package rules_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestRulePackFiles(t *testing.T) {
	source := os.DirFS(".")
	folders, err := fs.ReadDir(source, "checks")
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		dir := path.Join("checks", folder.Name())
		err := fs.WalkDir(source, dir, func(file string, entry fs.DirEntry, err error) error {
			if err != nil || file == dir {
				return err
			}
			relative := strings.TrimPrefix(file, dir+"/")
			parts := strings.Split(relative, "/")
			switch {
			case entry.IsDir() && len(parts) == 1 && strings.HasPrefix(relative, "since_") && len(relative) > len("since_"):
				if _, err := fs.ReadFile(source, path.Join(file, "rule.rego")); err != nil {
					t.Errorf("variant %s requires rule.rego: %v", file, err)
				}
			case entry.Type().IsRegular() && (relative == "check.md" || relative == "rule.rego" ||
				(len(parts) == 2 && strings.HasPrefix(parts[0], "since_") && parts[1] == "rule.rego")):
			default:
				t.Errorf("unexpected check folder entry %s", file)
				if entry.IsDir() {
					return fs.SkipDir
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, name := range []string{"rule.rego", "check.md"} {
			file := path.Join("checks", folder.Name(), name)
			if _, err := fs.ReadFile(source, file); err != nil {
				t.Errorf("read source %s: %v", file, err)
				continue
			}
			if _, err := fs.ReadFile(rules.Embedded(), file); err != nil {
				t.Errorf("read embedded %s: %v", file, err)
			}
		}
	}
}

func TestEmbeddedCatalog(t *testing.T) {
	pack := buildCatalog(t)
	for _, id := range []string{"LOG-001", "LOG-002", "MON-010", "MON-020", "MON-050"} {
		if !slices.ContainsFunc(pack.Checks, func(check catalog.Check) bool { return check.ID == id }) {
			t.Errorf("embedded catalog is missing required check %s", id)
		}
	}
}

func TestRulePackCompilerEmbedFiles(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-json", ".")
	output, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("go list -json .: %v\n%s", err, exit.Stderr)
		}
		t.Fatalf("go list -json .: %v", err)
	}
	var pack struct{ EmbedFiles []string }
	if err := json.Unmarshal(output, &pack); err != nil {
		t.Fatalf("decode go list: %v", err)
	}
	for _, file := range pack.EmbedFiles {
		if isRuleTestPath(file) {
			t.Errorf("go list embeds %q, want test paths excluded", file)
		}
	}
	err = fs.WalkDir(os.DirFS("."), ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if isRuleTestPath(file) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && (strings.HasSuffix(file, ".rego") || path.Base(file) == "check.md" || file == "nodes.yaml") &&
			!slices.Contains(pack.EmbedFiles, file) {
			t.Errorf("go list omits source %q from EmbedFiles", file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func isRuleTestPath(file string) bool {
	return slices.Contains(strings.Split(file, "/"), "testdata") || strings.HasSuffix(file, "_test.rego")
}

func TestRegoPackagesFollowPaths(t *testing.T) {
	for file, module := range loadModules(t, os.DirFS(".")) {
		name := strings.TrimSuffix(path.Base(file), ".rego")
		dir := path.Dir(file)
		var want string
		switch {
		case dir == "lib":
			want = "data.lib." + name
		case strings.HasPrefix(dir, "checks/"):
			want = "data." + strings.ReplaceAll(dir, "/", ".")
			if strings.HasSuffix(name, "_test") {
				want += "_test"
			}
		default:
			t.Errorf("%s: unexpected location for a Rego module", file)
			continue
		}
		if got := module.Package.Path.String(); got != want {
			t.Errorf("%s: package = %s, want %s", file, got, want)
		}
	}
}

func buildCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	pack, err := catalog.Build(rules.Embedded(), catalog.Identity{ID: "test-pack", Date: "2026-12-07"})
	if err != nil {
		t.Fatalf("build embedded catalog: %v", err)
	}
	return pack
}

func loadModules(t *testing.T, files fs.FS) map[string]*ast.Module {
	t.Helper()
	modules := make(map[string]*ast.Module)
	err := fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(file, ".rego") {
			return err
		}
		source, err := fs.ReadFile(files, file)
		if err != nil {
			return err
		}
		module, err := ast.ParseModuleWithOpts(file, string(source), ast.ParserOptions{
			RegoVersion: ast.RegoV1, ProcessAnnotation: true,
		})
		if err != nil {
			return err
		}
		modules[file] = module
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return modules
}
