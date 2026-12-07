package rules_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"k8s.io/client-go/util/jsonpath"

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

func TestMON050MonitorEndpointColumns(t *testing.T) {
	pack := buildCatalog(t)
	index := slices.IndexFunc(pack.Checks, func(check catalog.Check) bool { return check.ID == "MON-050" })
	if index < 0 {
		t.Fatal("embedded catalog is missing MON-050")
	}
	step := pack.Checks[index].Steps[0]
	_, expression, found := strings.Cut(step.Command, "-o jsonpath='")
	if !found || !strings.HasSuffix(expression, "'") {
		t.Fatalf("MON-050 step %q: command = %q, want a JSONPath argument", step.Title, step.Command)
	}
	for _, test := range []struct{ fixture, want string }{
		{"prometheus-wired", "[http,]\n"},
		{"endpoint-without-port", "[http,][,]\n"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			file := path.Join("checks/mon_050/testdata", test.fixture, "data.json")
			snapshot := fixtureInput(t, os.DirFS("."), file)
			reads := snapshot["kubernetes"].(map[string]any)
			output := jsonpath.New(step.Title).AllowMissingKeys(true)
			if err := output.Parse(strings.TrimSuffix(expression, "'")); err != nil {
				t.Fatalf("parse MON-050 JSONPath %q: %v", expression, err)
			}
			var rendered bytes.Buffer
			if err := output.Execute(&rendered, reads["monitoring.coreos.com/v1/servicemonitors"]); err != nil {
				t.Fatalf("execute MON-050 JSONPath: %v", err)
			}
			line := rendered.String()
			t.Logf("JSONPath output = %q", line)
			columns := strings.SplitN(line, "\t", 5)
			if len(columns) != 5 || columns[4] != test.want {
				t.Errorf("JSONPath row = %q, want five columns with final column %q", line, test.want)
			}
		})
	}
}

func TestRulePackCompilerEmbedFiles(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), filepath.Join(runtime.GOROOT(), "bin", "go"), "list", "-json", ".")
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

func TestRulePackValues(t *testing.T) {
	pack := buildCatalog(t)
	compiler := compileModules(t, loadModules(t, rules.Embedded()))
	source := os.DirFS(".")
	for _, check := range pack.Checks {
		t.Run(check.ID, func(t *testing.T) {
			testdata := path.Join(path.Dir(check.Rule.File), "testdata")
			fixtures, err := fs.Glob(source, testdata+"/*/data.json")
			if err != nil || len(fixtures) == 0 {
				t.Fatalf("find inputs under %s: found %v, error %v, want at least one testdata/<case>/data.json", testdata, fixtures, err)
			}

			query := prepareResult(t, compiler, check)
			wantStatus := describedStatuses(check)
			seen := make(map[string]bool)
			for _, file := range fixtures {
				t.Run(path.Base(path.Dir(file)), func(t *testing.T) {
					result := evaluate(t, query, fixtureInput(t, source, file))
					for _, entry := range resultEntries(t, result, check.Scope) {
						value := checkDescribedResult(t, file, entry, wantStatus)
						seen[value] = true
					}
				})
			}
			for _, value := range check.Values {
				if !seen[value.Value] {
					t.Errorf("%s: no fixture returned described value %q", testdata, value.Value)
				}
			}
		})
	}
}

func describedStatuses(check catalog.Check) map[string]string {
	statuses := make(map[string]string, len(check.Values))
	for _, value := range check.Values {
		statuses[value.Value] = value.Status
	}
	return statuses
}

func checkDescribedResult(t *testing.T, input string, entry resultEntry, wantStatus map[string]string) string {
	t.Helper()
	value, _ := entry.data["value"].(string)
	status, _ := entry.data["status"].(string)
	want, described := wantStatus[value]
	if !described {
		t.Errorf("%s: %s returned value %q, want a value from check.md", input, entry.name, value)
	} else if status != want {
		t.Errorf("%s: %s returned status %q for %q, want %q", input, entry.name, status, value, want)
	}
	return value
}

func TestRulePackUnavailableReads(t *testing.T) {
	pack := buildCatalog(t)
	modules := loadModules(t, rules.Embedded())
	resources := declaredResources(t, modules, pack.Checks)
	compiler := compileModules(t, modules)
	for _, check := range pack.Checks {
		t.Run(check.ID, func(t *testing.T) {
			query := prepareResult(t, compiler, check)
			wantStatus := describedStatuses(check)
			for _, outcome := range []string{"forbidden", "unsupported", "failed", "ok without items"} {
				t.Run(outcome, func(t *testing.T) {
					reads := make(map[string]any, len(resources))
					for resource := range resources {
						if outcome == "ok without items" {
							reads[resource] = map[string]any{"outcome": "ok"}
						} else {
							reads[resource] = map[string]any{"outcome": outcome, "items": []any{}}
						}
					}
					result := evaluate(t, query, map[string]any{"cluster": "fixture-unavailable-reads", "kubernetes": reads})
					for _, entry := range resultEntries(t, result, check.Scope) {
						checkDescribedResult(t, "all reads "+outcome, entry, wantStatus)
						if got := entry.data["status"]; got != "limitation" {
							t.Errorf("%s with all reads %s: status = %v (value %v), want limitation", entry.name, outcome, got, entry.data["value"])
						}
					}
				})
			}
		})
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

func compileModules(t *testing.T, modules map[string]*ast.Module) *ast.Compiler {
	t.Helper()
	capabilities := ast.CapabilitiesForThisVersion()
	capabilities.Builtins = slices.DeleteFunc(capabilities.Builtins, func(builtin *ast.Builtin) bool {
		name := builtin.Name
		return name == "http.send" || name == "time.now_ns" || strings.HasPrefix(name, "net.")
	})
	compiler := ast.NewCompiler().WithCapabilities(capabilities)
	compiler.Compile(modules)
	if compiler.Failed() {
		t.Fatal(compiler.Errors)
	}
	return compiler
}

func declaredResources(t *testing.T, modules map[string]*ast.Module, checks []catalog.Check) map[string]bool {
	t.Helper()
	resources := make(map[string]bool)
	for _, check := range checks {
		file := check.Rule.File
		module := modules[file]
		if module == nil {
			t.Fatalf("%s: no compiled source for declared reads", file)
		}
		hasNeeds := false
		for _, annotation := range module.Annotations {
			value, ok := annotation.Custom["needs"]
			if !ok {
				continue
			}
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("%s: encode METADATA custom.needs: %v", file, err)
			}
			var needs []struct {
				Resource string `json:"resource"`
			}
			if err := json.Unmarshal(data, &needs); err != nil || len(needs) == 0 {
				t.Fatalf("%s: METADATA custom.needs = %s (%v), want a non-empty list of resources", file, data, err)
			}
			for _, need := range needs {
				if need.Resource == "" {
					t.Fatalf("%s: METADATA custom.needs contains an empty resource in %s", file, data)
				}
				resources[need.Resource] = true
			}
			hasNeeds = true
		}
		if !hasNeeds {
			t.Fatalf("%s: missing METADATA custom.needs", file)
		}
	}
	return resources
}

func prepareResult(t *testing.T, compiler *ast.Compiler, check catalog.Check) rego.PreparedEvalQuery {
	t.Helper()
	query := "data." + strings.ReplaceAll(path.Dir(check.Rule.File), "/", ".") + ".result"
	prepared, err := rego.New(rego.Compiler(compiler), rego.Query(query), rego.StrictBuiltinErrors(true)).PrepareForEval(t.Context())
	if err != nil {
		t.Fatalf("prepare %s: %v", query, err)
	}
	return prepared
}

func fixtureInput(t *testing.T, source fs.FS, file string) map[string]any {
	t.Helper()
	data, err := fs.ReadFile(source, file)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Snapshot map[string]any `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil || fixture.Snapshot == nil {
		t.Fatalf("%s: invalid snapshot fixture: snapshot = %v, error = %v", file, fixture.Snapshot, err)
	}
	return fixture.Snapshot
}

func evaluate(t *testing.T, query rego.PreparedEvalQuery, input map[string]any) map[string]any {
	t.Helper()
	results, err := query.Eval(t.Context(), rego.EvalInput(input))
	if err != nil || len(results) != 1 || len(results[0].Expressions) != 1 {
		t.Fatalf("evaluate result = %v, error = %v, want one defined result", results, err)
	}
	value := results[0].Expressions[0].Value
	result, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("evaluate result = %v (%T), want a result object", value, value)
	}
	return result
}

func TestResultEntriesIdentifyServiceAndMonitor(t *testing.T) {
	result := map[string]any{"services": []any{
		map[string]any{"namespace": "apps", "name": "demo", "monitor": "observability/demo-metrics"},
		map[string]any{"namespace": "apps", "name": "", "monitor": "apps/unmatched"},
		map[string]any{"status": "limitation", "value": "unknown"},
	}}
	var names []string
	for _, entry := range resultEntries(t, result, "service") {
		names = append(names, entry.name)
	}
	want := []string{
		"cluster result",
		`service "apps"/"demo" (monitor "observability/demo-metrics")`,
		`service "apps"/"" (monitor "apps/unmatched")`,
		"service 2",
	}
	if !slices.Equal(names, want) {
		t.Errorf("result entry names = %q, want %q", names, want)
	}
}

type resultEntry struct {
	name string
	data map[string]any
}

func resultEntries(t *testing.T, result map[string]any, scope string) []resultEntry {
	t.Helper()
	entries := []resultEntry{{name: "cluster result", data: result}}
	services, found := result["services"]
	if scope != "service" || !found {
		return entries
	}
	list, ok := services.([]any)
	if !ok {
		t.Fatalf("result.services = %v (%T), want an array of service entries", services, services)
	}
	for i, service := range list {
		entry, ok := service.(map[string]any)
		if !ok {
			t.Fatalf("result.services[%d] = %v (%T), want a service entry object", i, service, service)
		}
		namespace, _ := entry["namespace"].(string)
		name, _ := entry["name"].(string)
		monitor, _ := entry["monitor"].(string)
		identity := "service " + strconv.Itoa(i)
		if namespace != "" || name != "" || monitor != "" {
			identity = fmt.Sprintf("service %q/%q (monitor %q)", namespace, name, monitor)
		}
		entries = append(entries, resultEntry{name: identity, data: entry})
	}
	return entries
}
