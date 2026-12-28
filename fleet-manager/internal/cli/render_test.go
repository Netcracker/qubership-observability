package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func TestRenderWritesReport(t *testing.T) {
	dir := t.TempDir()
	path := vmBackendResult(t, dir)
	t.Chdir(dir)

	stdout, stderr := runCLI(t, 0, "render", filepath.Base(path))
	if len(stdout) != 0 || !bytes.Contains(stderr, []byte("Open this file in a browser")) || !bytes.Contains(stderr, []byte("path=report.html")) || bytes.Contains(stderr, []byte("No results found")) {
		t.Errorf("render stdout length = %d, stderr = %s, want only a report.html opening hint on stderr", len(stdout), stderr)
	}
	html := readFile(t, "report.html")
	marker := []byte(`<script id="report-data" type="application/json">`)
	if got := bytes.Count(html, marker); got != 1 {
		t.Fatalf("report-data block count = %d, want 1", got)
	}
	_, tail, _ := bytes.Cut(html, marker)
	data, _, closed := bytes.Cut(tail, []byte("</script>"))
	if !closed {
		t.Fatal("report-data block has no closing script tag")
	}
	if err := schema.ValidateReport(data); err != nil {
		t.Fatalf("report-data does not validate: %v", err)
	}
	var report struct {
		Report   struct{ RendererVersion string }
		Clusters []result.ClusterResult
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if got, want := report.Report.RendererVersion, buildversion.Current().Version; got != want {
		t.Errorf("render report.rendererVersion = %q, want %q", got, want)
	}
	if got := len(report.Clusters); got != 1 {
		t.Fatalf("report cluster count = %d, want 1", got)
	}
	if got := report.Clusters[0].Cluster.Name; got != "vm-backend" {
		t.Errorf("report cluster name = %q, want %q", got, "vm-backend")
	}
}

func TestRenderRejectsInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	valid := vmBackendResult(t, filepath.Join(dir, "results"))
	old := writeFile(t, dir, "old.json", []byte(`{"schemaVersion":"0.2.0"}`))
	for _, tc := range []struct {
		name   string
		inputs []string
		output string
	}{
		{name: "missing inputs", output: filepath.Join(dir, "missing.html")},
		{name: "old schema", inputs: []string{old}, output: filepath.Join(dir, "old.html")},
		{name: "unwritable output", inputs: []string{filepath.Dir(valid)}, output: filepath.Join(dir, "absent", "report.html")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"render", "-o", tc.output}, tc.inputs...)
			runCLI(t, 1, args...)
			assertAbsent(t, tc.output)
		})
	}
}

func TestRenderPreservesResultInputs(t *testing.T) {
	for _, source := range []string{"direct", "directory", "hard link", "default destination"} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			path := vmBackendResult(t, dir)
			t.Chdir(dir)
			want := readFile(t, path)
			input, dest := path, path
			switch source {
			case "directory":
				input = dir
			case "hard link":
				dest = filepath.Join(dir, "alias.html")
				if err := os.Link(path, dest); err != nil {
					t.Fatal(err)
				}
			case "default destination":
				path = writeFile(t, dir, "report.html", want)
				input, dest = path, ""
			}
			args := []string{"render", input}
			if dest != "" {
				args = append(args, "-o", dest)
			}
			code, _, stderr := invokeCLI(t, args...)
			if code != 1 {
				t.Errorf("render exit code = %d, want 1; stderr: %s", code, stderr)
			}
			if got := readFile(t, path); !bytes.Equal(got, want) {
				t.Errorf("render changed the input %q (%d bytes, want the original %d bytes)", path, len(got), len(want))
			}
		})
	}
}

func vmBackendResult(t *testing.T, dir string) string {
	t.Helper()
	var report struct{ Clusters []json.RawMessage }
	if err := json.Unmarshal(readFile(t, "../../web/testdata/single-cluster.json"), &report); err != nil {
		t.Fatal(err)
	}
	if got := len(report.Clusters); got != 1 {
		t.Fatalf("single-cluster fixture has %d clusters, want 1", got)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return writeFile(t, dir, "vm-backend.json", report.Clusters[0])
}

func TestRenderWritesOnlyHTMLToStdout(t *testing.T) {
	dir := t.TempDir()
	path := vmBackendResult(t, dir)
	t.Chdir(dir)
	empty := t.TempDir()
	for _, tc := range []struct{ name, input string }{
		{"result", path},
		{"empty directory", empty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.input
			stdout, stderr := runCLI(t, 0, "render", input, "-o", "-")
			if !bytes.HasPrefix(stdout, []byte("<!doctype html>")) || !bytes.HasSuffix(bytes.TrimSpace(stdout), []byte("</html>")) ||
				!bytes.Contains(stdout, []byte(`<script id="report-data" type="application/json">{`)) {
				t.Errorf("render %q wrote %d bytes to stdout, want only a complete HTML report", input, len(stdout))
			}
			if bytes.Contains(stderr, []byte("Report saved")) || bytes.Contains(stderr, []byte("No results found")) != (input == empty) {
				t.Errorf("render %q stderr = %s, want only a warning for empty input", input, stderr)
			}
			assertAbsent(t, "-")
		})
	}
}

func TestRenderStdoutPreservesDashFile(t *testing.T) {
	dir := t.TempDir()
	path := vmBackendResult(t, dir)
	t.Chdir(dir)
	marker := []byte("keep this file")
	writeFile(t, dir, "-", marker)
	runCLI(t, 0, "render", path, "-o", "-")
	if got := readFile(t, "-"); !bytes.Equal(got, marker) {
		t.Errorf("render -o - changed the existing file named -: got %q, want %q", got, marker)
	}
}
