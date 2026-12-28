package scenario

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func (c *replayCluster) replayCases(t *testing.T, dir, name string, data replayData, runner *evaluate.Evaluator) {
	t.Helper()
	cases, err := readCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	needs := runner.Needs()
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
	for _, test := range cases {
		if len(test.Edits) == 0 {
			continue
		}
		stopReplay := false
		t.Run(filepath.Base(test.file), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer func() {
				stopReplay = stopReplay || ctx.Err() != nil
				cancel()
			}()
			authored, operations, err := caseObjects(data, test)
			if err != nil {
				t.Fatal(err)
			}
			api, err := c.reset(ctx, data, needs)
			if err != nil {
				stopReplay = true
				t.Fatal(err)
			}
			uids, err := c.load(ctx, data, api)
			if err != nil {
				stopReplay = true
				t.Fatal(err)
			}
			admitted, err := c.admitCase(ctx, data, operations, api, uids)
			if err != nil {
				t.Fatal(err)
			}
			compareCaseResults(t, ctx, runner, name, data, test, plan, authored, admitted)
		})
		if stopReplay {
			return
		}
	}
}

func compareCaseResults(t *testing.T, ctx context.Context, runner *evaluate.Evaluator, name string, data replayData,
	test ruleCase, plan map[string]snapshot.PlannedRead, authored, admitted map[string]snapshot.Entry,
) {
	t.Helper()
	want, err := caseSnapshot(name, data, test, plan, authored)
	if err != nil {
		t.Fatal(err)
	}
	got, err := caseSnapshot(name, data, test, plan, admitted)
	if err != nil {
		t.Fatal(err)
	}
	wantResults, wantDefects := runner.Run(ctx, want)
	gotResults, gotDefects := runner.Run(ctx, got)
	if len(wantDefects)+len(gotDefects) != 0 {
		t.Errorf("case evaluation defects after admission = %v; offline = %v; want none", gotDefects, wantDefects)
	}
	for _, id := range slices.Sorted(maps.Keys(wantResults)) {
		for _, diff := range jsondiff.Compare(resultFields(t, wantResults[id]), resultFields(t, gotResults[id])) {
			t.Errorf("%s admitted case differs from offline evaluation: %s", id, diff)
		}
	}
}

func (c *replayCluster) admitCase(ctx context.Context, data replayData, edits []editedObject, api replayAPIs,
	uids map[types.UID]types.UID,
) (map[string]snapshot.Entry, error) {
	objects := maps.Clone(data.objects.Kubernetes)
	originalUIDs := recordedUIDs(uids)
	for _, edit := range edits {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := edit.ref.Resource
		obj, err := c.admitOperation(ctx, edit, api[key], uids)
		if err != nil {
			return nil, fmt.Errorf("%v: %w", edit.ref, err)
		}
		entry := objects[key]
		items := slices.Clone(entry.Cluster.Items)
		index := slices.IndexFunc(items, func(item any) bool { return objectRef(key, item) == edit.ref })
		if obj == nil {
			entry.Cluster.Items = slices.Delete(items, index, index+1)
		} else {
			mapReplayUIDs(obj, originalUIDs)
			if index == -1 {
				entry.Cluster.Items = append(items, obj.Object)
			} else {
				items[index] = obj.Object
				entry.Cluster.Items = items
			}
		}
		objects[key] = entry
	}
	return objects, nil
}

func (c *replayCluster) admitOperation(ctx context.Context, edit editedObject, api replayAPI, uids map[types.UID]types.UID) (*unstructured.Unstructured, error) {
	gvr := resourceGVR(edit.ref.Resource)
	resource := c.admin.Resource(gvr).Namespace(edit.ref.Namespace)
	if edit.item == nil {
		if err := resource.Delete(ctx, edit.ref.Name, metav1.DeleteOptions{GracePeriodSeconds: new(int64)}); err != nil {
			return nil, fmt.Errorf("delete: %w", err)
		}
		if edit.ref.Resource == namespaceResource {
			return nil, finalizeReplayNamespace(ctx, resource, edit.ref.Name, false)
		}
		return nil, waitReplayDeletion(ctx, resource, edit.ref.Name)
	}
	var obj *unstructured.Unstructured
	var oldStatus any
	var err error
	if edit.patch != nil {
		current, err := resource.Get(ctx, edit.ref.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		oldStatus = current.Object["status"]
		mapReplayUIDs(current, recordedUIDs(uids))
		items := []any{current.Object}
		if err := patchItems(items, edit.patch, edit.ref); err != nil {
			return nil, err
		}
		obj, err = replayItem(items[0])
		if err != nil {
			return nil, err
		}
		mapReplayUIDs(obj, uids)
	} else {
		obj, err = replayItem(edit.item)
		if err != nil {
			return nil, err
		}
		remapOwners(obj, uids)
	}
	status, hasStatus := obj.Object["status"]
	if api.status {
		delete(obj.Object, "status")
	}
	if edit.patch == nil {
		obj, err = resource.Create(ctx, obj, metav1.CreateOptions{FieldValidation: metav1.FieldValidationStrict})
	} else {
		obj, err = resource.Update(ctx, obj, metav1.UpdateOptions{FieldValidation: metav1.FieldValidationStrict})
	}
	if err != nil {
		return nil, err
	}
	if api.status && !reflect.DeepEqual(oldStatus, status) {
		if hasStatus {
			obj.Object["status"] = status
		} else {
			delete(obj.Object, "status")
		}
		return resource.UpdateStatus(ctx, obj, metav1.UpdateOptions{FieldValidation: metav1.FieldValidationStrict})
	}
	return obj, nil
}

func recordedUIDs(uids map[types.UID]types.UID) map[types.UID]types.UID {
	recorded := make(map[types.UID]types.UID, len(uids))
	for old, current := range uids {
		recorded[current] = old
	}
	return recorded
}

func mapReplayUIDs(obj *unstructured.Unstructured, uids map[types.UID]types.UID) {
	remapOwners(obj, uids)
	if uid, ok := uids[obj.GetUID()]; ok {
		obj.SetUID(uid)
	}
}
