package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/cover"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/topdown"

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
	Services        []expectedService  `yaml:"services"`
	Workloads       []expectedWorkload `yaml:"workloads"`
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

type workloadID struct {
	Namespace string `yaml:"namespace"`
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
}

type expectedWorkload struct {
	workloadID      `yaml:",inline"`
	expectedVerdict `yaml:",inline"`
	Removed         bool `yaml:"removed"`
}

// entryChange is an expected change of one service or workload entry, identified by id.
type entryChange[ID comparable] struct {
	id      ID
	verdict expectedVerdict
	removed bool
}

func TestRuleCases(t *testing.T) {
	parallelWithReplay(t)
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
				services := make([]entryChange[serviceID], 0, len(expect.Services))
				for _, s := range expect.Services {
					services = append(services, entryChange[serviceID]{s.serviceID, s.expectedVerdict, s.Removed})
				}
				compareEntryChanges(t, id, "service", servicesByID(t, want), servicesByID(t, got), services)
				workloads := make([]entryChange[workloadID], 0, len(expect.Workloads))
				for _, w := range expect.Workloads {
					workloads = append(workloads, entryChange[workloadID]{w.workloadID, w.expectedVerdict, w.Removed})
				}
				compareEntryChanges(t, id, "workload", workloadsByID(t, want), workloadsByID(t, got), workloads)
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
	return entriesByID(t, result, "services", func(entry map[string]any) serviceID {
		namespace, _ := entry["namespace"].(string)
		name, _ := entry["name"].(string)
		monitor, _ := entry["monitor"].(string)
		return serviceID{namespace, name, monitor}
	})
}

func workloadsByID(t *testing.T, result map[string]any) map[workloadID]map[string]any {
	t.Helper()
	return entriesByID(t, result, "workloads", func(entry map[string]any) workloadID {
		namespace, _ := entry["namespace"].(string)
		kind, _ := entry["kind"].(string)
		name, _ := entry["name"].(string)
		return workloadID{namespace, kind, name}
	})
}

func entriesByID[ID comparable](t *testing.T, result map[string]any, field string, identify func(map[string]any) ID) map[ID]map[string]any {
	t.Helper()
	items, _ := result[field].([]any)
	index := make(map[ID]map[string]any, len(items))
	for _, item := range items {
		entry := item.(map[string]any)
		id := identify(entry)
		if _, found := index[id]; found {
			t.Fatalf("duplicate %s entry %+v", field, id)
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

func compareEntryChanges[ID comparable](t *testing.T, check, kind string, before, after map[ID]map[string]any, expected []entryChange[ID]) {
	t.Helper()
	for _, want := range expected {
		id := want.id
		label := fmt.Sprintf("%s %s %+v", check, kind, id)
		old, current := before[id], after[id]
		switch {
		case want.removed && old != nil && current == nil:
		case want.removed:
			t.Errorf("%s removal expected, before = %v, after = %v", label, old, current)
		case current == nil:
			t.Errorf("%s expected after editing, got no entry", label)
		case len(jsondiff.Compare(old, current)) == 0:
			t.Errorf("%s listed in expect but entry did not change", label)
		default:
			compareVerdict(t, label, current, want.verdict)
		}
		delete(before, id)
		delete(after, id)
	}
	for id, current := range after {
		for _, difference := range jsondiff.Compare(before[id], current) {
			t.Errorf("%s %s %+v changed without an expect entry: %v", check, kind, id, difference)
		}
		delete(before, id)
	}
	for id := range before {
		t.Errorf("%s %s %+v was removed without an expect entry", check, kind, id)
	}
}

func parallelWithReplay(t *testing.T) {
	t.Helper()
	if !testing.Short() && !*updateExpected {
		t.Parallel()
	}
}

var loadCaseEvaluator = sync.OnceValues(func() (*evaluate.Evaluator, error) {
	return evaluate.Load(context.Background(), rules.Embedded(), scenarioCatalogIdentity, nil)
})

func caseEvaluator(t *testing.T) *evaluate.Evaluator {
	t.Helper()
	runner, err := loadCaseEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func forEachCase(t *testing.T, runner *evaluate.Evaluator, visit func(*testing.T, string, ruleCase, snapshot.Snapshot)) {
	forEachCaseWithRecording(t, runner, func(_ func() (snapshot.Snapshot, error)) caseVisitor { return visit })
}

type caseVisitor func(*testing.T, string, ruleCase, snapshot.Snapshot)

// forEachCaseWithRecording shares one lazily built recording with the cases derived from it.
func forEachCaseWithRecording(t *testing.T, runner *evaluate.Evaluator,
	visitor func(func() (snapshot.Snapshot, error)) caseVisitor,
) {
	t.Helper()
	names, err := Names(scenarioRoot)
	if err != nil {
		t.Fatal(err)
	}
	needs := runner.Needs()
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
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
			recording := sync.OnceValues(func() (snapshot.Snapshot, error) {
				return buildCaseSnapshot(name, data, ruleCase{}, plan, needs["PRF-EBPF-001"]...)
			})
			visit := visitor(recording)
			for _, c := range append([]ruleCase{{}}, cases...) {
				label := "recording"
				if c.file != "" {
					label = filepath.Base(c.file)
				}
				t.Run(label, func(t *testing.T) {
					t.Parallel()
					build := recording
					if c.file != "" {
						build = func() (snapshot.Snapshot, error) {
							return buildCaseSnapshot(name, data, c, plan, needs["PRF-EBPF-001"]...)
						}
					}
					snap, err := build()
					if err != nil {
						t.Fatal(err)
					}
					visit(t, dir, c, snap)
				})
			}
		})
	}
}

// caseCoverage forwards each covered source location once per case. OPA's shared
// collector still computes ranges and reports coverage across all cases.
type caseCoverage struct {
	*cover.Cover
	seen map[*ast.Location]struct{}
}

func (c caseCoverage) TraceEvent(event topdown.Event) {
	var location *ast.Location
	switch node := event.Node.(type) {
	case *ast.Rule:
		if event.Op == topdown.ExitOp {
			location = node.Head.Location
		}
	case *ast.Expr:
		if event.Op == topdown.EvalOp && node != nil {
			location = node.Location
		}
	}
	if location == nil {
		return
	}
	if _, seen := c.seen[location]; !seen {
		c.seen[location] = struct{}{}
		if expr, ok := event.Node.(*ast.Expr); ok && bytes.HasPrefix(location.Text, []byte("else")) {
			copy := *expr
			copy.Location = branchLocation(location)
			event.Node = &copy
		}
		c.Cover.TraceEvent(event)
	}
}

// OPA gives a single-expression else body the source range of the remaining chain.
// Use the same branch range for trace events and for the uncovered expressions.
func branchLocation(loc *ast.Location) *ast.Location {
	if !bytes.HasPrefix(loc.Text, []byte("else")) {
		return loc
	}
	for i, b := range loc.Text {
		if b == '\n' && bytes.HasPrefix(bytes.TrimLeft(loc.Text[i+1:], " \t"), []byte("else")) {
			copy := *loc
			copy.Text = loc.Text[:i]
			return &copy
		}
	}
	return loc
}

func (c caseCoverage) Report(modules map[string]*ast.Module) cover.Report {
	for _, module := range modules {
		ast.WalkExprs(module, func(expr *ast.Expr) bool {
			expr.Location = branchLocation(expr.Location)
			return false
		})
	}
	return c.Cover.Report(modules)
}

func TestCaseCoverageMatchesOPA(t *testing.T) {
	const file = "coverage.rego"
	module, err := ast.ParseModule(file, `package coverage

result := [value |
	some value in input
	value > 0
]

result := ["never"] if {
	input == ["never"]
}
`)
	if err != nil {
		t.Fatal(err)
	}
	query, err := rego.New(rego.Query("data.coverage.result"), rego.ParsedModule(module)).PrepareForEval(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	full, deduplicated := cover.New(), cover.New()
	t.Run("inputs", func(t *testing.T) {
		for _, test := range []struct {
			name  string
			input []any
		}{
			{"repeated successful expression", []any{1, 2, 0}},
			{"empty comprehension", []any{-2, -1}},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				plain, err := query.Eval(t.Context(), rego.EvalInput(test.input))
				if err != nil {
					t.Fatal(err)
				}
				traced, err := query.Eval(t.Context(), rego.EvalInput(test.input), rego.EvalQueryTracer(full),
					rego.EvalQueryTracer(caseCoverage{deduplicated, make(map[*ast.Location]struct{})}))
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(traced, plain) {
					t.Errorf("traced input %v returned %+v, want the plain result %+v", test.input, traced, plain)
				}
			})
		}
	})
	modules := map[string]*ast.Module{file: module}
	got, want := deduplicated.Report(modules), full.Report(modules)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deduplicated report = %+v, want OPA coverage %+v", got.Files[file], want.Files[file])
	}
	if want.Files[file].CoveredLines == 0 || want.Files[file].NotCoveredLines == 0 {
		t.Errorf("coverage fixture report = %+v, want both covered and uncovered lines", want.Files[file])
	}
}

func TestRuleCoverage(t *testing.T) {
	parallelWithReplay(t)
	tracer := cover.New()
	runner := caseEvaluator(t)
	seen := make(map[string]map[string]string)
	var seenMu sync.Mutex
	forEachCase(t, runner, func(t *testing.T, _ string, _ ruleCase, snap snapshot.Snapshot) {
		local := caseCoverage{tracer, make(map[*ast.Location]struct{})}
		results, defects := runner.RunTraced(t.Context(), snap, local)
		if len(defects) != 0 {
			t.Fatalf("evaluator defects = %+v, want none", defects)
		}
		seenMu.Lock()
		defer seenMu.Unlock()
		for id, result := range results {
			if seen[id] == nil {
				seen[id] = make(map[string]string)
			}
			seen[id][result.Value] = result.Status
			for _, service := range result.Services {
				seen[id][service.Value] = service.Status
			}
			for _, workload := range result.Workloads {
				seen[id][workload.Value] = workload.Status
			}
		}
	})
	for _, check := range runner.Catalog().Checks {
		for _, value := range check.Values {
			if seen[check.ID][value.Value] != value.Status {
				t.Errorf("%s: no scenario or case returned described status/value %q/%q",
					check.Rule.File, value.Status, value.Value)
			}
		}
	}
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
	report := (caseCoverage{Cover: tracer}).Report(modules)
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

func TestCaseCoverageSeparatesElseBranches(t *testing.T) {
	const file = "branches.rego"
	module, err := ast.ParseModule(file, `package branches
result := "first" if input == 1
else := "second" if input == 2
else := "third" if {
	input == 3
}
else := "last"
`)
	if err != nil {
		t.Fatal(err)
	}
	tracer := caseCoverage{cover.New(), make(map[*ast.Location]struct{})}
	_, err = rego.New(rego.Query("data.branches.result"), rego.ParsedModule(module), rego.Input(2), rego.QueryTracer(tracer)).Eval(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	report := tracer.Report(map[string]*ast.Module{file: module})
	if !report.IsCovered(file, 3) || report.IsCovered(file, 5) || report.IsCovered(file, 7) {
		t.Errorf("only the second branch should succeed, got %+v", report.Files[file])
	}
}
