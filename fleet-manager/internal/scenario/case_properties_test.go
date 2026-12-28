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

func TestRulePackUnavailableReads(t *testing.T) {
	parallelWithReplay(t)
	runner := caseEvaluator(t)
	forEachCase(t, runner, func(t *testing.T, _ string, _ ruleCase, snap snapshot.Snapshot) {
		for _, test := range []struct {
			name string
			read snapshot.Read
		}{
			{"forbidden", snapshot.Read{Outcome: snapshot.Forbidden}},
			{"unsupported", snapshot.Read{Outcome: snapshot.Unsupported}},
			{"failed", snapshot.Read{Outcome: snapshot.Failed}},
			{"not_collected", snapshot.Read{Outcome: snapshot.NotCollected}},
			{"ok without items", snapshot.Read{Outcome: snapshot.OK}},
		} {
			t.Run(test.name, func(t *testing.T) {
				unavailable := snap
				unavailable.Kubernetes = maps.Clone(snap.Kubernetes)
				unavailable.Derived = maps.Clone(snap.Derived)
				for key := range unavailable.Derived {
					unavailable.Derived[key] = test.read
				}
				for key, entry := range snap.Kubernetes {
					unavailable.Kubernetes[key] = replaceCaseRead(entry, test.read)
				}
				results, defects := runner.Run(t.Context(), unavailable)
				if len(defects) > 0 {
					t.Fatalf("all reads %s yield evaluator defects %+v, want none", test.name, defects)
				}
				for id, result := range results {
					if result.Status != "limitation" || result.Value != "unknown" {
						t.Errorf("%s with all reads %s = %q/%q, want limitation/unknown",
							id, test.name, result.Status, result.Value)
					}
					for _, service := range result.Services {
						if service.Status != "limitation" || service.Value != "unknown" {
							t.Errorf("%s service %s/%s (monitor %s) with all reads %s = %q/%q, want limitation/unknown",
								id, service.Namespace, service.Name, service.Monitor, test.name, service.Status, service.Value)
						}
					}
					for _, workload := range result.Workloads {
						if workload.Status != "limitation" || workload.Value != "unknown" {
							t.Errorf("%s workload %s %s/%s with all reads %s = %q/%q, want limitation/unknown",
								id, workload.Kind, workload.Namespace, workload.Name, test.name, workload.Status, workload.Value)
						}
					}
				}
			})
		}
	})
}

func replaceCaseRead(entry snapshot.Entry, read snapshot.Read) snapshot.Entry {
	entry.Cluster = read
	entry.Namespaces = maps.Clone(entry.Namespaces)
	for ns := range entry.Namespaces {
		entry.Namespaces[ns] = read
	}
	return entry
}

func TestMON050MonitorEndpointColumns(t *testing.T) {
	runner := caseEvaluator(t)
	dir := filepath.Join(scenarioRoot, "vm-backend")
	const resource = "monitoring.coreos.com/v1/servicemonitors"
	demo := ObjectRef{Resource: resource, Namespace: "demo-app", Name: "demo"}
	recording, err := readReplay(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	withUnnamedPort, err := readCase(filepath.Join(dir, "cases", "mon_050-endpoint-without-port.yaml"))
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
		for _, test := range []struct {
			name string
			data ruleCase
			want string
		}{
			{"recorded named endpoint", ruleCase{}, "[http,]\n"},
			{"additional endpoint without a port", withUnnamedPort, "[http,][,]\n"},
		} {
			t.Run(test.name, func(t *testing.T) {
				objects, _, err := caseObjects(recording, test.data)
				if err != nil {
					t.Fatal(err)
				}
				items := objects[resource].Cluster.Items
				index := slices.IndexFunc(items, func(item any) bool { return objectRef(resource, item) == demo })
				if index < 0 {
					t.Fatalf("recorded ServiceMonitor %v is missing", demo)
				}
				output := jsonpath.New(step.Title).AllowMissingKeys(true)
				if err := output.Parse(strings.TrimSuffix(expression, "'")); err != nil {
					t.Fatal(err)
				}
				var rendered bytes.Buffer
				if err := output.Execute(&rendered, map[string]any{"items": []any{items[index]}}); err != nil {
					t.Fatal(err)
				}
				columns := strings.SplitN(rendered.String(), "\t", 5)
				if len(columns) != 5 || columns[4] != test.want {
					t.Errorf("JSONPath row = %q, want five columns ending with %q", rendered.String(), test.want)
				}
			})
		}
		return
	}
	t.Fatal("embedded catalog is missing MON-050")
}

func checkServiceDenial(t *testing.T, id, key string, before, after evaluate.Result) {
	t.Helper()
	// A denied identity list can prevent enumeration even when a prior verdict
	// used only other reads. Any surviving rows still need validation.
	if len(after.Services) == 0 && after.Status == "limitation" {
		switch key {
		case "v1/services", "monitoring.coreos.com/v1/servicemonitors", "monitoring.coreos.com/v1/podmonitors":
			return
		}
	}
	original := make(map[serviceID]evaluate.ServiceResult, len(before.Services))
	for _, service := range before.Services {
		original[serviceID{service.Namespace, service.Name, service.Monitor}] = service
	}
	// A denial can expose a problem in an entry that did not decide the original
	// summary. Check the surviving verdicts first, then recompute the summary.
	rank := map[string]int{"ok": 1, "disabled": 2, "recorded": 3, "limitation": 4, "problem": 5}
	limitedMonitors := make(map[string]bool)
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
		if current.Status == "limitation" {
			limitedMonitors[current.Monitor] = true
		}
		if rank[current.Status] > rank[worst.Status] {
			worst = current
		}
	}
	for ref, prior := range original {
		if len(after.Services) == 0 && after.Status == "limitation" && slices.Contains(prior.Reads(), key) {
			continue
		}
		// Removing a wiring read can hide the Service identity of a prior limitation.
		if (!slices.Contains(prior.Reads(), key) && prior.Status != "limitation") || !limitedMonitors[ref.Monitor] {
			t.Errorf("%s service %+v disappeared after denying %s (reads %v, monitor has a limitation: %t)",
				id, ref, key, prior.Reads(), limitedMonitors[ref.Monitor])
		}
	}
	if len(after.Services) == 0 && after.Status == "limitation" {
		return
	}
	if after.Status != worst.Status || after.Value != worst.Value {
		t.Errorf("%s summary after denying %s = %q/%q, want worst service %q/%q",
			id, key, after.Status, after.Value, worst.Status, worst.Value)
	}
}

// checkWorkloadDenial accepts an unchanged verdict independent of the denied read or a limitation.
// A dependent row can disappear if the summary or another row reports a limitation, or if a problem
// summary names the read in its reason. A limitation can outrank the worst remaining row. Otherwise the
// summary must match that row. An empty workload list requires a limitation.
func checkWorkloadDenial(t *testing.T, id, key string, before, after evaluate.Result) {
	t.Helper()
	original := make(map[workloadID]evaluate.WorkloadResult, len(before.Workloads))
	for _, workload := range before.Workloads {
		original[workloadID{workload.Namespace, workload.Kind, workload.Name}] = workload
	}
	rank := map[string]int{"not_applicable": 1, "ok": 2, "disabled": 3, "recorded": 4, "limitation": 5, "problem": 6}
	limited := after.Status == "limitation" || after.Status == "problem" && strings.Contains(after.Reason, key)
	var worst evaluate.WorkloadResult
	for _, current := range after.Workloads {
		ref := workloadID{current.Namespace, current.Kind, current.Name}
		prior, found := original[ref]
		if current.Status != "limitation" &&
			(!found || prior.Status != current.Status || prior.Value != current.Value || slices.Contains(current.Reads(), key)) {
			t.Errorf("%s workload %+v after denying %s = %q/%q, want limitation or original %q/%q independent of that read (reads %v)",
				id, ref, key, current.Status, current.Value, prior.Status, prior.Value, current.Reads())
		}
		delete(original, ref)
		if current.Status == "limitation" {
			limited = true
		}
		if rank[current.Status] > rank[worst.Status] {
			worst = current
		}
	}
	for ref, prior := range original {
		if !slices.Contains(prior.Reads(), key) || !limited {
			t.Errorf("%s workload %+v disappeared after denying %s (reads %v, result has a limitation: %t)",
				id, ref, key, prior.Reads(), limited)
		}
	}
	switch {
	case len(after.Workloads) == 0 && after.Status != "limitation":
		t.Errorf("%s summary after denying %s with no workload left = %q/%q, want a limitation",
			id, key, after.Status, after.Value)
	case len(after.Workloads) > 0 && (after.Status != worst.Status || after.Value != worst.Value) &&
		(after.Status != "limitation" || rank[worst.Status] >= rank[after.Status]):
		t.Errorf("%s summary after denying %s = %q/%q, want worst workload %q/%q",
			id, key, after.Status, after.Value, worst.Status, worst.Value)
	}
}

func TestWorkloadDenialSummaryCanReportMissingEvidence(t *testing.T) {
	for _, status := range []string{"ok", "disabled"} {
		row := evaluate.WorkloadResult{Namespace: "apps", Kind: "Deployment", Name: "app", Status: status, Value: status}
		before := evaluate.Result{Status: status, Value: status, Workloads: []evaluate.WorkloadResult{row}}
		after := evaluate.Result{Status: "limitation", Value: "unknown", Workloads: before.Workloads}
		checkWorkloadDenial(t, "test", "v1/pods", before, after)
	}
}
