package scenario

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	jsonpatch "github.com/evanphx/json-patch/v5"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/scheme"
)

const namespaceResource = "v1/namespaces"

type recording struct {
	needs   Needs
	objects map[string][]any
	crds    map[string]map[string]any
}

type resourcePlan struct {
	resource   string
	crd        string
	absent     string
	namespaced bool
	lists      capturedLists
}

func record(c capture, versions Versions, rules map[string][]snapshot.Need) (recording, error) {
	out := recording{needs: make(Needs), objects: make(map[string][]any), crds: make(map[string]map[string]any)}
	definitions, err := readCRDs(c)
	if err != nil {
		return out, err
	}
	for _, name := range versions.OmitCRDs {
		if _, ok := definitions[name]; !ok {
			return out, fmt.Errorf("omitCRDs lists %s, which has no recorded definition", name)
		}
	}
	scopes := declaredScopes(rules)
	projections := snapshot.MergeNeeds(slices.Collect(maps.Values(rules))...)
	_, keepNamespaceNeed := scopes[namespaceResource]
	if !keepNamespaceNeed {
		scopes[namespaceResource] = []snapshot.Scope{{}}
	}
	snap := snapshot.Snapshot{Kubernetes: make(map[string]snapshot.Entry)}
	plans := make(map[string]resourcePlan)
	for _, resource := range slices.Sorted(maps.Keys(scopes)) {
		plan, err := out.planResource(c, versions, definitions, resource)
		if err != nil {
			return out, err
		}
		if err := applyEdits(plan.lists, resource, versions.Edits); err != nil {
			return out, err
		}
		plans[resource] = plan
		if slices.Contains(scopes[resource], snapshot.Scope{}) && plan.absent == "" && plan.lists.cluster != nil {
			snap.Kubernetes[resource] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: *plan.lists.cluster}
		}
	}

	if plan, found := projections["v1/configmaps"]; found {
		projections["v1/configmaps"] = plan.WithEnvironmentReferences(snap)
	}

	for _, resource := range slices.Sorted(maps.Keys(scopes)) {
		plan := plans[resource]
		objects := make(map[ObjectRef]any)
		for _, scope := range scopes[resource] {
			entry, items, err := plan.selectScope(scope, snap, plans, versions.Uncovered)
			if err != nil {
				return out, err
			}
			out.needs[resource] = append(out.needs[resource], entry)
			if entry.ObjectCount != nil {
				for _, item := range items {
					ref := objectRef(resource, item)
					if ref.Name == "" {
						return out, fmt.Errorf("%s has a captured item without metadata.name", resource)
					}
					object := item.(map[string]any)
					if resource == "v1/secrets" {
						object = snapshot.SecretMetadata(object)
					}
					projected := projectRecordedObject(resource, projections[resource], object)
					if crd := definitions[crdName(resource)]; versions.ProjectCRDSchema && crd != nil {
						adaptProjectedCRD(crd, resource, object, projected)
					}
					objects[ref] = projected
				}
				out.objects[resource] = nil
			}
		}
		if _, present := out.objects[resource]; present {
			sorted := slices.SortedFunc(maps.Keys(objects), func(a, b ObjectRef) int {
				return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
			})
			items := make([]any, 0, len(sorted))
			for _, ref := range sorted {
				items = append(items, objects[ref])
			}
			out.objects[resource] = items
		}
	}
	for _, edit := range versions.Edits {
		if !slices.ContainsFunc(out.objects[edit.Object.Resource], func(item any) bool {
			return objectRef(edit.Object.Resource, item) == edit.Object
		}) {
			return out, fmt.Errorf("edit target %v is absent from the trimmed objects", edit.Object)
		}
	}
	if !keepNamespaceNeed {
		delete(out.needs, namespaceResource)
	}
	return out, nil
}

func declaredScopes(rules map[string][]snapshot.Need) map[string][]snapshot.Scope {
	scopes := make(map[string][]snapshot.Scope)
	for _, needs := range rules {
		for _, need := range needs {
			if need.Derived == nil && !slices.Contains(scopes[need.Resource], need.Scope) {
				scopes[need.Resource] = append(scopes[need.Resource], need.Scope)
			}
		}
	}
	for _, resourceScopes := range scopes {
		slices.SortFunc(resourceScopes, func(a, b snapshot.Scope) int {
			return strings.Compare(scopeName(a), scopeName(b))
		})
	}
	return scopes
}

func (out recording) planResource(c capture, versions Versions, definitions map[string]map[string]any, resource string) (resourcePlan, error) {
	plan := resourcePlan{resource: resource, lists: c.reads[resource]}
	name := crdName(resource)
	if name != "" && slices.Contains(versions.OmitCRDs, name) {
		plan.absent = AbsentOmitted
		return plan, nil
	}
	api, served, err := c.resource(resource)
	if err != nil {
		if waives(versions.Uncovered, resource) {
			plan.absent = AbsentUncovered
			return plan, nil
		}
		return plan, fmt.Errorf("discover %s: %w. Capture again with discovery for the required resource", resource, err)
	}
	if !served {
		plan.absent = AbsentNotServed
		return plan, nil
	}
	plan.namespaced = api.Namespaced
	if crd, ok := definitions[name]; ok {
		if !trimCRD(crd, resource) {
			return plan, fmt.Errorf("recorded CRD %s does not serve discovered resource %s", name, resource)
		}
		out.crds[name+".json"] = stripObject(crd)
		plan.crd = "crds/" + versions.CRDs + "/" + name + ".json"
	} else if !isBuiltin(resource, api.Kind) {
		if waives(versions.Uncovered, resource) {
			plan.absent = AbsentUncovered
			return plan, nil
		}
		return plan, fmt.Errorf("discovery serves %s but the capture has no CRD. Capture again with its definition", resource)
	} else {
		plan.crd = "built-in"
	}
	return plan, nil
}

func (p resourcePlan) selectScope(scope snapshot.Scope, snap snapshot.Snapshot, plans map[string]resourcePlan, waivers []Waiver) (NeedRecord, []any, error) {
	entry := NeedRecord{Scope: scopeName(scope), CRD: p.crd}
	if p.absent != "" {
		entry.Absent = p.absent
		return entry, nil, nil
	}
	items, from, err := p.selectItems(scope, snap, plans)
	if err == nil {
		count := len(items)
		entry.CaptureScope, entry.ObjectCount = from, &count
		return entry, items, nil
	}
	if errors.Is(err, errAnchorUnavailable) {
		entry.Absent = AbsentAnchor
		return entry, nil, nil
	}
	if waives(waivers, p.resource) {
		entry.Absent = AbsentUncovered
		return entry, nil, nil
	}
	return entry, nil, fmt.Errorf("%s (%s): %w. Capture again with the required resource and scope", p.resource, entry.Scope, err)
}

var errAnchorUnavailable = errors.New("anchor intentionally unavailable")

func (p resourcePlan) selectItems(scope snapshot.Scope, snap snapshot.Snapshot, plans map[string]resourcePlan) ([]any, snapshot.EntryScope, error) {
	if scope.Anchor == "" {
		if p.lists.cluster == nil {
			return nil, "", fmt.Errorf("capture has no cluster-wide list")
		}
		if p.lists.cluster.Outcome != snapshot.OK {
			return nil, "", fmt.Errorf("captured cluster-wide list is %s (%s)", p.lists.cluster.Outcome, p.lists.cluster.Error)
		}
		return p.lists.cluster.Items, snapshot.Cluster, nil
	}
	if !p.namespaced {
		return nil, "", fmt.Errorf("a cluster-scoped resource cannot use a namespace anchor")
	}
	anchorAbsence := plans[scope.Anchor].absent
	if anchorAbsence == AbsentOmitted || anchorAbsence == AbsentNotServed {
		return nil, "", errAnchorUnavailable
	}
	if snap.Kubernetes[scope.Anchor].Cluster.Outcome != snapshot.OK {
		return nil, "", fmt.Errorf("anchor %s has no successful cluster-wide list", scope.Anchor)
	}
	target := snapshot.Entry{Scope: snapshot.Namespaces, Namespaces: p.lists.namespaces}
	if p.lists.cluster != nil && p.lists.cluster.Outcome == snapshot.OK {
		target = snapshot.Entry{Scope: snapshot.Cluster, Cluster: *p.lists.cluster}
	} else {
		namespaces := (snapshot.PlannedRead{Anchors: []snapshot.Scope{scope}}).Namespaces(snap)
		if len(namespaces) > 0 && len(p.lists.namespaces) == 0 {
			if p.lists.cluster != nil {
				return nil, "", fmt.Errorf("captured cluster-wide list is %s (%s)", p.lists.cluster.Outcome, p.lists.cluster.Error)
			}
			return nil, "", fmt.Errorf("capture has no list")
		}
		for _, ns := range namespaces {
			read, exists := p.lists.namespaces[ns]
			if !exists {
				return nil, "", fmt.Errorf("capture has no list for namespace %s", ns)
			}
			if read.Outcome != snapshot.OK {
				return nil, "", fmt.Errorf("captured list for namespace %s is %s (%s)", ns, read.Outcome, read.Error)
			}
		}
	}
	scoped := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		scope.Anchor: snap.Kubernetes[scope.Anchor],
		p.resource:   target,
	}}
	view := snapshot.View([]snapshot.Need{{Resource: p.resource, Scope: scope}}, scoped)
	items := view[p.resource].(map[string]any)["items"].([]any)
	return items, target.Scope, nil
}

func isBuiltin(resource, kind string) bool {
	if resource == crdResource && kind == "CustomResourceDefinition" {
		return true
	}
	if resource == "apiregistration.k8s.io/v1/apiservices" && kind == "APIService" {
		return true
	}
	gv, _ := splitResource(resource)
	version, err := schema.ParseGroupVersion(gv)
	return err == nil && scheme.Scheme.Recognizes(version.WithKind(kind))
}

func waives(waivers []Waiver, resource string) bool {
	return slices.ContainsFunc(waivers, func(w Waiver) bool { return w.Resource == resource })
}

func objectRef(resource string, item any) ObjectRef {
	obj, _ := item.(map[string]any)
	name, _, _ := unstructured.NestedString(obj, "metadata", "name")
	ns, _, _ := unstructured.NestedString(obj, "metadata", "namespace")
	return ObjectRef{Resource: resource, Name: name, Namespace: ns}
}

func controllerGeneration(resource string) bool {
	switch resource {
	case "apps/v1/deployments", "apps/v1/statefulsets", "apps/v1/daemonsets":
		return true
	default:
		return false
	}
}

func projectRecordedObject(resource string, projection snapshot.PlannedRead, obj map[string]any) map[string]any {
	cleaned := stripObject(obj)
	if controllerGeneration(resource) {
		if generation, found, _ := unstructured.NestedFieldNoCopy(obj, "metadata", "generation"); found {
			cleaned["metadata"].(map[string]any)["generation"] = generation
		}
	}
	projected := projection.Project(cleaned)
	if resource == "apps/v1/statefulsets" {
		retainClaimTemplates(projected, cleaned)
	}
	return projected
}

// StatefulSet admission requires the claim templates backing projected volume mounts.
// Retain only the claim fields needed for admission, outside the collector projection.
func retainClaimTemplates(projected, original map[string]any) {
	templates, _, _ := unstructured.NestedSlice(original, "spec", "volumeClaimTemplates")
	claims := make([]any, 0, len(templates))
	for _, item := range templates {
		template, _ := item.(map[string]any)
		name, _, _ := unstructured.NestedString(template, "metadata", "name")
		if name == "" {
			continue
		}
		spec := make(map[string]any)
		for _, path := range [][]string{{"accessModes"}, {"resources", "requests", "storage"}, {"volumeMode"}} {
			if value, found, _ := unstructured.NestedFieldNoCopy(template, append([]string{"spec"}, path...)...); found {
				_ = unstructured.SetNestedField(spec, value, path...)
			}
		}
		claims = append(claims, map[string]any{"metadata": map[string]any{"name": name}, "spec": spec})
	}
	if len(claims) > 0 {
		_ = unstructured.SetNestedSlice(projected, claims, "spec", "volumeClaimTemplates")
	}
}

func stripObject(obj map[string]any) map[string]any {
	obj = maps.Clone(obj)
	metadata, _ := obj["metadata"].(map[string]any)
	metadata = maps.Clone(metadata)
	obj["metadata"] = metadata
	for _, key := range []string{"resourceVersion", "generation", "creationTimestamp", "selfLink", "managedFields"} {
		delete(metadata, key)
	}
	if annotations, ok := metadata["annotations"].(map[string]any); ok {
		annotations = maps.Clone(annotations)
		for key := range annotations {
			if strings.Contains(key, "last-applied") {
				delete(annotations, key)
			}
		}
		if len(annotations) == 0 {
			delete(metadata, "annotations")
		} else {
			metadata["annotations"] = annotations
		}
	}
	return obj
}

func applyEdits(lists capturedLists, resource string, edits []Edit) error {
	for _, edit := range edits {
		if edit.Object.Resource != resource {
			continue
		}
		var ops []map[string]any
		if err := edit.Patch.Decode(&ops); err != nil {
			return fmt.Errorf("edit %v: decode patch: %w", edit.Object, err)
		}
		body, err := json.Marshal(ops)
		if err != nil {
			return fmt.Errorf("edit %v: encode patch: %w", edit.Object, err)
		}
		patch, err := jsonpatch.DecodePatch(body)
		if err != nil {
			return fmt.Errorf("edit %v: %w", edit.Object, err)
		}
		if lists.cluster != nil {
			if err := patchItems(lists.cluster.Items, patch, edit.Object); err != nil {
				return err
			}
		}
		if err := patchItems(lists.namespaces[edit.Object.Namespace].Items, patch, edit.Object); err != nil {
			return err
		}
	}
	return nil
}

func patchItems(items []any, patch jsonpatch.Patch, ref ObjectRef) error {
	for i, item := range items {
		if objectRef(ref.Resource, item) != ref {
			continue
		}
		body, err := json.Marshal(item)
		if err != nil {
			return fmt.Errorf("edit %v: encode object: %w", ref, err)
		}
		opts := jsonpatch.NewApplyOptions()
		opts.SupportNegativeIndices = false
		body, err = patch.ApplyWithOptions(body, opts)
		if err != nil {
			return fmt.Errorf("edit %v: apply patch: %w", ref, err)
		}
		var patched map[string]any
		if err := decodeObjectJSON(body, &patched); err != nil {
			return fmt.Errorf("edit %v: decode patched object: %w", ref, err)
		}
		original := item.(map[string]any)
		if objectRef(ref.Resource, patched) != ref || !sameObjectType(original, patched) {
			return fmt.Errorf("edit %v changes the object's identity or type", ref)
		}
		items[i] = patched
	}
	return nil
}

func sameObjectType(before, after map[string]any) bool {
	for _, key := range []string{"apiVersion", "kind"} {
		old, oldFound := before[key]
		new, newFound := after[key]
		oldText, oldString := old.(string)
		newText, newString := new.(string)
		if oldFound != newFound || (oldFound && (!oldString || !newString || oldText != newText)) {
			return false
		}
	}
	return true
}
