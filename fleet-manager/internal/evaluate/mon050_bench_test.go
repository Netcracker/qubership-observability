package evaluate

import (
	"fmt"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

const (
	mon050Services = "v1/services"
	mon050Slices   = "discovery.k8s.io/v1/endpointslices"
	mon050Monitors = "monitoring.coreos.com/v1/servicemonitors"
	mon050Scrapes  = "operator.victoriametrics.com/v1beta1/vmservicescrapes"
)

func BenchmarkMON050(b *testing.B) {
	runner, err := Load(b.Context(), rules.Embedded(), testIdentity, nil)
	if err != nil {
		b.Fatal(err)
	}
	for _, size := range []struct {
		services int
		monitors int
	}{
		{500, 200},
		{2000, 800},
		{5000, 2000},
	} {
		snap := mon050Snapshot("victoriametrics", 500, size.services, size.monitors)
		b.Run(fmt.Sprintf("%d-services/%d-monitors", size.services, size.monitors), func(b *testing.B) {
			b.Run("MON-050", func(b *testing.B) {
				onlyMON050 := *runner
				for _, c := range runner.checks {
					if c.id == checkID {
						onlyMON050.checks = []check{c}
						break
					}
				}
				benchmarkMON050Snapshot(b, &onlyMON050, snap)
			})
			b.Run("all-checks", func(b *testing.B) {
				benchmarkMON050Snapshot(b, runner, snap)
			})
		})
	}
}

func benchmarkMON050Snapshot(b *testing.B, runner *Evaluator, snap snapshot.Snapshot) {
	b.Helper()
	b.ReportAllocs()
	for b.Loop() {
		results, defects := runner.Run(b.Context(), snap)
		if len(defects) != 0 || len(results) != len(runner.checks) || len(results[checkID].Services) == 0 {
			b.Fatalf("Run(%s) returned %d results with %d MON-050 service entries and defects %v, want %d results with service entries and no defects",
				snap.Cluster, len(results), len(results[checkID].Services), defects, len(runner.checks))
		}
	}
}

func mon050Snapshot(backend string, namespaceCount, serviceCount, monitorCount int) snapshot.Snapshot {
	snap := snapshot.Snapshot{
		Cluster:         fmt.Sprintf("mon050-%s-%d-%d-%d", backend, namespaceCount, serviceCount, monitorCount),
		SnapshotVersion: snapshot.Version,
		Kubernetes:      make(map[string]snapshot.Entry),
	}
	for _, resource := range []string{
		"v1/namespaces", mon050Services, mon050Slices, mon050Monitors, mon050Scrapes,
		"monitoring.netcracker.com/v1/platformmonitorings",
		"operator.victoriametrics.com/v1beta1/vmagents",
		"operator.victoriametrics.com/v1beta1/vmsingles",
		"monitoring.coreos.com/v1/prometheuses", "monitoring.coreos.com/v1/podmonitors",
		"logging.netcracker.com/v1/loggingservices", "v1/nodes", "apps/v1/deployments",
	} {
		snap.Kubernetes[resource] = snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{}},
		}
	}
	namespace := func(i int) string { return fmt.Sprintf("ns-%03d", i%namespaceCount) }
	addMON050Backend(snap, backend, namespace(0))
	for i := range namespaceCount {
		addMON050Item(snap, "v1/namespaces", map[string]any{
			"metadata": map[string]any{"name": namespace(i), "labels": map[string]any{"scrape": "enabled"}},
		})
	}
	for i := range serviceCount {
		name := fmt.Sprintf("service-%04d", i/namespaceCount)
		port := "http"
		if i%13 == 3 {
			port = "other"
		}
		addMON050Item(snap, mon050Services, map[string]any{
			"metadata": map[string]any{
				"namespace": namespace(i), "name": name,
				"labels": map[string]any{"app": fmt.Sprintf("app-%04d", i), "team": "platform"},
			},
			"spec": map[string]any{"ports": []any{map[string]any{"name": port, "port": 9898}}},
		})
		addMON050Item(snap, mon050Slices, map[string]any{
			"metadata": map[string]any{
				"namespace": namespace(i), "name": name + "-abc",
				"labels": map[string]any{"kubernetes.io/service-name": name},
			},
			"ports": []any{map[string]any{"name": port, "port": 9898}},
			"endpoints": []any{map[string]any{
				"conditions": map[string]any{"ready": i%11 != 2},
			}},
		})
	}
	for i := range monitorCount {
		target := i % serviceCount
		app := fmt.Sprintf("app-%04d", target)
		if i%17 == 4 {
			app = "absent"
		}
		spec := map[string]any{
			"endpoints": []any{map[string]any{"port": "http"}},
			"selector": map[string]any{
				"matchLabels":      map[string]any{"app": app},
				"matchExpressions": []any{map[string]any{"key": "team", "operator": "Exists"}},
			},
		}
		monitorNamespace := namespace(target)
		switch {
		case i%100 == 1:
			spec["namespaceSelector"] = map[string]any{"any": true}
		case i%2 == 0:
			monitorNamespace = namespace(target + 1)
			spec["namespaceSelector"] = map[string]any{"matchNames": []any{namespace(target + 2), namespace(target)}}
		}
		labels := map[string]any{"scrape": "enabled"}
		if i%19 == 5 {
			labels["scrape"] = "disabled"
		}
		metadata := map[string]any{
			"name": fmt.Sprintf("monitor-%04d", i), "namespace": monitorNamespace, "labels": labels,
		}
		addMON050Item(snap, mon050Monitors, map[string]any{"metadata": metadata, "spec": spec})
		if backend == "victoriametrics" {
			addMON050Item(snap, mon050Scrapes, map[string]any{"kind": "VMServiceScrape", "metadata": metadata, "spec": spec})
		}
	}
	return snap
}

func addMON050Backend(snap snapshot.Snapshot, backend, namespace string) {
	const installation = "platformmonitoring"
	sel := map[string]any{"matchLabels": map[string]any{"scrape": "enabled"}}
	platformSpec := map[string]any{"prometheus": map[string]any{"install": true}}
	backendResource := "monitoring.coreos.com/v1/prometheuses"
	backendSpec := map[string]any{"serviceMonitorSelector": sel, "serviceMonitorNamespaceSelector": sel}
	if backend == "victoriametrics" {
		platformSpec = map[string]any{"victoriametrics": map[string]any{"vmOperator": map[string]any{"image": "vm-operator"}}}
		backendResource = "operator.victoriametrics.com/v1beta1/vmagents"
		backendSpec = map[string]any{"serviceScrapeSelector": sel, "serviceScrapeNamespaceSelector": sel}
	}
	addMON050Item(snap, "monitoring.netcracker.com/v1/platformmonitorings", map[string]any{
		"metadata": map[string]any{"name": installation, "namespace": namespace},
		"spec":     platformSpec,
	})
	addMON050Item(snap, backendResource, map[string]any{
		"metadata": map[string]any{
			"name": "k8s", "namespace": namespace,
			"ownerReferences": []any{map[string]any{"controller": true, "kind": "PlatformMonitoring", "name": installation}},
		},
		"spec": backendSpec,
	})
}

func addMON050Item(snap snapshot.Snapshot, resource string, item map[string]any) {
	entry := snap.Kubernetes[resource]
	entry.Cluster.Items = append(entry.Cluster.Items, item)
	snap.Kubernetes[resource] = entry
}
