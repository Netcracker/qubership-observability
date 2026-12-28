package cli_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/cli"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func TestCollectWritesResultAndSnapshot(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, server.URL)
	t.Chdir(dir)

	_, stderr := runCLI(t, 0, "collect", "--kubeconfig", config, "--dump-snapshot", "snapshot.json")
	for _, want := range []string{"Reading Kubernetes resources", "Evaluating checks", "Result saved. Run fleet-manager render with this file", "path=demo-context.json", "outcome=completed", "elapsed="} {
		if !bytes.Contains(stderr, []byte(want)) {
			t.Errorf("collect stderr = %s, want %q", stderr, want)
		}
	}
	if bytes.Contains(stderr, []byte("fleet-manager rbac")) {
		t.Errorf("successful reads stderr = %s, want no RBAC warning", stderr)
	}
	doc := decodeResult(t, readFile(t, "demo-context.json"))
	if got, want := doc.Runs[0].CollectorVersion, buildversion.Current().Version; got != want {
		t.Errorf("collect result runs[0].collectorVersion = %q, want %q", got, want)
	}
	if got := doc.Cluster.Name; got != "demo-context" {
		t.Errorf("result cluster name = %q, want %q", got, "demo-context")
	}
	if got := doc.Cluster.Context; got != "demo-context" {
		t.Errorf("result context = %q, want %q", got, "demo-context")
	}
	if got := doc.Runs[0].VerificationTarget; got.Context != "demo-context" || !got.ExplicitKubeconfig {
		t.Errorf("collect --kubeconfig verification target = %+v, want context demo-context and explicit kubeconfig", got)
	}
	if got := doc.Runs[0].Outcome; got != "completed" {
		t.Errorf("result outcome = %q, want %q", got, "completed")
	}
	var snap snapshot.Snapshot
	if err := json.Unmarshal(readFile(t, "snapshot.json"), &snap); err != nil {
		t.Fatal(err)
	}
	replayed, _ := runCLI(t, 0, "collect", "--from-snapshot", "snapshot.json", "-o", "-")
	live, replay := doc.Runs[0], decodeResult(t, replayed).Runs[0]
	if !replay.Started.Equal(live.Started) || !replay.Observed.Equal(live.Observed) {
		t.Errorf("replay interval = %v to %v, want %v to %v", replay.Started, replay.Observed, live.Started, live.Observed)
	}
	if got := snap.Kubernetes["v1/nodes"].Cluster.Outcome; got != snapshot.OK {
		t.Errorf("snapshot v1/nodes outcome = %q, want %q", got, snapshot.OK)
	}
}

func TestCollectRecordsConnectionPrerequisites(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	config := writeKubeconfig(t, t.TempDir(), server.URL)
	secondConfig := writeKubeconfig(t, t.TempDir(), server.URL)
	defaultConfig := clientcmd.RecommendedHomeFile
	clientcmd.RecommendedHomeFile = config
	t.Cleanup(func() { clientcmd.RecommendedHomeFile = defaultConfig })

	for _, tc := range []struct {
		name, env, want string
		flags           []string
	}{
		{
			name:  "request timeout with an explicit context and cluster label",
			flags: []string{"--context", "demo-context", "--cluster-name", "demo", "--request-timeout", "0"},
			want:  `{"context":"demo-context","connection":{"flags":["request-timeout"]}}`,
		},
		{
			name: "unmodified defaults",
			want: `{"context":"demo-context","connection":{}}`,
		},
		{
			name: "environment",
			env:  config + string(os.PathListSeparator) + secondConfig,
			want: `{"context":"demo-context","connection":{"kubeconfigFromEnv":true}}`,
		},
		{
			name:  "flag overrides environment",
			env:   secondConfig,
			flags: []string{"--kubeconfig", config},
			want:  `{"context":"demo-context","explicitKubeconfig":true,"connection":{}}`,
		},
		{
			name:  "impersonation and merged configuration",
			env:   config + string(os.PathListSeparator) + secondConfig,
			flags: []string{"--as", "verification-reader", "--as-group", "viewers", "--as-group", "auditors", "--as-uid", "42"},
			want:  `{"context":"demo-context","connection":{"kubeconfigFromEnv":true,"flags":["as","as-group","as-uid"]}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KUBECONFIG", tc.env)
			stdout, _ := runCLI(t, 0, append([]string{"collect", "-o", "-"}, tc.flags...)...)
			var doc struct {
				Runs []struct {
					VerificationTarget map[string]any
				}
			}
			if err := json.Unmarshal(stdout, &doc); err != nil {
				t.Fatal(err)
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			for _, diff := range jsondiff.Compare(want, doc.Runs[0].VerificationTarget) {
				t.Errorf("collect verificationTarget%s", diff)
			}
		})
	}
}

func TestCollectRecordsInClusterServiceAccount(t *testing.T) {
	if os.Getenv("FLEET_TEST_IN_CLUSTER") != "1" {
		t.Skip("requires a writable test service-account directory")
	}

	const token = "test-service-account-token"
	api := kubernetesHandler(emptyCoreList)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "missing test service-account authentication", http.StatusUnauthorized)
			return
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	const serviceAccount = "/var/run/secrets/kubernetes.io/serviceaccount"
	for _, fixture := range []struct {
		name string
		data []byte
	}{
		{name: "token", data: []byte(token)},
		{name: "ca.crt", data: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})},
	} {
		path := filepath.Join(serviceAccount, fixture.name)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
		_, err = file.Write(fixture.data)
		if err := errors.Join(err, file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	host, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBERNETES_SERVICE_HOST", host)
	t.Setenv("KUBERNETES_SERVICE_PORT", port)
	t.Setenv("KUBECONFIG", "")
	dir := t.TempDir()
	defaultConfig := clientcmd.RecommendedHomeFile
	clientcmd.RecommendedHomeFile = filepath.Join(dir, "absent-kubeconfig")
	t.Cleanup(func() { clientcmd.RecommendedHomeFile = defaultConfig })

	output := filepath.Join(dir, "pod.json")
	runCLI(t, 0, "collect", "--cluster-name", "pod", "-o", output)
	var doc struct {
		Runs []struct {
			VerificationTarget map[string]any
		}
	}
	if err := json.Unmarshal(readFile(t, output), &doc); err != nil {
		t.Fatal(err)
	}
	if got := len(doc.Runs); got != 1 {
		t.Fatalf("collect result run count = %d, want 1", got)
	}
	want := map[string]any{"context": "", "connection": map[string]any{"inCluster": true}}
	for _, diff := range jsondiff.Compare(want, doc.Runs[0].VerificationTarget) {
		t.Errorf("collect verificationTarget%s", diff)
	}
}

func TestCollectSnapshotOmitsConnectionCredentials(t *testing.T) {
	const (
		token    = "test-connection-token"
		username = "test-url-user"
		password = "test-url-password"
	)
	server := httptest.NewTLSServer(kubernetesHandler(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/nodes" {
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("GET /api/v1/nodes did not carry the configured bearer token")
			}
			http.Error(w, "access denied for "+username+" "+password+" "+token, http.StatusForbidden)
			return
		}
		emptyCoreList(w, r)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	address := "https://" + url.UserPassword(username, password).String() + "@" + server.Listener.Addr().String()
	config := writeKubeconfig(t, dir, address)
	tokenFile := writeFile(t, dir, "token", []byte(token))
	snapshotPath := filepath.Join(dir, "snapshot.json")

	stdout, _ := runCLI(t, 0, "collect", "--kubeconfig", config, "--token-file", tokenFile,
		"--insecure-skip-tls-verify", "--dump-snapshot", snapshotPath, "-o", "-")
	data := readFile(t, snapshotPath)
	for _, credential := range []struct{ name, value string }{
		{name: "bearer token", value: token},
		{name: "URL username", value: username},
		{name: "URL password", value: password},
		{name: "kubeconfig path", value: config},
		{name: "token file path", value: tokenFile},
	} {
		if bytes.Contains(data, []byte(credential.value)) {
			t.Errorf("snapshot %q contains the planted %s", snapshotPath, credential.name)
		}
		if bytes.Contains(stdout, []byte(credential.value)) {
			t.Errorf("collect result contains the planted %s", credential.name)
		}
	}
	var snap snapshot.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatal(err)
	}
	read := snap.Kubernetes["v1/nodes"].Cluster
	if read.Outcome != snapshot.Forbidden {
		t.Errorf("snapshot v1/nodes outcome = %q, want %q", read.Outcome, snapshot.Forbidden)
	}
	const want = "HTTP 403: access denied for [redacted] [redacted] [redacted]"
	if redacted := strings.NewReplacer(token, "[test token]", username, "[test username]", password, "[test password]").
		Replace(read.Error); redacted != want {
		t.Errorf("snapshot v1/nodes error = %q, want %q", redacted, want)
	}
}

func TestCollectKeepsOnlyScrapeJobNamesFromNamedSecret(t *testing.T) {
	const canary = "test-secret-value-should-not-leave-extractor"
	const secretPath = "/api/v1/namespaces/monitoring/secrets/vmagent-k8s"
	const job = "serviceScrape/monitoring/sample/0"
	encodeConfig := func(config string) string {
		t.Helper()
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if _, err := io.WriteString(writer, config); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(compressed.Bytes())
	}
	valid := encodeConfig(fmt.Sprintf("scrape_configs:\n- job_name: %s\n  bearer_token: %s\n", job, canary))
	for _, tc := range []struct {
		name    string
		code    int
		data    string
		padding int
		want    string
	}{
		{"readable", http.StatusOK, valid, 0, "ok"},
		{"absent", http.StatusNotFound, "", 0, "absent"},
		{"forbidden with payload in diagnostic", http.StatusForbidden, "", 0, "forbidden"},
		{"missing configuration key", http.StatusOK, "", 0, "failed"},
		{"invalid gzip", http.StatusOK, base64.StdEncoding.EncodeToString([]byte(canary)), 0, "failed"},
		{"invalid YAML", http.StatusOK, encodeConfig("scrape_configs: [" + canary), 0, "failed"},
		{"non-string job name", http.StatusOK, encodeConfig("scrape_configs: [{job_name: 17}]"), 0, "failed"},
		{"oversized API response", http.StatusOK, valid, 2 << 20, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/apis/monitoring.netcracker.com/v1":
					_, _ = io.WriteString(w, `{"groupVersion":"monitoring.netcracker.com/v1","resources":[{"name":"platformmonitorings","namespaced":true}]}`)
				case "/apis/monitoring.netcracker.com/v1/platformmonitorings":
					_, _ = io.WriteString(w, `{"items":[{"metadata":{"namespace":"monitoring","name":"platform","uid":"installation-id"}}]}`)
				case "/apis/operator.victoriametrics.com/v1beta1":
					_, _ = io.WriteString(w, `{"groupVersion":"operator.victoriametrics.com/v1beta1","resources":[{"name":"vmagents","namespaced":true}]}`)
				case "/apis/operator.victoriametrics.com/v1beta1/vmagents":
					_, _ = io.WriteString(w, `{"items":[{"metadata":{"namespace":"monitoring","name":"k8s","ownerReferences":[{"apiVersion":"monitoring.netcracker.com/v1","kind":"PlatformMonitoring","name":"platform","uid":"installation-id","controller":true}]}}]}`)
				case secretPath:
					w.WriteHeader(tc.code)
					if tc.code != http.StatusOK {
						_, _ = io.WriteString(w, canary)
						return
					}
					if tc.padding > 0 {
						_, _ = io.WriteString(w, strings.Repeat(" ", tc.padding))
					}
					secretData := map[string]string{"unrelated": canary}
					if tc.data != "" {
						secretData["vmagent.yaml.gz"] = tc.data
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": secretData})
				default:
					if strings.Contains(r.URL.Path, "/secrets") {
						t.Errorf("unexpected Secret request %s %s", r.Method, r.URL.Path)
					}
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			dir := t.TempDir()
			dump := filepath.Join(dir, "snapshot.json")
			stdout, stderr := runCLI(t, 0, "collect", "--kubeconfig", writeKubeconfig(t, dir, server.URL),
				"--log-level", "debug", "--dump-snapshot", dump, "-o", "-")
			data := readFile(t, dump)
			wantWarnings := 0
			if tc.code == http.StatusForbidden {
				wantWarnings = 1
			}
			if got := bytes.Count(stderr, []byte("fleet-manager rbac")); got != wantWarnings {
				t.Errorf("Secret GET with HTTP %d produced %d RBAC warnings, want %d", tc.code, got, wantWarnings)
			}
			for name, output := range map[string][]byte{"result": stdout, "log": stderr, "snapshot dump": data} {
				if bytes.Contains(output, []byte(canary)) || bytes.Contains(output, []byte(base64.StdEncoding.EncodeToString([]byte(canary)))) || (tc.data != "" && bytes.Contains(output, []byte(tc.data))) {
					t.Errorf("%s contains Secret content", name)
				}
			}
			var snap snapshot.Snapshot
			if err := json.Unmarshal(data, &snap); err != nil {
				t.Fatal(err)
			}
			read := snap.Derived[snapshot.ScrapeJobs]
			if read.Outcome != snapshot.OK || len(read.Items) != 1 {
				t.Fatalf("scrape job read outcome=%s, count=%d, want ok and one agent", read.Outcome, len(read.Items))
			}
			fact := read.Items[0].(map[string]any)
			if fact["outcome"] != tc.want {
				t.Errorf("agent outcome = %v, want %s", fact["outcome"], tc.want)
			}
			if tc.want == "ok" && !bytes.Contains(data, []byte(job)) {
				t.Errorf("snapshot does not contain job %q", job)
			}
			if tc.want != "ok" && !strings.Contains(fmt.Sprint(fact["error"]), "monitoring/vmagent-k8s") {
				t.Error("failure diagnostic does not identify the Secret")
			}
		})
	}
}

func TestCollectExitCodes(t *testing.T) {
	unauthorized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Unauthorized as demo-user"}`, http.StatusUnauthorized)
	}))
	t.Cleanup(unauthorized.Close)
	unreachable := httptest.NewServer(http.NotFoundHandler())
	unreachable.Close()
	server := serveKubernetes(t, emptyCoreList)

	dir := t.TempDir()
	for _, tc := range []struct {
		name   string
		server string
		flags  []string
		output string
		want   int
		stderr string
	}{
		{
			name: "discovery unauthorized", server: unauthorized.URL,
			output: filepath.Join(dir, "unauthorized.json"), want: 2,
			stderr: "cannot reach or authenticate to the Kubernetes API server during discovery",
		},
		{
			name: "discovery unreachable", server: unreachable.URL,
			output: filepath.Join(dir, "unreachable.json"), want: 2,
			stderr: "cannot reach or authenticate to the Kubernetes API server during discovery (check network access",
		},
		{
			name: "unknown context", server: server.URL, flags: []string{"--context", "absent"},
			output: filepath.Join(dir, "unknown-context.json"), want: 1,
		},
		{
			name: "unwritable output", server: server.URL,
			output: filepath.Join(dir, "absent", "result.json"), want: 1, stderr: "writable directory",
		},
		{
			name: "invalid timeout", server: server.URL, flags: []string{"--timeout", "0s"},
			output: filepath.Join(dir, "invalid-timeout.json"), want: 1,
		},
		{
			name: "NaN QPS", server: server.URL, flags: []string{"--qps", "NaN"},
			output: filepath.Join(dir, "nan-qps.json"), want: 1,
		},
		{
			name: "zero QPS", server: server.URL, flags: []string{"--qps", "0"},
			output: filepath.Join(dir, "zero-qps.json"), want: 1,
		},
		{
			name: "negative QPS", server: server.URL, flags: []string{"--qps", "-1"},
			output: filepath.Join(dir, "negative-qps.json"), want: 1,
		},
		{
			name: "invalid burst", server: server.URL, flags: []string{"--burst", "-1"},
			output: filepath.Join(dir, "invalid-burst.json"), want: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := writeKubeconfig(t, t.TempDir(), tc.server)
			args := append([]string{"collect", "--kubeconfig", config, "-o", tc.output}, tc.flags...)
			_, stderr := runCLI(t, tc.want, args...)
			if !strings.Contains(string(stderr), tc.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.stderr)
			}
			assertAbsent(t, tc.output)
		})
	}
}

func TestCollectReportsConnectionSetupErrorsBeforeDiscovery(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		kubernetesHandler(emptyCoreList)(w, r)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	base := string(readFile(t, writeKubeconfig(t, dir, server.URL)))
	badCA := writeFile(t, dir, "invalid-ca.crt", []byte("not a certificate"))
	for _, tc := range []struct {
		name, config, diagnostic string
		flags                    []string
	}{
		{"absent cluster", strings.Replace(base, "cluster: demo", "cluster: missing", 1), "check --kubeconfig and the current context", nil},
		{"basic auth", strings.Replace(base, "user: {}", "user: {username: user, password: password}", 1), "basic authentication is unsupported", nil},
		{"non-HTTP server", strings.Replace(base, server.URL, "ftp://example.test", 1), "must be an HTTP or HTTPS URL", nil},
		{"malformed CA", base, "cannot configure Kubernetes HTTP transport", []string{"--certificate-authority", badCA}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caseDir := t.TempDir()
			config := writeFile(t, caseDir, "config", []byte(tc.config))
			out := filepath.Join(caseDir, "output.json")
			args := append([]string{"collect", "--kubeconfig", config, "-o", out}, tc.flags...)
			_, stderr := runCLI(t, 1, args...)
			if !strings.Contains(string(stderr), tc.diagnostic) {
				t.Errorf("collect stderr = %q, want %q", stderr, tc.diagnostic)
			}
			assertAbsent(t, out)
		})
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("discovery requests for invalid configurations = %d, want 0", got)
	}
}

func TestCollectRejectsExplicitlyEmptyPathsBeforeConnecting(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		kubernetesHandler(emptyCoreList)(w, r)
	}))
	t.Cleanup(server.Close)
	config := writeKubeconfig(t, dir, server.URL)
	for _, flag := range []string{"--output", "--dump-snapshot", "--from-snapshot"} {
		t.Run(flag, func(t *testing.T) {
			before := requests.Load()
			_, stderr := runCLI(t, 1, "collect", "--kubeconfig", config, flag+"=")
			if !strings.Contains(string(stderr), flag+" requires a path") {
				t.Errorf("stderr = %q, want diagnostic for an empty %s", stderr, flag)
			}
			if got := requests.Load() - before; got != 0 {
				t.Errorf("Kubernetes requests with empty %s = %d, want 0", flag, got)
			}
			assertAbsent(t, filepath.Join(dir, "demo-context.json"))
		})
	}
}

func TestCollectWritesPartialResultOnDeadline(t *testing.T) {
	var nodesRequested atomic.Bool
	server := serveKubernetes(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/nodes" {
			nodesRequested.Store(true)
			<-r.Context().Done()
			return
		}
		emptyCoreList(w, r)
	})
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, server.URL)
	output := filepath.Join(dir, "result.json")

	runCLI(t, 0, "collect", "--kubeconfig", config, "--timeout", "1s", "-o", output)
	doc := decodeResult(t, readFile(t, output))
	if !nodesRequested.Load() {
		t.Error("GET /api/v1/nodes did not start before the collection deadline")
	}
	run := doc.Runs[0]
	if run.Outcome != "partial" {
		t.Errorf("result outcome = %q, want %q", run.Outcome, "partial")
	}
	if count := doc.Cluster.NamespaceCount; count == nil {
		t.Error("result namespace count = nil, want 0 from the completed list")
	} else if *count != 0 {
		t.Errorf("result namespace count = %d, want 0 from the completed list", *count)
	}
	for _, limitation := range run.Limitations {
		if strings.HasPrefix(limitation, "v1/nodes (failed)") {
			return
		}
	}
	t.Errorf("result limitations = %q, want a failed nodes read", run.Limitations)
}

func TestCollectWritesPartialResultWhenRateLimitExceedsDeadline(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	config := writeKubeconfig(t, t.TempDir(), server.URL)

	for _, tc := range []struct {
		name string
		qps  string
		want string
	}{
		{name: "rate limit exceeds deadline", qps: "0.01", want: "partial"},
		{name: "rate limit allows all reads", qps: "1000", want: "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, _ := runCLI(t, 0, "collect", "--kubeconfig", config,
				"--qps", tc.qps, "--burst", "1", "--timeout", "1s", "-o", "-")
			doc := decodeResult(t, stdout)
			run := doc.Runs[0]
			if run.Outcome != tc.want {
				t.Errorf("result outcome with --qps %s = %q, want %q; limitations = %q",
					tc.qps, run.Outcome, tc.want, run.Limitations)
			}
		})
	}
}

func TestCommandsReportInvalidLogLevelInRequestedFormat(t *testing.T) {
	const message = `invalid --log-level "warning" (use debug, info, warn, or error)`
	for _, command := range []string{"version", "collect"} {
		t.Run(command+" JSON", func(t *testing.T) {
			stdout, stderr := runCLI(t, 1, command, "--log-level", "warning", "--log-format", "json")
			if len(stdout) != 0 {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			var entry struct{ Level, Msg, Command string }
			if err := json.Unmarshal(stderr, &entry); err != nil {
				t.Fatalf("stderr = %q, want a JSON log record: %v", stderr, err)
			}
			if entry.Level != "ERROR" || entry.Msg != message || entry.Command != "fleet-manager "+command {
				t.Errorf("log level, message and command = (%q, %q, %q), want (%q, %q, %q)",
					entry.Level, entry.Msg, entry.Command, "ERROR", message, "fleet-manager "+command)
			}
		})
	}
	t.Run("text", func(t *testing.T) {
		_, stderr := runCLI(t, 1, "version", "--log-level", "warning", "--log-format", "text")
		if !strings.Contains(string(stderr), "level=ERROR") || !strings.Contains(string(stderr), "invalid --log-level") {
			t.Errorf("stderr = %q, want a text error naming --log-level", stderr)
		}
	})
}

func TestCollectWritesStdoutAndLogsToStderr(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	config := writeKubeconfig(t, t.TempDir(), server.URL)

	stdout, stderr := runCLI(t, 0, "--log-format", "json", "collect", "--kubeconfig", config, "--log-level", "debug", "-o", "-")
	decodeResult(t, stdout)
	decoder := json.NewDecoder(bytes.NewReader(stderr))
	foundCompletion := false
	for {
		var record struct {
			Level string
			Msg   string
		}
		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("decode stderr log record: %v; stderr = %q", err, stderr)
		}
		foundCompletion = foundCompletion || (record.Level == "DEBUG" && record.Msg == "Kubernetes collection finished")
	}
	if !foundCompletion {
		t.Errorf("stderr = %q, want a debug collection completion record", stderr)
	}
}

func TestCollectFromSnapshotWithoutClusterAccess(t *testing.T) {
	dir := t.TempDir()
	saved := writeFile(t, dir, "snapshot.json", []byte(`{
		"snapshotVersion":1,"cluster":"replay","observedAt":"2026-12-07T08:30:04.25Z","kubernetes":{"v1/nodes":{"scope":"cluster","outcome":"ok","items":[]}}
	}`))

	stdout, _ := runCLI(t, 0, "collect", "--from-snapshot", saved,
		"--kubeconfig", filepath.Join(dir, "unavailable-kubeconfig"), "-o", "-")
	doc := decodeResult(t, stdout)
	if run := doc.Runs[0]; !run.Started.Equal(run.Observed) {
		t.Errorf("snapshot without a start replayed from %v to %v, want the observation for both", run.Started, run.Observed)
	}
	if got, want := doc.Runs[0].Observed.Format(time.RFC3339Nano), "2026-12-07T08:30:04.25Z"; got != want {
		t.Errorf("replay run observed = %s, want snapshot time %s", got, want)
	}

	if got, want := doc.Runs[0].CollectorVersion, buildversion.Current().Version; got != want {
		t.Errorf("collect result runs[0].collectorVersion = %q, want %q", got, want)
	}
	if got := doc.Cluster.Name; got != "replay" {
		t.Errorf("result cluster name = %q, want %q", got, "replay")
	}
	if got := doc.Cluster.Context; got != "" {
		t.Errorf("result context = %q, want empty for a replay", got)
	}
	if got := doc.Runs[0].VerificationTarget.Connection; got != nil {
		t.Errorf("Replay verification connection = %+v, want omitted live prerequisites", got)
	}
	if count := doc.Cluster.NodeCount; count == nil {
		t.Error("result node count = nil, want 0 from the snapshot")
	} else if *count != 0 {
		t.Errorf("result node count = %d, want 0 from the snapshot", *count)
	}
}

func TestCollectReplayStartAtOrAfterObservation(t *testing.T) {
	observed := time.Date(2026, 12, 7, 8, 30, 4, 0, time.UTC)
	for _, offset := range []time.Duration{0, time.Nanosecond} {
		t.Run(offset.String(), func(t *testing.T) {
			data := fmt.Sprintf(`{"snapshotVersion":1,"cluster":"replay","kubernetes":{},
				"startedAt":%q,"observedAt":%q}`,
				observed.Add(offset).Format(time.RFC3339Nano), observed.Format(time.RFC3339Nano))
			saved := writeFile(t, t.TempDir(), "snapshot.json", []byte(data))
			stdout, _ := runCLI(t, 0, "collect", "--from-snapshot", saved, "-o", "-")
			run := decodeResult(t, stdout).Runs[0]
			if !run.Started.Equal(observed) || !run.Observed.Equal(observed) {
				t.Errorf("replay interval = [%s, %s], want both bounds at %s", run.Started, run.Observed, observed)
			}
		})
	}
}

func TestCollectReplayKeepsDefaultOutputInWorkingDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	saved := writeFile(t, dir, "snapshot.json", []byte(`{"snapshotVersion":1,"cluster":"replay","kubernetes":{}}`))
	t.Chdir(dir)

	started := time.Now()
	runCLI(t, 0, "collect", "--from-snapshot", saved, "--cluster-name", "../outside")
	finished := time.Now()
	doc := decodeResult(t, readFile(t, "..%2Foutside.json"))
	if got := doc.Runs[0].Started; got.Before(started) || got.After(doc.Runs[0].Observed) {
		t.Errorf("old snapshot replay start = %s, want a timestamp in [%s, %s]", got, started, doc.Runs[0].Observed)
	}
	if got := doc.Runs[0].Observed; got.Before(started) || got.After(finished) {
		t.Errorf("old snapshot replay observed = %s, want a timestamp in [%s, %s]", got, started, finished)
	}
	if got := doc.Cluster.Name; got != "../outside" {
		t.Errorf("result cluster name = %q, want %q", got, "../outside")
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "work" {
			t.Errorf("unexpected entry %q in working directory's parent", entry.Name())
		}
	}
}

func TestCollectPreservesKubeconfigInputs(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	for _, source := range []string{"explicit config", "environment config", "snapshot destination"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			oldPath := writeKubeconfig(t, dir, server.URL)
			path := filepath.Join(dir, "demo-context.json")
			if err := os.Rename(oldPath, path); err != nil {
				t.Fatal(err)
			}
			want := readFile(t, path)
			args := []string{"collect"}
			switch source {
			case "explicit config":
				args = append(args, "--kubeconfig", path)
			case "environment config":
				t.Setenv("KUBECONFIG", path)
			case "snapshot destination":
				alias := filepath.Join(dir, "snapshot.json")
				if err := os.Symlink(path, alias); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--kubeconfig", path, "--dump-snapshot", alias, "-o", "-")
			}
			code, stdout, stderr := invokeCLI(t, args...)
			if code != 1 || len(stdout) != 0 {
				t.Errorf("collect exit code and stdout size = (%d, %d), want (1, 0); stderr: %s", code, len(stdout), stderr)
			}
			if got := readFile(t, path); !bytes.Equal(got, want) {
				t.Errorf("collect changed kubeconfig %q (%d bytes, want the original %d bytes)", path, len(got), len(want))
			}
		})
	}
}

func TestCollectPreservesCredentialFiles(t *testing.T) {
	server := httptest.NewTLSServer(kubernetesHandler(emptyCoreList))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, server.URL)
	token := writeFile(t, dir, "token", []byte("test-bearer-token"))
	pemCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	ca := writeFile(t, dir, "ca.crt", pemCA)
	for _, credential := range []struct{ name, path string }{{"bearer token", token}, {"certificate authority", ca}} {
		t.Run(credential.name, func(t *testing.T) {
			before := readFile(t, credential.path)
			for _, options := range [][]string{{"-o", credential.path}, {"-o", "-", "--dump-snapshot", credential.path}} {
				args := append([]string{"collect", "--kubeconfig", config, "--token-file", token, "--certificate-authority", ca}, options...)
				stdout, stderr := runCLI(t, 1, args...)
				if len(stdout) != 0 || !strings.Contains(string(stderr), "refer to the same file") {
					t.Errorf("collect %q stdout length and stderr = %d, %q; want no result and a path collision diagnostic", options, len(stdout), stderr)
				}
				if got := readFile(t, credential.path); !bytes.Equal(got, before) {
					t.Errorf("collect changed the %s file", credential.name)
				}
			}
		})
	}
}

func TestCollectProtectsSnapshotFromResultOutput(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"snapshotVersion":1,"cluster":"example","kubernetes":{}}`)
	path := writeFile(t, dir, "example.json", data)
	t.Chdir(dir)

	runCLI(t, 1, "collect", "--from-snapshot", path)
	if got := readFile(t, path); !bytes.Equal(got, data) {
		t.Errorf("snapshot = %q, want original content %q", got, data)
	}
}

func TestCollectProtectsReplayInputThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"snapshotVersion":1,"cluster":"example","kubernetes":{}}`)
	path := writeFile(t, dir, "example.json", data)
	t.Chdir(dir)
	if err := os.Symlink("example.json", "snap.json"); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := invokeCLI(t, "collect", "--from-snapshot", "snap.json")
	if code != 1 {
		t.Errorf("collect --from-snapshot snap.json exit code = %d, want 1; stderr = %q", code, stderr)
	}
	if !bytes.Contains(stderr, []byte("snap.json")) || !bytes.Contains(stderr, []byte("example.json")) {
		t.Errorf("stderr = %q, want both paths snap.json and example.json", stderr)
	}
	if got := readFile(t, path); !bytes.Equal(got, data) {
		t.Errorf("snapshot begins with %q, want original content %q", got[:min(len(got), 150)], data)
	}
}

func TestCollectRejectsSnapshotDumpAliasingResult(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, server.URL)
	data := []byte("existing result")
	output := writeFile(t, dir, "result.json", data)
	dump := filepath.Join(dir, "dump.json")
	if err := os.Symlink(output, dump); err != nil {
		t.Fatal(err)
	}

	_, stderr := runCLI(t, 1, "collect", "--kubeconfig", config, "--dump-snapshot", dump, "-o", output)
	if !bytes.Contains(stderr, []byte(dump)) || !bytes.Contains(stderr, []byte(output)) {
		t.Errorf("stderr = %q, want both paths %q and %q", stderr, dump, output)
	}
	if got := readFile(t, output); !bytes.Equal(got, data) {
		t.Errorf("result = %q, want original content %q", got, data)
	}
	if got, err := os.Readlink(dump); err != nil || got != output {
		t.Errorf("readlink %q = %q, %v, want %q, nil", dump, got, err, output)
	}
}

func serveKubernetes(t *testing.T, list http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(kubernetesHandler(list))
	t.Cleanup(server.Close)
	return server
}

func kubernetesHandler(list http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"groupVersion":"v1","resources":[
				{"name":"nodes","namespaced":false},{"name":"namespaces","namespaced":false}]}`)
		case "/api/v1/nodes", "/api/v1/namespaces":
			list(w, r)
		default:
			http.NotFound(w, r)
		}
	}
}

func emptyCoreList(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"items":[]}`)
}

func writeKubeconfig(t *testing.T, dir, server string) string {
	t.Helper()
	// The kubeconfig fixture uses YAML indentation.
	// editorconfig-checker-disable
	body := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: demo
  cluster:
    server: %s
contexts:
- name: demo-context
  context:
    cluster: demo
    user: demo
users:
- name: demo
  user: {}
current-context: demo-context
`, server)
	// editorconfig-checker-enable
	return writeFile(t, dir, "kubeconfig", []byte(body))
}

func runCLI(t *testing.T, want int, args ...string) ([]byte, []byte) {
	t.Helper()
	got, stdout, stderr := invokeCLI(t, args...)
	if got != want {
		t.Fatalf("fleet-manager %q exit code = %d, want %d; stderr: %s", args, got, want, stderr)
	}
	return stdout, stderr
}

func invokeCLI(t *testing.T, args ...string) (int, []byte, []byte) {
	t.Helper()
	defer klog.CaptureState().Restore()
	var stdout, stderr bytes.Buffer
	code := cli.Run(t.Context(), args, &stdout, &stderr)
	return code, stdout.Bytes(), stderr.Bytes()
}

func decodeResult(t *testing.T, data []byte) result.ClusterResult {
	t.Helper()
	if err := schema.ValidateClusterResult(data); err != nil {
		t.Fatalf("result does not validate: %v; JSON: %s", err, data)
	}
	var doc result.ClusterResult
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if got := len(doc.Runs); got != 1 {
		t.Fatalf("result run count = %d, want 1", got)
	}
	if got := doc.Runs[0].ID; got == "" {
		t.Error("result run ID is empty")
	}
	return doc
}

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat %q error = %v, want %v", path, err, fs.ErrNotExist)
	}
}

func TestCollectReportsAuthenticationDiagnostic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Unauthorized as demo-user"}`, http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	config := writeKubeconfig(t, t.TempDir(), server.URL)

	_, stderr := runCLI(t, 2, "collect", "--kubeconfig", config, "-o", "-")
	if !bytes.Contains(stderr, []byte("HTTP 401: Unauthorized as demo-user")) {
		t.Errorf("stderr = %q, want the API's authentication diagnostic", stderr)
	}
}

func TestCollectWarnWritesFileWithoutInfoLogs(t *testing.T) {
	server := serveKubernetes(t, emptyCoreList)
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, server.URL)
	output := filepath.Join(dir, "result.json")
	_, stderr := runCLI(t, 0, "collect", "--kubeconfig", config, "--log-level", "warn", "-o", output)
	decodeResult(t, readFile(t, output))
	for _, message := range []string{"Reading Kubernetes resources", "Evaluating checks", "Result saved", "fleet-manager render"} {
		if bytes.Contains(stderr, []byte(message)) {
			t.Errorf("collect --log-level warn printed %q", message)
		}
	}
}
