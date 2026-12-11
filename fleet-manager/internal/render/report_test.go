package render

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestAssembleFillsMissingChecksAndReportsUnknownChecks(t *testing.T) {
	input := strings.Replace(clusterFixture, `"limitations":[],"results":{}`, `"limitations":["read denied"],"results":{
		"MON-010":{"status":"ok","value":"installed"},
		"OLD-020":{"status":"ok","value":"present"},
		"OLD-010":{"status":"ok","value":"present"}
	}`, 1)
	doc := assemble(t, load(t, seed(t, t.TempDir(), "old-catalog.json", input)))
	if got, want := doc.Catalog.Catalog.ID, rules.CatalogID; got != want {
		t.Errorf("report catalog ID = %q, want %q", got, want)
	}
	if got, want := doc.Catalog.Catalog.Date, rules.CatalogDate; got != want {
		t.Errorf("report catalog date = %q, want %q", got, want)
	}
	run := onlyRun(t, doc)
	want := map[string]any{
		"status": "not_evaluated", "value": "not evaluated",
		"reason": `No result for check MON-020 in the run from catalog "previous-pack" (2026-11-13)`,
	}
	if got := run.Results["MON-020"]; !reflect.DeepEqual(got, want) {
		t.Errorf("Assemble() result for missing check MON-020 = %v, want %v", got, want)
	}
	want = map[string]any{"status": "ok", "value": "installed"}
	if got := run.Results["MON-010"]; !reflect.DeepEqual(got, want) {
		t.Errorf("Assemble() result for saved check MON-010 = %v, want %v", got, want)
	}
	for _, id := range []string{"OLD-010", "OLD-020"} {
		if got, exists := run.Results[id]; exists {
			t.Errorf("Assemble() result for unknown check %s = %v, want no entry", id, got)
		}
	}
	for _, check := range doc.Catalog.Checks {
		if _, exists := run.Results[check.ID]; !exists {
			t.Errorf("Assemble() results missing catalog check %s", check.ID)
		}
	}
	wantLimitations := []string{"read denied",
		"Omitted results for checks absent from catalog " + rules.CatalogID + " (" + rules.CatalogDate + "): OLD-010, OLD-020"}
	if !slices.Equal(run.Limitations, wantLimitations) {
		t.Errorf("Assemble() limitations = %q, want %q", run.Limitations, wantLimitations)
	}
}

func TestAssembleMergesRunsAndUsesCollectionExtrema(t *testing.T) {
	dir := t.TempDir()
	prodLate := seed(t, dir, "prod-late.json", strings.Replace(clusterFixture,
		`"started":null,"observed":null`, `"started":"2026-12-07T10:00:00Z","observed":"2026-12-07T10:05:00Z"`, 1))
	prodEarly := seed(t, dir, "prod-early.json", `{
		"schemaVersion":"0.3.0","catalog":{"id":"other-pack","date":"2026-10-13"},
		"cluster":{"name":"prod","context":"resumed-context"},"services":[],"tools":[],
		"runs":[{"id":"resume","outcome":"partial","started":"2026-12-07T11:00:00+02:00","observed":null,
			"resumedFrom":"collect","limitations":[],"results":{},"workloads":[]}]
	}`)
	other := seed(t, dir, "other.json", `{
		"schemaVersion":"0.3.0","catalog":{"id":"previous-pack","date":"2026-11-13"},
		"cluster":{"name":"other","context":""},"services":[],"tools":[],
		"runs":[{"id":"collect","outcome":"completed","started":"2026-12-07T09:30:00Z",
			"observed":"2026-12-07T11:15:00Z","limitations":[],"results":{}}]
	}`)

	doc := assemble(t, load(t, prodEarly, other, prodLate))
	if count := len(doc.Clusters); count != 2 {
		t.Fatalf("Assemble() cluster count = %d, want 2", count)
	}
	var clusterOrder []string
	runsByCluster := make(map[string][]string)
	for _, cluster := range doc.Clusters {
		var identity struct{ Name, Context string }
		if err := json.Unmarshal(cluster.Cluster, &identity); err != nil {
			t.Fatal(err)
		}
		clusterOrder = append(clusterOrder, identity.Name)
		for _, run := range cluster.Runs {
			runsByCluster[identity.Name] = append(runsByCluster[identity.Name], run.ID)
			if run.ID == "resume" {
				check, _ := run.Results["MON-020"].(map[string]any)
				resume := map[string]any{
					"resumedFrom": run.ResumedFrom, "observed": run.Observed, "workloads": string(run.Workloads),
					"context": identity.Context, "reason": check["reason"],
				}
				source := "collect"
				want := map[string]any{
					"resumedFrom": &source, "observed": (*string)(nil), "workloads": "[]", "context": "prod-context",
					"reason": `No result for check MON-020 in the run from catalog "other-pack" (2026-10-13)`,
				}
				if !reflect.DeepEqual(resume, want) {
					t.Errorf("Assemble() resumed run metadata = %v, want %v", resume, want)
				}
			}
		}
	}
	if want := []string{"prod", "other"}; !slices.Equal(clusterOrder, want) {
		t.Errorf("Assemble() cluster order = %q, want %q", clusterOrder, want)
	}
	wantRuns := map[string][]string{"prod": {"resume", "collect"}, "other": {"collect"}}
	if !reflect.DeepEqual(runsByCluster, wantRuns) {
		t.Errorf("Assemble() run IDs by cluster = %v, want %v", runsByCluster, wantRuns)
	}
	assertReportInfo(t, doc.Report, "2026-12-07T11:00:00+02:00", "2026-12-07T11:15:00Z")
}

func TestAssembleKeepsVerificationTargetsWhenMerging(t *testing.T) {
	dir := t.TempDir()
	reader := seed(t, dir, "reader.json", strings.Replace(clusterFixture,
		`"started":null,"observed":null`, `"started":"2026-12-07T09:00:00Z","observed":"2026-12-07T09:05:00Z"`, 1))
	admin := seed(t, dir, "admin.json", `{
		"schemaVersion":"0.3.0","catalog":{"id":"previous-pack","date":"2026-11-13"},
		"cluster":{"name":"prod","context":"admin"},"services":[],"tools":[],
		"runs":[{"id":"admin","outcome":"completed","started":"2026-12-07T10:00:00Z","observed":"2026-12-07T10:05:00Z",
			"verificationTarget":{"context":"admin","connection":{"kubeconfigFromEnv":true,"flags":["as","as-group","as-uid"]}},
			"limitations":[],"results":{}}]
	}`)
	unnamed := seed(t, dir, "unnamed.json", `{
		"schemaVersion":"0.3.0","catalog":{"id":"previous-pack","date":"2026-11-13"},
		"cluster":{"name":"prod","context":"shared"},"services":[],"tools":[],
		"runs":[{"id":"unnamed","outcome":"completed","started":"2026-12-07T08:00:00Z","observed":"2026-12-07T08:05:00Z",
			"verificationTarget":{"context":""},"limitations":[],"results":{}}]
	}`)

	doc := assemble(t, load(t, admin, reader, unnamed))
	got := make(map[string]*result.VerificationTarget)
	for _, run := range doc.Clusters[0].Runs {
		got[run.ID] = run.VerificationTarget
	}
	want := map[string]*result.VerificationTarget{
		"collect": {Context: "prod-context"},
		"admin": {Context: "admin", Connection: &target.ConnectionPrerequisites{
			KubeconfigFromEnv: true, Flags: []string{"as", "as-group", "as-uid"},
		}},
		"unnamed": {},
	}
	for id, target := range want {
		if !reflect.DeepEqual(got[id], target) {
			actualJSON, _ := json.Marshal(got[id])
			expectedJSON, _ := json.Marshal(target)
			t.Errorf("Assemble() verification target for %q = %s, want %s", id, actualJSON, expectedJSON)
		}
	}
}

func TestAssembleDoesNotInferVerificationTargetsFromAMergedLegacyResult(t *testing.T) {
	file := seed(t, t.TempDir(), "merged.json", `{
		"schemaVersion":"0.3.0","catalog":{"id":"previous-pack","date":"2026-11-13"},
		"cluster":{"name":"prod","context":"shared"},"services":[],"tools":[],
		"runs":[
			{"id":"older","outcome":"completed","started":null,"observed":null,"limitations":[],"results":{}},
			{"id":"newer","outcome":"completed","started":null,"observed":null,"limitations":[],"results":{}},
			{"id":"reader","outcome":"completed","started":null,"observed":null,"limitations":[],"results":{},
				"verificationTarget":{"context":"reader","explicitKubeconfig":true}}
		]
	}`)
	doc := assemble(t, load(t, file))
	targets := make(map[string]*result.VerificationTarget)
	for _, run := range doc.Clusters[0].Runs {
		targets[run.ID] = run.VerificationTarget
	}
	for id, want := range map[string]result.VerificationTarget{
		"older":  {},
		"newer":  {},
		"reader": {Context: "reader", ExplicitKubeconfig: true},
	} {
		if got := targets[id]; got == nil || *got != want {
			t.Errorf("Assemble() verification target for run %q = %+v, want %+v", id, got, want)
		}
	}
}

func TestAssembleReportsBothSourcesOfADuplicateRun(t *testing.T) {
	dir := t.TempDir()
	first := seed(t, dir, "original.json", clusterFixture)
	second := seed(t, dir, "copy.json", clusterFixture)
	_, err := Assemble(load(t, first, second), fixedClock, testRendererVersion)
	requireErrorParts(t, "Assemble", err, `duplicate run "collect" for cluster "prod"`, first, second)
}

func TestAssembleSelectsClusterMetadata(t *testing.T) {
	dir := t.TempDir()
	save := func(id, outcome, started, observed string) string {
		return seed(t, dir, id+".json", fmt.Sprintf(`{
			"schemaVersion":"0.3.0","catalog":{"id":%[1]q,"date":"2026-11-13"},
			"cluster":{"name":"prod","context":%[1]q},
			"services":[{"namespace":"apps","name":%[1]q}],
			"tools":[{"tool":%[1]q,"signal":"metrics","limitation":"no URL"}],
			"runs":[{"id":%[1]q,"outcome":%[2]q,"started":%[3]s,"observed":%[4]s,"limitations":[],
				"results":{"MON-010":{"status":"ok","value":"installed"}}}]
		}`, id, outcome, started, observed))
	}
	old := save("old", "completed", `"2026-12-07T10:00:00Z"`, `"2026-12-07T12:05:00+02:00"`)
	newer := save("new", "interrupted", `"2026-12-07T09:59:00Z"`, `"2026-12-07T10:06:00Z"`)
	partial := save("partial", "partial", `"2026-12-07T09:58:00Z"`, `"2026-12-07T10:07:00Z"`)
	failed := save("failed", "failed", `"2026-12-07T10:04:00Z"`, `"2026-12-07T10:30:00Z"`)
	unobserved := save("unobserved", "completed", `"2026-12-07T10:10:00Z"`, "null")
	tied := save("tied", "partial", `"2026-12-07T10:02:00Z"`, `"2026-12-07T12:06:00+02:00"`)
	pending := save("pending", "not_started", "null", "null")
	otherPending := save("other-pending", "not_started", "null", "null")
	for _, tt := range []struct {
		name  string
		paths []string
		want  string
	}{
		{"older observation first", []string{old, newer}, "new"},
		{"newer observation first", []string{newer, old}, "new"},
		{"partial run has latest usable observation", []string{failed, newer, partial}, "partial"},
		{"completed run has latest usable observation", []string{failed, old, unobserved}, "old"},
		{"equal observations favor the first input", []string{newer, tied}, "new"},
		{"fallback uses latest start", []string{pending, failed, unobserved}, "unobserved"},
		{"fallback without start times uses the first input", []string{pending, otherPending}, "pending"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := assemble(t, load(t, tt.paths...))
			if len(doc.Clusters) != 1 {
				t.Fatalf("Assemble() cluster count = %d, want 1", len(doc.Clusters))
			}
			cluster := doc.Clusters[0]
			var identity struct{ Context string }
			type service struct{ Namespace, Name string }
			var services []service
			var tools []struct{ Tool string }
			if err := json.Unmarshal(cluster.Cluster, &identity); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(cluster.Services, &services); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(cluster.Tools, &tools); err != nil {
				t.Fatal(err)
			}
			if identity.Context != tt.want {
				t.Errorf("Assemble() cluster context = %q, want %q", identity.Context, tt.want)
			}
			if want := []service{{"apps", tt.want}}; !slices.Equal(services, want) {
				t.Errorf("Assemble() cluster services = %+v, want %+v", services, want)
			}
			if len(tools) != 1 || tools[0].Tool != tt.want {
				t.Errorf("Assemble() cluster tools = %+v, want one tool named %q", tools, tt.want)
			}
			if cluster.Catalog.ID != tt.want {
				t.Errorf("Assemble() cluster catalog ID = %q, want %q", cluster.Catalog.ID, tt.want)
			}
		})
	}
}

func TestAssembleRejectsAnInvalidReport(t *testing.T) {
	inputs := load(t, seed(t, t.TempDir(), "run.json", clusterFixture))
	inputs[0].doc.SchemaVersion = "0.2.0"

	report, err := Assemble(inputs, fixedClock, testRendererVersion)
	if report.data != nil {
		t.Errorf("Assemble() returned a %d-byte report, want no report", len(report.data))
	}
	requireErrorParts(t, "Assemble", err, "validate report:", "/clusters/0/schemaVersion")
}

func TestAssembleFallsBackToGenerationTimeForEachMissingBound(t *testing.T) {
	const generated = "2026-12-07T12:00:00Z"
	for _, tt := range []struct {
		name, times, start, end string
	}{
		{"both times null", `"started":null,"observed":null`, generated, generated},
		{"only observation present", `"started":null,"observed":"2026-12-07T10:03:00Z"`, generated, "2026-12-07T10:03:00Z"},
		{"only start present", `"started":"2026-12-07T10:00:00Z","observed":null`, "2026-12-07T10:00:00Z", generated},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := strings.Replace(clusterFixture, `"started":null,"observed":null`, tt.times, 1)
			doc := assemble(t, load(t, seed(t, t.TempDir(), "run.json", input)))
			assertReportInfo(t, doc.Report, tt.start, tt.end)
		})
	}
}

func TestAssembleUsesGenerationTimeForAnEmptyFleet(t *testing.T) {
	doc := assemble(t, nil)
	assertReportInfo(t, doc.Report, "2026-12-07T12:00:00Z", "2026-12-07T12:00:00Z")
	if doc.Clusters == nil || len(doc.Clusters) != 0 {
		t.Errorf("Assemble(nil) clusters = %#v, want an empty array", doc.Clusters)
	}
}

func TestAssemblePreservesLeapSecondsAndSubNanosecondPrecision(t *testing.T) {
	dir := t.TempDir()
	leap := seed(t, dir, "leap.json", strings.NewReplacer(
		`"started":null`, `"started":"2026-12-31t23:59:59.9999999992z"`,
		`"observed":null`, `"observed":"2026-12-31T23:59:60Z"`,
	).Replace(clusterFixture))
	earlier := seed(t, dir, "earlier.json", strings.NewReplacer(
		`"id":"collect"`, `"id":"earlier"`,
		`"started":null`, `"started":"2026-12-31T23:59:59.9999999991Z"`,
		`"observed":null`, `"observed":"2026-12-31T23:59:59.9999999999Z"`,
	).Replace(clusterFixture))

	doc := assemble(t, load(t, leap, earlier))
	assertReportInfo(t, doc.Report, "2026-12-31T23:59:59.9999999991Z", "2026-12-31T23:59:60Z")
}

const testRendererVersion = "v0.0.0-report-test"

func fixedClock() time.Time {
	return time.Date(2026, 12, 7, 13, 0, 0, 0, time.FixedZone("UTC+1", 3600))
}

func assemble(t *testing.T, inputs []Input) document {
	t.Helper()
	return decodeReport(t, buildReport(t, inputs).data)
}

func decodeReport(t *testing.T, data []byte) document {
	t.Helper()
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode report JSON: %v", err)
	}
	return doc
}

func onlyRun(t *testing.T, doc document) run {
	t.Helper()
	if count := len(doc.Clusters); count != 1 {
		t.Fatalf("report cluster count = %d, want 1", count)
	}
	if count := len(doc.Clusters[0].Runs); count != 1 {
		t.Fatalf("report run count = %d, want 1", count)
	}
	return doc.Clusters[0].Runs[0]
}

func assertReportInfo(t *testing.T, got reportInfo, start, end string) {
	t.Helper()
	want := reportInfo{
		GeneratedAt: fixedClock().UTC(), RendererVersion: testRendererVersion,
		CollectionStart: start, CollectionEnd: end,
	}
	if got != want {
		t.Errorf("Assemble() report metadata = %+v, want %+v", got, want)
	}
}
