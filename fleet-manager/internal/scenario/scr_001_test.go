package scenario

import (
	"slices"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestSCR001ReportsOneMissingConfigurationAmongSeveralInstallations(t *testing.T) {
	runner := caseEvaluator(t)
	snap := snapshotForRecordedCase(t, runner, "vm-backend", "")
	read := snap.Derived[snapshot.ScrapeJobs]
	read.Items = append(slices.Clone(read.Items), map[string]any{
		"namespace": "second", "agent": "k8s", "installation": "platformmonitoring", "secret": "vmagent-k8s",
		"outcome": "absent", "items": []any{}, "error": "Secret second/vmagent-k8s is missing (HTTP 404)",
	})
	snap.Derived[snapshot.ScrapeJobs] = read
	results, defects := runner.Run(t.Context(), snap)
	if len(defects) != 0 {
		t.Fatalf("evaluator defects = %+v, want none", defects)
	}
	got := results["SCR-001"]
	if got.Status != "problem" || got.Value != "configuration missing" {
		t.Errorf("SCR-001 = %q/%q, want \"problem\"/\"configuration missing\"", got.Status, got.Value)
	}
	want := []evaluate.Evidence{
		{Resource: "v1/secrets", Namespace: "monitoring", Name: "vmagent-k8s", Field: "scrape_configs[].job_name", Value: "25 jobs"},
		{Resource: "v1/secrets", Namespace: "second", Name: "vmagent-k8s", Field: "scrape_configs[].job_name", Value: "absent"},
	}
	if !slices.Equal(got.Evidence, want) {
		t.Errorf("SCR-001 evidence = %+v, want %+v", got.Evidence, want)
	}
}
