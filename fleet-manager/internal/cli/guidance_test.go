package cli_test

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandExamples(t *testing.T) {
	for _, tc := range []struct{ command, example string }{
		{"", "fleet-manager collect -o cluster.json"},
		{"collect", "fleet-manager collect --context demo"},
		{"render", "fleet-manager render cluster.json"},
		{"rbac", "fleet-manager rbac > reader.yaml"},
		{"version", "fleet-manager version"},
	} {
		t.Run("fleet-manager "+tc.command, func(t *testing.T) {
			args := strings.Fields(tc.command)
			stdout, _ := runCLI(t, 0, append(args, "--help")...)
			if !bytes.Contains(stdout, []byte("Examples:")) || !bytes.Contains(stdout, []byte(tc.example)) {
				t.Errorf("%s help = %s, want example %q", tc.command, stdout, tc.example)
			}
		})
	}
}

func TestCommandRecoveryHints(t *testing.T) {
	dir := t.TempDir()
	config := writeKubeconfig(t, dir, "http://127.0.0.1:1")
	malformed := writeFile(t, dir, "bad.json", []byte("{"))
	old := writeFile(t, dir, "old.json", []byte(`{"schemaVersion":"9.0.0"}`))
	valid := vmBackendResult(t, filepath.Join(dir, "results"))
	t.Chdir(dir)
	for _, tc := range []struct {
		name string
		args []string
		hint string
	}{
		{"unknown command", []string{"unknown"}, "fleet-manager --help"},
		{"unknown flag", []string{"rbac", "--unknown"}, "fleet-manager rbac --help"},
		{"missing context", []string{"collect", "--kubeconfig", config, "--context", "absent"}, "kubectl config get-contexts with the same --kubeconfig"},
		{"no inputs", []string{"render"}, "fleet-manager render cluster.json"},
		{"missing file", []string{"render", "absent.json"}, "check the path"},
		{"malformed file", []string{"render", malformed}, "fleet-manager collect"},
		{"other schema", []string{"render", old}, "fleet-manager collect"},
		{"empty output", []string{"render", valid, "--output="}, "--output requires"},
		{"missing directory", []string{"render", valid, "-o", "absent/report.html"}, "writable directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr := runCLI(t, 1, tc.args...)
			if !bytes.Contains(stderr, []byte(tc.hint)) || bytes.Contains(stderr, []byte("Report saved")) {
				t.Errorf("%v stderr = %s, want %q without a success message", tc.args, stderr, tc.hint)
			}
		})
	}
}

func TestCollectDeniedReadsSuggestRBACOnce(t *testing.T) {
	server := serveKubernetes(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	config := writeKubeconfig(t, t.TempDir(), server.URL)
	stdout, stderr := runCLI(t, 0, "collect", "--kubeconfig", config, "--log-level", "warn", "-o", "-")
	decodeResult(t, stdout)
	if bytes.Count(stderr, []byte("fleet-manager rbac")) != 1 || !bytes.Contains(stderr, []byte("HTTP 403")) || bytes.Contains(stderr, []byte("level=INFO")) {
		t.Errorf("denied reads stderr = %s, want one HTTP 403 warning with RBAC guidance and no info logs", stderr)
	}
}

func TestRenderEmptyDirectoryWarns(t *testing.T) {
	t.Chdir(t.TempDir())
	_, stderr := runCLI(t, 0, "render", ".")
	if !bytes.Contains(stderr, []byte("No results found")) {
		t.Errorf("empty directory stderr = %s, want a warning about missing results", stderr)
	}
	readFile(t, "report.html")
}

func TestRBACHelpExplainsSeparateGrants(t *testing.T) {
	stdout, _ := runCLI(t, 0, "rbac", "--help")
	for _, want := range []string{
		"Bind the ClusterRole", "without a token Secret", "--token-secret", "The token does not expire",
		"kubectl create token <name> --namespace <namespace> --duration <d>",
		"MongoDB monitoring needs a separate grant",
	} {
		if !bytes.Contains(stdout, []byte(want)) {
			t.Errorf("rbac --help = %s, want %q", stdout, want)
		}
	}
}

func TestRenderOutputHelp(t *testing.T) {
	for _, args := range [][]string{{"help", "render"}, {"render", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, _ := runCLI(t, 0, args...)
			const want = "- for stdout"
			if !bytes.Contains(stdout, []byte(want)) || bytes.Contains(stdout, []byte("literal filename")) {
				t.Errorf("want help containing %q without %q, got:\n%s", want, "literal filename", stdout)
			}
		})
	}
}

func TestUnknownHelpTopic(t *testing.T) {
	for _, topic := range []string{"xyz", "render xyz"} {
		t.Run(topic, func(t *testing.T) {
			stdout, stderr := runCLI(t, 1, append([]string{"help"}, strings.Fields(topic)...)...)
			if len(stdout) != 0 || !bytes.Contains(stderr, []byte("unknown help topic")) ||
				!bytes.Contains(stderr, []byte(topic)) || !bytes.Contains(stderr, []byte("fleet-manager --help")) {
				t.Errorf("help %s wrote %d bytes to stdout and %s to stderr, want only a topic error with root help on stderr", topic, len(stdout), stderr)
			}
		})
	}
}

func TestRBACTokenSecretAppendsAccountSecret(t *testing.T) {
	args := []string{"rbac", "--service-account", "collector", "--namespace", "observability"}
	bundle, _ := runCLI(t, 0, args...)
	got, _ := runCLI(t, 0, append(args, "--token-secret")...)
	// editorconfig-checker-disable
	const secret = `---
apiVersion: v1
kind: Secret
metadata:
  annotations:
    kubernetes.io/service-account.name: collector
  name: collector
  namespace: observability
type: kubernetes.io/service-account-token
`
	// editorconfig-checker-enable
	want := append(bundle, secret...)
	if !bytes.Equal(got, want) {
		t.Errorf("rbac --token-secret should append the account Secret, got:\n%s\nwant:\n%s", got, want)
	}
}
