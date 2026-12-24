package scenario

import (
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
)

func TestTRC012SamplingEvidence(t *testing.T) {
	want := evaluate.Result{Evidence: []evaluate.Evidence{{
		Resource: "v1/configmaps", Namespace: "otel", Name: "opentelemetry-collector-config", Field: "data.otel.yaml",
		Value: map[string]any{
			"tail_sampling/main": map[string]any{
				"policies": []any{map[string]any{
					"name": "composite-policy", "type": "composite",
					"composite": map[string]any{
						"max_total_spans_per_second": 1000, "policy_order": []string{"probabilistic"},
						"composite_sub_policy": []any{map[string]any{
							"name": "probabilistic", "type": "probabilistic",
							"probabilistic": map[string]any{"sampling_percentage": 10},
						}},
						"rate_allocation": []any{map[string]any{"policy": "probabilistic", "percent": 100}},
					},
				}},
			},
			"probabilistic_sampler/baseline": map[string]any{"sampling_percentage": 0.5},
			"filter/removesessiontraces": map[string]any{
				"traces": map[string]any{"span": []string{`attributes["sentry.envelop.type"] == "session"`}},
			},
		},
	}}}
	got := evaluateRecordedCase(t, caseEvaluator(t), "shared-lab", "trc_012-active-policies-and-filter.yaml")["TRC-012"]
	for _, diff := range jsondiff.Compare(resultFields(t, want)["evidence"], resultFields(t, got)["evidence"]) {
		t.Errorf("TRC-012 evidence: %s", diff)
	}
}

func TestTRC008EvidenceForAnUnversionedCollector(t *testing.T) {
	runner := caseEvaluator(t)
	for _, tc := range []struct {
		name, file string
		want       []evaluate.Evidence
	}{
		{"latest tag gives the image without a version", "trc_008-latest-image.yaml", []evaluate.Evidence{{
			Resource: "apps/v1/deployments", Namespace: "otel", Name: "qubership-open-telemetry-collector",
			Field: "spec.template.spec.containers[].image",
			Value: map[string]any{"image": "qubership-open-telemetry-collector:latest", "version": ""},
		}}},
		{"unrecognized repository gives no evidence", "trc_008-custom-image-repository.yaml", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := evaluateRecordedCase(t, runner, "shared-lab", tc.file)["TRC-008"]
			for _, diff := range jsondiff.Compare(resultFields(t, evaluate.Result{Evidence: tc.want})["evidence"],
				resultFields(t, got)["evidence"]) {
				t.Errorf("TRC-008 evidence: %s", diff)
			}
		})
	}
}
