package rules_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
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
	"k8s.io/client-go/util/jsonpath"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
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
	runner := loadEvaluator(t)
	for _, check := range runner.Catalog().Checks {
		t.Run(check.ID, func(t *testing.T) {
			seen := make(map[string]bool)
			for _, file := range checkFixtures(t, check) {
				t.Run(path.Base(path.Dir(file)), func(t *testing.T) {
					result, defects := evaluateCheck(t, runner, check.ID, fixtureSnapshot(t, file))
					if len(defects) > 0 {
						t.Errorf("Run(%s) defects = %v, want none", file, defects)
					}
					for _, entry := range resultEntries(result) {
						seen[entry.value] = true
						if !slices.ContainsFunc(check.Values, func(value catalog.Value) bool {
							return value.Value == entry.value && value.Status == entry.status
						}) {
							t.Errorf("Run(%s) %s = %q/%q, want a value and status from check.md",
								file, entry.name, entry.status, entry.value)
						}
					}
				})
			}
			for _, value := range check.Values {
				if !seen[value.Value] {
					t.Errorf("%s: no fixture returned described value %q", check.Rule.File, value.Value)
				}
			}
		})
	}
}

func TestRulePackUnavailableReads(t *testing.T) {
	runner := loadEvaluator(t)
	for id, needs := range runner.Needs() {
		t.Run(id, func(t *testing.T) {
			for _, unavailable := range []struct {
				name string
				read snapshot.Read
			}{
				{"forbidden", snapshot.Read{Outcome: snapshot.Forbidden, Items: []any{}}},
				{"unsupported", snapshot.Read{Outcome: snapshot.Unsupported, Items: []any{}}},
				{"failed", snapshot.Read{Outcome: snapshot.Failed, Items: []any{}}},
				{"not_collected", snapshot.Read{Outcome: snapshot.NotCollected, Items: []any{}}},
				{"ok without items", snapshot.Read{Outcome: snapshot.OK}},
			} {
				t.Run(unavailable.name, func(t *testing.T) {
					snap := snapshot.Snapshot{
						Cluster: "fixture-unavailable-reads", Kubernetes: make(map[string]snapshot.Entry, len(needs)),
					}
					for _, need := range needs {
						snap.Kubernetes[need.Resource] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: unavailable.read}
					}
					result, defects := evaluateCheck(t, runner, id, snap)
					if len(defects) > 0 {
						t.Errorf("Run(all reads %s) defects = %v, want none", unavailable.name, defects)
					}
					for _, entry := range resultEntries(result) {
						if entry.status != "limitation" || entry.value != "unknown" {
							t.Errorf("Run(all reads %s) %s = %q/%q, want limitation/unknown",
								unavailable.name, entry.name, entry.status, entry.value)
						}
					}
				})
			}
		})
	}
}

func TestRulePackOneDeniedRead(t *testing.T) {
	runner := loadEvaluator(t)
	needsByID := runner.Needs()
	for _, check := range runner.Catalog().Checks {
		t.Run(check.ID, func(t *testing.T) {
			for _, file := range checkFixtures(t, check) {
				t.Run(path.Base(path.Dir(file)), func(t *testing.T) {
					snap := fixtureSnapshot(t, file)
					original, defects := evaluateCheck(t, runner, check.ID, snap)
					if len(defects) > 0 {
						t.Fatalf("Run(%s) defects = %v, want none", file, defects)
					}
					reads := original.Reads()
					for _, need := range needsByID[check.ID] {
						if snap.Kubernetes[need.Resource].Cluster.Outcome != snapshot.OK {
							continue
						}
						t.Run(need.Resource, func(t *testing.T) {
							denied := snap
							denied.Kubernetes = maps.Clone(snap.Kubernetes)
							denied.Kubernetes[need.Resource] = snapshot.Entry{
								Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Forbidden, Items: []any{}},
							}
							result, _ := evaluateCheck(t, runner, check.ID, denied)
							if result.Status != "limitation" &&
								(slices.Contains(reads, need.Resource) || result.Status != original.Status || result.Value != original.Value) {
								t.Errorf("Run(%s, denied %s) = %q/%q, want limitation or original %q/%q with the denied key absent from reads %q",
									file, need.Resource, result.Status, result.Value, original.Status, original.Value, reads)
							}
						})
					}
				})
			}
		})
	}
}

func TestMON050MalformedReadsRemainLimitations(t *testing.T) {
	runner := loadEvaluator(t)
	for _, test := range []struct {
		fixture string
		want    string
	}{
		{"missing-endpointslice-items", "the request for discovery.k8s.io/v1/endpointslices failed"},
		{"null-service-items", "the request for v1/services failed"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			file := path.Join("checks/mon_050/testdata", test.fixture, "data.json")
			result, defects := evaluateCheck(t, runner, "MON-050", fixtureSnapshot(t, file))
			reason := result.Reason
			if len(result.Services) == 1 {
				reason = result.Services[0].Reason
			}
			if result.Status != "limitation" || result.Value != "unknown" || reason != test.want || len(defects) > 0 {
				t.Errorf("Run(%s) status/value = %q/%q, reason = %q, defects = %v, want limitation/unknown with reason %q and no defects",
					file, result.Status, result.Value, reason, defects, test.want)
			}
		})
	}
}

func checkFixtures(t *testing.T, check catalog.Check) []string {
	t.Helper()
	pattern := path.Join(path.Dir(check.Rule.File), "testdata/*/data.json")
	fixtures, err := fs.Glob(os.DirFS("."), pattern)
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("find %s: found %v, error %v, want at least one fixture", pattern, fixtures, err)
	}
	return fixtures
}

func loadEvaluator(t *testing.T) *evaluate.Evaluator {
	t.Helper()
	runner, err := evaluate.Load(t.Context(), rules.Embedded(), catalog.Identity{ID: "test-pack", Date: "2026-12-07"}, nil)
	if err != nil {
		t.Fatalf("load embedded evaluator: %v", err)
	}
	return runner
}

func evaluateCheck(t *testing.T, runner *evaluate.Evaluator, id string, snap snapshot.Snapshot) (evaluate.Result, []evaluate.Defect) {
	t.Helper()
	results, defects := runner.Run(t.Context(), snap)
	result, ok := results[id]
	if !ok {
		t.Fatalf("Run(%s) = %v, want a result for %s", snap.Cluster, results, id)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal %s result %+v: %v", id, result, err)
	}
	if err := schema.ValidateResult(data); err != nil {
		t.Fatalf("ValidateResult(%s) for %s = %v, want nil", data, id, err)
	}
	return result, slices.DeleteFunc(defects, func(defect evaluate.Defect) bool { return defect.CheckID != id })
}

func fixtureSnapshot(t *testing.T, file string) snapshot.Snapshot {
	t.Helper()
	raw := fixtureInput(t, os.DirFS("."), file)
	cluster, _ := raw["cluster"].(string)
	reads := raw["kubernetes"].(map[string]any)
	snap := snapshot.Snapshot{
		Cluster: cluster, SnapshotVersion: snapshot.Version, Kubernetes: make(map[string]snapshot.Entry, len(reads)),
	}
	for resource, value := range reads {
		fields := value.(map[string]any)
		outcome, _ := fields["outcome"].(string)
		items, _ := fields["items"].([]any)
		snap.Kubernetes[resource] = snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Outcome(outcome), Items: items},
		}
	}
	return snap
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

func fixtureInput(t *testing.T, source fs.FS, file string) map[string]any {
	t.Helper()
	data, err := fs.ReadFile(source, file)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Snapshot map[string]any `json:"snapshot"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil || fixture.Snapshot == nil {
		t.Fatalf("%s: invalid snapshot fixture: snapshot = %v, error = %v", file, fixture.Snapshot, err)
	}
	return fixture.Snapshot
}

func TestResultEntriesIdentifyServiceAndMonitor(t *testing.T) {
	result := evaluate.Result{Services: []evaluate.ServiceResult{
		{Namespace: "apps", Name: "demo", Monitor: "observability/demo-metrics"},
		{Namespace: "apps", Monitor: "apps/unmatched"},
		{Status: "limitation", Value: "unknown"},
	}}
	var names []string
	for _, entry := range resultEntries(result) {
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
	name   string
	status string
	value  string
}

func resultEntries(result evaluate.Result) []resultEntry {
	entries := []resultEntry{{"cluster result", result.Status, result.Value}}
	for i, service := range result.Services {
		identity := "service " + strconv.Itoa(i)
		if service.Namespace != "" || service.Name != "" || service.Monitor != "" {
			identity = fmt.Sprintf("service %q/%q (monitor %q)", service.Namespace, service.Name, service.Monitor)
		}
		entries = append(entries, resultEntry{identity, service.Status, service.Value})
	}
	return entries
}
