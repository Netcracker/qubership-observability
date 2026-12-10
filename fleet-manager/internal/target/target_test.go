package target_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
	"github.com/spf13/pflag"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

const contexts = `apiVersion: v1
kind: Config
current-context: dev
contexts:
- name: dev
  context: {cluster: development}
- name: prod
  context: {cluster: production}
`

const clusters = `clusters:
- name: development
  cluster: {server: https://dev.example.test}
- name: production
  cluster: {server: https://prod.example.test}
`

func TestResolveSelectsKubeconfigContext(t *testing.T) {
	defaultPath := writeKubeconfig(t, contexts+clusters)
	explicitPath := writeKubeconfig(t, strings.ReplaceAll(contexts+clusters, "https://dev.", "https://explicit."))
	t.Setenv("KUBECONFIG", defaultPath)

	for _, tc := range []struct {
		name        string
		flags       []string
		clusterName string
		contextName string
		server      string
	}{
		{name: "current context", clusterName: "dev", contextName: "dev", server: "https://dev.example.test"},
		{name: "named context", flags: []string{"--context", "prod"}, clusterName: "prod", contextName: "prod",
			server: "https://prod.example.test"},
		{name: "explicit kubeconfig", flags: []string{"--kubeconfig", explicitPath}, clusterName: "dev", contextName: "dev",
			server: "https://explicit.example.test"},
		{name: "cluster override", flags: []string{"--cluster", "production", "--cluster-name", "prod"},
			clusterName: "prod", server: "https://prod.example.test"},
		{name: "server override", flags: []string{"--server", "https://prod.example.test", "--cluster-name", "prod"},
			clusterName: "prod", server: "https://prod.example.test"},
		{name: "same server override", flags: []string{"--server", "https://dev.example.test"},
			clusterName: "dev", contextName: "dev", server: "https://dev.example.test"},
		{name: "server override with equivalent root path", flags: []string{"--server", "https://dev.example.test/"},
			clusterName: "dev", contextName: "dev", server: "https://dev.example.test/"},
		{name: "server override with distinct path", flags: []string{"--server", "https://dev.example.test/tenant", "--cluster-name", "tenant"},
			clusterName: "tenant", server: "https://dev.example.test/tenant"},
		{name: "token with named context", flags: []string{"--token", "test-token"},
			clusterName: "dev", contextName: "dev", server: "https://dev.example.test"},
		{name: "explicit cluster name", flags: []string{"--cluster-name", "local"}, clusterName: "local", contextName: "dev",
			server: "https://dev.example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := options(t, tc.flags...).Resolve()
			if err != nil {
				t.Fatalf("Resolve() returned %v, want nil", err)
			}
			if connection.ClusterName != tc.clusterName || connection.ContextName != tc.contextName || connection.Config.Host != tc.server {
				t.Errorf("Resolve() cluster, context and server = (%q, %q, %q), want (%q, %q, %q)",
					connection.ClusterName, connection.ContextName, connection.Config.Host, tc.clusterName, tc.contextName, tc.server)
			}
		})
	}
}

func TestResolveKeepsVerificationContextForRedirectedConnection(t *testing.T) {
	t.Setenv("KUBECONFIG", writeKubeconfig(t, contexts+clusters))
	connection, err := options(t, "--context", "prod", "--server", "https://redirect.example.test",
		"--cluster-name", "redirected").Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := connection.VerificationContext, "prod"; got != want || connection.ContextName != "" {
		t.Errorf("Resolve() verification context = %q and cluster context = %q, want %q and empty",
			got, connection.ContextName, want)
	}
}

func TestResolveRecordsProxyEnvironmentWithoutValues(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "https://test:proxy-password@proxy.example.test")
	t.Setenv("NO_PROXY", "dev.example.test")
	t.Setenv("KUBECONFIG", writeKubeconfig(t, contexts+clusters))
	for _, tc := range []struct {
		name  string
		flags []string
		want  []string
	}{
		{name: "environment", want: []string{"HTTPS_PROXY", "NO_PROXY"}},
		{name: "override", flags: []string{"--proxy-url", "https://other.example.test"}},
		{name: "loopback", flags: []string{"--server", "https://127.0.0.1", "--cluster-name", "local"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := options(t, tc.flags...).Resolve()
			if err != nil {
				t.Fatal(err)
			}
			if got := connection.Connection.ProxyEnvironment; !slices.Equal(got, tc.want) {
				t.Errorf("Resolve() proxy environment names = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveRecordsConnectionOverridesWithoutValues(t *testing.T) {
	t.Setenv("KUBECONFIG", writeKubeconfig(t, contexts+clusters+"users:\n- name: reader\n  user: {}\n"))
	tokenFile := writeTargetFile(t, "private-token-file", "private-token")
	caFile := writeTargetFile(t, "private-ca-file", "")
	certFile := writeTargetFile(t, "private-cert-file", "")
	keyFile := writeTargetFile(t, "private-key-file", "")
	for _, tc := range []struct {
		name  string
		flags []string
		want  []string
	}{
		{"impersonation", []string{"--as=reader", "--as-group=viewers", "--as-uid=42"}, []string{"as", "as-group", "as-uid"}},
		{"certificate authority", []string{"--certificate-authority=" + caFile}, []string{"certificate-authority"}},
		{"client certificate", []string{"--client-certificate=" + certFile, "--client-key=" + keyFile}, []string{"client-certificate", "client-key"}},
		{"cluster", []string{"--cluster=production"}, []string{"cluster"}},
		{"disable compression", []string{"--disable-compression=true"}, []string{"disable-compression"}},
		{"explicit TLS verification", []string{"--insecure-skip-tls-verify=false"}, []string{"insecure-skip-tls-verify"}},
		{"proxy", []string{"--proxy-url=https://user:secret@proxy.example.test"}, []string{"proxy-url"}},
		{"request timeout", []string{"--request-timeout=30s"}, []string{"request-timeout"}},
		{"server shorthand", []string{"-s", "https://prod.example.test"}, []string{"server"}},
		{"TLS server name", []string{"--tls-server-name=api.example.test"}, []string{"tls-server-name"}},
		{"token", []string{"--token=private-token"}, []string{"token"}},
		{"token file", []string{"--token-file=" + tokenFile}, []string{"token-file"}},
		{"user", []string{"--user=reader"}, []string{"user"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := options(t, append([]string{"--cluster-name", "target"}, tc.flags...)...).Resolve()
			if err != nil {
				t.Fatalf("Resolve() returned %v, want nil", err)
			}
			if got := connection.Connection.Flags; !slices.Equal(got, tc.want) {
				t.Errorf("Resolve() prerequisite flags = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveRequiresNameWhenOverridingTheContextTarget(t *testing.T) {
	t.Setenv("KUBECONFIG", writeKubeconfig(t, contexts+clusters))
	for _, tc := range []struct {
		flag  string
		value string
	}{
		{flag: "--cluster", value: "production"},
		{flag: "--server", value: "https://prod.example.test"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			connection, err := options(t, tc.flag, tc.value).Resolve()
			if !errors.Is(err, target.ErrInvalidTarget) || !strings.Contains(err.Error(), "--cluster-name") {
				t.Errorf("Resolve(%s %s) = (%q, %v), want ErrInvalidTarget naming --cluster-name", tc.flag, tc.value, connection.ClusterName, err)
			}
		})
	}
}

func TestResolveMergesKubeconfigFiles(t *testing.T) {
	contextPath := writeKubeconfig(t, contexts+"clusters:\n- name: development\n  cluster: {server: https://first.example.test}\n")
	clusterPath := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n"+clusters)
	t.Setenv("KUBECONFIG", contextPath+string(os.PathListSeparator)+clusterPath)

	for _, tc := range []struct {
		name   string
		server string
	}{
		{name: "dev", server: "https://first.example.test"},
		{name: "prod", server: "https://prod.example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := options(t, "--context", tc.name).Resolve()
			if err != nil {
				t.Fatalf("Resolve() returned %v, want nil", err)
			}
			if connection.ClusterName != tc.name || connection.Config.Host != tc.server {
				t.Errorf("Resolve() name and server = (%q, %q), want (%q, %q)", connection.ClusterName, connection.Config.Host, tc.name, tc.server)
			}
		})
	}
}

func TestResolveSetsImpersonation(t *testing.T) {
	path := writeKubeconfig(t, contexts+clusters)
	connection, err := options(t, "--kubeconfig", path, "--as", "reader",
		"--as-group", "viewers", "--as-group", "auditors").Resolve()
	if err != nil {
		t.Fatalf("Resolve() returned %v, want nil", err)
	}
	wantGroups := []string{"viewers", "auditors"}
	if got := connection.Config.Impersonate; got.UserName != "reader" || !slices.Equal(got.Groups, wantGroups) {
		t.Errorf("Resolve() impersonation user and groups = (%q, %q), want (%q, %q)",
			got.UserName, got.Groups, "reader", wantGroups)
	}
}

func TestResolveRejectsInvalidKubeconfig(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{name: "missing file", flags: []string{"--kubeconfig", filepath.Join(t.TempDir(), "absent")}},
		{name: "unknown context", flags: []string{
			"--kubeconfig", writeKubeconfig(t, contexts+clusters), "--context", "absent",
		}},
		{name: "missing current context", flags: []string{
			"--kubeconfig", writeKubeconfig(t, strings.Replace(contexts+clusters, "current-context: dev", "current-context: absent", 1)),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, err := options(t, tc.flags...).Resolve()
			if !errors.Is(err, target.ErrInvalidTarget) || connection.Config != nil || connection.ClusterName != "" {
				t.Errorf("Resolve() config present, name and error = (%t, %q, %v), want (false, empty, ErrInvalidTarget)",
					connection.Config != nil, connection.ClusterName, err)
			}
		})
	}
}

func TestResolveRequiresClusterNameWithoutContext(t *testing.T) {
	path := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n")
	args := []string{"--kubeconfig", path, "--server", "https://api.example.test", "--token", "test-token"}
	connection, err := options(t, args...).Resolve()
	if !errors.Is(err, target.ErrInvalidTarget) || connection.Config != nil || connection.ClusterName != "" {
		t.Errorf("Resolve() without a context or cluster name = (config present: %t, name: %q, error: %v), want no target and ErrInvalidTarget",
			connection.Config != nil, connection.ClusterName, err)
	}
	if err == nil || !strings.Contains(err.Error(), "--cluster-name") {
		t.Errorf("Resolve() error = %v, want a message naming --cluster-name", err)
	}

	connection, err = options(t, append(args, "--cluster-name", "remote")...).Resolve()
	if err != nil || connection.Config == nil || connection.ClusterName != "remote" {
		t.Errorf("Resolve(--cluster-name remote) = (config present: %t, name: %q, error: %v), want (true, remote, nil)",
			connection.Config != nil, connection.ClusterName, err)
		return
	}
	if got := connection.Connection; !got.NoContext || got.InCluster {
		t.Errorf("Resolve() noContext = %t and inCluster = %t, want true and false", got.NoContext, got.InCluster)
	}
}

func TestResolveRejectsBearerTokenOverHTTP(t *testing.T) {
	const token = "test-http-bearer-token"
	credentials := map[string]string{"bearer token": token}
	path := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n")
	for _, tc := range []struct {
		flag  string
		value string
	}{
		{flag: "--token", value: token},
		{flag: "--token-file", value: writeTargetFile(t, "token", token)},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			connection, err := options(t, "--kubeconfig", path, "--server", "http://api.example.test",
				"--cluster-name", "cluster-"+token, tc.flag, tc.value).Resolve()
			assertRedacted(t, connection.ClusterName, "cluster name", credentials)
			if connection.Config != nil {
				verifyBearerRequest(t, connection.Config, "")
				t.Error("Resolve() returned an HTTP configuration with a bearer token flag")
			}
			if !errors.Is(err, target.ErrInvalidTarget) || !strings.Contains(err.Error(), "HTTPS") {
				t.Errorf("Resolve() error = %s, want ErrInvalidTarget explaining the HTTPS requirement", maskedError(err, credentials))
			}
		})
	}
}

func TestResolveSendsBearerTokenOverHTTPS(t *testing.T) {
	const token = "test-https-bearer-token"
	credentials := map[string]string{"bearer token": token}
	path := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n")
	for _, tc := range []struct {
		flag  string
		value string
	}{
		{flag: "--token", value: token},
		{flag: "--token-file", value: writeTargetFile(t, "token", " \n"+token+"\n")},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			connection, err := options(t, "--kubeconfig", path, "--server", "https://api.example.test",
				"--cluster-name", "cluster-"+token, tc.flag, tc.value).Resolve()
			if err != nil {
				t.Fatalf("Resolve() error = %s, want nil", maskedError(err, credentials))
			}
			assertRedacted(t, connection.ClusterName, "cluster name", credentials)
			verifyBearerRequest(t, connection.Config, token)
		})
	}
}

func TestResolveRejectsInvalidTokenFile(t *testing.T) {
	const token = "test-conflicting-bearer-token"
	credentials := map[string]string{"bearer token": token}
	path := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n")
	for _, tc := range []struct {
		name    string
		flags   []string
		message string
	}{
		{name: "missing file", flags: []string{"--token-file", filepath.Join(t.TempDir(), "absent")},
			message: "cannot read --token-file"},
		{name: "whitespace only", flags: []string{"--token-file", writeTargetFile(t, "token", " \t\n")},
			message: "--token-file must contain a bearer token"},
		{name: "conflicting flags", flags: []string{"--token-file", writeTargetFile(t, "token", token), "--token", token},
			message: "use either --token or --token-file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--kubeconfig", path, "--server", "https://api.example.test", "--cluster-name", "cluster"}
			_, err := options(t, append(args, tc.flags...)...).Resolve()
			if !errors.Is(err, target.ErrInvalidTarget) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Resolve() error = %s, want ErrInvalidTarget with %q", maskedError(err, credentials), tc.message)
			}
			assertRedacted(t, err.Error(), "target setup error", credentials)
		})
	}
}

func TestResolveSetsClientCertificateAndKey(t *testing.T) {
	path := writeKubeconfig(t, contexts+clusters)
	cert := writeTargetFile(t, "client.crt", "test certificate")
	key := writeTargetFile(t, "client.key", "test key")
	connection, err := options(t, "--kubeconfig", path, "--client-certificate", cert, "--client-key", key).Resolve()
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	if got := connection.Config.CertFile; got != cert {
		t.Errorf("Resolve() CertFile = %q, want %q", got, cert)
	}
	if got := connection.Config.KeyFile; got != key {
		t.Errorf("Resolve() KeyFile = %q, want %q", got, key)
	}
}

func verifyBearerRequest(t *testing.T, config *rest.Config, wantToken string) {
	t.Helper()
	var requests int
	config.Wrap(func(http.RoundTripper) http.RoundTripper {
		return transportFunc(func(req *http.Request) (*http.Response, error) {
			requests++
			want := ""
			if wantToken != "" {
				want = "Bearer " + wantToken
			}
			if got := req.Header.Get("Authorization"); got != want {
				t.Errorf("Authorization header present = %t, want %t with the expected credential", got != "", want != "")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
	})
	client, err := rest.HTTPClientFor(config)
	if err != nil {
		t.Fatal("HTTPClientFor() failed for the resolved target")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, config.Host, nil)
	if err != nil {
		t.Fatal("NewRequestWithContext() failed for the resolved server")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("Do() failed for the recording transport")
	}
	_ = resp.Body.Close()
	if requests != 1 {
		t.Errorf("recorded requests = %d, want 1", requests)
	}
}

func TestResolveRedactsKubeconfigCredentials(t *testing.T) {
	const (
		token    = "test-kubeconfig-bearer-token"
		username = "test-url-username"
		password = "test-url-password"
		server   = "https://" + username + ":" + password + "@api.example.test"
	)
	credentials := map[string]string{"bearer token": token, "URL username": username, "URL password": password}
	input := `apiVersion: v1
kind: Config
current-context: protected
contexts:
- name: protected
  context: {cluster: cluster, user: reader}
clusters:
- name: cluster
  cluster: {server: ` + server + `}
users:
- name: reader
  user: {token: ` + token + `}
`
	path := writeKubeconfig(t, input)
	connection, err := options(t, "--kubeconfig", path,
		"--cluster-name", "protected-"+username+"-"+password+"-"+token).Resolve()
	if err != nil {
		t.Fatalf("Resolve() error = %s, want nil", maskedError(err, credentials))
	}
	assertRedacted(t, connection.ClusterName, "cluster name", credentials)
	assertRedacted(t, connection.Config.Host, "API server address", credentials)
	if !strings.HasPrefix(connection.ClusterName, "protected-") {
		t.Error("Resolve() removed the safe part of the cluster name")
	}
	if connection.Config.Host != "https://api.example.test" {
		t.Error("Resolve() did not preserve the API server's scheme and host")
	}

	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	connection.Config.Wrap(func(http.RoundTripper) http.RoundTripper {
		return transportFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer "+token {
				t.Error("collection request did not carry the configured bearer token")
			}
			if req.URL.User != nil {
				t.Error("collection request URL carries user information")
			}
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("access denied for " + username + " " + password + " " + token))}, nil
		})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	snap, err := collect.RunTarget(ctx, connection, map[string][]snapshot.Need{"check": {{Resource: "v1/pods"}}}, 1, logger)
	if err != nil {
		t.Fatalf("collect.RunTarget() error = %s for forbidden discovery, want nil", maskedError(err, credentials))
	}
	diagnostic := snap.Kubernetes["v1/pods"].Cluster.Error
	assertRedacted(t, diagnostic, "read diagnostic", credentials)
	if got, want := strings.Count(diagnostic, "[redacted]"), len(credentials); got != want {
		t.Errorf("read diagnostic redactions = %d, want %d", got, want)
	}
	if !strings.HasPrefix(diagnostic, "HTTP 403: access denied for ") {
		t.Errorf("read diagnostic = %q, want the HTTP status and denial message", mask(diagnostic, credentials))
	}
	if !strings.Contains(log.String(), "Kubernetes collection finished") {
		t.Error("collect.Run() did not log its completion")
	}
	assertRedacted(t, log.String(), "collection log", credentials)

	redactedContext := writeKubeconfig(t, strings.ReplaceAll(input, "protected", "protected-"+token))
	redacted, err := options(t, "--kubeconfig", redactedContext).Resolve()
	if err != nil {
		t.Fatalf("Resolve() error with a credential in the context = %s, want nil", maskedError(err, credentials))
	}
	if redacted.VerificationContext != "" || redacted.ContextName != "protected-[redacted]" {
		t.Errorf("Resolve() contexts = (%q, %q), want empty verification context and redacted cluster context",
			mask(redacted.VerificationContext, credentials), mask(redacted.ContextName, credentials))
	}

	_, err = options(t, "--kubeconfig", path, "--context", server+"/"+token).Resolve()
	if !errors.Is(err, target.ErrInvalidTarget) {
		t.Fatalf("Resolve() error for unknown context = %s, want ErrInvalidTarget", maskedError(err, credentials))
	}
	assertRedacted(t, err.Error(), "unknown context error", credentials)
}

func TestResolveDisablesExecPluginStdin(t *testing.T) {
	path := writeKubeconfig(t, `apiVersion: v1
kind: Config
current-context: managed
contexts:
- name: managed
  context: {cluster: cluster, user: exec}
clusters:
- name: cluster
  cluster: {server: https://api.example.test}
users:
- name: exec
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      command: test-plugin
      interactiveMode: Always
`)
	connection, err := options(t, "--kubeconfig", path).Resolve()
	if err != nil {
		t.Fatalf("Resolve() returned %v, want nil", err)
	}
	if connection.Config.ExecProvider == nil {
		t.Fatal("Resolve() exec provider is nil, want the kubeconfig exec provider")
	}
	if got := connection.Config.ExecProvider.InteractiveMode; got != clientcmdapi.NeverExecInteractiveMode {
		t.Errorf("Resolve() exec interactive mode = %q, want %q", got, clientcmdapi.NeverExecInteractiveMode)
	}
}

func options(t *testing.T, args ...string) *target.Options {
	t.Helper()
	flags := pflag.NewFlagSet("collect", pflag.ContinueOnError)
	var options target.Options
	options.AddFlags(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatalf("connection flags returned %v, want nil", err)
	}
	return &options
}

func writeKubeconfig(t *testing.T, content string) string {
	t.Helper()
	return writeTargetFile(t, "kubeconfig", content)
}

func writeTargetFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertRedacted(t *testing.T, value, field string, credentials map[string]string) {
	t.Helper()
	for name, credential := range credentials {
		if strings.Contains(value, credential) {
			t.Errorf("%s contains the planted %s, want it redacted", field, name)
		}
	}
}

func mask(value string, credentials map[string]string) string {
	values := make([]string, 0, len(credentials))
	for _, credential := range credentials {
		values = append(values, credential)
	}
	return target.Redactor(values...)(value)
}

func maskedError(err error, credentials map[string]string) string {
	if err == nil {
		return "<nil>"
	}
	return mask(err.Error(), credentials)
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
