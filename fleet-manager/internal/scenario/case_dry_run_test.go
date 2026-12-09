package scenario

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func (c *replayCluster) dryRunCases(t *testing.T, ctx context.Context, dir string, data replayData, api replayAPIs, uids map[types.UID]types.UID) {
	t.Helper()
	cases, err := readCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		_, edited, err := caseObjects(data, test)
		if err != nil {
			t.Fatalf("%s: %v", test.file, err)
		}
		for _, object := range edited {
			if err := c.dryRunObject(ctx, data, object, api[object.ref.Resource], uids); err != nil {
				t.Errorf("%s: %v: %v", test.file, object.ref, err)
			}
		}
	}
}

func (c *replayCluster) dryRunObject(ctx context.Context, data replayData, edit editedObject, api replayAPI, uids map[types.UID]types.UID) error {
	obj, err := replayItem(edit.item)
	if err != nil {
		return err
	}
	cleanReplayObject(obj)
	remapOwners(obj, uids)
	if obj.GetKind() != "" && obj.GetKind() != api.kind {
		return fmt.Errorf("kind = %q, want %q", obj.GetKind(), api.kind)
	}
	gvr := resourceGVR(edit.ref.Resource)
	obj.SetAPIVersion(gvr.GroupVersion().String())
	obj.SetKind(api.kind)
	resource := c.admin.Resource(gvr).Namespace(edit.ref.Namespace)
	dryRun := []string{metav1.DryRunAll}
	if !edit.added {
		current, err := resource.Get(ctx, edit.ref.Name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		obj.SetResourceVersion(current.GetResourceVersion())
		obj.SetUID(current.GetUID())
		if edit.ref.Resource == "v1/services" {
			restoreAllocatedIPs(data, edit.ref, obj, current)
		}
		options := metav1.UpdateOptions{DryRun: dryRun}
		if _, err := resource.Update(ctx, obj, options); err != nil {
			return fmt.Errorf("dry-run update: %w", err)
		}
		if api.status && !reflect.DeepEqual(obj.Object["status"], current.Object["status"]) {
			if status, found := obj.Object["status"]; found {
				current.Object["status"] = status
			} else {
				delete(current.Object, "status")
			}
			if _, err := resource.UpdateStatus(ctx, current, options); err != nil {
				return fmt.Errorf("dry-run status update: %w", err)
			}
		}
		return nil
	}
	status, hasStatus := obj.Object["status"]
	if !api.status || !hasStatus {
		if _, err := resource.Create(ctx, obj, metav1.CreateOptions{DryRun: dryRun}); err != nil {
			return fmt.Errorf("dry-run create: %w", err)
		}
		return nil
	}
	// Create discards the status of a resource with a status subresource, so the
	// added object is created for real and its status sent as a dry-run update.
	created, err := resource.Create(ctx, obj, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("create: %w", err)
	}
	created.Object["status"] = status
	_, statusErr := resource.UpdateStatus(ctx, created, metav1.UpdateOptions{DryRun: dryRun})
	deleteErr := ignoreNotFound(resource.Delete(ctx, created.GetName(), metav1.DeleteOptions{GracePeriodSeconds: new(int64)}))
	if statusErr != nil {
		return fmt.Errorf("dry-run status update: %w", statusErr)
	}
	if deleteErr != nil {
		return fmt.Errorf("delete after status check: %w", deleteErr)
	}
	return nil
}

func restoreAllocatedIPs(data replayData, ref ObjectRef, obj, current *unstructured.Unstructured) {
	for _, recorded := range data.objects.Kubernetes[ref.Resource].Cluster.Items {
		if objectRef(ref.Resource, recorded) != ref {
			continue
		}
		for _, field := range []string{"clusterIP", "clusterIPs"} {
			original, _, _ := unstructured.NestedFieldNoCopy(recorded.(map[string]any), "spec", field)
			edited, _, _ := unstructured.NestedFieldNoCopy(obj.Object, "spec", field)
			if !reflect.DeepEqual(original, edited) {
				continue
			}
			allocated, found, _ := unstructured.NestedFieldCopy(current.Object, "spec", field)
			if found {
				_ = unstructured.SetNestedField(obj.Object, allocated, "spec", field)
			}
		}
		return
	}
}
