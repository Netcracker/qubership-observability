package evaluate

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestMON050PreservesScanResults(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		snap snapshot.Snapshot
	}{
		{"victoriametrics-mixed-selectors", mon050Snapshot("victoriametrics", 5, 23, 8)},
		{"prometheus-missing-and-multiple-slices", mon050SnapshotWithSliceChanges()},
		{"match-names-keeps-snapshot-order", mon050SnapshotWithMultipleTargets()},
		{"healthy-monitor-and-boolean-match-names", mon050SnapshotWithBooleanMatchNames()},
		{"duplicate-first-problem", mon050SnapshotWithDuplicateProblem()},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, c := range runner.checks {
				if c.id == checkID {
					assertMON050ScanResult(t, c, test.name, test.snap)
					return
				}
			}
			t.Fatalf("Load(embedded rules) has no check %q", checkID)
		})
	}
}

func assertMON050ScanResult(t *testing.T, c check, name string, snap snapshot.Snapshot) {
	t.Helper()
	input := map[string]any{"cluster": snap.Cluster, "kubernetes": snapshot.View(c.needs, snap)}
	results, err := c.query.Eval(t.Context(), rego.EvalInput(input))
	if err != nil || len(results) != 1 || len(results[0].Expressions) != 1 {
		t.Fatalf("Eval(%s) = %v, %v, want one defined result", snap.Cluster, results, err)
	}
	got, err := json.Marshal(results[0].Expressions[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	// The fixtures pin the scan verdicts, Service entry order, and reported evidence.
	file := filepath.Join("testdata", "mon050-scan-results", name+".json")
	baseline, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Compact(&want, baseline); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want.Bytes()) {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, got, "", "  "); err != nil {
			t.Fatal(err)
		}
		t.Errorf("Eval(%s) =\n%s\nwant\n%s", snap.Cluster, formatted.Bytes(), baseline)
	}
}

func mon050SnapshotWithSliceChanges() snapshot.Snapshot {
	snap := mon050Snapshot("prometheus", 7, 37, 12)
	entry := snap.Kubernetes[mon050Slices]
	// ns-000/service-0000 has no slice. ns-002/service-0000 has a ready and an unready slice.
	entry.Cluster.Items = entry.Cluster.Items[1:]
	snap.Kubernetes[mon050Slices] = entry
	addMON050Item(snap, mon050Slices, map[string]any{
		"metadata": map[string]any{
			"namespace": "ns-002", "name": "service-0000-ready",
			"labels": map[string]any{"kubernetes.io/service-name": "service-0000"},
		},
		"ports":     []any{map[string]any{"name": "http", "port": 9898}},
		"endpoints": []any{map[string]any{}},
	})
	return snap
}

func mon050SnapshotWithMultipleTargets() snapshot.Snapshot {
	snap := mon050Snapshot("prometheus", 3, 10, 2)
	monitors := snap.Kubernetes[mon050Monitors].Cluster.Items
	spec := monitors[0].(map[string]any)["spec"].(map[string]any)
	spec["namespaceSelector"] = map[string]any{"matchNames": []any{"ns-002", "ns-000", "ns-002"}}
	spec["selector"] = map[string]any{"matchExpressions": []any{map[string]any{"key": "team", "operator": "Exists"}}}
	spec = monitors[1].(map[string]any)["spec"].(map[string]any)
	spec["namespaceSelector"] = map[string]any{"any": true, "matchNames": []any{"absent"}}
	spec["selector"] = map[string]any{}
	return snap
}

func mon050SnapshotWithDuplicateProblem() snapshot.Snapshot {
	snap := mon050Snapshot("prometheus", 3, 10, 5)
	monitors := snap.Kubernetes[mon050Monitors].Cluster.Items
	addMON050Item(snap, mon050Monitors, monitors[2].(map[string]any))
	return snap
}

func mon050SnapshotWithBooleanMatchNames() snapshot.Snapshot {
	snap := mon050Snapshot("prometheus", 2, 2, 2)
	monitors := snap.Kubernetes[mon050Monitors].Cluster.Items
	spec := monitors[1].(map[string]any)["spec"].(map[string]any)
	spec["namespaceSelector"] = map[string]any{"matchNames": false}
	return snap
}

func TestMON050MalformedReadsRemainLimitations(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range []string{mon050Slices, mon050Services} {
		t.Run(resource, func(t *testing.T) {
			snap := mon050Snapshot("victoriametrics", 1, 1, 1)
			snap.Kubernetes[resource] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}}
			results, defects := runner.Run(t.Context(), snap)
			result := results[checkID]
			reason := result.Reason
			if len(result.Services) == 1 {
				reason = result.Services[0].Reason
			}
			want := "the request for " + resource + " failed"
			if resource == mon050Slices {
				if len(result.Services) != 1 || result.Services[0].Namespace != "ns-000" || result.Services[0].Name != "service-0000" {
					t.Errorf("services after malformed EndpointSlice read = %+v, want the ns-000/service-0000 entry", result.Services)
				}
			}
			if result.Status != "limitation" || result.Value != "unknown" || reason != want || len(defects) != 0 {
				t.Errorf("Run with malformed %s = %+v, reason %q, defects %v, want limitation/unknown with reason %q and no defects",
					resource, result, reason, defects, want)
			}
		})
	}
}

func TestMON050ShowsWhichPortAnEndpointSliceExposes(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := mon050Snapshot("victoriametrics", 1, 1, 1)
	slice := snap.Kubernetes[mon050Slices].Cluster.Items[0].(map[string]any)
	slice["ports"] = []any{map[string]any{"name": "admin", "port": 9999}}
	results, defects := runner.Run(t.Context(), snap)
	services := results[checkID].Services
	if len(services) != 1 || services[0].Value != "no ready endpoint" || len(defects) != 0 {
		t.Fatalf("MON-050 Service results = %+v, defects = %v; want one Service without a ready endpoint on its port", services, defects)
	}
	for _, fact := range services[0].Evidence {
		if fact.Resource == mon050Slices && fact.Field == "ports[].name" {
			if got, want := fact.Value, []any{"admin"}; !reflect.DeepEqual(got, want) {
				t.Errorf("EndpointSlice port evidence = %#v, want %#v", got, want)
			}
			return
		}
	}
	t.Errorf("Service evidence = %+v, want the EndpointSlice port name", services[0].Evidence)
}

func TestMON050UsesOnlyNecessaryNamespaceReads(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range []struct{ name, resource, nsSelector, selector string }{
		{"prometheus", "monitoring.coreos.com/v1/prometheuses", "serviceMonitorNamespaceSelector", "serviceMonitorSelector"},
		{"victoriametrics", "operator.victoriametrics.com/v1beta1/vmagents", "serviceScrapeNamespaceSelector", "serviceScrapeSelector"},
	} {
		for _, tc := range []struct {
			name, want    string
			selector      map[string]any
			allNamespaces bool
		}{
			{name: "all namespaces", want: "selected and structurally wired", allNamespaces: true},
			{name: "label-dependent namespace", want: "unknown"},
			{name: "object labels exclude independently", want: "monitor unselected", selector: map[string]any{"matchLabels": map[string]any{"scrape": "excluded"}}},
		} {
			t.Run(backend.name+"/"+tc.name, func(t *testing.T) {
				snap := mon050Snapshot(backend.name, 1, 1, 1)
				spec := snap.Kubernetes[backend.resource].Cluster.Items[0].(map[string]any)["spec"].(map[string]any)
				if tc.allNamespaces {
					spec[backend.nsSelector] = map[string]any{}
				}
				if tc.selector != nil {
					spec[backend.selector] = tc.selector
				}
				const namespaces = "v1/namespaces"
				snap.Kubernetes[namespaces] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Forbidden}}
				results, defects := runner.Run(t.Context(), snap)
				got := results[checkID]
				if got.Value != tc.want || len(got.Services) != 1 || got.Services[0].Name != "service-0000" || len(defects) != 0 {
					t.Errorf("MON-050 = %+v, defects = %v; want one service-0000 entry with value %q", got, defects, tc.want)
				}
				if slices.Contains(got.Reads(), namespaces) {
					t.Errorf("MON-050 reads = %v, want no Namespace dependency with %s", got.Reads(), tc.name)
				}
			})
		}
	}
}

func TestMON050UsesTheVictoriaMetricsOperatorWatchScope(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := mon050Snapshot("victoriametrics", 2, 2, 2)
	for _, resource := range []string{mon050Monitors, mon050Scrapes} {
		snap.Kubernetes[resource].Cluster.Items[1].(map[string]any)["metadata"].(map[string]any)["namespace"] = "ns-000"
	}
	agent := snap.Kubernetes["operator.victoriametrics.com/v1beta1/vmagents"].Cluster.Items[0].(map[string]any)
	agent["spec"].(map[string]any)["serviceScrapeNamespaceSelector"] = map[string]any{"matchLabels": map[string]any{"scrape": "excluded"}}
	addMON050Item(snap, "apps/v1/deployments", map[string]any{
		"metadata": map[string]any{
			"name": "victoriametrics-operator", "namespace": "ns-000",
			"labels":          map[string]any{"app.kubernetes.io/name": "victoriametrics-operator"},
			"ownerReferences": []any{map[string]any{"kind": "PlatformMonitoring", "name": "platformmonitoring", "controller": true}},
		},
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{
			"name": "victoriametrics-operator", "env": []any{map[string]any{"name": "WATCH_NAMESPACE", "value": "ns-000"}},
		}}}}},
	})
	results, defects := runner.Run(t.Context(), snap)
	values := make(map[string]string)
	for _, service := range results[checkID].Services {
		values[service.Monitor] = service.Value
	}
	for monitor, want := range map[string]string{
		"ns-000/monitor-0001": "selected and structurally wired", "ns-001/monitor-0000": "monitor unselected",
	} {
		if got := values[monitor]; got != want {
			t.Errorf("MON-050 %s = %q, want %q; all values %v, defects %v", monitor, got, want, values, defects)
		}
	}
}

func TestMON050KeepsBothServicesForAnUnnamedEndpoint(t *testing.T) {
	runner, err := Load(t.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		endpoint   map[string]any
	}{
		{"fully named", "selected and structurally wired", map[string]any{"port": "admin"}},
		{"target port only", "unknown", map[string]any{"targetPort": "admin"}},
		{"empty named port with target port", "unknown", map[string]any{"port": "", "targetPort": "admin"}},
		{"empty named port without target port", "unknown", map[string]any{"port": ""}},
		{"omitted named port", "unknown", map[string]any{"path": "/metrics"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := mon050Snapshot("victoriametrics", 1, 1, 1)
			service := snap.Kubernetes[mon050Services].Cluster.Items[0].(map[string]any)
			labels := service["metadata"].(map[string]any)["labels"]
			addMON050Item(snap, mon050Services, map[string]any{
				"metadata": map[string]any{"name": "admin", "namespace": "ns-000", "labels": labels},
				"spec":     map[string]any{"ports": []any{map[string]any{"name": "admin"}}},
			})
			addMON050Item(snap, mon050Slices, map[string]any{
				"metadata":  map[string]any{"name": "admin-ready", "namespace": "ns-000", "labels": map[string]any{"kubernetes.io/service-name": "admin"}},
				"ports":     []any{map[string]any{"name": "admin"}},
				"endpoints": []any{map[string]any{"conditions": map[string]any{"ready": true}}},
			})
			spec := snap.Kubernetes[mon050Scrapes].Cluster.Items[0].(map[string]any)["spec"].(map[string]any)
			spec["endpoints"] = append(spec["endpoints"].([]any), tc.endpoint)
			results, defects := runner.Run(t.Context(), snap)
			got := make(map[string]string)
			for _, entry := range results[checkID].Services {
				got[entry.Name] = entry.Value
			}
			want := map[string]string{"service-0000": tc.want, "admin": tc.want}
			if !maps.Equal(got, want) || len(defects) != 0 {
				t.Errorf("MON-050 service values = %v, defects = %v; want %v without defects", got, defects, want)
			}
		})
	}
}
