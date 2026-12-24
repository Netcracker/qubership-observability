package snapshot_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/open-policy-agent/opa/v1/ast"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestMergeNeedsCombinesProjectionsAcrossScopes(t *testing.T) {
	const resource = "v1/configmaps"
	cluster := snapshot.Need{Resource: resource, Projection: &snapshot.Projection{
		Fields: []string{"metadata.labels", "data"}, Keys: []string{"first"},
	}}
	namespaced := snapshot.Need{Resource: resource, Scope: snapshot.Scope{Anchor: "v1/services"},
		Projection: &snapshot.Projection{Fields: []string{"metadata.uid"}, Keys: []string{"second"}},
	}
	source := map[string]any{
		"metadata":   map[string]any{"name": "example", "uid": "id", "labels": map[string]any{"app": "sample"}},
		"data":       map[string]any{"first": "a", "second": "b", "second-suffix": "drop"},
		"binaryData": map[string]any{"encoded": "drop"},
	}
	want := map[string]any{
		"metadata": source["metadata"],
		"data":     map[string]any{"first": "a", "second": "b"},
	}
	forward := snapshot.MergeNeeds([]snapshot.Need{cluster}, []snapshot.Need{namespaced})[resource]
	backward := snapshot.MergeNeeds([]snapshot.Need{namespaced}, []snapshot.Need{cluster})[resource]
	for _, test := range []struct {
		name string
		plan snapshot.PlannedRead
	}{
		{"cluster need first", forward},
		{"namespaced need first", backward},
	} {
		t.Run(test.name, func(t *testing.T) {
			if len(test.plan.Anchors) != 0 {
				t.Errorf("MergeNeeds() anchors = %v, want cluster scope", test.plan.Anchors)
			}
			if got := test.plan.Project(source); !reflect.DeepEqual(got, want) {
				t.Errorf("Project() = %#v, want %#v", got, want)
			}
		})
	}
	namespaced.Projection = nil
	whole := snapshot.MergeNeeds([]snapshot.Need{namespaced}, []snapshot.Need{cluster})[resource]
	if got := whole.Project(source); !reflect.DeepEqual(got, source) {
		t.Errorf("Project() with an unprojected need = %#v, want %#v", got, source)
	}
}

func TestParseNeedsAcceptsProjection(t *testing.T) {
	module := parseProjectedNeed(t, "v1/pods", "{fields: [status.phase], env: [TRACING_HOST]}")
	needs, err := snapshot.ParseNeeds(module)
	if err != nil {
		t.Fatalf("ParseNeeds() = %v, want success", err)
	}
	want := &snapshot.Projection{Fields: []string{"status.phase"}, Env: []string{"TRACING_HOST"}}
	if got := needs[0].Projection; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseNeeds() projection = %+v, want %+v", got, want)
	}
}

func TestParseNeedsRejectsInvalidProjection(t *testing.T) {
	for _, test := range []struct{ name, resource, projection, reason string }{
		{"empty", "v1/pods", "{}", "non-empty object"},
		{"wrong type", "v1/pods", "false", "non-empty object"},
		{"non-string field", "v1/pods", "{fields: [3]}", "non-empty strings"},
		{"unknown key", "v1/pods", "{field: [spec]}", "unknown projection field"},
		{"array index", "v1/pods", "{fields: ['spec.containers[0]']}", "without wildcards or indexes"},
		{"env on an unrelated resource", "v1/services", "{env: [TRACING_HOST]}", "requires a pod or workload"},
		{"keys on an unrelated resource", "v1/pods", "{keys: [setting]}", "requires v1/configmaps"},
	} {
		t.Run(test.name, func(t *testing.T) {
			module := parseProjectedNeed(t, test.resource, test.projection)
			_, err := snapshot.ParseNeeds(module)
			if err == nil || !strings.Contains(err.Error(), test.reason) {
				t.Errorf("ParseNeeds(%s, %s) = %v, want an error containing %q", test.resource, test.projection, err, test.reason)
			}
		})
	}
}

func parseProjectedNeed(t *testing.T, resource, projection string) *ast.Module {
	t.Helper()
	source := "# METADATA\n# custom:\n#   needs:\n#     - resource: " + resource +
		"\n#       projection: " + projection + "\npackage checks.test"
	module, err := ast.ParseModuleWithOpts("rule.rego", source, ast.ParserOptions{ProcessAnnotation: true})
	if err != nil {
		t.Fatalf("parse rule metadata for %s with projection %s: %v", resource, projection, err)
	}
	return module
}

func TestWorkloadProjectionFiltersAllContainerKindsUnderKeptSpec(t *testing.T) {
	const resource = "batch/v1/cronjobs"
	const podSpec = "spec.jobTemplate.spec.template.spec"
	withSpec := snapshot.Need{Resource: resource, Projection: &snapshot.Projection{Fields: []string{"spec"}}}
	endpoint := snapshot.Need{Resource: resource, Projection: &snapshot.Projection{Env: []string{"ENDPOINT"}}}
	flag := snapshot.Need{Resource: resource, Projection: &snapshot.Projection{Env: []string{"FLAG"}}}
	source := map[string]any{}
	want := map[string]any{}
	wantFieldsOnly := map[string]any{}
	for _, containers := range []string{"containers", "initContainers", "ephemeralContainers"} {
		path := strings.Split(podSpec+"."+containers, ".")
		image := map[string]any{"name": "app", "image": "example/app:v1"}
		endpoint := map[string]any{"name": "ENDPOINT", "value": "https://example.test"}
		flag := map[string]any{"name": "FLAG", "value": "enabled"}
		setProjectionObject(t, source, path, []any{map[string]any{
			"name": "app", "image": "example/app:v1",
			"env": []any{endpoint, flag, map[string]any{"name": "ENDPOINT_HEADERS", "value": "example"}},
		}})
		setProjectionObject(t, want, path, []any{map[string]any{
			"name": "app", "image": "example/app:v1", "env": []any{endpoint, flag},
		}})
		setProjectionObject(t, wantFieldsOnly, path, []any{image})
	}
	plan := snapshot.MergeNeeds([]snapshot.Need{withSpec}, []snapshot.Need{endpoint}, []snapshot.Need{flag})[resource]
	if got := plan.Project(source); !reflect.DeepEqual(got, want) {
		t.Errorf("Project() with two env allowlists = %#v, want %#v", got, want)
	}
	plan = snapshot.MergeNeeds([]snapshot.Need{withSpec})[resource]
	if got := plan.Project(source); !reflect.DeepEqual(got, wantFieldsOnly) {
		t.Errorf("Project() with only a spec path = %#v, want %#v", got, wantFieldsOnly)
	}
}

func setProjectionObject(t *testing.T, object map[string]any, path []string, value any) {
	t.Helper()
	if err := unstructured.SetNestedField(object, value, path...); err != nil {
		t.Fatalf("set %v in projection test object: %v", path, err)
	}
}

func TestLoggingCustomProjectionKeepsOnlyPresence(t *testing.T) {
	need := snapshot.Need{Resource: snapshot.LoggingServices, Projection: &snapshot.Projection{Fields: []string{
		"spec.fluentd.customOutputConf", "spec.fluentbit.aggregator.customLuaScriptConf",
		"spec.fluentbit.customInputConf",
	}}}
	plan := snapshot.MergeNeeds([]snapshot.Need{need})[snapshot.LoggingServices]
	source := map[string]any{"spec": map[string]any{
		"fluentd": map[string]any{"customOutputConf": "synthetic output"},
		"fluentbit": map[string]any{
			"customInputConf":  "",
			"customFilterConf": "unselected",
			"aggregator": map[string]any{"customLuaScriptConf": map[string]any{
				"script.lua": "synthetic script", "empty.lua": "",
			}},
		},
	}}
	want := map[string]any{"spec": map[string]any{
		"fluentd": map[string]any{"customOutputConf": "present"},
		"fluentbit": map[string]any{
			"customInputConf": "",
			"aggregator": map[string]any{"customLuaScriptConf": map[string]any{
				"script.lua": "present", "empty.lua": "",
			}},
		},
	}}
	if got := plan.Project(source); !reflect.DeepEqual(got, want) {
		t.Errorf("projection of custom settings = %v, want %v", got, want)
	}
	if got := plan.Project(want); !reflect.DeepEqual(got, want) {
		t.Errorf("projection of already redacted settings = %v, want %v", got, want)
	}
}
