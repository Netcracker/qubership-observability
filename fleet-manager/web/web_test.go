package web

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/render"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

var update = flag.Bool("update", false, "rewrite testdata/single-cluster.json from the vm-backend scenario")

const dataMarker = `<script id="report-data" type="application/json">null</script>`

func TestTemplateHasOneReportDataMarker(t *testing.T) {
	if got := bytes.Count(Template(), []byte(dataMarker)); got != 1 {
		t.Errorf("template contains %d copies of %s, want 1", got, dataMarker)
	}
}

// The report opens from disk on a machine that may have no network access, so the
// template carries its styles and scripts inline and requests nothing.
func TestTemplateRequestsNothingOverTheNetwork(t *testing.T) {
	template := Template()
	for _, tt := range []struct {
		name    string
		pattern string
	}{
		{"external script", `(?i)<script\b[^>]*\ssrc\s*=`},
		{"external stylesheet", `(?i)<link\b[^>]*\brel\s*=\s*["']?stylesheet`},
		{"CSS import", `(?i)@import\b`},
		{"remote CSS resource", `(?i)url\(\s*["']?(https?:)?//`},
		{"fetch call", `\bfetch\s*\(`},
		{"XMLHttpRequest", `\bXMLHttpRequest\b`},
		{"dynamic import", `\bimport\s*\(`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if match := regexp.MustCompile(tt.pattern).Find(template); match != nil {
				t.Errorf("template contains %q, which matches %s", match, tt.pattern)
			}
		})
	}
}

func TestFixturesFillTheTemplate(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("testdata holds no report fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			report, err := render.FromDocument(data)
			if err != nil {
				t.Fatalf("render.FromDocument(%s): %v", path, err)
			}
			if _, err := render.HTML(Template(), report); err != nil {
				t.Errorf("render.HTML(template, %s): %v", path, err)
			}
		})
	}
}

// The single-cluster fixture is the report of the vm-backend scenario's expected
// results, built by the result builder and the renderer as the command line builds
// it. After a change to a check, its description, or a scenario's expected results,
// run go test ./web -run TestSingleClusterFixture -update and format the fixture with
// Prettier, which the repository's JSON linter expects.
func TestSingleClusterFixtureMatchesTheVMBackendScenario(t *testing.T) {
	path := filepath.Join("testdata", "single-cluster.json")
	got := vmBackendReport(t)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wantDoc, gotDoc any
	if err := jsondiff.Decode(want, &wantDoc); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if err := jsondiff.Decode(got, &gotDoc); err != nil {
		t.Fatalf("decode the vm-backend report: %v", err)
	}
	for _, difference := range jsondiff.Compare(wantDoc, gotDoc) {
		t.Errorf("vm-backend report differs from %s at %s", path, difference)
	}
}

// vmBackendReport returns the indented report document of the vm-backend scenario,
// with the embedded catalog and fixed collection times.
func vmBackendReport(t *testing.T) []byte {
	t.Helper()
	scenario := filepath.Join("..", "testdata", "scenarios", "vm-backend")
	pack, err := catalog.Build(rules.Embedded(), catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate})
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]evaluate.Result, len(pack.Checks))
	for _, check := range pack.Checks {
		var res evaluate.Result
		decodeFile(t, filepath.Join(scenario, "expected", check.ID+".json"), &res)
		results[check.ID] = res
	}
	snap := snapshot.Snapshot{
		SnapshotVersion: snapshot.Version,
		Cluster:         "vm-backend",
		Kubernetes: map[string]snapshot.Entry{
			"v1/namespaces": clusterList(t, filepath.Join(scenario, "objects", "_v1_namespaces.json")),
			"v1/nodes":      clusterList(t, filepath.Join(scenario, "objects", "_v1_nodes.json")),
		},
	}
	started := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	doc, err := result.Build(result.Input{
		Cluster:  "vm-backend",
		Context:  "kind-fleet-manager",
		Catalog:  pack,
		Snapshot: snap,
		Results:  results,
		Run:      result.RunInfo{ID: "vm-backend", Outcome: "completed", Started: started, Observed: started.Add(2 * time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "vm-backend.json")
	if err := result.Write(file, doc); err != nil {
		t.Fatal(err)
	}
	inputs, err := render.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	report, err := render.Assemble(inputs, func() time.Time { return started.Add(5 * time.Minute) })
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

func clusterList(t *testing.T, path string) snapshot.Entry {
	t.Helper()
	var list struct{ Items []any }
	decodeFile(t, path, &list)
	return snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: list.Items}}
}

func decodeFile(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jsondiff.Decode(data, target); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}
