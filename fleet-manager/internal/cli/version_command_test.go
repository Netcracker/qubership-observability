package cli

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func TestVersionPrintsVCSDetails(t *testing.T) {
	build := buildversion.Info{
		Version:  "0.0.0-dev+0123456789ab-dirty",
		Revision: "0123456789abcdef0123456789abcdef01234567",
		Time:     "2026-12-07T08:30:00Z",
		Modified: "true",
	}
	want := fmt.Sprintf(
		"0.0.0-dev+0123456789ab-dirty\n"+
			"Revision: 0123456789abcdef0123456789abcdef01234567\n"+
			"Commit time: 2026-12-07T08:30:00Z\n"+
			"Modified: true\n"+
			"Schema: %s\nCatalog: %s %s\n", schema.Version, rules.CatalogID, rules.CatalogDate,
	)

	var stdout, stderr bytes.Buffer
	cmd := newVersionCommand(build)
	cmd.SetArgs([]string{})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Errorf("version command returned %v, want nil", err)
	}
	if got := stdout.String(); got != want {
		t.Errorf("version stdout = %q, want %q", got, want)
	}
	if got := stderr.String(); got != "" {
		t.Errorf("version stderr = %q, want empty", got)
	}
}
