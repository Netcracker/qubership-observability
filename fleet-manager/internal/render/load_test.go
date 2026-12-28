package render

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const clusterFixture = `{
	"schemaVersion":"0.3.0",
	"catalog":{"id":"previous-pack","date":"2026-11-13"},
	"cluster":{"name":"prod","context":"prod-context"},
	"services":[],"tools":[],
	"runs":[{"id":"collect","outcome":"completed","started":null,"observed":null,"limitations":[],"results":{}}]
}`

func TestLoadReadsFilesAndDirectoryJSONInOrder(t *testing.T) {
	dir := t.TempDir()
	explicit := seed(t, t.TempDir(), "saved-result", clusterFixture)
	b := seed(t, dir, "b.json", clusterFixture)
	a := seed(t, dir, "a.json", clusterFixture)
	seed(t, dir, "ignored.txt", "invalid result")

	nested := filepath.Join(dir, "nested.json")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	seed(t, nested, "ignored.json", "invalid result")

	inputs := load(t, explicit, dir)
	var paths []string
	for _, input := range inputs {
		paths = append(paths, input.path)
	}
	if want := []string{explicit, a, b}; !slices.Equal(paths, want) {
		t.Errorf("Load(%q, %q) paths = %q, want %q", explicit, dir, paths, want)
	}
}

func TestLoadChecksSchemaVersionBeforeValidatingTheResult(t *testing.T) {
	path := seed(t, t.TempDir(), "old.json", `{"schemaVersion":"0.2.0"}`)
	_, err := Load(path)
	requireErrorParts(t, "Load", err, path, `has schemaVersion "0.2.0", expected "0.3.0"`)
}

func TestLoadRejectsAnInvalidCurrentResult(t *testing.T) {
	path := seed(t, t.TempDir(), "invalid.json", strings.Replace(clusterFixture, "completed", "unknown", 1))
	_, err := Load(path)
	requireErrorParts(t, "Load", err, path, "/runs/0/outcome")
}

func TestLoadRejectsAnInvalidFileAfterAValidDirectoryMember(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir, "a.json", clusterFixture)
	invalid := seed(t, dir, "b.json", strings.Replace(clusterFixture, "completed", "unknown", 1))
	inputs, err := Load(dir)
	requireErrorParts(t, "Load", err, invalid, "/runs/0/outcome")
	if len(inputs) != 0 {
		t.Errorf("Load(%q) returned %d results with an invalid member, want 0", dir, len(inputs))
	}
}

func load(t *testing.T, paths ...string) []Input {
	t.Helper()
	inputs, err := Load(paths...)
	if err != nil {
		t.Fatalf("Load(%q): %v", paths, err)
	}
	return inputs
}

func seed(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatalf("write fixture %q: %v", path, err)
	}
	return path
}

func requireErrorParts(t *testing.T, operation string, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s error = nil, want an error containing %q", operation, parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%s error = %q, want it to contain %q", operation, err, part)
		}
	}
}
