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

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/render"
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

// After changing the catalog or the vm-backend replay result, run
// go test ./web -run TestSingleClusterFixture -update and format the fixture
// with Prettier, which the repository's JSON linter expects.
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

func vmBackendReport(t *testing.T) []byte {
	t.Helper()
	file := filepath.Join("..", "testdata", "scenarios", "vm-backend", "result.json")
	inputs, err := render.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	report, err := render.Assemble(inputs, func() time.Time {
		return time.Date(2026, 12, 7, 9, 5, 0, 0, time.UTC)
	}, "v0.0.0-report-fixture")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}
