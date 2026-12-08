package scenario

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"go.yaml.in/yaml/v3"
	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	crdv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/validation"
	metavalidation "k8s.io/apimachinery/pkg/api/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

type ruleCase struct {
	file     string
	Change   string                    `yaml:"change"`
	Why      string                    `yaml:"why"`
	Edits    []caseEdit                `yaml:"edits"`
	Deny     []string                  `yaml:"deny"`
	OmitCRDs []string                  `yaml:"omitCRDs"`
	Expect   map[string]expectedChange `yaml:"expect"`
}

type caseEdit struct {
	Object ObjectRef      `yaml:"object"`
	Patch  yaml.Node      `yaml:"patch"`
	Add    map[string]any `yaml:"add"`
	Delete bool           `yaml:"delete"`
}

func readCases(dir string) ([]ruleCase, error) {
	dir = filepath.Join(dir, "cases")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cases []ruleCase
	for _, entry := range entries {
		file := filepath.Join(dir, entry.Name())
		c, err := readCase(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func readCase(file string) (ruleCase, error) {
	c := ruleCase{file: file}
	f, err := os.Open(file)
	if err != nil {
		return c, err
	}
	defer func() { _ = f.Close() }()
	if filepath.Ext(file) != ".yaml" {
		return c, fmt.Errorf("case filename must end in .yaml")
	}
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&c); err != nil {
		return c, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return c, fmt.Errorf("expected one YAML document")
	}
	switch {
	case strings.TrimSpace(c.Change) == "":
		return c, fmt.Errorf("change is required")
	case strings.TrimSpace(c.Why) == "":
		return c, fmt.Errorf("why is required")
	case len(c.Edits)+len(c.Deny)+len(c.OmitCRDs) == 0:
		return c, fmt.Errorf("case requires edits, deny, or omitCRDs")
	case c.Expect == nil:
		return c, fmt.Errorf("expect is required")
	}
	return c, nil
}

type editedObject struct {
	ref   ObjectRef
	item  any
	added bool
}

func caseObjects(data replayData, c ruleCase) (map[string]snapshot.Entry, []editedObject, error) {
	objects := maps.Clone(data.objects.Kubernetes)
	var edited []editedObject
	for _, edit := range c.Edits {
		key := edit.Object.Resource
		entry, found := objects[key]
		if !found || !slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == "" }) {
			return nil, nil, fmt.Errorf("edit %v: resource has no recorded list", edit.Object)
		}
		items, modified, err := applyCaseEdit(entry.Cluster.Items, edit)
		if err != nil {
			return nil, nil, fmt.Errorf("edit %v: %w", edit.Object, err)
		}
		if modified.item != nil {
			modified.added = modified.added || !slices.ContainsFunc(data.objects.Kubernetes[key].Cluster.Items, func(item any) bool {
				return objectRef(key, item) == modified.ref
			})
			edited = append(edited, modified)
		}
		entry.Cluster.Items = items
		objects[key] = entry
	}
	return objects, edited, nil
}

func applyCaseEdit(items []any, edit caseEdit) ([]any, editedObject, error) {
	ref := edit.Object
	change := editedObject{ref: ref}
	actions := 0
	for _, set := range []bool{edit.Patch.Kind != 0, edit.Add != nil, edit.Delete} {
		if set {
			actions++
		}
	}
	if actions != 1 {
		return nil, change, fmt.Errorf("expected exactly one of patch, add, or delete")
	}
	if edit.Add != nil {
		if ref.Name != "" || ref.Namespace != "" {
			return nil, change, fmt.Errorf("add takes name and namespace from the object metadata")
		}
		ref = objectRef(ref.Resource, edit.Add)
		if ref.Name == "" {
			return nil, change, fmt.Errorf("added object requires metadata.name")
		}
		gv, _ := splitResource(ref.Resource)
		kind, _ := edit.Add["kind"].(string)
		if edit.Add["apiVersion"] != gv || kind == "" {
			return nil, change, fmt.Errorf("added object requires apiVersion %s and a kind", gv)
		}
	}
	index := slices.IndexFunc(items, func(item any) bool { return objectRef(ref.Resource, item) == ref })
	if edit.Add != nil {
		if index >= 0 {
			return nil, change, fmt.Errorf("added object %v is already recorded", ref)
		}
		return append(slices.Clone(items), edit.Add), editedObject{ref: ref, item: edit.Add, added: true}, nil
	}
	if index < 0 {
		return nil, change, fmt.Errorf("object is absent from the recording")
	}
	items = slices.Clone(items)
	if edit.Delete {
		return slices.Delete(items, index, index+1), change, nil
	}
	if edit.Patch.Kind != yaml.SequenceNode {
		return nil, change, fmt.Errorf("patch must be an array of JSON Patch operations")
	}
	var ops []map[string]any
	if err := edit.Patch.Decode(&ops); err != nil {
		return nil, change, err
	}
	body, err := json.Marshal(ops)
	if err != nil {
		return nil, change, err
	}
	patch, err := jsonpatch.DecodePatch(body)
	if err != nil {
		return nil, change, err
	}
	if err := patchItems(items[index:index+1], patch, ref); err != nil {
		return nil, change, err
	}
	change.item = items[index]
	return items, change, nil
}

func buildCaseSnapshot(name string, data replayData, c ruleCase, plan map[string]snapshot.PlannedRead) (snapshot.Snapshot, error) {
	objects, edited, err := caseObjects(data, c)
	if err != nil {
		return snapshot.Snapshot{}, err
	}
	for _, object := range edited {
		if file := data.crds[crdName(object.ref.Resource)]; file != "" {
			if err := validateCaseCR(file, object); err != nil {
				return snapshot.Snapshot{}, fmt.Errorf("%v: %w", object.ref, err)
			}
		}
	}
	for _, key := range c.Deny {
		if _, found := plan[key]; !found {
			return snapshot.Snapshot{}, fmt.Errorf("deny names undeclared resource %s", key)
		}
	}
	for _, name := range c.OmitCRDs {
		if _, found := data.crds[name]; !found {
			return snapshot.Snapshot{}, fmt.Errorf("omitCRDs names CRD %s absent from the scenario", name)
		}
	}
	snap := snapshot.Snapshot{
		Cluster: name, SnapshotVersion: snapshot.Version, Kubernetes: make(map[string]snapshot.Entry, len(plan)),
	}
	for key := range plan {
		read := objects[key].Cluster
		switch {
		case slices.Contains(data.versions.OmitCRDs, crdName(key)) || slices.Contains(c.OmitCRDs, crdName(key)),
			slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == AbsentNotServed }):
			read = snapshot.Read{Outcome: snapshot.Unsupported}
		case slices.Contains(data.versions.Identity.Deny, key) || slices.Contains(c.Deny, key):
			read = snapshot.Read{Outcome: snapshot.Forbidden}
		case slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == AbsentUncovered }):
			read = snapshot.Read{Outcome: snapshot.Unsupported}
		case read.Outcome == "":
			read = snapshot.Read{Outcome: snapshot.NotCollected}
		}
		if read.Outcome == snapshot.OK {
			read.Items = slices.Clone(read.Items)
			slices.SortFunc(read.Items, func(a, b any) int {
				left, right := objectRef(key, a), objectRef(key, b)
				return strings.Compare(left.Namespace+"/"+left.Name, right.Namespace+"/"+right.Name)
			})
		}
		snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: read}
	}
	originalNamespaces := make(map[string]bool)
	for _, item := range data.objects.Kubernetes[namespaceResource].Cluster.Items {
		originalNamespaces[objectRef(namespaceResource, item).Name] = true
	}
	for key, planned := range plan {
		if len(planned.Anchors) == 0 {
			continue
		}
		entry := snap.Kubernetes[key]
		original := snapshot.Snapshot{Kubernetes: data.objects.Kubernetes}
		covered := planned.Namespaces(original)
		scoped := make(map[string]snapshot.Read)
		for _, namespace := range planned.Namespaces(snap) {
			if !originalNamespaces[namespace] || (entry.Cluster.Outcome == snapshot.OK && !slices.Contains(covered, namespace)) {
				return snapshot.Snapshot{}, fmt.Errorf("%s selects namespace %s, which the scenario did not record", key, namespace)
			}
			read := snapshot.Read{Outcome: entry.Cluster.Outcome, Items: []any{}}
			for _, item := range entry.Cluster.Items {
				if objectRef(key, item).Namespace == namespace {
					read.Items = append(read.Items, item)
				}
			}
			scoped[namespace] = read
		}
		snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Namespaces, Namespaces: scoped}
	}
	return snap, nil
}

func validateCaseCR(file string, object editedObject) error {
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var crd crdv1.CustomResourceDefinition
	if err := json.Unmarshal(body, &crd); err != nil {
		return err
	}
	gv, _ := splitResource(object.ref.Resource)
	_, version, _ := strings.Cut(gv, "/")
	index := slices.IndexFunc(crd.Spec.Versions, func(v crdv1.CustomResourceDefinitionVersion) bool {
		return v.Name == version && v.Served && v.Schema != nil
	})
	if index < 0 {
		return fmt.Errorf("%s has no schema for served version %s", file, version)
	}
	obj, err := replayItem(object.item)
	if err != nil {
		return err
	}
	if obj.GetKind() != "" && obj.GetKind() != crd.Spec.Names.Kind {
		return fmt.Errorf("kind = %q, want %q", obj.GetKind(), crd.Spec.Names.Kind)
	}
	namespaced := crd.Spec.Scope == crdv1.NamespaceScoped
	if errs := metavalidation.ValidateObjectMetaAccessor(obj, namespaced, metavalidation.NameIsDNSSubdomain, field.NewPath("metadata")); len(errs) != 0 {
		return errs.ToAggregate()
	}
	var schema apiextensions.JSONSchemaProps
	if err := crdv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(
		crd.Spec.Versions[index].Schema.OpenAPIV3Schema, &schema, nil,
	); err != nil {
		return err
	}
	validator, _, err := validation.NewSchemaValidator(&schema)
	if err != nil {
		return err
	}
	if errs := validation.ValidateCustomResource(nil, obj.Object, validator); len(errs) != 0 {
		return errs.ToAggregate()
	}
	return nil
}
