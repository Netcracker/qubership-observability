package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

const templateStart = `<!doctype html><title>Fleet Manager</title><script id="report-data" type="application/json">`
const templateEnd = `</script><main></main>`
const testTemplate = templateStart + "null" + templateEnd

func TestHTMLKeepsCollectedStringsAndExactEvidenceNumbersInJSON(t *testing.T) {
	const text = "</script><script>&\u2028\u2029"
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{
		"schemaVersion":"0.3.0","catalog":{"id":"previous-pack","date":"2026-11-13"},
		"cluster":{"name":%s,"context":""},"services":[],"tools":[],
		"runs":[{"id":%s,"outcome":"completed","started":null,"observed":null,"limitations":[],"results":{
			"MON-010":{"status":"ok","value":"installed","evidence":[
				{"resource":"v1/services","namespace":"apps","name":"demo","field":"annotation","value":%s},
				{"resource":"v1/services","namespace":"apps","name":"demo","field":"counter","value":{"total":9007199254740993}}
			]}
		}}]
	}`, quoted, quoted, quoted)
	report := buildReport(t, load(t, seed(t, t.TempDir(), "collected.json", input)))
	html, err := HTML([]byte(testTemplate), report)
	if err != nil {
		t.Fatalf("HTML(): %v", err)
	}
	data, hasPrefix := bytes.CutPrefix(html, []byte(templateStart))
	data, hasSuffix := bytes.CutSuffix(data, []byte(templateEnd))
	if !hasPrefix || !hasSuffix {
		t.Fatalf("HTML() prefix matches = %t, suffix matches = %t, want both true", hasPrefix, hasSuffix)
	}
	for _, char := range []rune{'<', '>', '&', '\u2028', '\u2029'} {
		if bytes.ContainsRune(data, char) {
			t.Errorf("HTML() report block contains literal %U, want it escaped", char)
		}
	}
	if err := schema.ValidateReport(data); err != nil {
		t.Fatalf("ValidateReport(HTML() report block): %v", err)
	}

	var doc struct {
		Clusters []struct {
			Cluster struct{ Name string }
			Runs    []struct {
				ID      string
				Results map[string]struct {
					Evidence []struct {
						Field string
						Value any
					}
				}
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("decode HTML report block: %v", err)
	}
	if len(doc.Clusters) != 1 || len(doc.Clusters[0].Runs) != 1 {
		t.Fatalf("HTML() clusters = %+v, want one cluster with one run", doc.Clusters)
	}
	cluster := doc.Clusters[0]
	run := cluster.Runs[0]
	evidence := make(map[string]any)
	for _, entry := range run.Results["MON-010"].Evidence {
		evidence[entry.Field] = entry.Value
	}
	if cluster.Cluster.Name != text {
		t.Errorf("HTML() JSON cluster name = %q, want %q", cluster.Cluster.Name, text)
	}
	if run.ID != text {
		t.Errorf("HTML() JSON run ID = %q, want %q", run.ID, text)
	}
	if evidence["annotation"] != text {
		t.Errorf("HTML() JSON annotation = %#v, want %q", evidence["annotation"], text)
	}
	counter, _ := evidence["counter"].(map[string]any)
	if got, want := counter["total"], json.Number("9007199254740993"); got != want {
		t.Errorf("HTML() JSON counter total = %#v, want %#v", got, want)
	}
}

func TestHTMLRejectsUnescapedScriptCharacters(t *testing.T) {
	for _, tt := range []struct {
		name, char string
	}{
		{"less than", "<"}, {"greater than", ">"}, {"ampersand", "&"},
		{"line separator", "\u2028"}, {"paragraph separator", "\u2029"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report := Report{data: []byte(`{"collected":"` + tt.char + `"}`)}
			got, err := HTML([]byte(testTemplate), report)
			if err == nil || !strings.Contains(err.Error(), "unescaped character") || got != nil {
				t.Errorf("HTML() with literal %q = (%q, %v), want no HTML and an unescaped-character error",
					tt.char, got, err)
			}
		})
	}
}

func TestHTMLRequiresExactlyOneMarker(t *testing.T) {
	report := buildReport(t, nil)
	for _, tt := range []struct {
		name, template, message string
	}{
		{"missing marker", "<main></main>", "contains 0 copies"},
		{"repeated marker", testTemplate + testTemplate, "contains 2 copies"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := HTML([]byte(tt.template), report)
			requireErrorParts(t, "HTML", err, tt.message, dataMarker)
		})
	}
}

func TestWriteReplacesThePreviousHTML(t *testing.T) {
	path := seed(t, t.TempDir(), "report.html", "old report")
	report := buildReport(t, nil)

	if err := Write(path, []byte(testTemplate), report); err != nil {
		t.Fatalf("Write(%q): %v", path, err)
	}
	want, err := HTML([]byte(testTemplate), report)
	if err != nil {
		t.Fatalf("HTML(): %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		offset := 0
		for offset < min(len(got), len(want)) && got[offset] == want[offset] {
			offset++
		}
		const excerptRadius = 16
		start := max(0, offset-excerptRadius)
		gotExcerpt := got[start:min(len(got), offset+excerptRadius)]
		wantExcerpt := want[start:min(len(want), offset+excerptRadius)]
		t.Errorf("Write(%q) first differs at byte %d (excerpts from byte %d). Wrote %d bytes with %q, want %d bytes with %q",
			path, offset, start, len(got), gotExcerpt, len(want), wantExcerpt)
	}
	assertOutputDirectory(t, path)
}

func TestWriteCleansUpAfterARenameFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.html")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := seed(t, path, "marker", "existing directory contents")
	err := Write(path, []byte(testTemplate), buildReport(t, nil))
	var linkErr *os.LinkError
	if !errors.As(err, &linkErr) || linkErr.Op != "rename" || linkErr.New != path {
		t.Errorf("Write(%q) = %v, want rename error for that path", path, err)
	}
	assertOutputDirectory(t, path)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "existing directory contents" {
		t.Errorf("file %q after Write() = (%q, %v), want existing directory contents", marker, data, err)
	}
}

func buildReport(t *testing.T, inputs []Input) Report {
	t.Helper()
	report, err := Assemble(inputs, fixedClock, testRendererVersion)
	if err != nil {
		t.Fatalf("Assemble(): %v", err)
	}
	return report
}

func assertOutputDirectory(t *testing.T, path string) {
	t.Helper()
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{filepath.Base(path)}; !slices.Equal(names, want) {
		t.Errorf("directory %q after Write() contains %q, want %q", dir, names, want)
	}
}
