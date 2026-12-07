package target_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"k8s.io/klog/v2"
)

func TestConfigureKubernetesLoggingRedactsCredentials(t *testing.T) {
	const token = "test-klog-bearer-token"
	credentials := map[string]string{"bearer token": token}
	path := writeKubeconfig(t, "apiVersion: v1\nkind: Config\n")
	connection, err := options(t, "--kubeconfig", path, "--server", "https://api.example.test",
		"--cluster-name", "cluster", "--token", token).Resolve()
	if err != nil {
		t.Fatalf("Resolve() error = %s, want nil", maskedError(err, credentials))
	}
	var output bytes.Buffer
	t.Cleanup(klog.CaptureState().Restore)
	connection.ConfigureKubernetesLogging(slog.New(slog.NewTextHandler(&output, nil)))

	klog.Errorf("credential validation failed for %s", token)
	klog.ErrorS(errors.New("invalid token "+token), "credential validation failed", "value", token)

	got := output.String()
	assertRedacted(t, got, "Kubernetes log", credentials)
	if count := strings.Count(got, "credential validation failed"); count != 2 {
		t.Errorf("Kubernetes log contains %d validation messages, want 2", count)
	}
	if count := strings.Count(got, "[redacted]"); count != 3 {
		t.Errorf("Kubernetes log contains %d redactions, want 3", count)
	}
}

func TestConfigureKubernetesLoggingOmitsUndecodableExecOutput(t *testing.T) {
	const token = "test-unknown-exec-bearer-token"
	path := writeKubeconfig(t, contexts+clusters)
	connection, err := options(t, "--kubeconfig", path).Resolve()
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	var output bytes.Buffer
	t.Cleanup(klog.CaptureState().Restore)
	connection.ConfigureKubernetesLogging(slog.New(slog.NewTextHandler(&output, nil)))

	klog.Errorf("refreshing credentials: decoding stdout: Object 'Kind' is missing in '%s'",
		`{"status":{"token":"`+token+`"}}`)

	got := output.String()
	assertRedacted(t, got, "Kubernetes log", map[string]string{"exec token": token})
	if !strings.Contains(got, "Unable to decode exec credential plugin output during refresh") {
		t.Error("Kubernetes log is missing the exec credential refresh failure")
	}
}
