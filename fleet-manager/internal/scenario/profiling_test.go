package scenario

import (
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
)

func TestProfilingCaseEvidence(t *testing.T) {
	runner := caseEvaluator(t)
	const imageField = "spec.template.spec.containers[].image"
	const legacyImage = "registry.example.com/agents/legacy-collector:latest"
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	recordedTools := []evaluate.Evidence{{
		Resource: "apps/v1/deployments", Namespace: "profiling", Name: "alloy", Field: imageField,
		Value: map[string]any{"tool": "alloy", "image": "docker.io/grafana/alloy:v1.22.0",
			"scale": map[string]any{"replicas": 1}, "signals": "unknown"},
	}, {
		Resource: "apps/v1/daemonsets", Namespace: "profiling", Name: "beyla", Field: imageField,
		Value: map[string]any{"tool": "beyla", "image": "docker.io/grafana/beyla:3.46.0",
			"scale": map[string]any{"desired nodes": 1}, "signals": "unknown"},
	}}
	tests := []struct {
		file, check string
		want        []evaluate.Evidence
	}{
		{
			"prf_qub_001-current-collector.yaml", "PRF-QUB-001", []evaluate.Evidence{{
				Resource: "apps/v1/statefulsets", Namespace: "profiler", Name: "profiler-backend-collector", Field: imageField,
				Value: map[string]any{"image": "registry.example.com/agents/renamed-profiler:aaa3b97@" + digest,
					"version": digest, "layout": "profiler-backend StatefulSet"},
			}},
		},
		{
			"prf_qub_001-archived-collector.yaml", "PRF-QUB-001", []evaluate.Evidence{{
				Resource: "apps/v1/deployments", Namespace: "profiler", Name: "collector", Field: imageField,
				Value: map[string]any{"image": legacyImage, "version": "latest", "layout": "archived profiler-stack collector Deployment"},
			}},
		},
		{
			"prf_ebpf_001-mounted-configs.yaml", "PRF-EBPF-001", []evaluate.Evidence{{
				Resource: "apps/v1/deployments", Namespace: "profiling", Name: "alloy", Field: imageField,
				Value: map[string]any{"tool": "alloy", "image": "registry.example.com/agents/renamed-alloy:v1.22.0",
					"scale": map[string]any{"replicas": 1}, "signals": []string{"metrics"}},
			}, {
				Resource: "apps/v1/deployments", Namespace: "profiling", Name: "alloy-profiles", Field: imageField,
				Value: map[string]any{"tool": "alloy", "image": "docker.io/grafana/alloy:v1.22.0",
					"scale": map[string]any{"replicas": 2}, "signals": []string{"profiles"}},
			}, {
				Resource: "apps/v1/daemonsets", Namespace: "profiling", Name: "beyla", Field: imageField,
				Value: map[string]any{"tool": "beyla", "image": "docker.io/grafana/beyla:3.46.0",
					"scale": map[string]any{"desired nodes": 1}, "signals": []string{"metrics", "traces"}},
			}},
		},
		{"prf_ebpf_001-configmap-denied.yaml", "PRF-EBPF-001", recordedTools},
		{"hlt_001-workload-list-denied.yaml", "PRF-EBPF-001", recordedTools},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			got := evaluateRecordedCase(t, runner, "shared-lab", tc.file)[tc.check]
			for _, diff := range jsondiff.Compare(resultFields(t, evaluate.Result{Evidence: tc.want})["evidence"],
				resultFields(t, got)["evidence"]) {
				t.Error(diff)
			}
		})
	}
}
