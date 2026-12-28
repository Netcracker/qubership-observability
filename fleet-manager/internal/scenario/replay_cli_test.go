package scenario

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/klog/v2"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/cli"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func verifyCollectCommand(t *testing.T, ctx context.Context, scenarioDir string, config *rest.Config) {
	t.Helper()
	defer klog.CaptureState().Restore()
	dir := t.TempDir()
	path := filepath.Join(dir, "kubeconfig")
	const contextName = "vm-backend"
	kubeconfig := clientcmdapi.Config{
		Clusters: map[string]*clientcmdapi.Cluster{contextName: {
			Server: config.Host, CertificateAuthority: config.CAFile, CertificateAuthorityData: config.CAData,
		}},
		AuthInfos: map[string]*clientcmdapi.AuthInfo{contextName: {
			ClientCertificate: config.CertFile, ClientCertificateData: config.CertData,
			ClientKey: config.KeyFile, ClientKeyData: config.KeyData,
			Impersonate: config.Impersonate.UserName,
		}},
		Contexts:       map[string]*clientcmdapi.Context{contextName: {Cluster: contextName, AuthInfo: contextName}},
		CurrentContext: contextName,
	}
	if err := clientcmd.WriteToFile(kubeconfig, path); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "result.json")
	var stdout, stderr bytes.Buffer
	if code := cli.Run(ctx, []string{"collect", "--kubeconfig", path, "--output", output}, &stdout, &stderr); code != 0 {
		t.Fatalf("collect exit code = %d, want 0; stderr: %s", code, stderr.String())
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.ValidateClusterResult(data); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Runs []struct{ Results map[string]any }
	}
	if err := jsondiff.Decode(data, &doc); err != nil {
		t.Fatal(err)
	}
	if got := len(doc.Runs); got != 1 {
		t.Fatalf("collect run count = %d, want 1", got)
	}
	expectedDir := filepath.Join(scenarioDir, "expected")
	entries, err := os.ReadDir(expectedDir)
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string]any, len(entries))
	for _, entry := range entries {
		file := filepath.Join(expectedDir, entry.Name())
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var expected any
		if err := jsondiff.Decode(body, &expected); err != nil {
			t.Fatalf("decode %s: %v", file, err)
		}
		want[strings.TrimSuffix(entry.Name(), ".json")] = expected
	}
	for _, difference := range jsondiff.Compare(want, doc.Runs[0].Results) {
		t.Errorf("collect results: %s", difference)
	}
}
