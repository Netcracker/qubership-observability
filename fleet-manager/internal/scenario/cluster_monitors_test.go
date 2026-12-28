package scenario

import (
	"maps"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestMON033RequestedNGINXMonitorFollowsItsReads(t *testing.T) {
	const (
		routes      = "route.openshift.io/v1/routes"
		podMonitors = "monitoring.coreos.com/v1/podmonitors"
	)
	runner := caseEvaluator(t)
	snap := snapshotForRecordedCase(t, runner, "shared-lab", "mon_033-requested-nginx-missing.yaml")
	for _, tc := range []struct {
		resource              string
		outcome               snapshot.Outcome
		status, value, reason string
	}{
		{routes, snapshot.Unsupported, "problem", "missing", "NGINX Ingress: missing"},
		{routes, snapshot.OK, "ok", "wired", "NGINX Ingress: excluded by the platform (the OpenShift Route API is served)"},
		{routes, snapshot.Forbidden, "limitation", "unknown",
			"NGINX Ingress: unknown (access denied (HTTP 403) when listing " + routes + ")"},
		{podMonitors, snapshot.Forbidden, "limitation", "unknown",
			"NGINX Ingress: unknown (access denied (HTTP 403) when listing " + podMonitors + ")"},
	} {
		t.Run(tc.resource+" "+string(tc.outcome), func(t *testing.T) {
			candidate := snap
			candidate.Kubernetes = maps.Clone(snap.Kubernetes)
			candidate.Kubernetes[tc.resource] = replaceCaseRead(
				snap.Kubernetes[tc.resource], snapshot.Read{Outcome: tc.outcome, Items: []any{}},
			)
			results, defects := runner.Run(t.Context(), candidate)
			got := results["MON-033"]
			if len(defects) != 0 || got.Status != tc.status || got.Value != tc.value || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("MON-033 with %s reads %s = %s/%s (%s), defects %v, want %s/%s with reason containing %q",
					tc.resource, tc.outcome, got.Status, got.Value, got.Reason, defects, tc.status, tc.value, tc.reason)
			}
		})
	}
}
