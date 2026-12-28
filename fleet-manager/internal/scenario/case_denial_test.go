package scenario

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

type denialPair struct {
	check, read string
}

type denialState struct {
	snap     snapshot.Snapshot
	results  map[string]evaluate.Result
	changes  evaluate.ReadChanges
	readable map[string][]string
}

func newDenialState(ctx context.Context, runner *evaluate.Evaluator, snap snapshot.Snapshot, needsByID map[string][]snapshot.Need) (denialState, []evaluate.Defect) {
	results, defects, changes := runner.RunWithReadChanges(ctx, snap)
	readable := make(map[string][]string)
	for _, id := range slices.Sorted(maps.Keys(needsByID)) {
		needs := needsByID[id]
		view := snapshot.View(needs, snap)
		for _, need := range needs {
			if view[need.Resource].(map[string]any)["outcome"] == string(snapshot.OK) {
				readable[need.Resource] = append(readable[need.Resource], id)
			}
		}
	}
	return denialState{snap, results, changes, readable}, defects
}

func (s denialState) withDeniedRead(key string) snapshot.Snapshot {
	denied := s.snap
	read := snapshot.Read{Outcome: snapshot.Forbidden}
	if _, derived := s.snap.Derived[key]; derived {
		denied.Derived = maps.Clone(s.snap.Derived)
		denied.Derived[key] = read
	} else {
		denied.Kubernetes = maps.Clone(s.snap.Kubernetes)
		denied.Kubernetes[key] = replaceCaseRead(s.snap.Kubernetes[key], read)
	}
	return denied
}

func (s denialState) deny(ctx context.Context, key string) (map[string]evaluate.Result, []evaluate.Defect) {
	denied := s.withDeniedRead(key)
	if _, derived := s.snap.Derived[key]; derived {
		return s.changes.RunForDerivedReadChange(ctx, denied, key)
	}
	return s.changes.RunForKubernetesReadChange(ctx, denied, key)
}

// These case denials produce a different result from the corresponding recording denial.
// The full matrix identifies additions to this list.
var denialsWithDifferentRecordingResults = map[string][]string{
	// Infrastructure installation inventory changes profiling and tracing workload entries.
	"shared-lab/mon_063-uninstalled.yaml": {"apps/v1/statefulsets"},
	"shared-lab/mon_064-uninstalled.yaml": {"apps/v1/statefulsets"},

	// ServiceMonitor edits change the MON-050 service entries when converted scrapes are unavailable.
	"shared-lab/mon_061-port-missing.yaml":     {"operator.victoriametrics.com/v1beta1/vmservicescrapes"},
	"shared-lab/mon_062-port-missing.yaml":     {"operator.victoriametrics.com/v1beta1/vmservicescrapes"},
	"shared-lab/mon_063-port-missing.yaml":     {"operator.victoriametrics.com/v1beta1/vmservicescrapes"},
	"shared-lab/mon_064-port-missing.yaml":     {"operator.victoriametrics.com/v1beta1/vmservicescrapes"},
	"vm-backend/mon_050-named-port-fixed.yaml": {"operator.victoriametrics.com/v1beta1/vmservicescrapes"},

	// Scaling down one collection mode changes the MON-047 limitation reason with pods denied.
	"shared-lab/mon_047-one-collection-mode-scaled-down.yaml": {"v1/pods"},
}

func caseDenials(c ruleCase, state, recording denialState, needsByID map[string][]snapshot.Need) map[string]bool {
	// The legacy MongoDB fact is visible to the full pack, so its denial can carry
	// differences from checks with no declaration for that read.
	keep := map[string]bool{snapshot.MongoDBAuth: true}
	caseName := state.snap.Cluster + "/" + filepath.Base(c.file)
	for _, key := range denialsWithDifferentRecordingResults[caseName] {
		keep[key] = true
	}
	for id, needs := range needsByID {
		if _, expected := c.Expect[id]; expected || !reflect.DeepEqual(state.results[id], recording.results[id]) {
			for _, need := range needs {
				keep[need.Resource] = true
			}
		}
	}
	for key, ids := range state.readable {
		for _, id := range ids {
			if !slices.Contains(recording.readable[key], id) {
				keep[key] = true
			}
		}
	}
	return keep
}

// TestRulePackOneDeniedRead checks the readable declarations in the recordings and the selected case denials.
// Full mode also checks the omitted denials against the corresponding recording results.
func TestRulePackOneDeniedRead(t *testing.T) {
	parallelWithReplay(t)
	runner := caseEvaluator(t)
	needsByID := runner.Needs()
	full := os.Getenv("FLEET_FULL_DENIAL_MATRIX") == "1"
	// A subtest filter can deliberately restrict the matrix, as the race sample does.
	checkCoverage := !strings.Contains(flag.Lookup("test.run").Value.String(), "/") &&
		!strings.Contains(flag.Lookup("test.skip").Value.String(), "/")
	var coverageMu sync.Mutex
	covered := make(map[denialPair]bool)
	if checkCoverage {
		t.Cleanup(func() {
			if len(covered) == 0 {
				t.Error("selected denial matrix is empty")
			}
			var missing []string
			declared := make(map[denialPair]bool)
			for id, needs := range needsByID {
				for _, need := range needs {
					pair := denialPair{id, need.Resource}
					declared[pair] = true
					if !covered[pair] {
						missing = append(missing, id+" / "+need.Resource)
					}
				}
			}
			slices.Sort(missing)
			t.Logf("selected denials cover %d of %d declared check-read pairs", len(covered), len(declared))
			if len(missing) > 0 {
				t.Errorf("declared check-read pairs missing a selected denial:\n%s", strings.Join(missing, "\n"))
			}
		})
	}

	forEachCaseWithRecording(t, runner, func(buildRecording func() (snapshot.Snapshot, error)) caseVisitor {
		recordingState := sync.OnceValues(func() (denialState, error) {
			snap, err := buildRecording()
			if err != nil {
				return denialState{}, err
			}
			state, defects := newDenialState(t.Context(), runner, snap, needsByID)
			if len(defects) > 0 {
				return denialState{}, fmt.Errorf("recording evaluator defects = %+v, want none", defects)
			}
			return state, nil
		})
		recordingDenials := sync.OnceValue(func() map[string]func() (map[string]evaluate.Result, []evaluate.Defect) {
			recording, _ := recordingState()
			denials := make(map[string]func() (map[string]evaluate.Result, []evaluate.Defect), len(recording.readable))
			for key := range recording.readable {
				denials[key] = sync.OnceValues(func() (map[string]evaluate.Result, []evaluate.Defect) {
					return recording.deny(t.Context(), key)
				})
			}
			return denials
		})
		return func(ct *testing.T, _ string, c ruleCase, snap snapshot.Snapshot) {
			recording, err := recordingState()
			if err != nil {
				ct.Fatal(err)
			}
			state := recording
			var keep map[string]bool
			if c.file != "" {
				var defects []evaluate.Defect
				state, defects = newDenialState(ct.Context(), runner, snap, needsByID)
				if len(defects) > 0 {
					ct.Fatalf("evaluator defects = %+v, want none", defects)
				}
				keep = caseDenials(c, state, recording, needsByID)
			}
			selected := 0
			for _, key := range slices.Sorted(maps.Keys(state.readable)) {
				ids := state.readable[key]
				kept := c.file == "" || keep[key]
				if kept {
					selected++
				} else if !full {
					continue
				}
				ct.Run(key, func(dt *testing.T) {
					if checkCoverage && kept {
						coverageMu.Lock()
						denied := state.withDeniedRead(key)
						for _, id := range ids {
							for _, need := range needsByID[id] {
								if need.Resource != key {
									continue
								}
								view := snapshot.View([]snapshot.Need{need}, denied)
								if view[key].(map[string]any)["outcome"] == string(snapshot.Forbidden) {
									covered[denialPair{id, key}] = true
								}
							}
						}
						coverageMu.Unlock()
					}
					deny := func() (map[string]evaluate.Result, []evaluate.Defect) { return state.deny(dt.Context(), key) }
					if full && c.file == "" {
						deny = recordingDenials()[key]
					}
					results, defects := deny()
					if len(defects) > 0 {
						dt.Fatalf("denying %s yields evaluator defects %+v, want none", key, defects)
					}
					checkDenial(dt, key, ids, state.results, results)
					if kept {
						return
					}
					want, defects := recordingDenials()[key]()
					if len(defects) > 0 {
						dt.Fatalf("recording denial of %s yields evaluator defects %+v, want none", key, defects)
					}
					if different := differentDenialResults(results, want); len(different) > 0 {
						dt.Errorf("omitted denial of %s differs from recording for %s", key, strings.Join(different, ", "))
					}
				})
			}
			ct.Logf("denials selected: %d of %d", selected, len(state.readable))
		}
	})
}

func differentDenialResults(got, want map[string]evaluate.Result) []string {
	var different []string
	for id, expected := range want {
		result, found := got[id]
		switch {
		case !found:
			different = append(different, id+" (missing in case)")
		case !reflect.DeepEqual(result, expected):
			var fields []string
			if result.Reason != expected.Reason {
				fields = append(fields, "reason")
			}
			if !reflect.DeepEqual(result.Reads(), expected.Reads()) {
				fields = append(fields, "reads")
			}
			if !reflect.DeepEqual(result.Evidence, expected.Evidence) {
				fields = append(fields, "evidence")
			}
			if !reflect.DeepEqual(result.Services, expected.Services) {
				fields = append(fields, "services")
			}
			if !reflect.DeepEqual(result.Workloads, expected.Workloads) {
				fields = append(fields, "workloads")
			}
			detail := fmt.Sprintf("%s (case %q/%q, recording %q/%q", id,
				result.Status, result.Value, expected.Status, expected.Value)
			if len(fields) > 0 {
				detail += ", differing fields: " + strings.Join(fields, ", ")
			}
			different = append(different, detail+")")
		}
	}
	for id := range got {
		if _, found := want[id]; !found {
			different = append(different, id+" (missing in recording)")
		}
	}
	slices.Sort(different)
	return different
}

func checkDenial(t *testing.T, key string, ids []string, original, results map[string]evaluate.Result) {
	t.Helper()
	for _, id := range ids {
		before := original[id]
		after, found := results[id]
		if !found {
			t.Errorf("%s after denying %s: evaluator returned no result", id, key)
			continue
		}
		if len(before.Services) > 0 || len(after.Services) > 0 {
			checkServiceDenial(t, id, key, before, after)
			continue
		}
		if len(before.Workloads) > 0 || len(after.Workloads) > 0 {
			checkWorkloadDenial(t, id, key, before, after)
			continue
		}
		if after.Status != "limitation" &&
			(slices.Contains(before.Reads(), key) || after.Status != before.Status || after.Value != before.Value) {
			t.Errorf("%s after denying %s = %q/%q, want limitation or original %q/%q independent of %s (reads %v)",
				id, key, after.Status, after.Value, before.Status, before.Value, key, before.Reads())
		}
	}
}
