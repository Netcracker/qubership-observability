package snapshot

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEnvironmentConfigMapProjectionKeepsOnlyReferencedKeys(t *testing.T) {
	plan := MergeNeeds([]Need{
		{Resource: "apps/v1/deployments", Projection: &Projection{Env: []string{"TRACING_ENABLED", "TRACING_HOST"}}},
		{Resource: "v1/configmaps", Projection: &Projection{Keys: []string{"TRACING_ENABLED", "TRACING_HOST", "otel.yaml"}}},
	})
	workload := projectionObject(t, `{"metadata":{"namespace":"apps","name":"example"},"spec":{"template":{"spec":{"containers":[
		{"name":"app","envFrom":[{"prefix":"TRACING_","configMapRef":{"name":"settings"}}],
		 "env":[{"name":"TRACING_HOST","valueFrom":{"configMapKeyRef":{"name":"settings","key":"endpoint"}}},
		       {"name":"UNRELATED","valueFrom":{"configMapKeyRef":{"name":"settings","key":"other"}}}]}
	]}}}}`)
	snap := Snapshot{Kubernetes: map[string]Entry{
		"apps/v1/deployments": {Scope: Cluster, Cluster: Read{Outcome: OK, Items: []any{workload}}},
	}}
	projector := plan["v1/configmaps"].WithEnvironmentReferences(snap)
	for _, test := range []struct {
		name      string
		namespace string
		want      map[string]any
	}{
		{"settings", "apps", map[string]any{"ENABLED": "true", "endpoint": "https://collector.example", "otel.yaml": "receivers: {}"}},
		{"other", "apps", map[string]any{"otel.yaml": "receivers: {}"}},
		{"settings", "elsewhere", map[string]any{"otel.yaml": "receivers: {}"}},
	} {
		cm := projectionObject(t, `{"kind":"ConfigMap","metadata":{},"data":{
			"ENABLED":"true","TRACING_ENABLED":"false","endpoint":"https://demo@collector.example",
			"other":"unused","otel.yaml":"receivers: {}"
		}}`)
		cm["metadata"] = map[string]any{"name": test.name, "namespace": test.namespace}
		got := projector.Project(cm)["data"]
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("ConfigMap %s/%s data = %#v, want %#v", test.namespace, test.name, got, test.want)
		}
	}
}

func projectionObject(t *testing.T, body string) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(body), &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func TestWholeWorkloadPreservesEnvironmentReferences(t *testing.T) {
	workload := projectionObject(t, `{"metadata":{"namespace":"apps"},"spec":{"template":{"spec":{"containers":[
 {"env":[{"name":"TRACING_ENABLED","valueFrom":{"configMapKeyRef":{"name":"settings","key":"ENABLED"}}}]}
 ]}}}}`)
	cm := projectionObject(t, `{"metadata":{"namespace":"apps","name":"settings"},"data":{"ENABLED":"true","TRACING_ENABLED":"false"}}`)
	for _, resource := range []string{"apps/v1/deployments", "apps/v1/statefulsets"} {
		whole := []Need{{Resource: resource}}
		selected := []Need{{Resource: resource, Projection: &Projection{Env: []string{"TRACING_ENABLED"}}}, {Resource: "v1/configmaps", Projection: &Projection{Keys: []string{"TRACING_ENABLED"}}}}
		snap := Snapshot{Kubernetes: map[string]Entry{resource: {Scope: Cluster, Cluster: Read{Outcome: OK, Items: []any{workload}}}}}
		for order, plan := range map[string]map[string]PlannedRead{"whole first": MergeNeeds(whole, selected), "whole last": MergeNeeds(selected, whole)} {
			got := plan["v1/configmaps"].WithEnvironmentReferences(snap).Project(cm)["data"]
			if !reflect.DeepEqual(got, map[string]any{"ENABLED": "true"}) {
				t.Errorf("%s %s data = %v, want only ENABLED=true", resource, order, got)
			}
		}
	}
}
