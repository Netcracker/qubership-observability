package evaluate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func BenchmarkPodProjection(b *testing.B) {
	const pods = "v1/pods"
	const count = 3000
	full := podBenchmarkSnapshot(count)
	for _, test := range []struct{ name, projection string }{
		{name: "whole"},
		{name: "projected", projection: "#       projection: {fields: [metadata.labels, spec.nodeName, spec.containers.image, status], env: [TRACING_HOST]}\n"},
	} {
		b.Run(test.name, func(b *testing.B) {
			files := syntheticPack(b, `result := `+wiredVerdict+` if {
				count([pod | some pod in input.kubernetes["v1/pods"].items; pod.status.phase == "Running"]) == 3000
			}`)
			files[ruleFile].Data = []byte(strings.Replace(string(files[ruleFile].Data),
				"#     - resource: v1/nodes\n", "#     - resource: v1/pods\n"+test.projection, 1))
			runner, err := Load(b.Context(), files, testIdentity, nil)
			if err != nil {
				b.Fatal(err)
			}

			snap := full
			read := full.Kubernetes[pods].Cluster
			plan := snapshot.MergeNeeds(runner.Needs()[checkID])[pods]
			items := make([]any, len(read.Items))
			for i, item := range read.Items {
				items[i] = plan.Project(item.(map[string]any))
			}
			read.Items = items
			snap.Kubernetes = map[string]snapshot.Entry{
				pods:          {Scope: snapshot.Cluster, Cluster: read},
				"v1/services": full.Kubernetes["v1/services"],
			}
			body, err := json.Marshal(snap)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				results, defects := runner.Run(b.Context(), snap)
				if len(defects) != 0 || len(results) != 1 {
					b.Fatalf("Run(%s) returned %d results and defects %v, want one result and no defects",
						test.name, len(results), defects)
				}
			}
			b.ReportMetric(float64(len(body)), "snapshot-B")
		})
	}
}

func podBenchmarkSnapshot(count int) snapshot.Snapshot {
	const pods = "v1/pods"
	snap := syntheticSnapshot(snapshot.OK)
	snap.SnapshotVersion = snapshot.Version
	entry := snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}}
	for i := range count {
		env := []any{map[string]any{"name": "TRACING_HOST", "value": "tracing.default.svc"}}
		for setting := range 50 {
			env = append(env, map[string]any{"name": fmt.Sprintf("APP_SETTING_%02d", setting), "value": strings.Repeat("x", 60)})
		}
		entry.Cluster.Items = append(entry.Cluster.Items, map[string]any{
			"apiVersion": "v1", "kind": "Pod",
			"metadata": map[string]any{"name": fmt.Sprintf("pod-%04d", i), "namespace": fmt.Sprintf("ns-%03d", i%100),
				"labels": map[string]any{"app": "example"}, "annotations": map[string]any{"description": strings.Repeat("x", 512)}},
			"spec": map[string]any{"nodeName": fmt.Sprintf("node-%d", i%20), "containers": []any{
				map[string]any{"name": "app", "image": "example/app:v1", "env": env},
				map[string]any{"name": "sidecar", "image": "example/sidecar:v1", "env": env},
			}},
			"status": map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
		})
	}
	snap.Kubernetes[pods] = entry
	return snap
}
