package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

// The scenario manifest and waiver use YAML indentation.
// editorconfig-checker-disable
const testManifest = `source:
  capture: capture
  archiveSHA256: 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
kubernetes: 1.35.0
crds: fixtures
edits:
  - object: {resource: v1/services, namespace: alpha, name: anchor}
    reason: Select the anchor for ConfigMap reads.
    patch: [{"op": "replace", "path": "/metadata/labels/track", "value": "active"}]
`

const configmapWaiver = `uncovered:
  - resource: v1/configmaps
    reason: This capture lists ConfigMaps by namespace.
`

// editorconfig-checker-enable

const (
	services   = "v1/services"
	configmaps = "v1/configmaps"
	widgets    = "example.com/v1/widgets"
)

var anchorScope = snapshot.Scope{Anchor: services, LabelSelector: "track=active"}

func testRules() map[string][]snapshot.Need {
	return map[string][]snapshot.Need{
		"TEST-001": {
			{Resource: services},
			{Resource: configmaps, Scope: anchorScope},
			{Resource: widgets, Scope: anchorScope},
		},
	}
}

func TestRegenerateTrimsAfterEditsAndNamespaceSelection(t *testing.T) {
	root := t.TempDir()
	dir := installManifest(t, root, "selected", testManifest)
	issues, err := Regenerate(root, "testdata", "", testRules())
	if err != nil {
		t.Fatalf("Regenerate(selected) = %v, want success with denial outside the selected namespace", err)
	}
	requireErrorText(t, errors.Join(issues...), "api__v1__nodes.json")

	index, err := LoadNeeds(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 2
	wantEntry := []NeedRecord{{Scope: "anchor:v1/services?labelSelector=track=active", CRD: "built-in",
		CaptureScope: snapshot.Namespaces, ObjectCount: &count}}
	if got := index[configmaps]; !reflect.DeepEqual(got, wantEntry) {
		t.Errorf("needs.json[%q] = %s, want %s", configmaps, asJSON(got), asJSON(wantEntry))
	}

	assertList(t, dir, configmaps, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"v1","kind":"ConfigMap","metadata":{"annotations":{"keep":"value"},"name":"a","namespace":"alpha"}},
		{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"z","namespace":"alpha","uid":"uid-z"},"data":{"key":"value"}}
	]}`)
	assertList(t, dir, widgets, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"example.com/v1","kind":"Widget","metadata":{"name":"target","namespace":"alpha"}}
	]}`)
	assertList(t, dir, services, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"v1","kind":"Service","metadata":{"labels":{"track":"active"},"name":"anchor","namespace":"alpha"}},
		{"apiVersion":"v1","kind":"Service","metadata":{"labels":{"track":"excluded"},"name":"other","namespace":"beta"}}
	]}`)

	crdDir := filepath.Join(root, "crds", "fixtures")
	crds, err := os.ReadDir(crdDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(crds) != 1 || crds[0].Name() != "widgets.example.com.json" {
		t.Errorf("generated CRD files = %v, want only widgets.example.com.json", crds)
	}
	assertJSON(t, filepath.Join(crdDir, "widgets.example.com.json"), `{
		"metadata":{"name":"widgets.example.com","uid":"widget-definition","annotations":{"keep":"value"}},
		"spec":{"group":"example.com","scope":"Namespaced","names":{"plural":"widgets","kind":"Widget"},
			"versions":[{"name":"v1","served":true,"storage":true,"schema":{"openAPIV3Schema":{
				"type":"object","properties":{"spec":{"type":"object","default":{"description":"keep default"},
				"properties":{"description":{"type":"string"}}}}
			}}}]}
	}`)
	for _, resource := range []string{"v1/nodes", "example.com/v1/gadgets"} {
		path := filepath.Join(dir, "objects", ObjectFile(resource))
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("os.Stat(%q) error = %v, want not exist for unused resource", path, err)
		}
	}
	namespaces := filepath.Join(dir, "objects", ObjectFile(namespaceResource))
	if _, err := os.Stat(namespaces); err != nil {
		t.Errorf("os.Stat(%q) = %v, want the namespace list even without an explicit need", namespaces, err)
	}
}

func TestRegenerateUsesSelectedNamespaceDenials(t *testing.T) {
	root := t.TempDir()
	installManifest(t, root, "denied", testManifest)
	needs := testRules()
	needs["TEST-001"][1].Scope.LabelSelector = "track"
	_, err := Regenerate(root, "testdata", "", needs)
	requireErrorText(t, err, "v1/configmaps", "namespace beta is forbidden", "api__v1__namespaces__beta__configmaps.json", "Capture again")
}

func TestRegenerateRequiresCaptureForMissingList(t *testing.T) {
	root := t.TempDir()
	captureRoot := t.TempDir()
	dir := filepath.Join(captureRoot, "capture")
	if err := os.CopyFS(dir, os.DirFS(captureFixture)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "api__v1__nodes.json")); err != nil {
		t.Fatal(err)
	}
	installManifest(t, root, "incomplete", testManifest)
	needs := testRules()
	needs["TEST-002"] = []snapshot.Need{{Resource: "v1/nodes"}}
	_, err := Regenerate(root, captureRoot, "", needs)
	requireErrorText(t, err, "v1/nodes", "no cluster-wide list", "Capture again")
}

func TestRegenerateRequiresCaptureForNarrowLists(t *testing.T) {
	root := t.TempDir()
	installManifest(t, root, "incomplete", testManifest)
	needs := testRules()
	needs["TEST-002"] = []snapshot.Need{{Resource: configmaps}}
	_, err := Regenerate(root, "testdata", "", needs)
	requireErrorText(t, err, configmaps, "no cluster-wide list", "Capture again")
}

func TestRegenerateUsesDiscoveryForUnservedResource(t *testing.T) {
	root := t.TempDir()
	dir := installManifest(t, root, "no-api", testManifest)
	needs := testRules()
	needs["TEST-002"] = []snapshot.Need{{Resource: "absent.example.com/v1/widgets"}, {Resource: "v1/pods"}}
	if _, err := Regenerate(root, "testdata", "", needs); err != nil {
		t.Fatal(err)
	}
	index, err := LoadNeeds(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, need := range needs["TEST-002"] {
		want := []NeedRecord{{Scope: "cluster", Absent: AbsentNotServed}}
		if got := index[need.Resource]; !reflect.DeepEqual(got, want) {
			t.Errorf("needs.json[%q] = %v, want %v", need.Resource, got, want)
		}
	}
}

func TestRegenerateRecordsWaivedMissingList(t *testing.T) {
	root := t.TempDir()
	dir := installManifest(t, root, "waived", testManifest+configmapWaiver)
	needs := testRules()
	needs["TEST-002"] = []snapshot.Need{{Resource: configmaps}}
	if _, err := Regenerate(root, "testdata", "", needs); err != nil {
		t.Fatal(err)
	}
	index, err := LoadNeeds(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := NeedRecord{Scope: "cluster", CRD: "built-in", Absent: AbsentUncovered}
	if got := index[configmaps]; len(got) != 2 || !reflect.DeepEqual(got[1], want) {
		t.Errorf("needs.json[%q] = %s, want the anchored read and %s", configmaps, asJSON(got), asJSON(want))
	}
}

func TestRegenerateIsByteIdentical(t *testing.T) {
	roots := []string{t.TempDir(), t.TempDir()}
	outputs := make([]map[string]string, 0, len(roots))
	for _, root := range roots {
		installManifest(t, root, "recorded", testManifest)
		if _, err := Regenerate(root, "testdata", "recorded", testRules()); err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, readTree(t, root))
	}
	for path, first := range outputs[0] {
		if got := outputs[1][path]; got != first {
			t.Errorf("second run %s = %q, want first run bytes %q", path, got, first)
		}
	}
	for path := range outputs[1] {
		if _, exists := outputs[0][path]; !exists {
			t.Errorf("second run added %s, want only files from the first run", path)
		}
	}
}

func TestRegenerateSingleScenarioRejectsChangedSharedCRD(t *testing.T) {
	root := installSharedScenarios(t)
	captureRoot := t.TempDir()
	dir := filepath.Join(captureRoot, "capture")
	if err := os.CopyFS(dir, os.DirFS(captureFixture)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "customresourcedefinitions.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(body), `"type": "string"`, `"type": "integer"`, 1)
	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	before := readTree(t, root)
	_, err = Regenerate(root, captureRoot, "first", testRules())
	requireErrorText(t, err, "widgets.example.com.json", "fixtures", "-all")
	shared := "crds/fixtures/widgets.example.com.json"
	after := readTree(t, root)
	if after[shared] != before[shared] {
		t.Errorf("Regenerate(first) wrote %s = %s, want original %s", shared, after[shared], before[shared])
	}
}

func TestRegenerateSingleScenarioAcceptsIdenticalSharedCRD(t *testing.T) {
	root := installSharedScenarios(t)
	if _, err := Regenerate(root, "testdata", "first", testRules()); err != nil {
		t.Errorf("Regenerate(first with the recorded CRD) = %v, want success", err)
	}
}

func TestRegenerateSingleScenarioAcceptsSharedCRDWithOldServerMetadata(t *testing.T) {
	root := installSharedScenarios(t)
	path := filepath.Join(root, "crds", "fixtures", "widgets.example.com.json")
	clean, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(clean), `"metadata":{`, `"metadata":{"resourceVersion":"23","generation":2,`, 1)
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Regenerate(root, "testdata", "first", testRules()); err != nil {
		t.Fatalf("Regenerate(first with old server metadata) = %v, want success", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(clean) {
		t.Errorf("shared CRD after regeneration = %s, want cleaned definition %s", got, clean)
	}
}

func installSharedScenarios(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	installManifest(t, root, "first", testManifest)
	installManifest(t, root, "second", testManifest)
	if _, err := Regenerate(root, "testdata", "", testRules()); err != nil {
		t.Fatal(err)
	}
	return root
}

func installManifest(t *testing.T, root, name, body string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "versions.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(filepath.Join(root, path))
		out[path] = string(body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertList(t *testing.T, dir, resource, want string) {
	t.Helper()
	assertJSON(t, filepath.Join(dir, "objects", ObjectFile(resource)), want)
}

func assertJSON(t *testing.T, path, want string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected any
	if err := json.Unmarshal(body, &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("%s = %s, want %s", path, asJSON(actual), asJSON(expected))
	}
}

func asJSON(value any) []byte {
	body, _ := json.Marshal(value)
	return body
}

func TestRegenerateProjectsConfigMapsAndKeepsAnchorLabels(t *testing.T) {
	root := t.TempDir()
	dir := installManifest(t, root, "selected", testManifest)
	rules := testRules()
	rules["TEST-001"][0].Projection = &snapshot.Projection{Fields: []string{"metadata.name"}}
	rules["TEST-001"][1].Projection = &snapshot.Projection{Keys: []string{"key"}}
	if _, err := Regenerate(root, "testdata", "", rules); err != nil {
		t.Fatalf("Regenerate(selected) = %v, want success", err)
	}
	assertList(t, dir, configmaps, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"a","namespace":"alpha"}},
		{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"z","namespace":"alpha"},"data":{"key":"value"}}
	]}`)
	assertList(t, dir, services, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"v1","kind":"Service","metadata":{"labels":{"track":"active"},"name":"anchor","namespace":"alpha"}},
		{"apiVersion":"v1","kind":"Service","metadata":{"labels":{"track":"excluded"},"name":"other","namespace":"beta"}}
	]}`)
}

func TestRegenerateKeepsOnlySecretMetadata(t *testing.T) {
	root := t.TempDir()
	dir := installManifest(t, root, "selected", testManifest)
	captureRoot := t.TempDir()
	captureDir := filepath.Join(captureRoot, "capture")
	if err := os.CopyFS(captureDir, os.DirFS(captureFixture)); err != nil {
		t.Fatal(err)
	}
	discoveryPath := filepath.Join(captureDir, "api__v1.json")
	discovery, err := os.ReadFile(discoveryPath)
	if err != nil {
		t.Fatal(err)
	}
	withSecrets := bytes.Replace(discovery, []byte(`"resources": [`), []byte(`"resources": [
		{"name":"secrets","kind":"Secret","namespaced":true,"verbs":["list"]},`), 1)
	if err := os.WriteFile(discoveryPath, withSecrets, 0o644); err != nil {
		t.Fatal(err)
	}
	const imported = `{"kind":"SecretList","items":[
		{"apiVersion":"v1","kind":"Secret","metadata":{"name":"imported","namespace":"alpha"},"data":{"canary":"YQ=="}}
	]}`
	if err := os.WriteFile(filepath.Join(captureDir, "api__v1__secrets.json"), []byte(imported), 0o644); err != nil {
		t.Fatal(err)
	}
	const secrets = "v1/secrets"
	rules := testRules()
	rules["TEST-002"] = []snapshot.Need{{Resource: secrets}}
	if _, err := Regenerate(root, captureRoot, "", rules); err != nil {
		t.Fatalf("Regenerate(selected) = %v, want success with metadata only", err)
	}
	assertList(t, dir, secrets, `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"imported","namespace":"alpha"}}
	]}`)
}

func TestRegenerateAcceptsMissingListsForEmptyAnchorSelection(t *testing.T) {
	root := t.TempDir()
	captureRoot := t.TempDir()
	captureDir := filepath.Join(captureRoot, "capture")
	if err := os.CopyFS(captureDir, os.DirFS(captureFixture)); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(captureDir, "api__v1__namespaces__*__configmaps.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	dir := installManifest(t, root, "empty-anchor", testManifest)
	needs := testRules()
	needs["TEST-001"][1].Scope.LabelSelector = "track=missing"
	_, err = Regenerate(root, captureRoot, "", needs)
	if err != nil {
		t.Fatalf("Regenerate(empty-anchor) = %v, want success with no selected namespaces", err)
	}

	index, err := LoadNeeds(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	want := []NeedRecord{{Scope: "anchor:v1/services?labelSelector=track=missing", CRD: "built-in",
		CaptureScope: snapshot.Namespaces, ObjectCount: &count}}
	if got := index[configmaps]; !reflect.DeepEqual(got, want) {
		t.Errorf("needs.json[%q] = %s, want %s", configmaps, asJSON(got), asJSON(want))
	}
	assertList(t, dir, configmaps, `{"apiVersion":"v1","kind":"List","items":[]}`)
}
