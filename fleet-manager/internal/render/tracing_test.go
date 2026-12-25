package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestTraceProcessorEvidenceOmitsComparisonLiterals(t *testing.T) {
	// editorconfig-checker-disable
	const config = `processors:
  filter/test:
    traces:
      span: ['attributes["http.request.header.authorization"] == "filterMarker"']
  tail_sampling:
    policies:
      - name: synthetic
        type: string_attribute
        string_attribute:
          key: http.request.header.authorization
          values: [policyMarker]
      - name: expressions
        type: ottl_condition
        ottl_condition:
          error_mode: ignore
          span: ['attributes["test"] == "conditionMarker"']
      - name: baseline
        type: probabilistic
        probabilistic:
          sampling_percentage: 12.5
          unknown: extraMarker
service:
  pipelines:
    traces:
      processors: [filter/test, tail_sampling]
`
	// editorconfig-checker-enable
	result := traceSamplingResult(t, config)
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Replace(clusterFixture, `"results":{}`, `"results":{"TRC-012":`+string(body)+`}`, 1)
	report := buildReport(t, load(t, seed(t, t.TempDir(), "collected.json", input)))
	html, err := HTML([]byte(testTemplate), report)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"result": body, "HTML": html} {
		if bytes.Contains(data, []byte("Marker")) {
			t.Errorf("%s exposes a synthetic comparison or unknown setting", name)
		}
		for _, want := range []string{"filter/test", "tail_sampling", "string_attribute", "http.request.header.authorization", "ottl_condition", "ignore", "12.5"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("%s lost %s", name, want)
			}
		}
	}
}

func traceSamplingResult(t *testing.T, config string) evaluate.Result {
	t.Helper()
	runner, err := evaluate.Load(t.Context(), rules.Embedded(), catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate}, nil)
	if err != nil {
		t.Fatal(err)
	}
	deployment := map[string]any{
		"metadata": map[string]any{"namespace": "demo", "name": "collector", "labels": map[string]any{"app": "open-telemetry-collector"}},
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"volumes": []any{
			map[string]any{"name": "opentelemetry-collector-vol", "configMap": map[string]any{"name": "settings"}},
		}}}},
	}
	cm := map[string]any{"metadata": map[string]any{"namespace": "demo", "name": "settings"}, "data": map[string]any{"otel.yaml": config}}
	snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		"apps/v1/deployments": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{deployment}}},
		"v1/configmaps":       {Scope: snapshot.Namespaces, Namespaces: map[string]snapshot.Read{"demo": {Outcome: snapshot.OK, Items: []any{cm}}}},
	}}
	results, _ := runner.Run(t.Context(), snap)
	return results["TRC-012"]
}

func TestTraceSamplingPolicyEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, policies, want string
	}{
		{
			"and with nested not",
			`[{"name":"both","type":"and","and":{"and_sub_policy":[
				{"name":"exclude","type":"not","not":{"not_sub_policy":[
					{"name":"route","type":"string_attribute","string_attribute":{"key":"route","values":["private"]}}
				]}}
			]}}]`,
			`[{"name":"both","type":"and","and":{"and_sub_policy":[
				{"name":"exclude","type":"not","not":{"not_sub_policy":[
					{"name":"route","type":"string_attribute","string_attribute":{"key":"route"}}
				]}}
			]}}]`,
		},
		{
			"latency thresholds alongside numeric bounds",
			`[{"name":"slow","type":"latency","latency":{"threshold_ms":100,"upper_threshold_ms":500}},
			{"name":"size","type":"numeric_attribute","numeric_attribute":{"key":"size","min_value":17,"max_value":23}}]`,
			`[{"name":"slow","type":"latency","latency":{"threshold_ms":100,"upper_threshold_ms":500}},
			{"name":"size","type":"numeric_attribute","numeric_attribute":{"key":"size"}}]`,
		},
		{
			"slash in attribute key",
			`[{"name":"route","type":"string_attribute","string_attribute":{"key":"app/route","values":["private"]}}]`,
			`[{"name":"route","type":"string_attribute","string_attribute":{"key":"app/route"}}]`,
		},
		{
			"slash in setting name mimics an attribute path",
			`[{"name":"route","type":"string_attribute","string_attribute/key":"private"}]`,
			`[{"name":"route","type":"string_attribute"}]`,
		},
		{
			"object in place of a string attribute key",
			`[{"name":"route","type":"string_attribute","string_attribute":{"key":{"values":["private"]}}}]`,
			`[{"name":"route","type":"string_attribute"}]`,
		},
		{
			"boolean comparison alongside invert flag",
			`[{"name":"flag","type":"boolean_attribute","boolean_attribute":{"key":"enabled","value":false,"invert_match":true}}]`,
			`[{"name":"flag","type":"boolean_attribute","boolean_attribute":{"key":"enabled","invert_match":true}}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := `{"processors":{"tail_sampling":{"policies":` + tc.policies + `}},
				"service":{"pipelines":{"traces":{"processors":["tail_sampling"]}}}}`
			result := traceSamplingResult(t, config)
			if len(result.Evidence) != 1 {
				t.Fatalf("TRC-012 returned %d evidence entries, want 1 (status %s)", len(result.Evidence), result.Status)
			}
			var want any
			if err := json.Unmarshal([]byte(`{"tail_sampling":{"policies":`+tc.want+`}}`), &want); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(result.Evidence[0].Value)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, expected) {
				t.Errorf("TRC-012 evidence = %s, want %s", got, expected)
			}
		})
	}
}
