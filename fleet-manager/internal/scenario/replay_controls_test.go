package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

func TestReplayDiscoveryWaitsForRecordedCRD(t *testing.T) {
	const groupVersion = "monitoring.example.net/v1"
	const resource = groupVersion + "/monitors"
	var queries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list := metav1.APIResourceList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "APIResourceList"}}
		switch r.URL.Path {
		case "/api/v1":
			list.GroupVersion = "v1"
			list.APIResources = []metav1.APIResource{{Name: "namespaces", Kind: "Namespace"}}
		case "/apis/" + groupVersion:
			list.GroupVersion = groupVersion
			if queries.Add(1) > 1 {
				list.APIResources = []metav1.APIResource{
					{Name: "monitors", Kind: "Monitor"},
					{Name: "monitors/status", Kind: "Monitor"},
				}
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(list); err != nil {
			t.Errorf("write discovery response: %v", err)
		}
	}))
	defer server.Close()

	data := replayData{
		objects: snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{resource: {}}},
		crds:    map[string]string{"monitors.monitoring.example.net": "unused.yaml"},
	}
	needs := map[string][]snapshot.Need{"test": {{Resource: resource}}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	api, err := discoverReplayAPIs(ctx, &rest.Config{Host: server.URL}, data, needs)
	if err != nil {
		t.Fatal(err)
	}
	want := replayAPI{kind: "Monitor", status: true}
	if got := api[resource]; got != want {
		t.Errorf("discovered API = %+v after %d requests, want %+v", got, queries.Load(), want)
	}
	if got := queries.Load(); got != 2 {
		t.Errorf("discovery requests = %d, want 2", got)
	}
}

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

func TestReplayPreservesControllerObservationLag(t *testing.T) {
	for _, tt := range []struct {
		name     string
		observed int64
		want     int64
	}{
		{name: "change still pending", observed: 4, want: 0},
		{name: "change already observed", observed: 5, want: 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			obj := &unstructured.Unstructured{Object: map[string]any{
				"metadata": map[string]any{"generation": int64(5)},
				"status":   map[string]any{"observedGeneration": tt.observed},
			}}
			restoreUnobservedGeneration("apps/v1/deployments", obj)
			got, _, err := unstructured.NestedInt64(obj.Object, "status", "observedGeneration")
			if err != nil || got != tt.want {
				t.Errorf("replayed observed generation = %d, error = %v, want %d", got, err, tt.want)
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

func TestReadReplayRejectsMissingObservationTime(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "versions.yaml"), []byte(testManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readReplay(dir, "")
	const want = "versions.yaml must set observedAt for replay"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("readReplay(%s) = %v, want an error containing %q", dir, err, want)
	}
}

func TestAPIServerObjectsCanBeIdentifiedAfterProjection(t *testing.T) {
	for _, tt := range []struct {
		name, key, namespace, object string
		want                         bool
	}{
		{"API EndpointSlice", "discovery.k8s.io/v1/endpointslices", "default", "kubernetes", true},
		{"authentication ConfigMap", "v1/configmaps", "kube-system", "extension-apiserver-authentication", true},
		{"legacy token tracking", "v1/configmaps", "kube-system", "kube-apiserver-legacy-service-account-token-tracking", true},
		{"tracking name outside kube-system", "v1/configmaps", "default", "kube-apiserver-legacy-service-account-token-tracking", false},
		{"same ConfigMap name in another namespace", "v1/configmaps", "default", "extension-apiserver-authentication", false},
		{"other ConfigMap in kube-system", "v1/configmaps", "kube-system", "collector-config", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			obj := &unstructured.Unstructured{}
			obj.SetName(tt.object)
			obj.SetNamespace(tt.namespace)
			if got := apiServerObject(tt.key, obj); got != tt.want {
				t.Errorf("apiServerObject(%s, %s/%s) = %t, want %t", tt.key, tt.namespace, tt.object, got, tt.want)
			}
		})
	}
}

func TestReplayResetPreservesTrackingConfigMap(t *testing.T) {
	cluster := newReplayTestCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	const key = "v1/configmaps"
	const name = "kube-apiserver-legacy-service-account-token-tracking"
	configMaps := cluster.admin.Resource(resourceGVR(key)).Namespace("kube-system")
	before, err := configMaps.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get kube-system/%s before reset: %v", name, err)
	}
	if err := cluster.resetObjects(ctx, key); err != nil {
		t.Fatal(err)
	}
	after, err := configMaps.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get kube-system/%s after reset: %v", name, err)
	}
	if after.GetUID() != before.GetUID() {
		t.Errorf("kube-system/%s UID after reset = %s, want original UID %s", name, after.GetUID(), before.GetUID())
	}
}

func TestReplayResetRemovesExtraNamespace(t *testing.T) {
	cluster := newReplayTestCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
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
			api, err := discoverReplayAPIs(ctx, replayConfig, data, map[string][]snapshot.Need{"test": {{Resource: key}}})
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
	// Cluster-backed tests use the same API server in sequence.
	return replayCluster{admin: admin, installed: replayInstalledCRDs}
}

func TestReplayFidelityProjectsDeniedPodFromAdminList(t *testing.T) {
	cluster := newReplayTestCluster(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	const key = "v1/pods"
	const name = "replay-projected-pod"
	if err := cluster.resetObjects(ctx, key); err != nil {
		t.Fatalf("reset pods before fidelity check: %v", err)
	}
	pod := map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": name, "namespace": "default"},
		"spec":     map[string]any{"containers": []any{map[string]any{"name": "app", "image": "example/app:v1"}}},
	}
	pods := cluster.admin.Resource(resourceGVR(key)).Namespace("default")
	created, err := pods.Create(ctx, &unstructured.Unstructured{Object: pod}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := pods.Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
			t.Errorf("delete replay pod %s: %v", name, err)
		}
	})
	if policy, _, _ := unstructured.NestedString(created.Object, "spec", "restartPolicy"); policy != "Always" {
		t.Fatalf("created pod restartPolicy = %q, want default Always", policy)
	}
	needs := map[string][]snapshot.Need{"test": {{Resource: key, Projection: &snapshot.Projection{
		Fields: []string{"spec.containers.name", "spec.containers.image"},
	}}}}
	data := replayData{
		versions: Versions{Identity: Identity{Deny: []string{key}}},
		objects: snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
			key: {Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{pod}}},
		}},
	}
	snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		key: {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Forbidden}},
	}}
	cluster.verify(t, ctx, snap, data, replayAPIs{key: {}}, needs, nil)
}
