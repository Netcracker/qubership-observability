package cli_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/rbac"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestChecksHelp(t *testing.T) {
	t.Run("no arguments", func(t *testing.T) {
		out, stderr := runCLI(t, 0, "checks")
		help, _ := runCLI(t, 0, "checks", "--help")
		if len(stderr) != 0 || !bytes.Equal(out, help) || !bytes.Contains(out, []byte("fleet-manager checks list")) {
			t.Errorf("want checks help with list example:\n%s\ngot stdout:\n%s\nstderr: %s", help, out, stderr)
		}
	})
	t.Run("list", func(t *testing.T) {
		out, _ := runCLI(t, 0, "checks", "list", "--help")
		for _, want := range []string{"fleet-manager checks list -o json", "installation-specific names", "default Secret names", "docs/Design.md#rbac"} {
			if !bytes.Contains(out, []byte(want)) {
				t.Errorf("want %q in help, got:\n%s", want, out)
			}
		}
	})
	t.Run("unknown subcommand", func(t *testing.T) {
		out, stderr := runCLI(t, 1, "checks", "lisst")
		if len(out) != 0 || !bytes.Contains(stderr, []byte("lisst")) || !bytes.Contains(stderr, []byte("fleet-manager checks --help")) {
			t.Errorf("want only a typo error with checks help on stderr, got stdout %q, stderr %q", out, stderr)
		}
	})
}

func TestChecksListInvalidOutput(t *testing.T) {
	for _, args := range [][]string{{"-o", "yaml"}, {"--output="}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr := runCLI(t, 1, append([]string{"checks", "list"}, args...)...)
			if len(out) != 0 || !bytes.Contains(stderr, []byte("invalid --output")) || !bytes.Contains(stderr, []byte("use table or json")) {
				t.Errorf("stdout = %s, stderr = %s", out, stderr)
			}
		})
	}
}

func TestChecksListExplicitTable(t *testing.T) {
	want, _ := runCLI(t, 0, "checks", "list")
	got, stderr := runCLI(t, 0, "checks", "list", "--output", "table")
	if len(stderr) != 0 || !bytes.Equal(got, want) {
		t.Errorf("explicit table = %q, want %q, stderr = %q", got, want, stderr)
	}
}

func TestChecksListOffline(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
	table, stderr := runCLI(t, 0, "checks", "list")
	data, diagnostics := runCLI(t, 0, "checks", "list", "--output", "json")
	if len(stderr)+len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %s%s", stderr, diagnostics)
	}
	var objects []map[string]any
	if err := json.Unmarshal(data, &objects); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"id", "installationDependentReads", "reads", "row"}
	for i, object := range objects {
		if got := slices.Sorted(maps.Keys(object)); !slices.Equal(got, wantKeys) {
			t.Fatalf("row %d keys = %v, want %v", i, got, wantKeys)
		}
	}
	var rows []struct {
		ID                         string   `json:"id"`
		Row                        string   `json:"row"`
		Reads                      []string `json:"reads"`
		InstallationDependentReads []string `json:"installationDependentReads"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rows); err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Build(rules.Embedded(), catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(c.Checks))
	for _, check := range c.Checks {
		ids = append(ids, check.ID)
	}
	slices.Sort(ids)
	lines := strings.Split(strings.TrimSuffix(string(table), "\n"), "\n")
	if len(rows) != len(ids) || len(lines) != len(ids)+1 {
		t.Fatalf("got %d JSON entries and %d table lines for %d checks", len(rows), len(lines), len(ids))
	}
	const scrape = "core/secrets[vmagent,vmagent-k8s]"
	wantDependent := map[string][]string{
		"MON-050":      {scrape},
		"MON-056":      {"core/secrets", scrape},
		"MON-062":      {"core/secrets[consul-bootstrap-acl-token,consul-ca-cert,consul-outer-ca-cert]", scrape},
		"PRF-EBPF-001": {"core/configmaps"},
		"LOG-003":      {},
		"LOG-005":      {},
		"LOG-006":      {},
		"LOG-007":      {},
	}
	golden := []string{lines[0]}
	for i, row := range rows {
		if row.ID != ids[i] || row.Row == "" {
			t.Errorf("row %d = %+v, want %s with report row", i, row, ids[i])
		}
		if row.InstallationDependentReads == nil {
			t.Errorf("%s installationDependentReads must be an array, got null", row.ID)
		}
		if want, ok := wantDependent[row.ID]; ok {
			if !slices.Equal(row.InstallationDependentReads, want) {
				t.Errorf("%s installationDependentReads = %v, want %v", row.ID, row.InstallationDependentReads, want)
			}
			delete(wantDependent, row.ID)
		}
		for j, read := range row.Reads {
			if slices.Contains(row.InstallationDependentReads, read) {
				row.Reads[j] += " (installation-specific names)"
			}
		}
		want := row.ID + " " + row.Row + " " + strings.Join(row.Reads, ", ")
		if got := strings.Join(strings.Fields(lines[i+1]), " "); got != want {
			t.Errorf("table row %q, want %q", got, want)
		}
		if row.ID == "MON-050" || row.ID == "TRC-008" {
			golden = append(golden, lines[i+1])
		}
	}
	for id := range wantDependent {
		t.Errorf("missing check %s", id)
	}
	if got, want := strings.Join(golden, "\n")+"\n", string(readFile(t, "testdata/checks-list.golden")); got != want {
		t.Errorf("table slice:\n%s\nwant:\n%s", got, want)
	}
}

func TestCatalogConfigurationNameScopes(t *testing.T) {
	needs, err := snapshot.RuleNeeds(rules.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	for id, reads := range needs {
		for _, need := range reads {
			if d := need.Derived; d != nil && d.NameScope != snapshot.FixedNames && d.NameScope != snapshot.InstallationSpecificNames {
				t.Errorf("%s: %s has invalid name scope %d", id, need.Resource, d.NameScope)
			}
		}
	}
}

func TestChecksListMatchesRBAC(t *testing.T) {
	data, _ := runCLI(t, 0, "checks", "list", "-o", "json")
	var rows []struct {
		ID    string
		Reads []string
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	needs, err := snapshot.RuleNeeds(rules.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		// Compare one object at a time: RBAC merges names from multiple needs.
		var got, want []string
		for _, read := range row.Reads {
			resource, names, named := strings.Cut(read, "[")
			if !named {
				got = append(got, resource)
				continue
			}
			for _, name := range strings.Split(strings.TrimSuffix(names, "]"), ",") {
				got = append(got, resource+"/"+name)
			}
		}
		role := rbac.Manifests(map[string][]snapshot.Need{row.ID: needs[row.ID]}, "reader", "", "", false)[0]
		raw, err := yaml.Marshal(role.Fields["rules"])
		if err != nil {
			t.Fatal(err)
		}
		var grants []struct {
			Groups    []string `yaml:"apiGroups"`
			Resources []string `yaml:"resources"`
			Names     []string `yaml:"resourceNames"`
		}
		if err := yaml.Unmarshal(raw, &grants); err != nil {
			t.Fatal(err)
		}
		for _, grant := range grants {
			group := grant.Groups[0]
			if group == "" {
				group = "core"
			}
			resource := group + "/" + grant.Resources[0]
			if len(grant.Names) == 0 {
				want = append(want, resource)
			}
			for _, name := range grant.Names {
				want = append(want, resource+"/"+name)
			}
		}
		// Add reads marked ExternalGrant (currently MongoDB) to the ClusterRole reads.
		for _, need := range needs[row.ID] {
			if d := need.Derived; d != nil && d.ExternalGrant {
				want = append(want, strings.Replace(d.Resource, "v1/", "core/", 1))
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s reads = %v, want %v", row.ID, got, want)
		}
	}
}
