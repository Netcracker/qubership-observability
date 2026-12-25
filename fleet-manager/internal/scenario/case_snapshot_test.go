package scenario

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"go.yaml.in/yaml/v4"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type ruleCase struct {
	file          string
	ScrapeSecret  string                    `yaml:"scrapeSecret"`
	AddScrapeJobs map[string][]string       `yaml:"addScrapeJobs"`
	Change        string                    `yaml:"change"`
	Why           string                    `yaml:"why"`
	Edits         []caseEdit                `yaml:"edits"`
	Deny          []string                  `yaml:"deny"`
	OmitCRDs      []string                  `yaml:"omitCRDs"`
	Expect        map[string]expectedChange `yaml:"expect"`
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
	case len(c.Edits)+len(c.Deny)+len(c.OmitCRDs)+len(c.AddScrapeJobs) == 0 && c.ScrapeSecret == "":
		return c, fmt.Errorf("case requires edits, deny, omitCRDs, scrapeSecret, or addScrapeJobs")
	case !slices.Contains([]string{"", "absent", "forbidden", "malformed", "empty"}, c.ScrapeSecret):
		return c, fmt.Errorf("invalid scrapeSecret outcome %q", c.ScrapeSecret)
	case c.Expect == nil:
		return c, fmt.Errorf("expect is required")
	}
	return c, nil
}

type editedObject struct {
	ref   ObjectRef
	item  any
	patch jsonpatch.Patch
}

func caseObjects(data replayData, c ruleCase) (map[string]snapshot.Entry, []editedObject, error) {
	objects := maps.Clone(data.objects.Kubernetes)
	var edited []editedObject
	for _, edit := range c.Edits {
		key := edit.Object.Resource
		entry, found := objects[key]
		namedConfig := false
		if edit.Add != nil {
			ref := objectRef(key, edit.Add)
			namedConfig = (key == "v1/secrets" && slices.Contains(
				[]string{"logging-fluentd", "logging-fluentbit", "logging-fluentbit-aggregator"}, ref.Name)) ||
				(key == "v1/configmaps" && ref.Name == "logging-fluentbit-forwarder")
		}
		if !namedConfig && (!found || !slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == "" })) {
			return nil, nil, fmt.Errorf("edit %v: resource has no recorded list", edit.Object)
		}
		items, modified, err := applyCaseEdit(entry.Cluster.Items, edit)
		if err != nil {
			return nil, nil, fmt.Errorf("edit %v: %w", edit.Object, err)
		}
		edited = append(edited, modified)
		entry.Cluster.Items = items
		objects[key] = entry
		if err := editCaseVersions(objects, modified); err != nil {
			return nil, nil, err
		}
	}
	return objects, edited, nil
}

func otherCaseVersions(objects map[string]snapshot.Entry, ref ObjectRef) []ObjectRef {
	crd := crdName(ref.Resource)
	if crd == "" {
		return nil
	}
	var refs []ObjectRef
	for _, key := range slices.Sorted(maps.Keys(objects)) {
		if key != ref.Resource && crdName(key) == crd {
			refs = append(refs, ObjectRef{Resource: key, Namespace: ref.Namespace, Name: ref.Name})
		}
	}
	return refs
}

func editCaseVersions(objects map[string]snapshot.Entry, edit editedObject) error {
	for _, ref := range otherCaseVersions(objects, edit.ref) {
		entry := objects[ref.Resource]
		items := slices.Clone(entry.Cluster.Items)
		index := slices.IndexFunc(items, func(item any) bool { return objectRef(ref.Resource, item) == ref })
		switch {
		case edit.item == nil:
			if index >= 0 {
				items = slices.Delete(items, index, index+1)
			}
		case edit.patch == nil:
			version, _ := splitResource(ref.Resource)
			copy := maps.Clone(edit.item.(map[string]any))
			copy["apiVersion"] = version
			items = append(items, copy)
		case index >= 0:
			for _, operation := range edit.patch {
				// Assertions were evaluated against the version named by the case.
				if operation.Kind() == "test" {
					continue
				}
				err := patchItems(items[index:index+1], jsonpatch.Patch{operation}, ref)
				// A served version's projection can omit a field retained by the edited version.
				if errors.Is(err, jsonpatch.ErrMissing) && slices.Contains([]string{"replace", "remove"}, operation.Kind()) {
					continue
				}
				if err != nil {
					return err
				}
			}
		}
		entry.Cluster.Items = items
		objects[ref.Resource] = entry
	}
	return nil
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
		// Match the unstructured types used by recorded and patched objects.
		body, err := json.Marshal(edit.Add)
		if err != nil {
			return nil, change, err
		}
		var added map[string]any
		if err := decodeObjectJSON(body, &added); err != nil {
			return nil, change, err
		}
		return append(slices.Clone(items), added), editedObject{ref: ref, item: added}, nil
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
	change.patch = patch
	return items, change, nil
}

func buildCaseSnapshot(name string, data replayData, c ruleCase, plan map[string]snapshot.PlannedRead, derivedNeeds ...snapshot.Need) (snapshot.Snapshot, error) {
	objects, _, err := caseObjects(data, c)
	if err != nil {
		return snapshot.Snapshot{}, err
	}
	return caseSnapshot(name, data, c, plan, objects, derivedNeeds...)
}

func caseSnapshot(name string, data replayData, c ruleCase, plan map[string]snapshot.PlannedRead, objects map[string]snapshot.Entry, derivedNeeds ...snapshot.Need) (snapshot.Snapshot, error) {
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
		Cluster: name, SnapshotVersion: snapshot.Version, ObservedAt: data.versions.ObservedAt,
		Kubernetes: make(map[string]snapshot.Entry, len(plan)),
	}
	for _, key := range slices.Sorted(maps.Keys(plan)) {
		read := objects[key].Cluster
		switch {
		case slices.Contains(data.versions.OmitCRDs, crdName(key)) || slices.Contains(c.OmitCRDs, crdName(key)),
			slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == AbsentNotServed }):
			read = snapshot.Read{Outcome: snapshot.Unsupported}
		case slices.Contains(data.versions.Identity.Deny, key) || slices.Contains(c.Deny, key):
			read = snapshot.Read{Outcome: snapshot.Forbidden}
		case slices.ContainsFunc(data.index[key], func(record NeedRecord) bool { return record.Absent == AbsentUncovered }),
			len(data.index[key]) == 0 && crdName(key) != "" && waives(data.versions.Uncovered, key):
			read = snapshot.Read{Outcome: snapshot.Unsupported}
		case read.Outcome == "":
			read = snapshot.Read{Outcome: snapshot.NotCollected}
		}
		if read.Outcome == snapshot.OK {
			read.Items = slices.Clone(read.Items)
			planned := plan[key]
			if key == "v1/configmaps" {
				planned = planned.WithEnvironmentReferences(snap)
			}
			for i, item := range read.Items {
				read.Items[i] = planned.Project(item.(map[string]any))
			}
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
	facts := collect.ScrapeJobFacts(snap, func(ns, name string) (int, []byte) {
		if slices.Contains(data.versions.Identity.Deny, "v1/secrets") {
			return http.StatusForbidden, nil
		}
		secret := data.scrapeSecret
		if secret == nil || secret.GetNamespace() != ns || secret.GetName() != name || c.ScrapeSecret == "absent" {
			return http.StatusNotFound, nil
		}
		switch c.ScrapeSecret {
		case "forbidden":
			return http.StatusForbidden, nil
		case "malformed":
			return http.StatusOK, []byte("not gzip")
		case "empty":
			var body bytes.Buffer
			writer := gzip.NewWriter(&body)
			_, _ = writer.Write([]byte("scrape_configs: []"))
			_ = writer.Close()
			return http.StatusOK, body.Bytes()
		}
		value, _, _ := unstructured.NestedString(secret.Object, "data", "vmagent.yaml.gz")
		body, _ := base64.StdEncoding.DecodeString(value)
		return http.StatusOK, body
	})
	if err := appendCaseJobs(facts, c.AddScrapeJobs); err != nil {
		return snapshot.Snapshot{}, err
	}
	snap.Derived = map[string]snapshot.Read{snapshot.ScrapeJobs: facts}
	snap.Derived[snapshot.MongoDBAuth] = collect.MongoDBAuthFacts(snap, func(ns, name string) (int, map[string]json.RawMessage) {
		if slices.Contains(data.versions.Identity.Deny, "v1/secrets") || slices.Contains(c.Deny, "v1/secrets") {
			return http.StatusForbidden, nil
		}
		for _, fixture := range data.mongoAuth {
			if fixture.Namespace == ns && fixture.Name == name {
				fields := make(map[string]json.RawMessage, len(fixture.Keys))
				for _, key := range fixture.Keys {
					fields[key] = json.RawMessage("null")
				}
				return http.StatusOK, fields
			}
		}
		return http.StatusNotFound, nil
	})

	consulFacts := collect.ConsulMonitorSecretFacts(snap, func(ns, name string) int {
		if slices.Contains(data.versions.Identity.Deny, "v1/secrets") || slices.Contains(c.Deny, "v1/secrets") {
			return http.StatusForbidden
		}
		for _, item := range objects["v1/secrets"].Cluster.Items {
			ref := objectRef("v1/secrets", item)
			if ref.Namespace == ns && ref.Name == name {
				return http.StatusOK
			}
		}
		return http.StatusNotFound
	})
	if len(consulFacts.Items) > 0 {
		snap.Derived[snapshot.ConsulMonitorSecrets] = consulFacts
	}
	readLogging := func(ns, name string, forwarder bool) (int, map[string][]byte) {
		key := "v1/secrets"
		if forwarder {
			key = "v1/configmaps"
		}
		if slices.Contains(data.versions.Identity.Deny, key) || slices.Contains(c.Deny, key) {
			return http.StatusForbidden, nil
		}
		for _, item := range objects[key].Cluster.Items {
			ref := objectRef(key, item)
			if ref.Namespace != ns || ref.Name != name {
				continue
			}
			object := item.(map[string]any)
			fields, _, _ := unstructured.NestedStringMap(object, "data")
			if forwarder {
				files := make(map[string][]byte, len(fields))
				for key, value := range fields {
					files[key] = []byte(value)
				}
				return http.StatusOK, files
			}
			files := make(map[string][]byte)
			for k, value := range fields {
				files[k], _ = base64.StdEncoding.DecodeString(value)
			}
			plain, _, _ := unstructured.NestedStringMap(object, "stringData")
			for k, value := range plain {
				files[k] = []byte(value)
			}
			return http.StatusOK, files
		}
		return http.StatusNotFound, nil
	}
	snap.Derived[snapshot.LoggingConfig] = collect.LoggingConfigFacts(snap, false, readLogging)
	snap.Derived[snapshot.LoggingForwarderConfig] = collect.LoggingConfigFacts(snap, true, readLogging)
	for _, need := range derivedNeeds {
		if need.Resource != snapshot.ProfilingConfigs {
			continue
		}
		keys := make(map[string]bool)
		for _, key := range need.Projection.Keys {
			keys[key] = true
		}
		snap.Derived[need.Resource] = collect.ProfilingConfigFacts(snap, keys, func(ns, name string) (int, map[string]string) {
			key := need.Derived.Resource
			if slices.Contains(data.versions.Identity.Deny, key) || slices.Contains(c.Deny, key) {
				return http.StatusForbidden, nil
			}
			for _, item := range objects[key].Cluster.Items {
				ref := objectRef(key, item)
				if ref.Namespace == ns && ref.Name == name {
					fields, _, _ := unstructured.NestedStringMap(item.(map[string]any), "data")
					return http.StatusOK, fields
				}
			}
			return http.StatusNotFound, nil
		})
	}

	return snap, nil
}

// Add synthetic job names after extracting facts. Cases carry only job names and VMAgent identities.
func appendCaseJobs(facts snapshot.Read, additions map[string][]string) error {
	if len(additions) == 0 {
		return nil
	}
	pending := maps.Clone(additions)
	for _, raw := range facts.Items {
		record := raw.(map[string]any)
		key := fmt.Sprintf("%s/%s", record["namespace"], record["agent"])
		jobs, found := pending[key]
		if !found || record["outcome"] != string(snapshot.OK) {
			continue
		}
		configured := record["items"].([]any)
		for _, job := range jobs {
			if strings.TrimSpace(job) == "" || slices.Contains(configured, any(job)) {
				return fmt.Errorf("case has an empty or duplicate scrape job for %s", key)
			}
			configured = append(configured, job)
		}
		record["items"] = configured
		delete(pending, key)
	}
	if len(pending) > 0 {
		return fmt.Errorf("case adds jobs to unavailable VMAgents: %v", slices.Sorted(maps.Keys(pending)))
	}
	return nil
}

func TestCaseSnapshotSkipsConfigMapReferencesFromDeniedWorkloads(t *testing.T) {
	const deployments = "apps/v1/deployments"
	const configmaps = "v1/configmaps"
	const flag = "TRACING_ENABLED"
	workload := map[string]any{
		"metadata": map[string]any{"name": "app", "namespace": "apps"},
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{
			map[string]any{"name": "app", "envFrom": []any{
				map[string]any{"configMapRef": map[string]any{"name": "settings"}},
			}},
		}}}},
	}
	configMap := map[string]any{
		"metadata": map[string]any{"name": "settings", "namespace": "apps"},
		"data":     map[string]any{flag: "true"},
	}
	plan := snapshot.MergeNeeds([]snapshot.Need{
		{Resource: deployments, Projection: &snapshot.Projection{Env: []string{flag}}},
		{Resource: configmaps, Projection: &snapshot.Projection{Keys: []string{flag}}},
	})
	objects := map[string]snapshot.Entry{
		deployments: {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{workload}}},
		configmaps:  {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{configMap}}},
	}
	snap, err := caseSnapshot("denied workloads", replayData{}, ruleCase{Deny: []string{deployments}}, plan, objects)
	if err != nil {
		t.Fatal(err)
	}
	got := snap.Kubernetes[configmaps].Cluster.Items[0].(map[string]any)
	if value, found := got["data"]; found {
		t.Errorf("ConfigMap data with denied Deployment read = %v, want no environment values", value)
	}
}

func TestCaseSnapshotTreatsWaivedMissingCRDReadAsUnsupported(t *testing.T) {
	const resource = "netcracker.com/v1/patronicores"
	data := replayData{versions: Versions{Uncovered: []Waiver{{Resource: resource, Reason: "legacy capture"}}}}
	plan := snapshot.MergeNeeds([]snapshot.Need{{Resource: resource}})
	snap, err := caseSnapshot("legacy", data, ruleCase{}, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := snap.Kubernetes[resource].Cluster.Outcome; got != snapshot.Unsupported {
		t.Errorf("waived CRD read outcome = %q, want %q", got, snapshot.Unsupported)
	}
}
