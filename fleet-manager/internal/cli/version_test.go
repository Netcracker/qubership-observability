package cli_test

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func TestVersionUsesTheLinkerVersion(t *testing.T) {
	const version = "v0.0.0-linker-test"
	executable := filepath.Join(t.TempDir(), "fleet-manager")
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-ldflags",
		"-X github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion.release="+version,
		"-o", executable, "./cmd/fleet-manager")
	build.Dir = "../.."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Fleet Manager with version %q: %v\n%s", version, err, output)
	}

	for _, test := range []struct {
		arg, want string
	}{
		{arg: "version", want: fmt.Sprintf("%s\nSchema: %s\nCatalog: %s %s\n",
			version, schema.Version, rules.CatalogID, rules.CatalogDate)},
		{arg: "--version", want: "fleet-manager version " + version + "\n"},
	} {
		t.Run(test.arg, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), executable, test.arg)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Errorf("fleet-manager %s: %v, want exit code 0", test.arg, err)
			}
			if got := stdout.String(); got != test.want {
				t.Errorf("fleet-manager %s stdout = %q, want %q", test.arg, got, test.want)
			}
			if got := stderr.String(); got != "" {
				t.Errorf("fleet-manager %s stderr = %q, want empty", test.arg, got)
			}
		})
	}
}
