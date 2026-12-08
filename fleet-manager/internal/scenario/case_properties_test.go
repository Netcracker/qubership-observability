package scenario

import (
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"k8s.io/client-go/util/jsonpath"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestRulePackValues(t *testing.T) {
	runner := caseEvaluator(t)
	seen := make(map[string]map[string]string)
	forEachCase(t, runner, func(t *testing.T, _ string, _ ruleCase, snap snapshot.Snapshot) {
		results, defects := runner.Run(t.Context(), snap)
		if len(defects) > 0 {
			t.Fatalf("evaluator defects = %+v, want none", defects)
		}
		for id, result := range results {
			if seen[id] == nil {
				seen[id] = make(map[string]string)
			}
			seen[id][result.Value] = result.Status
			for _, service := range result.Services {
				seen[id][service.Value] = service.Status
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
}

func TestRulePackOneDeniedRead(t *testing.T) {
	runner := caseEvaluator(t)
	needsByID := runner.Needs()
	forEachCase(t, runner, func(t *testing.T, _ string, _ ruleCase, snap snapshot.Snapshot) {
		original, defects := runner.Run(t.Context(), snap)
		if len(defects) > 0 {
			t.Fatalf("evaluator defects = %+v, want none", defects)
		}
		denials := make(map[string][]string)
		for id, needs := range needsByID {
			view := snapshot.View(needs, snap)
			for _, need := range needs {
				if view[need.Resource].(map[string]any)["outcome"] == string(snapshot.OK) {
					denials[need.Resource] = append(denials[need.Resource], id)
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(denials)) {
			t.Run(key, func(t *testing.T) {
				denied := snap
				denied.Kubernetes = maps.Clone(snap.Kubernetes)
				read := denied.Kubernetes[key]
				read.Cluster = snapshot.Read{Outcome: snapshot.Forbidden}
				read.Namespaces = maps.Clone(read.Namespaces)
				for ns := range read.Namespaces {
					read.Namespaces[ns] = snapshot.Read{Outcome: snapshot.Forbidden}
				}
				denied.Kubernetes[key] = read
				results, defects := runner.Run(t.Context(), denied)
				if len(defects) > 0 {
					t.Fatalf("denying %s yields evaluator defects %+v, want none", key, defects)
				}
				for _, id := range denials[key] {
					before, after := original[id], results[id]
					if len(before.Services) > 0 && len(after.Services) > 0 {
						checkServiceDenial(t, id, key, before, after)
						continue
					}
					if after.Status != "limitation" &&
						(slices.Contains(before.Reads(), key) || after.Status != before.Status || after.Value != before.Value) {
						t.Errorf("%s after denying %s = %q/%q, want limitation or original %q/%q independent of %s (reads %v)",
							id, key, after.Status, after.Value, before.Status, before.Value, key, before.Reads())
					}
				}
			})
		}
	})
}

func TestMON050MonitorEndpointColumns(t *testing.T) {
	runner := caseEvaluator(t)
	dir := filepath.Join(scenarioRoot, "prometheus-backend")
	const resource = "monitoring.coreos.com/v1/servicemonitors"
	recording, err := readObjectList(dir, resource)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range runner.Catalog().Checks {
		if check.ID != "MON-050" {
			continue
		}
		step := check.Steps[0]
		_, expression, found := strings.Cut(step.Command, "-o jsonpath='")
		if !found || !strings.HasSuffix(expression, "'") {
			t.Fatalf("MON-050 step %q: command = %q, want a JSONPath argument", step.Title, step.Command)
		}
		output := jsonpath.New(step.Title).AllowMissingKeys(true)
		if err := output.Parse(strings.TrimSuffix(expression, "'")); err != nil {
			t.Fatal(err)
		}
		var rendered bytes.Buffer
		if err := output.Execute(&rendered, map[string]any{"items": recording.Cluster.Items}); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(rendered.String()), "\n")
		if len(lines) != len(recording.Cluster.Items) {
			t.Errorf("JSONPath returned %d rows for %d recorded monitors", len(lines), len(recording.Cluster.Items))
		}
		for _, line := range lines {
			columns := strings.SplitN(line, "\t", 5)
			if len(columns) != 5 || !strings.HasPrefix(columns[4], "[") || !strings.HasSuffix(columns[4], "]") {
				t.Errorf("JSONPath row = %q, want five columns ending with endpoint port pairs", line)
			}
		}
		return
	}
	t.Fatal("embedded catalog is missing MON-050")
}

func checkServiceDenial(t *testing.T, id, key string, before, after evaluate.Result) {
	t.Helper()
	original := make(map[serviceID]evaluate.ServiceResult, len(before.Services))
	for _, service := range before.Services {
		original[serviceID{service.Namespace, service.Name, service.Monitor}] = service
	}
	// A denial can expose a problem in an entry that did not decide the original
	// summary. Check the surviving verdicts first, then recompute the summary.
	rank := map[string]int{"ok": 1, "limitation": 2, "problem": 3}
	var worst evaluate.ServiceResult
	for _, current := range after.Services {
		ref := serviceID{current.Namespace, current.Name, current.Monitor}
		prior, found := original[ref]
		if current.Status != "limitation" &&
			(!found || prior.Status != current.Status || prior.Value != current.Value || slices.Contains(prior.Reads(), key)) {
			t.Errorf("%s service %+v after denying %s = %q/%q, want limitation or original %q/%q independent of that read (reads %v)",
				id, ref, key, current.Status, current.Value, prior.Status, prior.Value, prior.Reads())
		}
		delete(original, ref)
		if rank[current.Status] > rank[worst.Status] {
			worst = current
		}
	}
	for ref := range original {
		t.Errorf("%s service %+v disappeared after denying %s", id, ref, key)
	}
	if after.Status != worst.Status || after.Value != worst.Value {
		t.Errorf("%s summary after denying %s = %q/%q, want worst service %q/%q",
			id, key, after.Status, after.Value, worst.Status, worst.Value)
	}
}
