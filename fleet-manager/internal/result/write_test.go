package result_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
)

func TestWriteReplacesThePreviousResultWithValidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.json")
	const old = `{"previous":"result"}`
	seedFile(t, path, old)

	doc := build(t, resultInput())
	if err := result.Write(path, doc); err != nil {
		t.Fatalf("Write(%q, %+v): %v", path, doc, err)
	}
	want := `{
		"schemaVersion": "0.3.0",
		"catalog": {"id": "test-pack", "date": "2026-12-07"},
		"cluster": {"name": "test-cluster", "context": ""},
		"services": [],
		"tools": [],
		"runs": [{
			"id": "run-1", "outcome": "completed",
			"verificationTarget": {"context": ""},
			"started": "2026-12-07T08:30:00Z", "observed": "2026-12-07T08:30:04.25Z",
			"limitations": [],
			"results": {"MON-010": {"status": "ok", "value": "installed"}}
		}]
	}`
	assertResultJSON(t, readFile(t, path), want)
	assertDirectoryContents(t, dir, []string{"result.json"})
}

// TestWriteProducesIdenticalFilesForEqualInputs guards the saved file, not
// only Build's value: two runs over the same input must not differ in bytes,
// so a result can be compared with a stored copy.
func TestWriteProducesIdenticalFilesForEqualInputs(t *testing.T) {
	dir := t.TempDir()
	in := resultInput()
	in.Results["MON-020"] = evaluate.Result{Status: "ok", Value: "installed"}
	paths := []string{filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")}
	for _, path := range paths {
		doc := build(t, in)
		if err := result.Write(path, doc); err != nil {
			t.Fatalf("Write(%q, %+v): %v", path, doc, err)
		}
	}
	first, second := readFile(t, paths[0]), readFile(t, paths[1])
	if !bytes.Equal(first, second) {
		t.Errorf("second written result = %s, want the same bytes as the first %s", second, first)
	}
}

func TestWriteKeepsThePreviousResultWhenValidationFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.json")
	const old = `{"previous":"result"}`
	seedFile(t, path, old)
	doc := build(t, resultInput())
	doc.SchemaVersion = "0.2.0"

	requireSchemaErrorAt(t, result.Write(path, doc), "/schemaVersion")
	if got := string(readFile(t, path)); got != old {
		t.Errorf("file %q after Write with schemaVersion %q = %s, want %s", path, doc.SchemaVersion, got, old)
	}
	assertDirectoryContents(t, dir, []string{"result.json"})
}

func TestWriteRemovesTemporaryFileWhenRenameFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir %q: %v", path, err)
	}
	const marker = "existing directory contents"
	markerPath := filepath.Join(path, "marker")
	seedFile(t, markerPath, marker)

	err := result.Write(path, build(t, resultInput()))
	var linkErr *os.LinkError
	if !errors.As(err, &linkErr) || linkErr.Op != "rename" || linkErr.New != path {
		t.Errorf("Write(%q) = %v, want a rename error for that path", path, err)
	}
	assertDirectoryContents(t, dir, []string{"result.json"})
	if got := string(readFile(t, markerPath)); got != marker {
		t.Errorf("file %q after Write = %q, want %q", markerPath, got, marker)
	}
}

func TestWriteLeavesNoFileInAnUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("test requires directory mode bits to deny writes")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod %q to 0500: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Errorf("restore permissions on %q: %v", dir, err)
		}
	})
	path := filepath.Join(dir, "result.json")

	err := result.Write(path, build(t, resultInput()))
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Write(%q) = %v, want a permission error", path, err)
	}
	assertDirectoryContents(t, dir, nil)
}

func seedFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("seed file %q: %v", path, err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file %q: %v", path, err)
	}
	return data
}

func assertDirectoryContents(t *testing.T, dir string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read directory %q: %v", dir, err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("directory %q contains %q, want %q", dir, got, want)
	}
}
