package scenario

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/cover"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

type expectedVerdict struct {
	Status         string `yaml:"status"`
	Value          string `yaml:"value"`
	ReasonContains string `yaml:"reasonContains"`
}

type expectedChange struct {
	expectedVerdict `yaml:",inline"`
	Services        []expectedService `yaml:"services"`
}

type serviceID struct {
	Namespace string `yaml:"namespace"`
	Name      string `yaml:"name"`
	Monitor   string `yaml:"monitor"`
}

type expectedService struct {
	serviceID       `yaml:",inline"`
	expectedVerdict `yaml:",inline"`
	Removed         bool `yaml:"removed"`
}

func TestRuleCases(t *testing.T) {
	if *updateExpected {
		t.Skip("expected results are being regenerated")
	}
	runner := caseEvaluator(t)
	forEachCase(t, runner, func(t *testing.T, dir string, c ruleCase, snap snapshot.Snapshot) {
		results, defects := runner.Run(t.Context(), snap)
		if len(defects) != 0 {
			t.Fatalf("evaluator defects = %+v, want none", defects)
		}
		for id, result := range results {
			file := filepath.Join(dir, "expected", id+".json")
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var want map[string]any
			if err := jsondiff.Decode(body, &want); err != nil {
				t.Fatalf("decode %s: %v", file, err)
			}
			got := resultFields(t, result)
			diff := jsondiff.Compare(want, got)
			expect, listed := c.Expect[id]
			switch {
			case c.file == "":
				for _, difference := range diff {
					t.Errorf("%s: %s", file, difference)
				}
			case listed && len(diff) == 0:
				t.Errorf("%s listed in expect but result did not change", id)
			case !listed && len(diff) != 0:
				t.Errorf("%s changed without an expect entry: %v", id, diff)
			case listed:
				compareVerdict(t, id, got, expect.expectedVerdict)
				compareServiceChanges(t, id, servicesByID(t, want), servicesByID(t, got), expect.Services)
			}
		}
		for id := range c.Expect {
			if _, found := results[id]; !found {
				t.Errorf("expect names check %s absent from the evaluator results", id)
			}
		}
	})
}

func resultFields(t *testing.T, result evaluate.Result) map[string]any {
	t.Helper()
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := jsondiff.Decode(body, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func servicesByID(t *testing.T, result map[string]any) map[serviceID]map[string]any {
	t.Helper()
	items, _ := result["services"].([]any)
	index := make(map[serviceID]map[string]any, len(items))
	for _, item := range items {
		entry := item.(map[string]any)
		namespace, _ := entry["namespace"].(string)
		name, _ := entry["name"].(string)
		monitor, _ := entry["monitor"].(string)
		id := serviceID{namespace, name, monitor}
		if _, found := index[id]; found {
			t.Fatalf("duplicate service entry %+v", id)
		}
		index[id] = entry
	}
	return index
}

func compareVerdict(t *testing.T, label string, got map[string]any, want expectedVerdict) {
	t.Helper()
	if got["status"] != want.Status || got["value"] != want.Value {
		t.Errorf("%s status/value = %q/%q, want %q/%q", label, got["status"], got["value"], want.Status, want.Value)
	}
	reason, _ := got["reason"].(string)
	if !strings.Contains(reason, want.ReasonContains) {
		t.Errorf("%s reason = %q, want it to contain %q", label, reason, want.ReasonContains)
	}
}

func compareServiceChanges(t *testing.T, check string, before, after map[serviceID]map[string]any, expected []expectedService) {
	t.Helper()
	for _, want := range expected {
		id := want.serviceID
		label := fmt.Sprintf("%s service %+v", check, id)
		old, current := before[id], after[id]
		switch {
		case want.Removed && old != nil && current == nil:
		case want.Removed:
			t.Errorf("%s removal expected, before = %v, after = %v", label, old, current)
		case current == nil:
			t.Errorf("%s expected after editing, got no entry", label)
		case len(jsondiff.Compare(old, current)) == 0:
			t.Errorf("%s listed in expect but entry did not change", label)
		default:
			compareVerdict(t, label, current, want.expectedVerdict)
		}
		delete(before, id)
		delete(after, id)
	}
	for id, current := range after {
		for _, difference := range jsondiff.Compare(before[id], current) {
			t.Errorf("%s service %+v changed without an expect entry: %v", check, id, difference)
		}
		delete(before, id)
	}
	for id := range before {
		t.Errorf("%s service %+v was removed without an expect entry", check, id)
	}
}

func caseEvaluator(t *testing.T) *evaluate.Evaluator {
	t.Helper()
	runner, err := evaluate.Load(t.Context(), rules.Embedded(), scenarioCatalogIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func forEachCase(t *testing.T, runner *evaluate.Evaluator, visit func(*testing.T, string, ruleCase, snapshot.Snapshot)) {
	t.Helper()
	names, err := Names(scenarioRoot)
	if err != nil {
		t.Fatal(err)
	}
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(runner.Needs()))...)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(scenarioRoot, name)
			data, err := readReplay(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			cases, err := readCases(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range append([]ruleCase{{}}, cases...) {
				label := "recording"
				if c.file != "" {
					label = filepath.Base(c.file)
				}
				t.Run(label, func(t *testing.T) {
					snap, err := buildCaseSnapshot(name, data, c, plan)
					if err != nil {
						t.Fatal(err)
					}
					visit(t, dir, c, snap)
				})
			}
		})
	}
}

func TestRuleCoverage(t *testing.T) {
	tracer := cover.New()
	runner := caseEvaluator(t)
	forEachCase(t, runner, func(t *testing.T, _ string, _ ruleCase, snap snapshot.Snapshot) {
		if _, defects := runner.RunTraced(t.Context(), snap, tracer); len(defects) != 0 {
			t.Fatalf("evaluator defects = %+v, want none", defects)
		}
	})
	modules := map[string]*ast.Module{}
	pack := rules.Embedded()
	err := fs.WalkDir(pack, "checks", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() != "rule.rego" {
			return err
		}
		body, err := fs.ReadFile(pack, file)
		if err != nil {
			return err
		}
		module, err := ast.ParseModule(file, string(body))
		if err != nil {
			return err
		}
		modules[file] = module
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report := tracer.Report(modules)
	for _, file := range slices.Sorted(maps.Keys(modules)) {
		defaults := map[int]bool{}
		for _, rule := range modules[file].Rules {
			if rule.Default && rule.Head.Name == "result" {
				defaults[rule.Head.Location.Row] = true
			}
		}
		for _, uncovered := range report.Files[file].NotCovered {
			for row := uncovered.Start.Row; row <= uncovered.End.Row; row++ {
				if !defaults[row] {
					t.Errorf("%s:%d: no recording or case evaluates this line", file, row)
				}
			}
		}
	}
}
