package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	kubejson "k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
)

type replayData struct {
	versions     Versions
	index        Needs
	objects      snapshot.Snapshot
	crds         map[string]string
	storage      map[string]string
	scrapeSecret *unstructured.Unstructured
	mongoAuth    []mongoAuthFixture
}

func readReplay(dir, serverVersion string) (replayData, error) {
	data := replayData{
		objects: snapshot.Snapshot{Kubernetes: make(map[string]snapshot.Entry)},
		crds:    make(map[string]string),
	}
	var err error
	data.versions, err = LoadVersions(dir)
	if err != nil {
		return data, err
	}
	if serverVersion != "" && data.versions.Kubernetes != strings.TrimPrefix(serverVersion, "v") {
		return data, fmt.Errorf("%s records Kubernetes %s in versions.yaml, but envtest runs %s. Set KUBEBUILDER_ASSETS for Kubernetes %s",
			dir, data.versions.Kubernetes, serverVersion, data.versions.Kubernetes)
	}
	if data.versions.ObservedAt == nil {
		return data, fmt.Errorf("%s: versions.yaml must set observedAt for replay", dir)
	}
	data.index, err = LoadNeeds(dir)
	if err != nil {
		return data, err
	}
	keys := map[string]bool{namespaceResource: true}
	for key, records := range data.index {
		for _, record := range records {
			if record.Absent != "" {
				continue
			}
			keys[key] = true
			if record.CRD != "built-in" {
				name := crdName(key)
				if !slices.Contains(data.versions.OmitCRDs, name) {
					data.crds[name] = filepath.Join(filepath.Dir(dir), record.CRD)
				}
			}
		}
	}
	data.storage = make(map[string]string)
	for name, file := range data.crds {
		body, err := os.ReadFile(file)
		if err != nil {
			return data, err
		}
		var crd struct {
			Spec struct {
				Versions []struct {
					Name    string
					Storage bool
				}
			}
		}
		if err := json.Unmarshal(body, &crd); err != nil {
			return data, fmt.Errorf("decode storage version for %s: %w", name, err)
		}
		for _, version := range crd.Spec.Versions {
			if version.Storage {
				data.storage[name] = version.Name
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		list, err := readObjectList(dir, key)
		if err != nil {
			return data, fmt.Errorf("read %s: %w", key, err)
		}
		data.objects.Kubernetes[key] = list
	}
	body, err := os.ReadFile(filepath.Join(dir, "scrape-secret.json"))
	if err == nil {
		data.scrapeSecret = new(unstructured.Unstructured)
		err = json.Unmarshal(body, data.scrapeSecret)
	}
	if err != nil && !os.IsNotExist(err) {
		return data, fmt.Errorf("read sanitized scrape Secret fixture: %w", err)
	}
	body, err = os.ReadFile(filepath.Join(dir, "mongodb-monitor-auth.json"))
	if err == nil {
		err = json.Unmarshal(body, &data.mongoAuth)
	}
	if err != nil && !os.IsNotExist(err) {
		return data, fmt.Errorf("read MongoDB Secret key fixture: %w", err)
	}
	return data, nil
}

type mongoAuthFixture struct {
	Namespace string
	Name      string
	Keys      []string
}

type replayCluster struct {
	admin     dynamic.Interface
	installed map[string]installedReplayCRD
}

type installedReplayCRD struct {
	file     string
	revision string
}

func resourceGVR(key string) schema.GroupVersionResource {
	gv, plural := splitResource(key)
	groupVersion, err := schema.ParseGroupVersion(gv)
	if err != nil {
		panic(err)
	}
	return groupVersion.WithResource(plural)
}

func (c *replayCluster) reconcileCRDs(ctx context.Context, want map[string]string) error {
	crds := c.admin.Resource(resourceGVR(crdResource))
	current, err := crds.List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list CRDs for reset: %w", err)
	}
	ready := make(map[string]bool, len(want))
	for _, object := range current.Items {
		name := object.GetName()
		if file := want[name]; file != "" && object.GetDeletionTimestamp() == nil &&
			c.installed[name] == (installedReplayCRD{file, object.GetResourceVersion()}) {
			ready[name] = true
			continue
		}
		if err := crds.Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
			return fmt.Errorf("delete CRD %s: %w", name, err)
		}
		delete(c.installed, name)
		if err := pollReplay(ctx, func(ctx context.Context) (bool, error) {
			_, err := crds.Get(ctx, name, metav1.GetOptions{})
			return apierrors.IsNotFound(err), ignoreNotFound(err)
		}); err != nil {
			return fmt.Errorf("wait for removal of CRD %s: %w", name, err)
		}
	}
	names := slices.Sorted(maps.Keys(want))
	for _, name := range names {
		if !ready[name] {
			path := want[name]
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var obj unstructured.Unstructured
			if err := kubejson.Unmarshal(body, &obj.Object); err != nil {
				return fmt.Errorf("decode CRD %s: %w", path, err)
			}
			if obj.GetName() != name {
				return fmt.Errorf("CRD file %s names %s, want %s", path, obj.GetName(), name)
			}
			cleanReplayObject(&obj)
			obj.SetAPIVersion("apiextensions.k8s.io/v1")
			obj.SetKind("CustomResourceDefinition")
			delete(obj.Object, "status")
			if _, err := crds.Create(ctx, &obj, metav1.CreateOptions{}); err != nil {
				return fmt.Errorf("install CRD %s: %w", name, err)
			}
		}
	}
	for _, name := range names {
		if ready[name] {
			continue
		}
		if err := pollReplay(ctx, func(ctx context.Context) (bool, error) {
			obj, err := crds.Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			raw, _, err := unstructured.NestedFieldNoCopy(obj.Object, "status", "conditions")
			if err != nil {
				return false, err
			}
			conditions, _ := raw.([]any)
			for _, condition := range conditions {
				fields, _ := condition.(map[string]any)
				if fields["type"] == "Established" && fields["status"] == "True" {
					c.installed[name] = installedReplayCRD{want[name], obj.GetResourceVersion()}
					return true, nil
				}
			}
			return false, nil
		}); err != nil {
			return fmt.Errorf("wait for CRD %s to become Established: %w", name, err)
		}
	}
	return nil
}

func pollReplay(ctx context.Context, check wait.ConditionWithContextFunc) error {
	return wait.PollUntilContextCancel(ctx, 50*time.Millisecond, true, check)
}

func ignoreNotFound(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func (c *replayCluster) reset(ctx context.Context, data replayData, needs map[string][]snapshot.Need) (replayAPIs, error) {
	if err := c.reconcileCRDs(ctx, data.crds); err != nil {
		return nil, err
	}
	api, err := discoverReplayAPIs(ctx, replayConfig, data, needs)
	if err != nil {
		return nil, err
	}
	return api, c.resetObjectLists(ctx, data, api)
}

func (c *replayCluster) resetObjectLists(ctx context.Context, data replayData, api replayAPIs) error {
	for _, key := range slices.Sorted(maps.Keys(api)) {
		if key != namespaceResource {
			if err := c.resetObjects(ctx, key); err != nil {
				return err
			}
		}
	}
	return c.resetReplayNamespaces(ctx, data.objects.Kubernetes[namespaceResource].Cluster.Items)
}

func (c *replayCluster) resetObjects(ctx context.Context, key string) error {
	resource := c.admin.Resource(resourceGVR(key))
	list, err := resource.List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list %s for reset: %w", key, err)
	}
	propagation := metav1.DeletePropagationBackground
	deleted := false
	for _, obj := range list.Items {
		if apiServerObject(key, &obj) {
			continue
		}
		namespaced := resource.Namespace(obj.GetNamespace())
		if err := clearReplayFinalizers(ctx, namespaced, &obj); err != nil {
			return fmt.Errorf("clear %s %s/%s finalizers during reset: %w", key, obj.GetNamespace(), obj.GetName(), err)
		}
		err := namespaced.Delete(ctx, obj.GetName(), metav1.DeleteOptions{
			PropagationPolicy: &propagation, GracePeriodSeconds: new(int64),
		})
		if err := ignoreNotFound(err); err != nil {
			return fmt.Errorf("delete %s %s/%s during reset: %w", key, obj.GetNamespace(), obj.GetName(), err)
		}
		deleted = true
	}
	if !deleted {
		return nil
	}
	if err := pollReplay(ctx, func(ctx context.Context) (bool, error) {
		list, err := resource.List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, err
		}
		return !slices.ContainsFunc(list.Items, func(obj unstructured.Unstructured) bool {
			return !apiServerObject(key, &obj)
		}), nil
	}); err != nil {
		return fmt.Errorf("wait for %s to be empty after reset: %w", key, err)
	}
	return nil
}

func (c *replayCluster) resetReplayNamespaces(ctx context.Context, items []any) error {
	want := make(map[string]bool)
	for _, item := range items {
		want[objectRef(namespaceResource, item).Name] = true
	}
	namespaces := c.admin.Resource(resourceGVR(namespaceResource))
	list, err := namespaces.List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("list namespaces for reset: %w", err)
	}
	for _, obj := range list.Items {
		name := obj.GetName()
		if want[name] && obj.GetDeletionTimestamp() == nil {
			continue
		}
		if err := clearReplayFinalizers(ctx, namespaces, &obj); err != nil {
			return fmt.Errorf("clear namespace %s finalizers during reset: %w", name, err)
		}
		if err := ignoreNotFound(namespaces.Delete(ctx, name, metav1.DeleteOptions{})); err != nil {
			return fmt.Errorf("delete namespace %s during reset: %w", name, err)
		}
		if err := finalizeReplayNamespace(ctx, namespaces, name, true); err != nil {
			return err
		}
	}
	return nil
}

func finalizeReplayNamespace(ctx context.Context, namespaces dynamic.ResourceInterface, name string, reset bool) error {
	current, err := namespaces.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read terminating namespace %s: %w", name, err)
	}
	// Envtest has no namespace controller to clear the Kubernetes finalizer.
	finalizers, _, err := unstructured.NestedStringSlice(current.Object, "spec", "finalizers")
	if err != nil {
		return fmt.Errorf("read namespace %s finalizers: %w", name, err)
	}
	remaining := slices.DeleteFunc(finalizers, func(name string) bool { return reset || name == "kubernetes" })
	if err := unstructured.SetNestedStringSlice(current.Object, remaining, "spec", "finalizers"); err != nil {
		return err
	}
	if _, err := namespaces.Update(ctx, current, metav1.UpdateOptions{}, "finalize"); ignoreNotFound(err) != nil {
		return fmt.Errorf("finalize namespace %s: %w", name, err)
	}
	if err := waitReplayDeletion(ctx, namespaces, name); err != nil {
		return fmt.Errorf("wait for removal of namespace %s: %w", name, err)
	}
	return nil
}

func waitReplayDeletion(ctx context.Context, resource dynamic.ResourceInterface, name string) error {
	return pollReplay(ctx, func(ctx context.Context) (bool, error) {
		_, err := resource.Get(ctx, name, metav1.GetOptions{})
		return apierrors.IsNotFound(err), ignoreNotFound(err)
	})
}

func clearReplayFinalizers(ctx context.Context, resource dynamic.ResourceInterface, obj *unstructured.Unstructured) error {
	if len(obj.GetFinalizers()) == 0 {
		return nil
	}
	obj.SetFinalizers(nil)
	_, err := resource.Update(ctx, obj, metav1.UpdateOptions{})
	return ignoreNotFound(err)
}

type replayObject struct {
	key string
	obj *unstructured.Unstructured
}

func (c *replayCluster) load(ctx context.Context, data replayData, api replayAPIs) (map[types.UID]types.UID, error) {
	keys := []string{namespaceResource}
	for _, key := range slices.Sorted(maps.Keys(data.objects.Kubernetes)) {
		if key != namespaceResource {
			keys = append(keys, key)
		}
	}
	// The API server stores an object only once even when the recorder lists several served versions.
	// Prefer the recorded storage version so other versions are produced by API conversion.
	slices.SortStableFunc(keys[1:], func(a, b string) int {
		if replayStorageVersion(data, a) == replayStorageVersion(data, b) {
			return 0
		}
		if replayStorageVersion(data, a) {
			return -1
		}
		return 1
	})
	crs := make(map[[3]string]replayObject)
	var pending []replayObject
	recorded := make(map[types.UID]bool)
	for _, key := range keys {
		for _, item := range data.objects.Kubernetes[key].Cluster.Items {
			obj, err := replayItem(item)
			if err != nil {
				return nil, fmt.Errorf("decode recorded %s: %w", key, err)
			}
			if apiServerObject(key, obj) {
				continue
			}
			if crd := crdName(key); crd != "" {
				identity := [3]string{crd, obj.GetNamespace(), obj.GetName()}
				if prior, exists := crs[identity]; exists && prior.key != key {
					if uid := obj.GetUID(); uid != "" && prior.obj.GetUID() != "" && uid != prior.obj.GetUID() {
						return nil, fmt.Errorf("recorded versions of %s %s/%s have different UIDs", crd, identity[1], identity[2])
					}
					continue
				}
				crs[identity] = replayObject{key: key, obj: obj}
			}
			if uid := obj.GetUID(); uid != "" {
				if recorded[uid] {
					return nil, fmt.Errorf("recorded %s %s has duplicate UID %s", key, obj.GetName(), uid)
				}
				recorded[uid] = true
			}
			pending = append(pending, replayObject{key: key, obj: obj})
		}
	}
	uids := make(map[types.UID]types.UID)
	for len(pending) > 0 {
		var deferred []replayObject
		for _, object := range pending {
			if slices.ContainsFunc(object.obj.GetOwnerReferences(), func(ref metav1.OwnerReference) bool {
				return recorded[ref.UID] && uids[ref.UID] == ""
			}) {
				deferred = append(deferred, object)
				continue
			}
			uid, err := c.createObject(ctx, object, api[object.key], uids)
			if err != nil {
				return nil, err
			}
			if old := object.obj.GetUID(); old != "" {
				uids[old] = uid
			}
		}
		if len(deferred) == len(pending) {
			return nil, fmt.Errorf("owner reference cycle prevents loading %s %s", pending[0].key, pending[0].obj.GetName())
		}
		pending = deferred
	}
	if data.scrapeSecret != nil {
		secrets := c.admin.Resource(resourceGVR("v1/secrets")).Namespace(data.scrapeSecret.GetNamespace())
		if _, err := secrets.Create(ctx, data.scrapeSecret.DeepCopy(), metav1.CreateOptions{}); err != nil {
			return nil, fmt.Errorf("seed sanitized scrape Secret fixture: %w", err)
		}
	}
	for _, fixture := range data.mongoAuth {
		fields := make(map[string]any, len(fixture.Keys))
		for _, key := range fixture.Keys {
			fields[key] = ""
		}
		secret := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "Secret",
			"metadata": map[string]any{"name": fixture.Name, "namespace": fixture.Namespace},
			"data":     fields,
		}}
		secrets := c.admin.Resource(resourceGVR("v1/secrets")).Namespace(fixture.Namespace)
		if _, err := secrets.Create(ctx, secret, metav1.CreateOptions{}); err != nil {
			return nil, fmt.Errorf("seed MongoDB Secret key fixture: %w", err)
		}
	}
	return uids, nil
}

func replayStorageVersion(data replayData, key string) bool {
	gv, _ := splitResource(key)
	_, version, grouped := strings.Cut(gv, "/")
	return grouped && data.storage[crdName(key)] == version
}

func replayItem(item any) (*unstructured.Unstructured, error) {
	body, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	var obj unstructured.Unstructured
	if err := kubejson.Unmarshal(body, &obj.Object); err != nil {
		return nil, err
	}
	return &obj, nil
}

func (c *replayCluster) createObject(ctx context.Context, item replayObject, api replayAPI, uids map[types.UID]types.UID) (types.UID, error) {
	key, obj := item.key, item.obj.DeepCopy()
	restoreUnobservedGeneration(key, obj)
	cleanReplayObject(obj)
	remapOwners(obj, uids)
	gvr := resourceGVR(key)
	obj.SetAPIVersion(gvr.GroupVersion().String())
	obj.SetKind(api.kind)
	if key == "v1/services" {
		ip, _, _ := unstructured.NestedString(obj.Object, "spec", "clusterIP")
		if ip != "None" {
			unstructured.RemoveNestedField(obj.Object, "spec", "clusterIP")
			unstructured.RemoveNestedField(obj.Object, "spec", "clusterIPs")
		}
	}
	if key == "v1/secrets" {
		obj.Object = map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": obj.Object["metadata"]}
	}

	status, hasStatus := obj.Object["status"]
	if api.status {
		delete(obj.Object, "status")
	}
	resource := c.admin.Resource(gvr).Namespace(obj.GetNamespace())
	ref := fmt.Sprintf("%s %s/%s", key, obj.GetNamespace(), obj.GetName())
	var created *unstructured.Unstructured
	var err error
	existingNamespace := false
	if key == namespaceResource {
		created, err = resource.Get(ctx, obj.GetName(), metav1.GetOptions{})
		existingNamespace = err == nil
	}
	if key != namespaceResource || apierrors.IsNotFound(err) {
		created, err = resource.Create(ctx, obj, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) && key == namespaceResource {
			created, err = resource.Get(ctx, obj.GetName(), metav1.GetOptions{})
			existingNamespace = err == nil
		}
	}
	if existingNamespace && (!maps.Equal(created.GetLabels(), obj.GetLabels()) ||
		!maps.Equal(created.GetAnnotations(), obj.GetAnnotations()) ||
		!slices.Equal(created.GetFinalizers(), obj.GetFinalizers())) {
		created.SetLabels(obj.GetLabels())
		created.SetAnnotations(obj.GetAnnotations())
		created.SetFinalizers(obj.GetFinalizers())
		created, err = resource.Update(ctx, created, metav1.UpdateOptions{})
	}
	if err != nil {
		return "", fmt.Errorf("create or relabel %s: %w", ref, err)
	}
	if hasStatus && api.status && (!existingNamespace || !reflect.DeepEqual(created.Object["status"], status)) {
		created.Object["status"] = status
		if _, err := resource.UpdateStatus(ctx, created, metav1.UpdateOptions{}); err != nil {
			return "", fmt.Errorf("restore status of %s: %w", ref, err)
		}
	}
	return created.GetUID(), nil
}

// A newly created controller starts at generation one. Zero preserves the
// observation lag of a recording whose controller had yet to see its generation.
func restoreUnobservedGeneration(resource string, obj *unstructured.Unstructured) {
	if !controllerGeneration(resource) {
		return
	}
	observed, found, _ := unstructured.NestedInt64(obj.Object, "status", "observedGeneration")
	if found && observed < obj.GetGeneration() {
		_ = unstructured.SetNestedField(obj.Object, int64(0), "status", "observedGeneration")
	}
}

func apiServerObject(key string, obj *unstructured.Unstructured) bool {
	if key == "v1/configmaps" {
		return obj.GetNamespace() == "kube-system" &&
			(obj.GetName() == "extension-apiserver-authentication" ||
				obj.GetName() == "kube-apiserver-legacy-service-account-token-tracking")
	}
	if obj.GetNamespace() != "default" {
		return false
	}
	switch key {
	case "v1/services":
		return obj.GetName() == "kubernetes"
	case "discovery.k8s.io/v1/endpointslices":
		return obj.GetName() == "kubernetes" || obj.GetLabels()["kubernetes.io/service-name"] == "kubernetes"
	default:
		return false
	}
}

func remapOwners(obj *unstructured.Unstructured, uids map[types.UID]types.UID) {
	refs, _, _ := unstructured.NestedSlice(obj.Object, "metadata", "ownerReferences")
	for _, ref := range refs {
		fields, ok := ref.(map[string]any)
		if !ok {
			continue
		}
		old, _ := fields["uid"].(string)
		if uid, ok := uids[types.UID(old)]; ok {
			fields["uid"] = string(uid)
		}
	}
	if len(refs) != 0 {
		_ = unstructured.SetNestedSlice(obj.Object, refs, "metadata", "ownerReferences")
	}
}

var replayServerFields = []string{
	"uid", "resourceVersion", "creationTimestamp", "generation", "managedFields", "selfLink",
	"deletionTimestamp", "deletionGracePeriodSeconds", "finalizers",
}

func cleanReplayObject(obj *unstructured.Unstructured) {
	for _, field := range replayServerFields {
		unstructured.RemoveNestedField(obj.Object, "metadata", field)
	}
}
