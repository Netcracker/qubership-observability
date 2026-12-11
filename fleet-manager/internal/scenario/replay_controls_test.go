package scenario

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

func TestReplayFidelityNormalization(t *testing.T) {
	const (
		headless          = `{"spec":{"clusterIP":"None","clusterIPs":["None"]}}`
		controlPlaneTaint = `{"key":"node-role.kubernetes.io/control-plane","effect":"NoSchedule"}`
		notReadyTaint     = `{"key":"node.kubernetes.io/not-ready","effect":"NoSchedule"}`
	)
	tests := []struct {
		name      string
		resource  string
		wantJSON  string
		gotJSON   string
		wantPaths []string
	}{
		{"headless Service becomes ordinary", "v1/services", headless,
			`{"spec":{"clusterIP":"10.0.0.8","clusterIPs":["10.0.0.8"]}}`, []string{".spec.clusterIP", ".spec.clusterIPs[0]"}},
		{"headless Service loses clusterIPs", "v1/services", headless,
			`{"spec":{"clusterIP":"None"}}`, []string{".spec.clusterIPs"}},
		{"allocated Service IPs change", "v1/services",
			`{"spec":{"clusterIP":"10.0.0.4","clusterIPs":["10.0.0.4","2001:db8::4"]}}`,
			`{"spec":{"clusterIP":"10.0.0.8","clusterIPs":["10.0.0.8","2001:db8::8"]}}`, nil},
		{"allocatable Service becomes headless", "v1/services",
			`{"spec":{"clusterIP":"10.0.0.8","clusterIPs":["10.0.0.8"]}}`, headless, []string{".spec.clusterIP", ".spec.clusterIPs"}},
		{"admission adds the not-ready taint", "v1/nodes",
			`{"spec":{"taints":[` + controlPlaneTaint + `]}}`,
			`{"spec":{"taints":[` + controlPlaneTaint + `,` + notReadyTaint + `]}}`, nil},
		{"recorded control-plane taint disappears", "v1/nodes",
			`{"spec":{"taints":[` + controlPlaneTaint + `]}}`, `{"spec":{"taints":[` + notReadyTaint + `]}}`, []string{".spec.taints"}},
		{"recorded not-ready taint disappears", "v1/nodes",
			`{"spec":{"taints":[` + notReadyTaint + `]}}`, `{"spec":{}}`, []string{".spec.taints"}},
		{"unexpected taint is added", "v1/nodes", `{"spec":{}}`,
			`{"spec":{"taints":[{"key":"node.kubernetes.io/not-ready","effect":"NoExecute"}]}}`, []string{".spec.taints"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var want, got map[string]any
			if err := jsondiff.Decode([]byte(tt.wantJSON), &want); err != nil {
				t.Fatal(err)
			}
			if err := jsondiff.Decode([]byte(tt.gotJSON), &got); err != nil {
				t.Fatal(err)
			}
			normalizeReplayPair(tt.resource, want, got)
			diffs := jsondiff.Compare(want, got)
			var paths []string
			for _, difference := range diffs {
				paths = append(paths, difference.Path)
			}
			if !slices.Equal(paths, tt.wantPaths) {
				t.Errorf("fidelity for %s with recorded %s and listed %s = %v, want differences at %v",
					tt.resource, tt.wantJSON, tt.gotJSON, diffs, tt.wantPaths)
			}
		})
	}
}

func TestReadReplayRejectsMismatchedServerVersion(t *testing.T) {
	const serverVersion = "v1.34.0"
	dir := filepath.Join(scenarioRoot, "denied")
	data, err := readReplay(dir, serverVersion)
	want := fmt.Sprintf("records Kubernetes %s in versions.yaml, but envtest runs %s", data.versions.Kubernetes, serverVersion)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("readReplay(%s, %s) error = %v, want an error containing %q", dir, serverVersion, err, want)
	}
}

func TestReplayResetRemovesExtraNamespace(t *testing.T) {
	cluster := newReplayTestCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	recorded, err := readObjectList(filepath.Join(scenarioRoot, "denied"), namespaceResource)
	if err != nil {
		t.Fatal(err)
	}
	const name = "replay-extra-namespace"
	namespaces := cluster.admin.Resource(resourceGVR(namespaceResource))
	_, err = namespaces.Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Namespace",
		"metadata":   map[string]any{"name": name},
		"spec":       map[string]any{"finalizers": []any{"kubernetes"}},
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create extra namespace %s: %v", name, err)
	}
	data := replayData{objects: snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{namespaceResource: recorded}}}
	if _, err := cluster.reset(ctx, data, nil); err != nil {
		t.Fatalf("reset with extra namespace %s: %v", name, err)
	}
	got, err := namespaces.Get(ctx, name, metav1.GetOptions{})
	if !apierrors.IsNotFound(err) {
		t.Errorf("GET namespace %s after reset = %v, error %v, want HTTP 404", name, got, err)
	}
}

func TestReplayLoadsSecretMetadata(t *testing.T) {
	cluster := newReplayTestCluster(t)
	const key = "v1/secrets"
	const namespace = "default"
	for _, tt := range []struct {
		name string
		data map[string]any
	}{
		{"replay-recorded-secret", nil},
		{"replay-secret-with-data", map[string]any{"canary": "Y2FuYXJ5"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			labels := map[string]string{"app": "replay"}
			annotations := map[string]string{"scenario": "secret-metadata"}
			recorded := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "meta.k8s.io/v1",
				"kind":       "PartialObjectMetadata",
			}}
			recorded.SetName(tt.name)
			recorded.SetNamespace(namespace)
			recorded.SetLabels(labels)
			recorded.SetAnnotations(annotations)
			if tt.data != nil {
				recorded.Object["data"] = tt.data
			}
			data := replayData{objects: snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
				key: {Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{recorded.Object}}},
			}}}
			api, err := discoverReplayAPIs(ctx, data, map[string][]snapshot.Need{"test": {{Resource: key}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cluster.load(ctx, data, api); err != nil {
				t.Fatalf("load recorded Secret %s/%s: %v", namespace, tt.name, err)
			}
			secrets := cluster.admin.Resource(resourceGVR(key)).Namespace(namespace)
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := secrets.Delete(ctx, tt.name, metav1.DeleteOptions{}); err != nil {
					t.Errorf("delete Secret %s/%s: %v", namespace, tt.name, err)
				}
			})
			got, err := secrets.Get(ctx, tt.name, metav1.GetOptions{})
			if err != nil {
				t.Fatalf("GET loaded Secret %s/%s: %v", namespace, tt.name, err)
			}
			if got.GetAPIVersion() != "v1" || got.GetKind() != "Secret" {
				t.Errorf("loaded Secret GVK = %v, want v1 Secret", got.GroupVersionKind())
			}
			if got.GetName() != tt.name || got.GetNamespace() != namespace {
				t.Errorf("loaded Secret identity = %s/%s, want %s/%s", got.GetNamespace(), got.GetName(), namespace, tt.name)
			}
			if !maps.Equal(got.GetLabels(), labels) || !maps.Equal(got.GetAnnotations(), annotations) {
				t.Errorf("loaded Secret labels %v and annotations %v, want labels %v and annotations %v",
					got.GetLabels(), got.GetAnnotations(), labels, annotations)
			}
			fields, _, err := unstructured.NestedStringMap(got.Object, "data")
			if err != nil || len(fields) != 0 {
				t.Errorf("loaded Secret data = %v, error %v, want empty data", fields, err)
			}
		})
	}
}

func newReplayTestCluster(t *testing.T) replayCluster {
	t.Helper()
	if testing.Short() {
		t.Skip("scenario replay requires envtest and is skipped in short mode")
	}
	admin, err := dynamic.NewForConfig(replayConfig)
	if err != nil {
		t.Fatal(err)
	}
	return replayCluster{admin: admin, installed: make(map[string]string)}
}
