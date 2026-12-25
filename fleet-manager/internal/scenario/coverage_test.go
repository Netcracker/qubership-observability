package scenario

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const testRecordCommand = "go run ./tools/scenario -capture $FLEET_MANAGER_CAPTURES -all"

func TestCoverageAcceptsWaiverWithAnotherCoveringScenario(t *testing.T) {
	root := t.TempDir()
	installCoverageIndex(t, root, "old", testManifest+configmapWaiver,
		`{"v1/configmaps":[{"scope":"cluster","absent":"uncovered"}]}`)
	covered := installCoverageIndex(t, root, "new", testManifest,
		`{"v1/configmaps":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":0}]}`)
	writeCoverageList(t, covered, configmaps, `{"apiVersion":"v1","kind":"List","items":[]}`)
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: configmaps}}}
	if got := CoverageErrors(root, needs); len(got) != 0 {
		t.Errorf("CoverageErrors(old waiver and new empty list) = %v, want no coverage errors", got)
	}
}

func TestCoverageReportsMissingObjectList(t *testing.T) {
	root := t.TempDir()
	installCoverageIndex(t, root, "recorded", testManifest,
		`{"v1/services":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":0}]}`)
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: services}}}
	requireCoverageDiagnostic(t, CoverageErrors(root, needs),
		"scenario recorded", "check TEST-001", "v1/services (cluster)", "_v1_services.json", "no such file")
}

func TestCoverageReportsMissingSharedCRD(t *testing.T) {
	root := t.TempDir()
	dir := installCoverageIndex(t, root, "recorded", testManifest,
		`{"example.com/v1/widgets":[{"scope":"cluster","crd":"crds/fixtures/widgets.example.com.json",
		"captureScope":"cluster","objectCount":0}]}`)
	writeCoverageList(t, dir, widgets, `{"apiVersion":"v1","kind":"List","items":[]}`)
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: widgets}}}
	requireCoverageDiagnostic(t, CoverageErrors(root, needs), "scenario recorded", "check TEST-001",
		"example.com/v1/widgets (cluster)", "crds/fixtures/widgets.example.com.json", "no such file")
}

func TestCoverageReportsIncorrectObjectCount(t *testing.T) {
	root := t.TempDir()
	dir := installCoverageIndex(t, root, "recorded", testManifest,
		`{"v1/services":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":1}]}`)
	writeCoverageList(t, dir, services, `{"apiVersion":"v1","kind":"List","items":[]}`)
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: services}}}
	requireCoverageDiagnostic(t, CoverageErrors(root, needs), "scenario recorded", "check TEST-001",
		"v1/services (cluster)", "_v1_services.json", "0 objects", "objectCount is 1")
}

func TestCoverageCountsObjectsWithinEachAnchor(t *testing.T) {
	root := t.TempDir()
	installManifest(t, root, "recorded", testManifest)
	needs := testRules()
	needs["TEST-002"] = []snapshot.Need{{Resource: widgets}}
	if _, err := Regenerate(root, "testdata", "", needs); err != nil {
		t.Fatal(err)
	}
	if got := CoverageErrors(root, needs); len(got) != 0 {
		t.Errorf("CoverageErrors(cluster list of two Widgets with one Widget in the anchor) = %v, want no errors", got)
	}
}

func TestCoverageReportsWaivedScopeDespiteAnotherCheckCoveringResource(t *testing.T) {
	root := t.TempDir()
	dir := installCoverageIndex(t, root, "recorded", testManifest+configmapWaiver,
		`{"v1/configmaps":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":0},
		{"scope":"anchor:v1/services","absent":"uncovered"}],
		"v1/services":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":0}]}`)
	for _, resource := range []string{configmaps, services} {
		writeCoverageList(t, dir, resource, `{"apiVersion":"v1","kind":"List","items":[]}`)
	}
	needs := map[string][]snapshot.Need{
		"TEST-CLUSTER": {{Resource: configmaps}},
		"TEST-ANCHORED": {
			{Resource: services},
			{Resource: configmaps, Scope: snapshot.Scope{Anchor: services}},
		},
	}
	got := CoverageErrors(root, needs)
	if len(got) != 1 {
		t.Errorf("CoverageErrors() = %v, want one aggregate diagnostic", got)
	}
	requireCoverageDiagnostic(t, got, "no scenario covers", "check TEST-ANCHORED",
		"v1/configmaps (anchor:v1/services)", "scenario recorded (uncovered)")
}

func TestCoverageReportsNewlyDeclaredNeed(t *testing.T) {
	root := t.TempDir()
	installCoverageIndex(t, root, "old", testManifest, `{}`)
	needs := map[string][]snapshot.Need{"TEST-NEW": {{Resource: services}}}
	got := CoverageErrors(root, needs)
	requireCoverageDiagnostic(t, got, "scenario old", "check TEST-NEW", "v1/services (cluster)")
	requireCoverageDiagnostic(t, got, "no scenario covers", "check TEST-NEW", "v1/services (cluster)", "scenario old")
}

func TestCoverageReportsStaleResource(t *testing.T) {
	root := t.TempDir()
	installCoverageIndex(t, root, "old", testManifest, `{"v1/services":[{"scope":"cluster","absent":"omitted"}]}`)
	requireCoverageDiagnostic(t, CoverageErrors(root, nil),
		"scenario old", "stale resource v1/services (cluster)", "no check")
}

func TestCoverageReportsStaleScope(t *testing.T) {
	root := t.TempDir()
	dir := installCoverageIndex(t, root, "old", testManifest,
		`{"v1/configmaps":[{"scope":"cluster","crd":"built-in","captureScope":"cluster","objectCount":0},
		{"scope":"anchor:v1/services","absent":"anchor unavailable"}]}`)
	writeCoverageList(t, dir, configmaps, `{"apiVersion":"v1","kind":"List","items":[]}`)
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: configmaps}}}
	requireCoverageDiagnostic(t, CoverageErrors(root, needs),
		"scenario old", "stale scope anchor:v1/services", "v1/configmaps", "TEST-001")
}

func TestCoverageReportsScenariosWhenEveryScenarioWaivesNeed(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"old", "new"} {
		installCoverageIndex(t, root, name, testManifest+configmapWaiver,
			`{"v1/configmaps":[{"scope":"cluster","absent":"uncovered"}]}`)
	}
	needs := map[string][]snapshot.Need{"TEST-001": {{Resource: configmaps}}}
	got := CoverageErrors(root, needs)
	if len(got) != 1 {
		t.Errorf("CoverageErrors(old and new waivers) = %v, want one aggregate diagnostic", got)
	}
	requireCoverageDiagnostic(t, got, "no scenario covers", "check TEST-001", "v1/configmaps (cluster)",
		"scenario old (uncovered)", "scenario new (uncovered)")
}

func installCoverageIndex(t *testing.T, root, name, versions, index string) string {
	t.Helper()
	dir := installManifest(t, root, name, versions)
	if err := os.WriteFile(filepath.Join(dir, "needs.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeCoverageList(t *testing.T, dir, resource, body string) {
	t.Helper()
	objects := filepath.Join(dir, "objects")
	if err := os.MkdirAll(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(objects, ObjectFile(resource)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func requireCoverageDiagnostic(t *testing.T, got []error, want ...string) {
	t.Helper()
	for _, err := range got {
		message := err.Error()
		if strings.Contains(message, testRecordCommand) && !slices.ContainsFunc(want, func(field string) bool {
			return !strings.Contains(message, field)
		}) {
			return
		}
	}
	t.Errorf("CoverageErrors() = %v, want one diagnostic containing %q and %q", errors.Join(got...), want, testRecordCommand)
}
