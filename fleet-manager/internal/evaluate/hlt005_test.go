package evaluate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestHLT005VMSingleRouteRequests(t *testing.T) {
	const (
		platform = "monitoring.netcracker.com/v1/platformmonitorings"
		gateway  = "gateway.networking.k8s.io/v1/httproutes"
		route    = `{
			"metadata": {"name":"monitoring-vmsingle-k8s-http-route","namespace":"monitoring","ownerReferences":[
				{"apiVersion":"monitoring.netcracker.com/v1","kind":"PlatformMonitoring",
				"name":"platform","uid":"platform-uid","controller":true}
			]},
			"spec":{"rules":[{"backendRefs":[{"name":"vmsingle-k8s","namespace":"metrics","port":8429}]}]}
		}`
	)
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, outcome, routes, status, value, reason string
		ingressRequested, deniedIngress, omitRoute   bool
		vmAuth                                       string
	}{
		{name: "HTTPRoute alone to cross-namespace Service", outcome: "ok", routes: "[" + route + "]",
			status: "ok", value: "routes ready", reason: "Service metrics/vmsingle-k8s has ready endpoints (port 8429)"},
		{name: "ready HTTPRoute with denied Ingress and uncollected Route", outcome: "ok", routes: "[" + route + "]",
			deniedIngress: true, omitRoute: true, status: "limitation", value: "unknown", reason: "access denied (HTTP 403)"},
		{name: "ready HTTPRoute with uncollected Route", outcome: "ok", routes: "[" + route + "]",
			omitRoute: true, status: "limitation", value: "unknown", reason: "route.openshift.io/v1/routes was not collected"},
		{name: "missing HTTPRoute", outcome: "ok", routes: "[]",
			status: "problem", value: "route broken", reason: "requested route is missing"},
		{name: "HTTPRoute API unavailable", outcome: "unsupported", routes: "null",
			status: "limitation", value: "unknown", reason: "does not serve " + gateway},
		{name: "stale controller UID", outcome: "ok", routes: "[" + strings.Replace(route, "platform-uid", "old-uid", 1) + "]",
			status: "problem", value: "route broken", reason: "requested route is missing"},
		{name: "both requested with VMAuth install omitted", outcome: "ok", routes: "[" + route + "]",
			ingressRequested: true, vmAuth: "{}",
			status: "problem", value: "route broken",
			reason: "monitoring-vmsingle-k8s-http-route: Service metrics/vmsingle-k8s has ready endpoints (port 8429); " +
				"monitoring-vmsingle-k8s: Ingress not created while VMAuth is installed; use the VMAuth route"},
		{name: "both requested with VMAuth explicitly off", outcome: "ok", routes: "[" + route + "]",
			ingressRequested: true, vmAuth: `{"install":false}`,
			status: "problem", value: "route broken",
			reason: "monitoring-vmsingle-k8s-http-route: Service metrics/vmsingle-k8s has ready endpoints (port 8429); " +
				"monitoring-vmsingle-k8s: requested route is missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{}}
			put := func(key string, outcome snapshot.Outcome, objects string) {
				t.Helper()
				var items []any
				if err := json.Unmarshal([]byte(objects), &items); err != nil {
					t.Fatalf("decode %s fixture: %v", key, err)
				}
				snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: outcome, Items: items}}
			}
			ingress := snapshot.OK
			if tc.deniedIngress {
				ingress = snapshot.Forbidden
			}
			if !tc.omitRoute {
				put("route.openshift.io/v1/routes", snapshot.Unsupported, "null")
			}
			pmSpec := `"vmSingle":{"httpRoute":{"install":true}}`
			if tc.ingressRequested {
				pmSpec = `"vmSingle":{"httpRoute":{"install":true},"ingress":{"install":true}},"vmAuth":` + tc.vmAuth
			}
			put(platform, snapshot.OK, `[{
				"metadata":{"name":"platform","namespace":"monitoring","uid":"platform-uid"},
				"spec":{"victoriametrics":{`+pmSpec+`}}
			}]`)
			put(gateway, snapshot.Outcome(tc.outcome), tc.routes)
			put("networking.k8s.io/v1/ingresses", ingress, "[]")
			put("v1/services", snapshot.OK, `[{
				"metadata":{"name":"vmsingle-k8s","namespace":"metrics"},"spec":{"ports":[{"port":8429}]}
			}]`)
			put("discovery.k8s.io/v1/endpointslices", snapshot.OK, `[{
				"metadata":{"namespace":"metrics","labels":{"kubernetes.io/service-name":"vmsingle-k8s"}},
				"ports":[{"port":8429}],"endpoints":[{"conditions":{"ready":true}}]
			}]`)
			results, defects := runner.Run(t.Context(), snap)
			got := results["HLT-005"]
			if got.Status != tc.status || got.Value != tc.value || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("HLT-005 = %q/%q (%s), want %q/%q with %q; defects = %v",
					got.Status, got.Value, got.Reason, tc.status, tc.value, tc.reason, defects)
			}
		})
	}
}
