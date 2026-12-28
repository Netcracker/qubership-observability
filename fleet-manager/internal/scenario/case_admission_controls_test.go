package scenario

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestCaseAdmissionChecksKubernetesOperationsInOrder(t *testing.T) {
	if testing.Short() {
		t.Skip("case admission requires envtest")
	}
	base, err := readReplay(filepath.Join(scenarioRoot, "vm-backend"), replayServerVersion)
	if err != nil {
		t.Fatal(err)
	}
	runner := caseEvaluator(t)
	cluster := newReplayTestCluster(t)
	const monitors = "monitoring.coreos.com/v1/podmonitors"
	ref := ObjectRef{Resource: monitors, Namespace: "monitoring", Name: "monitoring-operator"}
	newMonitor := map[string]any{
		"apiVersion": "monitoring.coreos.com/v1", "kind": "PodMonitor",
		"metadata": map[string]any{"namespace": ref.Namespace, "name": ref.Name},
		"spec":     map[string]any{"selector": map[string]any{}, "podMetricsEndpoints": []any{map[string]any{"port": "http"}}},
	}
	for _, tc := range []struct {
		name, patch, wantError string
		operations             []editedObject
	}{
		{
			name: "delete and recreate PodMonitor", patch: `[{"op":"replace","path":"/spec/podMetricsEndpoints/0/port","value":"metrics"}]`,
			operations: []editedObject{{ref: ref}, {ref: ref, item: newMonitor}},
		},
		{
			name: "patch assertion uses the recorded UID",
			patch: `[{"op":"test","path":"/metadata/uid","value":"199c3a3c-7628-4604-bd54-d6749cbc497b"},
				{"op":"replace","path":"/spec/podMetricsEndpoints/0/port","value":"metrics"}]`,
		},
		{
			name: "immutable UID after add", patch: `[{"op":"add","path":"/metadata/uid","value":"different-uid"}]`,
			operations: []editedObject{{ref: ref}, {ref: ref, item: newMonitor}}, wantError: "UID in precondition",
		},
		{
			name: "invalid owner reference boolean", patch: `[{"op":"add","path":"/metadata/ownerReferences","value":[{"apiVersion":"v1","kind":"ConfigMap","name":"owner","uid":"owner-uid","controller":"true"}]}]`,
			wantError: "controller",
		},
		{
			name: "invalid finalizer", patch: `[{"op":"add","path":"/metadata/finalizers","value":["invalid finalizer"]}]`,
			wantError: "finalizers",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			api, err := cluster.reset(ctx, base, runner.Needs())
			if err != nil {
				t.Fatal(err)
			}
			uids, err := cluster.load(ctx, base, api)
			if err != nil {
				t.Fatal(err)
			}
			patch, err := jsonpatch.DecodePatch([]byte(tc.patch))
			if err != nil {
				t.Fatal(err)
			}
			operations := append(tc.operations, editedObject{ref: ref, item: newMonitor, patch: patch})
			objects, err := cluster.admitCase(ctx, base, operations, api, uids)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Errorf("case admission = %v, want an error naming %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range objects[monitors].Cluster.Items {
				if objectRef(monitors, item) == ref {
					ports, _, _ := unstructured.NestedSlice(item.(map[string]any), "spec", "podMetricsEndpoints")
					if len(ports) != 1 || ports[0].(map[string]any)["port"] != "metrics" {
						t.Errorf("admitted endpoints = %v, want one endpoint on metrics", ports)
					}
					return
				}
			}
			t.Errorf("admitted PodMonitors do not include %v", ref)
		})
	}
}

func TestCaseAdmissionUsesKubernetesDefaultingAndStatus(t *testing.T) {
	if testing.Short() {
		t.Skip("case admission requires envtest")
	}
	base, err := readReplay(filepath.Join(scenarioRoot, "vm-backend"), replayServerVersion)
	if err != nil {
		t.Fatal(err)
	}
	runner := caseEvaluator(t)
	cluster := newReplayTestCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	api, err := cluster.reset(ctx, base, runner.Needs())
	if err != nil {
		t.Fatal(err)
	}
	uids, err := cluster.load(ctx, base, api)
	if err != nil {
		t.Fatal(err)
	}
	patch := func(t *testing.T, ref ObjectRef, body string) (*unstructured.Unstructured, error) {
		t.Helper()
		ops, err := jsonpatch.DecodePatch([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return cluster.admitOperation(ctx, editedObject{ref: ref, item: true, patch: ops}, api[ref.Resource], uids)
	}
	t.Run("unknown backend install field", func(t *testing.T) {
		ref := ObjectRef{Resource: "monitoring.netcracker.com/v1/platformmonitorings", Namespace: "monitoring", Name: "platformmonitoring"}
		for _, field := range []string{"vmAgnet", "vmSingel"} {
			_, err := patch(t, ref, `[{"op":"add","path":"/spec/victoriametrics/`+field+`","value":{"install":true}}]`)
			if err == nil || !strings.Contains(err.Error(), field) {
				t.Errorf("admission of %s = %v, want strict validation naming the unknown field", field, err)
			}
		}
	})
	t.Run("restored namespace name label", func(t *testing.T) {
		ref := ObjectRef{Resource: namespaceResource, Name: "demo-app"}
		obj, err := patch(t, ref, `[{"op":"remove","path":"/metadata/labels/kubernetes.io~1metadata.name"}]`)
		if err != nil {
			t.Fatal(err)
		}
		if got := obj.GetLabels()["kubernetes.io/metadata.name"]; got != ref.Name {
			t.Errorf("admitted namespace name label = %q, want %q", got, ref.Name)
		}
	})
	t.Run("nullable selector", func(t *testing.T) {
		ref := ObjectRef{Resource: "operator.victoriametrics.com/v1beta1/vmagents", Namespace: "monitoring", Name: "k8s"}
		obj, err := patch(t, ref, `[{"op":"add","path":"/spec/serviceScrapeNamespaceSelector","value":null}]`)
		if err != nil {
			t.Fatal(err)
		}
		value, _, _ := unstructured.NestedFieldNoCopy(obj.Object, "spec", "serviceScrapeNamespaceSelector")
		if value != nil {
			t.Errorf("admitted nullable selector = %v, want null or absent", value)
		}
	})
	t.Run("status follows the admitted Service type", func(t *testing.T) {
		ref := ObjectRef{Resource: "v1/services", Namespace: "demo-app", Name: "demo"}
		obj, err := patch(t, ref, `[{"op":"add","path":"/spec/type","value":"LoadBalancer"},
			{"op":"add","path":"/status","value":{"loadBalancer":{"ingress":[{"ip":"192.0.2.1"}]}}}]`)
		if err != nil {
			t.Fatal(err)
		}
		ingresses, _, _ := unstructured.NestedSlice(obj.Object, "status", "loadBalancer", "ingress")
		if len(ingresses) != 1 || ingresses[0].(map[string]any)["ip"] != "192.0.2.1" {
			t.Errorf("admitted Service ingress = %v, want 192.0.2.1", ingresses)
		}
		_, err = patch(t, ref, `[{"op":"add","path":"/spec/type","value":"ClusterIP"},
			{"op":"add","path":"/status","value":{"loadBalancer":{"ingress":[{"ip":"192.0.2.2"}]}}}]`)
		if err == nil || !strings.Contains(err.Error(), "loadBalancer") {
			t.Errorf("ClusterIP Service with load balancer ingress = %v, want a status error", err)
		}
	})
	t.Run("added Namespace with status is removed before the next case", func(t *testing.T) {
		ref := ObjectRef{Resource: namespaceResource, Name: "case-namespace"}
		item := map[string]any{
			"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ref.Name},
			"status": map[string]any{"phase": "Active"},
		}
		operation := editedObject{ref: ref, item: item}
		if _, err := cluster.admitOperation(ctx, operation, api[ref.Resource], uids); err != nil {
			t.Fatal(err)
		}
		if err := cluster.resetReplayNamespaces(ctx, base.objects.Kubernetes[namespaceResource].Cluster.Items); err != nil {
			t.Fatal(err)
		}
		if _, err := cluster.admitOperation(ctx, operation, api[ref.Resource], uids); err != nil {
			t.Errorf("create Namespace after resetting the case baseline: %v", err)
		}
	})
	t.Run("baseline reset releases case finalizers", func(t *testing.T) {
		ref := ObjectRef{Resource: "monitoring.coreos.com/v1/podmonitors", Namespace: "monitoring", Name: "monitoring-operator"}
		obj, err := patch(t, ref, `[{"op":"add","path":"/metadata/finalizers","value":["example.com/hold"]}]`)
		if err != nil {
			t.Fatal(err)
		}
		if got := obj.GetFinalizers(); len(got) != 1 || got[0] != "example.com/hold" {
			t.Errorf("admitted finalizers = %q, want [example.com/hold]", got)
		}
		resetCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if _, err := cluster.reset(resetCtx, base, runner.Needs()); err != nil {
			t.Errorf("reset after an admitted finalizer: %v", err)
		}
	})
	t.Run("case can delete and recreate a Namespace", func(t *testing.T) {
		deleteCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		ref := ObjectRef{Resource: namespaceResource, Name: "case-deleted-namespace"}
		item := map[string]any{
			"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ref.Name},
		}
		add := editedObject{ref: ref, item: item}
		objects, err := cluster.admitCase(deleteCtx, base, []editedObject{add, {ref: ref}, add}, api, uids)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range objects[namespaceResource].Cluster.Items {
			if objectRef(namespaceResource, item) == ref {
				return
			}
		}
		t.Errorf("admitted Namespaces do not include recreated %v", ref)
	})
	t.Run("reset restores a recorded Namespace held in termination", func(t *testing.T) {
		if _, err := cluster.load(ctx, base, api); err != nil {
			t.Fatal(err)
		}
		ref := ObjectRef{Resource: namespaceResource, Name: "demo-app"}
		if _, err := patch(t, ref, `[{"op":"add","path":"/metadata/finalizers","value":["example.com/hold"]}]`); err != nil {
			t.Fatal(err)
		}
		deleteCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if _, err := cluster.admitOperation(deleteCtx, editedObject{ref: ref}, api[ref.Resource], uids); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("delete Namespace with a custom finalizer = %v, want the operation deadline", err)
		}
		restoredAPI, err := cluster.reset(ctx, base, runner.Needs())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cluster.load(ctx, base, restoredAPI); err != nil {
			t.Errorf("reload after a recorded Namespace started terminating = %v, want a usable baseline", err)
		}
	})
}
