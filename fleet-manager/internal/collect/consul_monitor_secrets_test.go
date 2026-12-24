package collect

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestConsulMonitorSecretFacts(t *testing.T) {
	monitor := func(name string, endpoints ...any) map[string]any {
		return map[string]any{
			"metadata": map[string]any{
				"namespace": "catalog",
				"name":      name,
				"labels":    map[string]any{"app.kubernetes.io/part-of": "consul-service"},
			},
			"spec": map[string]any{"endpoints": endpoints},
		}
	}
	ref := func(name string) map[string]any { return map[string]any{"name": name, "key": "configured-key"} }
	token := func(name string) map[string]any { return map[string]any{"bearerTokenSecret": ref(name)} }
	workload := func(name, role string) snapshot.Entry {
		return snapshot.Entry{Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{map[string]any{
			"metadata": map[string]any{"namespace": "catalog", "name": name, "labels": map[string]any{
				"app.kubernetes.io/part-of": "consul-service", "component": role,
			}},
			"spec": map[string]any{"template": map[string]any{"spec": map[string]any{
				"containers": []any{map[string]any{"name": "consul"}},
			}}},
		}}}}
	}
	snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		"apps/v1/statefulsets": workload("catalog-server", "server"),
		"apps/v1/daemonsets":   workload("catalog", "client"),
		consulServiceMonitors: {Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{
			monitor("catalog-server-service-monitor", token("acl"), map[string]any{
				"tlsConfig": map[string]any{"ca": map[string]any{"secret": ref("ca")}},
			}),
			monitor("catalog-client-service-monitor", token("acl"), token("client-acl")),
			monitor("unrelated-service-monitor", token("unrelated")),
		}}},
	}}
	statuses := map[string]int{"acl": http.StatusOK, "ca": http.StatusNotFound, "client-acl": http.StatusForbidden}
	calls := map[string]int{}
	facts := ConsulMonitorSecretFacts(snap, func(ns, name string) int {
		calls[ns+"/"+name]++
		return statuses[name]
	})
	wantCalls := map[string]int{"catalog/acl": 1, "catalog/ca": 1, "catalog/client-acl": 1}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Errorf("named metadata reads = %v, want %v", calls, wantCalls)
	}
	want := []any{
		map[string]any{"namespace": "catalog", "name": "acl", "outcome": "present"},
		map[string]any{"namespace": "catalog", "name": "ca", "outcome": "missing"},
		map[string]any{"namespace": "catalog", "name": "client-acl", "outcome": "unknown"},
	}
	if facts.Outcome != snapshot.OK || !reflect.DeepEqual(facts.Items, want) {
		t.Errorf("facts = %+v, want outcome %q and items %v", facts, snapshot.OK, want)
	}
}

func TestRunReadsConsulSecretMetadataOnlyForMatchingAgent(t *testing.T) {
	for _, tc := range []struct {
		name, response, want string
	}{
		{"metadata", `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata"}`, "present"},
		{"full object", `{"apiVersion":"v1","kind":"Secret"}`, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets := 0
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/apps/v1":
					return reply(200, `{"groupVersion":"apps/v1","resources":[{"name":"statefulsets","namespaced":true}]}`), nil
				case "/apis/apps/v1/statefulsets":
					return reply(200, `{"items":[{"metadata":{"namespace":"catalog","name":"catalog-server","labels":{"component":"server","app.kubernetes.io/part-of":"consul-service"}},"spec":{"template":{"spec":{"containers":[{"name":"consul"}]}}}}]}`), nil
				case "/apis/monitoring.coreos.com/v1":
					return reply(200, `{"groupVersion":"monitoring.coreos.com/v1","resources":[{"name":"servicemonitors","namespaced":true}]}`), nil
				case "/apis/monitoring.coreos.com/v1/servicemonitors":
					return reply(200, `{"items":[{"metadata":{"namespace":"catalog","name":"catalog-server-service-monitor"},"spec":{"endpoints":[{"tlsConfig":{"ca":{"secret":{"name":"catalog-ca"}}}}]}},{"metadata":{"namespace":"elsewhere","name":"catalog-server-service-monitor","labels":{"app.kubernetes.io/part-of":"consul-service"}},"spec":{"endpoints":[{"bearerTokenSecret":{"name":"orphan"}}]}}]}`), nil
				case "/api/v1/namespaces/catalog/secrets/catalog-ca":
					gets++
					const want = "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1"
					if req.Method != http.MethodGet || req.Header.Get("Accept") != want {
						t.Errorf("Secret request %s uses Accept %q, want GET with %q", req.Method, req.Header.Get("Accept"), want)
					}
					return reply(200, tc.response), nil
				default:
					t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					return reply(404, ""), nil
				}
			}, need("apps/v1/statefulsets"), need(consulServiceMonitors), snapshot.Need{
				Resource: snapshot.ConsulMonitorSecrets, Derived: &snapshot.NamedConfigurationNeed{},
			})
			want := []any{map[string]any{"namespace": "catalog", "name": "catalog-ca", "outcome": tc.want}}
			if got := snap.Derived[snapshot.ConsulMonitorSecrets].Items; gets != 1 || !reflect.DeepEqual(got, want) {
				t.Errorf("GET count %d and facts %v, want one GET and %v", gets, got, want)
			}
		})
	}
}
