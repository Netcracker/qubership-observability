package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
)

type replayAPI struct {
	kind   string
	status bool
}

type replayAPIs map[string]replayAPI

func discoverReplayAPIs(ctx context.Context, data replayData, needs map[string][]snapshot.Need) (replayAPIs, error) {
	disco, err := discovery.NewDiscoveryClientForConfig(replayConfig)
	if err != nil {
		return nil, err
	}
	keys := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
	keys[namespaceResource] = snapshot.PlannedRead{}
	api := make(replayAPIs)
	groups := make(map[string]*metav1.APIResourceList)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		gv, plural := splitResource(key)
		list, queried := groups[gv]
		if !queried {
			path := "/apis/" + gv
			if gv == "v1" {
				path = "/api/v1"
			}
			list = new(metav1.APIResourceList)
			err := disco.RESTClient().Get().AbsPath(path).Do(ctx).Into(list)
			if err != nil && !apierrors.IsNotFound(err) {
				return nil, fmt.Errorf("discover %s: %w", gv, err)
			}
			groups[gv] = list
		}
		var served replayAPI
		for _, resource := range list.APIResources {
			switch resource.Name {
			case plural:
				served.kind = resource.Kind
			case plural + "/status":
				served.status = true
			}
		}
		_, recorded := data.objects.Kubernetes[key]
		if served.kind == "" && recorded {
			return nil, fmt.Errorf("discovery does not serve %s, which is marked present in the scenario", key)
		}
		if served.kind != "" {
			api[key] = served
		}
	}
	return api, nil
}

func (c *replayCluster) collectorConfig(t *testing.T, ctx context.Context, scenario string, needs map[string][]snapshot.Need, deny []string) *rest.Config {
	t.Helper()
	if len(deny) == 0 {
		return replayConfig
	}
	const rbacVersion = "rbac.authorization.k8s.io/v1"
	const rbacGroup = "rbac.authorization.k8s.io"
	const prefix = "fleet-manager-scenario-"
	keys := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
	rules := []any{}
	var allowedPath string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if slices.Contains(deny, key) {
			continue
		}
		gvr := resourceGVR(key)
		if allowedPath == "" {
			allowedPath = "/apis/" + key
			if gvr.Group == "" {
				allowedPath = "/api/" + key
			}
		}
		rules = append(rules, map[string]any{
			"apiGroups": []any{gvr.Group}, "resources": []any{gvr.Resource}, "verbs": []any{"get", "list"},
		})
	}
	roles := c.admin.Resource(resourceGVR(rbacVersion + "/clusterroles"))
	role, err := roles.Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": rbacVersion, "kind": "ClusterRole",
		"metadata": map[string]any{"generateName": prefix}, "rules": rules,
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("create collector ClusterRole: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := roles.Delete(ctx, role.GetName(), metav1.DeleteOptions{}); err != nil {
			t.Errorf("delete collector ClusterRole %s: %v", role.GetName(), err)
		}
	})
	// Kubernetes includes the user name in the denial messages saved in result.json.
	user := prefix + scenario
	binding := role.GetName()
	bindings := c.admin.Resource(resourceGVR(rbacVersion + "/clusterrolebindings"))
	_, err = bindings.Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": rbacVersion, "kind": "ClusterRoleBinding",
		"metadata": map[string]any{"name": binding},
		"roleRef":  map[string]any{"apiGroup": rbacGroup, "kind": "ClusterRole", "name": role.GetName()},
		"subjects": []any{map[string]any{"apiGroup": rbacGroup, "kind": "User", "name": user}},
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatalf("bind collector ClusterRole to %s: %v", user, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := bindings.Delete(ctx, binding, metav1.DeleteOptions{}); err != nil {
			t.Errorf("delete collector ClusterRoleBinding %s: %v", binding, err)
		}
	})
	config := rest.CopyConfig(replayConfig)
	config.Impersonate = rest.ImpersonationConfig{UserName: user}
	if allowedPath == "" {
		return config
	}
	client, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	// The RBAC authorizer uses informers, so a successful binding write precedes enforcement.
	if err := pollReplay(ctx, func(ctx context.Context) (bool, error) {
		err := client.RESTClient().Get().AbsPath(allowedPath).Param("limit", "1").Do(ctx).Error()
		if apierrors.IsForbidden(err) {
			return false, nil
		}
		return true, ignoreNotFound(err)
	}); err != nil {
		t.Fatalf("wait for collector RBAC binding %s: %v", user, err)
	}
	return config
}

func (c *replayCluster) verify(t *testing.T, ctx context.Context, snap snapshot.Snapshot, data replayData, api replayAPIs,
	needs map[string][]snapshot.Need, uids map[types.UID]types.UID,
) {
	t.Helper()
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
	anchors := snapshot.Snapshot{Kubernetes: maps.Clone(data.objects.Kubernetes)}
	for _, key := range data.versions.Identity.Deny {
		delete(anchors.Kubernetes, key)
	}
	for _, key := range slices.Sorted(maps.Keys(snap.Kubernetes)) {
		if _, planned := plan[key]; !planned {
			t.Errorf("collect.Run returned undeclared resource %s", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(plan)) {
		entry := snap.Kubernetes[key]
		recorded := data.objects.Kubernetes[key].Cluster.Items
		denied := slices.Contains(data.versions.Identity.Deny, key)
		_, served := api[key]
		absent := slices.ContainsFunc(data.index[key], func(record NeedRecord) bool {
			return record.Absent == AbsentOmitted || record.Absent == AbsentNotServed
		})
		waived := slices.ContainsFunc(data.index[key], func(record NeedRecord) bool {
			return record.Absent == AbsentUncovered
		})
		want := snapshot.OK
		switch {
		case absent || (!served && waived):
			want = snapshot.Unsupported
		case denied:
			want = snapshot.Forbidden
		}
		planned := plan[key]
		if len(planned.Anchors) == 0 {
			if entry.Scope != snapshot.Cluster {
				t.Errorf("collect.Run(%s) scope = %q, want %q", key, entry.Scope, snapshot.Cluster)
				continue
			}
			verifyReplayRead(t, key, "", entry.Cluster, want, recorded, uids)
			continue
		}
		namespaces := planned.Namespaces(anchors)
		got := slices.Sorted(maps.Keys(entry.Namespaces))
		if entry.Scope != snapshot.Namespaces || !slices.Equal(got, namespaces) {
			t.Errorf("collect.Run(%s) scope %q and namespaces %v, want %q and %v",
				key, entry.Scope, got, snapshot.Namespaces, namespaces)
		}
		for _, ns := range namespaces {
			var scoped []any
			for _, item := range recorded {
				if objectRef(key, item).Namespace == ns {
					scoped = append(scoped, item)
				}
			}
			verifyReplayRead(t, key, ns, entry.Namespaces[ns], want, scoped, uids)
		}
	}
	for id, reads := range needs {
		view := snapshot.View(reads, snap)
		for _, need := range reads {
			recordScope := scopeName(need.Scope)
			for _, record := range data.index[need.Resource] {
				if record.Scope == recordScope && record.Absent == AbsentUncovered {
					outcome := view[need.Resource].(map[string]any)["outcome"]
					if outcome == string(snapshot.OK) {
						t.Errorf("%s sees uncovered %s (%s) as ok. Make the read unavailable in versions.yaml",
							id, need.Resource, recordScope)
					}
				}
			}
		}
	}
	// An admin list checks denied data and objects outside anchored reads.
	for _, key := range slices.Sorted(maps.Keys(data.objects.Kubernetes)) {
		planned, collected := plan[key]
		if collected && len(planned.Anchors) == 0 && !slices.Contains(data.versions.Identity.Deny, key) {
			continue
		}
		items, err := c.admin.Resource(resourceGVR(key)).List(ctx, metav1.ListOptions{})
		if err != nil {
			t.Errorf("list %s as admin for fidelity: %v", key, err)
			continue
		}
		got := make([]any, 0, len(items.Items))
		for _, item := range items.Items {
			got = append(got, item.Object)
		}
		compareReplayItems(t, key, "", data.objects.Kubernetes[key].Cluster.Items, got, uids)
	}
}

func verifyReplayRead(t *testing.T, key, ns string, read snapshot.Read, want snapshot.Outcome, recorded []any, uids map[types.UID]types.UID) {
	t.Helper()
	if read.Outcome != want {
		t.Errorf("collect.Run(%s, namespace %q) outcome = %q (%s), want %q from discovery, needs.json and identity.deny",
			key, ns, read.Outcome, read.Error, want)
		return
	}
	if want == snapshot.OK {
		if read.Items == nil {
			t.Errorf("collect.Run(%s, namespace %q) = nil items, want an array", key, ns)
		}
		compareReplayItems(t, key, ns, recorded, read.Items, uids)
	} else if len(read.Items) != 0 {
		t.Errorf("collect.Run(%s, namespace %q) returned %d items for %q, want none", key, ns, len(read.Items), want)
	}
}

func compareReplayItems(t *testing.T, key, namespace string, recorded, got []any, uids map[types.UID]types.UID) {
	t.Helper()
	index := func(items []any, remap map[types.UID]types.UID) (map[string]map[string]any, int) {
		objects := make(map[string]map[string]any)
		apiObjects := 0
		for _, item := range items {
			body, err := json.Marshal(item)
			if err != nil {
				t.Fatalf("encode %s for fidelity: %v", key, err)
			}
			var obj unstructured.Unstructured
			if err := jsondiff.Decode(body, &obj.Object); err != nil {
				t.Fatalf("decode %s for fidelity: %v", key, err)
			}
			if apiServerObject(key, &obj) {
				apiObjects++
				continue
			}
			name := obj.GetName()
			if obj.GetNamespace() != "" {
				name = obj.GetNamespace() + "/" + name
			}
			if objects[name] != nil {
				t.Errorf("%s lists %s twice, want one object", key, name)
			}
			objects[name] = comparableReplayObject(key, &obj, remap)
		}
		return objects, apiObjects
	}
	wantObjects, recordedAPI := index(recorded, uids)
	gotObjects, listedAPI := index(got, nil)
	if listedAPI > 1 || (recordedAPI > 0 && listedAPI != 1) {
		t.Errorf("%s lists %d default/kubernetes objects with %d recorded, want one", key, listedAPI, recordedAPI)
	}
	for _, name := range slices.Sorted(maps.Keys(wantObjects)) {
		want := wantObjects[name]
		actual, present := gotObjects[name]
		if !present {
			t.Errorf("fidelity %s (namespace %q) missing %s", key, namespace, name)
			continue
		}
		normalizeReplayPair(key, want, actual)
		for _, difference := range jsondiff.Compare(want, actual) {
			t.Errorf("fidelity %s %s: %s", key, name, difference)
		}
		delete(gotObjects, name)
	}
	for _, name := range slices.Sorted(maps.Keys(gotObjects)) {
		t.Errorf("fidelity %s (namespace %q) has unexpected %s", key, namespace, name)
	}
}

func comparableReplayObject(key string, obj *unstructured.Unstructured, uids map[types.UID]types.UID) map[string]any {
	cleanReplayObject(obj)
	remapOwners(obj, uids)
	delete(obj.Object, "apiVersion")
	delete(obj.Object, "kind")
	if key == "v1/secrets" {
		delete(obj.Object, "type")
	}
	return obj.Object
}

func normalizeReplayPair(key string, want, got map[string]any) {
	switch key {
	case "v1/services":
		ip, _, _ := unstructured.NestedString(want, "spec", "clusterIP")
		if ip != "None" {
			removeAllocatedServiceIPs(want)
			removeAllocatedServiceIPs(got)
		}
	case "v1/nodes":
		removeAddedNotReadyTaint(want, got)
	}
}

func removeAllocatedServiceIPs(object map[string]any) {
	ip, _, _ := unstructured.NestedString(object, "spec", "clusterIP")
	if isIPAddress(ip) {
		unstructured.RemoveNestedField(object, "spec", "clusterIP")
	}
	ips, _, _ := unstructured.NestedStringSlice(object, "spec", "clusterIPs")
	if len(ips) > 0 && !slices.ContainsFunc(ips, func(ip string) bool { return !isIPAddress(ip) }) {
		unstructured.RemoveNestedField(object, "spec", "clusterIPs")
	}
}

func isIPAddress(ip string) bool {
	_, err := netip.ParseAddr(ip)
	return err == nil
}

func removeAddedNotReadyTaint(want, got map[string]any) {
	// The TaintNodesByCondition admission plugin appends this taint when creating a Node.
	added := map[string]any{"key": "node.kubernetes.io/not-ready", "effect": "NoSchedule"}
	recorded, recordedField, _ := unstructured.NestedSlice(want, "spec", "taints")
	listed, _, _ := unstructured.NestedSlice(got, "spec", "taints")
	if len(listed) == 0 || !reflect.DeepEqual(listed[len(listed)-1], added) ||
		slices.ContainsFunc(recorded, func(taint any) bool { return reflect.DeepEqual(taint, added) }) {
		return
	}
	listed = listed[:len(listed)-1]
	if len(listed) == 0 && !recordedField {
		unstructured.RemoveNestedField(got, "spec", "taints")
		return
	}
	_ = unstructured.SetNestedSlice(got, listed, "spec", "taints")
}
