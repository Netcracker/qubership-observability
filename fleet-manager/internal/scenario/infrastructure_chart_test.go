package scenario

import (
	"strings"
	"testing"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestChartInfrastructureExcludedFromApplicationRows(t *testing.T) {
	runner := caseEvaluator(t)
	results := evaluateRecordedCase(t, runner, "shared-lab", "mon_062-client.yaml")
	for _, id := range []string{"TRC-001", "TRC-004", "TRC-005", "PRF-QUB-002", "PRF-QUB-004"} {
		value, found := results[id]
		if !found {
			t.Errorf("shared-lab case is missing %s", id)
			continue
		}
		rows := workloadsByID(t, resultFields(t, value))
		sample := workloadID{Namespace: "fm-sample", Kind: "Deployment", Name: "sample-diag"}
		if _, found := rows[sample]; !found {
			t.Errorf("%s application rows omit the sample workload %+v", id, sample)
		}
		for identity := range rows {
			switch identity.Namespace {
			case "rabbitmq", "consul", "clickhouse", "opensearch":
				t.Errorf("%s reports infrastructure workload %+v as an application", id, identity)
			}
		}
	}
	for id, expected := range map[string]string{
		"PRF-EBPF-001": "beyla",
		"PRF-QUB-001":  "profiler-backend-collector",
	} {
		found := false
		for _, fact := range results[id].Evidence {
			if fact.Name == expected {
				found = true
			}
			switch fact.Namespace {
			case "rabbitmq", "consul", "clickhouse", "opensearch":
				t.Errorf("%s reports infrastructure workload evidence %+v", id, fact)
			}
		}
		if !found {
			t.Errorf("%s evidence %v has no profiling workload named %s", id, results[id].Evidence, expected)
		}
	}
}

func TestConsulReadinessGraceExpiresAfterTenMinutes(t *testing.T) {
	runner := caseEvaluator(t)
	snap := snapshotForRecordedCase(t, runner, "shared-lab", "mon_062-readiness-grace.yaml")
	for _, tc := range []struct {
		elapsed       time.Duration
		status, value string
	}{
		{5 * time.Minute, "limitation", "unknown"},
		{5*time.Minute + time.Second, "problem", "workload not ready"},
	} {
		candidate := snap
		observed := snap.ObservedAt.Add(tc.elapsed)
		candidate.ObservedAt = &observed
		results, defects := runner.Run(t.Context(), candidate)
		got := results["MON-062"]
		if len(defects) != 0 || got.Status != tc.status || got.Value != tc.value {
			t.Errorf("MON-062 after advancing observation by %v = %s/%s (defects %v), want %s/%s",
				tc.elapsed, got.Status, got.Value, defects, tc.status, tc.value)
		}
	}
}

func TestConsulHTTPSCAReferenceOutcomes(t *testing.T) {
	runner := caseEvaluator(t)
	for _, tc := range []struct {
		outcome, status, value string
	}{
		{"present", "ok", "scraped"},
		{"unknown", "limitation", "unknown"},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			snap := snapshotForRecordedCase(t, runner, "shared-lab", "mon_062-ca-secret-missing.yaml")
			snap.Derived[snapshot.ConsulMonitorSecrets] = snapshot.Read{
				Outcome: snapshot.OK,
				Items:   []any{map[string]any{"namespace": "consul", "name": "consul-ca-cert", "outcome": tc.outcome}},
			}
			results, defects := runner.Run(t.Context(), snap)
			got := results["MON-062"]
			if len(defects) != 0 || got.Status != tc.status || got.Value != tc.value {
				t.Errorf("MON-062 with CA outcome %s = %s/%s (defects %v), want %s/%s",
					tc.outcome, got.Status, got.Value, defects, tc.status, tc.value)
			}
		})
	}
}

func TestConsulReportsIncompleteClientInventoryWithHealthyServer(t *testing.T) {
	runner := caseEvaluator(t)
	snap := snapshotForRecordedCase(t, runner, "shared-lab", "")
	key := "apps/v1/daemonsets"
	snap.Kubernetes[key] = replaceCaseRead(snap.Kubernetes[key], snapshot.Read{Outcome: snapshot.Forbidden})
	results, defects := runner.Run(t.Context(), snap)
	got := results["MON-062"]
	if len(defects) != 0 || got.Status != "limitation" || got.Value != "unknown" {
		t.Errorf("MON-062 with denied DaemonSets = %s/%s (defects %v), want limitation/unknown",
			got.Status, got.Value, defects)
	}
	rows := servicesByID(t, resultFields(t, got))
	for _, tc := range []struct{ monitor, status, value string }{
		{"consul/consul-client-service-monitor", "limitation", "unknown"},
		{"consul/consul-server-service-monitor", "ok", "scraped"},
	} {
		id := serviceID{Namespace: "consul", Name: "consul", Monitor: tc.monitor}
		if row := rows[id]; row["status"] != tc.status || row["value"] != tc.value {
			t.Errorf("MON-062 row %+v = %v, want %s/%s", id, row, tc.status, tc.value)
		}
	}
}

func TestConsulRejectsWrongMetricsFormatWithGeneratedJob(t *testing.T) {
	runner := caseEvaluator(t)
	snap := snapshotForRecordedCase(t, runner, "shared-lab", "")
	ref := ObjectRef{Resource: snapshot.ServiceMonitors, Namespace: "consul", Name: "consul-server-service-monitor"}
	patch, err := jsonpatch.DecodePatch([]byte(`[{"op": "replace", "path": "/spec/endpoints/0/params/format", "value": ["json"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	if err := patchItems(snap.Kubernetes[ref.Resource].Cluster.Items, patch, ref); err != nil {
		t.Fatal(err)
	}
	results, defects := runner.Run(t.Context(), snap)
	got := results["MON-062"]
	if len(defects) != 0 || got.Status != "problem" || got.Value != "monitor not wired" ||
		!strings.Contains(got.Reason, "format=prometheus") {
		t.Errorf("MON-062 with format=json = %s/%s (%s), defects %v, want problem/monitor not wired for format",
			got.Status, got.Value, got.Reason, defects)
	}
}
