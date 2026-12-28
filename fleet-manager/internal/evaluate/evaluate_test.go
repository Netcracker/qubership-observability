package evaluate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/topdown"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

const (
	checkID      = "MON-050"
	ruleFile     = "checks/mon_050/rule.rego"
	peerCheckID  = "MON-049"
	peerRuleFile = "checks/mon_049/rule.rego"
	wired        = `"status": "ok", "value": "selected and structurally wired"`
	service      = `"namespace": "apps", "name": "demo", "monitor": "apps/metrics"`
	workload     = `"namespace": "apps", "kind": "Deployment", "name": "demo"`
	wiredVerdict = "{" + wired + "}"
	unready      = `"status": "problem", "value": "no ready endpoint"`
)

func TestLoadRequiresCatalogFallback(t *testing.T) {
	const description = "checks/mon_050/check.md"
	for _, test := range []struct {
		name        string
		replacement string
	}{
		{"missing unknown", "value: undetermined\n    status: limitation"},
		{"unknown with wrong status", "value: unknown\n    status: problem"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := syntheticPack(t, "result := "+wiredVerdict)
			files[description].Data = bytes.Replace(files[description].Data,
				[]byte("value: unknown\n    status: limitation"), []byte(test.replacement), 1)
			_, err := Load(t.Context(), files, testIdentity, nil)
			if err == nil || !strings.Contains(err.Error(), checkID) ||
				!strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), "limitation") {
				t.Errorf("Load(%s) = %v, want an error naming %s and the required unknown value with status limitation",
					test.name, err, checkID)
			}
		})
	}
}

func TestLoadRejectsInvalidRuleSources(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"malformed source", syntheticSource("result := {"), "rego_parse_error"},
		{"compiler error", syntheticSource("result := unknown_function(1)"), "undefined function unknown_function"},
		{"wrong package", strings.Replace(syntheticSource("result := "+wiredVerdict), "package checks.mon_050", "package checks.another_check", 1),
			"package is data.checks.another_check, want data.checks.mon_050"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := syntheticPack(t, "result := "+wiredVerdict)
			files[ruleFile].Data = []byte(tc.source)
			runner, err := Load(t.Context(), files, testIdentity, nil)
			if runner != nil || err == nil || !strings.Contains(err.Error(), ruleFile) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load(%s) = (%v, %v), want no evaluator and %q in %s", tc.name, runner, err, tc.want, ruleFile)
			}
		})
	}
}

func TestLoadRejectsNondeterministicBuiltins(t *testing.T) {
	for _, builtin := range ast.CapabilitiesForThisVersion().Builtins {
		if !builtin.Nondeterministic {
			continue
		}
		t.Run(builtin.Name, func(t *testing.T) {
			args := make([]string, builtin.Decl.Arity())
			for i := range args {
				args[i] = fmt.Sprintf("input.args[%d]", i)
			}
			body := fmt.Sprintf("result := %s(%s)", builtin.Name, strings.Join(args, ", "))
			_, err := Load(t.Context(), syntheticPack(t, body), testIdentity, nil)
			want := "undefined function " + builtin.Name
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Load(%s) = %v, want error containing %q", body, err, want)
			}
		})
	}
}

func TestRunRejectsRuleDefects(t *testing.T) {
	tests := []struct {
		name   string
		scope  string
		body   string
		reason string
	}{
		{"undefined result", "", "result := input.missing", "did not return one defined result"},
		{"builtin error", "", `default result := ` + wiredVerdict + "\n" +
			`result := ` + wiredVerdict + ` if to_number(input.cluster) > 0`, "eval_builtin_error"},
		{"non-object result", "", `result := ["ok", "selected and structurally wired"]`, "must be an object"},
		{"missing status", "", `result := {"value": "selected and structurally wired"}`, "string status and value"},
		{"unknown value", "", `result := {"status": "ok", "value": "synthetic"}`, "value absent from the catalog"},
		{"wrong status", "", `result := {"status": "problem", "value": "selected and structurally wired"}`, "status that does not match"},
		{"undeclared read", "", `result := {` + wired + `, "reads": ["v1/secrets"]}`, "key outside its declared needs"},
		{"reads is not an array", "", `result := {` + wired + `, "reads": "v1/services"}`, "reads must be an array"},
		{"bad service shape", "", `result := {` + wired + `, "services": [{"name": "demo", ` + wired + `}]}`, "result schema"},
		{"unknown service value", "", `result := {` + wired + `, "services": [{` + service +
			`, "status": "ok", "value": "synthetic"}]}`, "services[0] returned a value absent from the catalog"},
		{"wrong service status", "", `result := {` + wired + `, "services": [{` + service +
			`, "status": "problem", "value": "selected and structurally wired"}]}`, "services[0] used a status that does not match"},
		{"workloads of a service-scoped check", "", `result := {` + wired + `, "workloads": [{` + workload + `, ` + wired + `}]}`,
			"Rule result has workloads, which a check with scope service does not return"},
		{"services of a workload-scoped check", "workload", `result := {` + wired + `, "services": [{` + service + `, ` + wired + `}]}`,
			"Rule result has services, which a check with scope workload does not return"},
		{"services of a cluster-scoped check", "cluster", `result := {` + wired + `, "services": []}`,
			"Rule result has services, which a check with scope cluster does not return"},
		{"workloads of a cluster-scoped check", "cluster", `result := {` + wired + `, "workloads": [{` + workload + `, ` + wired + `}]}`,
			"Rule result has workloads, which a check with scope cluster does not return"},
		{"workloads is not an array", "workload", `result := {` + wired + `, "workloads": {}}`, "Rule result workloads must be an array"},
		{"bad workload shape", "workload", `result := {` + wired + `, "workloads": [{"namespace": "apps", "name": "demo", ` + wired + `}]}`,
			"result schema"},
		{"unknown workload value", "workload", `result := {` + wired + `, "workloads": [{` + workload +
			`, "status": "ok", "value": "synthetic"}]}`, "workloads[0] returned a value absent from the catalog"},
		{"wrong workload status", "workload", `result := {` + wired + `, "workloads": [{` + workload +
			`, "status": "problem", "value": "selected and structurally wired"}]}`, "workloads[0] used a status that does not match"},
		{"undeclared workload read", "workload", `result := {` + wired + `, "workloads": [{` + workload + `, ` + wired +
			`, "reads": ["v1/secrets"]}]}`, "workloads[0] reads contains a key outside its declared needs"},
		{"repeated workload", "workload", `result := {` + unready + `, "workloads": [
			{` + workload + `, ` + unready + `},
			{"namespace": "apps", "kind": "StatefulSet", "name": "demo", ` + wired + `},
			{` + workload + `, ` + wired + `}
		]}`, "rule workloads[2] repeats Deployment apps/demo of workloads[0]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var log bytes.Buffer
			files := syntheticPack(t, test.body)
			if test.scope != "" {
				setScope(files, test.scope)
			}
			runner := loadSynthetic(t, files, slog.New(slog.NewJSONHandler(&log, nil)))
			results, defects := runner.Run(t.Context(), syntheticSnapshot(snapshot.OK))
			got := validResult(t, results, checkID)
			if got.Status != "limitation" || got.Value != "unknown" || !strings.Contains(got.Reason, test.reason) {
				t.Errorf("Run(%s) = %+v, want limitation/unknown with a reason containing %q", test.body, got, test.reason)
			}
			want := []Defect{{CheckID: checkID, Rule: ruleFile, Reason: got.Reason}}
			if !slices.Equal(defects, want) {
				t.Errorf("Run(%s) defects = %+v, want %+v", test.body, defects, want)
			}
			var record map[string]any
			if err := json.Unmarshal(log.Bytes(), &record); err != nil {
				t.Fatalf("Run(%s) log = %q (%v), want one JSON record", test.body, log.String(), err)
			}
			if record["msg"] != "Rule defect" || record["cluster"] != "fixture" || record["check_id"] != checkID ||
				record["rule"] != ruleFile || record["reason"] != got.Reason {
				t.Errorf("Run(%s) log = %v, want rule defect for cluster fixture, check %s, rule %s and reason %q",
					test.body, record, checkID, ruleFile, got.Reason)
			}
		})
	}
}

func TestRunExposesObservationTimeAndDerivedFacts(t *testing.T) {
	runner := loadSynthetic(t, syntheticPack(t, `result := `+wiredVerdict+` if {
		input.observedAt == "2026-12-07T00:00:00.000000123Z"
		input.derived.jobs == {"outcome": "ok", "items": [{"name": "example", "number": 9007199254740993}]}
		input.derived.targets == {"outcome": "forbidden", "items": [], "error": "HTTP 403"}
		not input.derived.profilingConfigs
		not input.derived.consulMonitorSecrets
	}`), nil)
	snap := syntheticSnapshot(snapshot.OK)
	observedAt := time.Date(2026, 12, 7, 0, 0, 0, 123, time.UTC)
	snap.ObservedAt = &observedAt
	snap.Derived = map[string]snapshot.Read{
		"jobs": {Outcome: snapshot.OK, Items: []any{map[string]any{
			"name": "example", "number": json.Number("9007199254740993"),
		}}},
		"targets":                     {Outcome: snapshot.Forbidden, Error: "HTTP 403"},
		snapshot.ProfilingConfigs:     {Outcome: snapshot.OK, Items: []any{}},
		snapshot.ConsulMonitorSecrets: {Outcome: snapshot.OK, Items: []any{}},
	}
	_, defects := runner.Run(t.Context(), snap)
	if len(defects) != 0 {
		t.Errorf("Run() defects = %+v, want none when the Rego input matches the snapshot", defects)
	}
}

func TestRunOmitsEmptyDerivedFactsAndMissingObservationTime(t *testing.T) {
	runner := loadSynthetic(t, syntheticPack(t, `result := `+wiredVerdict+` if {
		not input.observedAt
		not input.derived
	}`), nil)
	for _, test := range []struct {
		name    string
		derived map[string]snapshot.Read
	}{
		{name: "missing derived section"},
		{name: "empty derived section", derived: map[string]snapshot.Read{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			snap := syntheticSnapshot(snapshot.OK)
			snap.Derived = test.derived
			_, defects := runner.Run(t.Context(), snap)
			if len(defects) != 0 {
				t.Errorf("Run() defects = %+v, want none with undefined derived and observedAt", defects)
			}
		})
	}
}

func TestRunForDerivedReadChangeMatchesFullEvaluation(t *testing.T) {
	const legacyKey = "jobs"
	files := syntheticPack(t, `result := `+wiredVerdict+` if {
		input.kubernetes.loggingConfig.outcome == "ok"
		input.derived.jobs.outcome == "ok"
	} else := {"status": "limitation", "value": "unknown", "reason": "unavailable input"}`)
	files[ruleFile].Data = bytes.Replace(files[ruleFile].Data, []byte("#     - resource: v1/nodes"),
		[]byte("#     - derived: loggingConfig"), 1)
	files["checks/mon_049/check.md"] = files["checks/mon_050/check.md"]
	files[peerRuleFile] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(syntheticSource(`result := `+wiredVerdict+` if {
		input.derived.jobs.outcome == "ok"
	} else := {"status": "limitation", "value": "unknown", "reason": "unavailable input"}`), "mon_050", "mon_049"))}
	runner := loadSynthetic(t, files, nil)
	snap := syntheticSnapshot(snapshot.OK)
	snap.Derived = map[string]snapshot.Read{
		legacyKey:              {Outcome: snapshot.OK, Items: []any{}},
		snapshot.LoggingConfig: {Outcome: snapshot.OK, Items: []any{}},
	}
	baseline, defects, changes := runner.RunWithReadChanges(t.Context(), snap)
	if len(defects) != 0 || validResult(t, baseline, checkID).Status != "ok" ||
		validResult(t, baseline, peerCheckID).Status != "ok" {
		t.Fatalf("baseline results = %+v, defects = %+v, want both checks ok", baseline, defects)
	}
	for _, key := range []string{snapshot.LoggingConfig, legacyKey} {
		t.Run(key, func(t *testing.T) {
			denied := snap
			denied.Derived = maps.Clone(snap.Derived)
			denied.Derived[key] = snapshot.Read{Outcome: snapshot.Forbidden}
			want, fullDefects := runner.Run(t.Context(), denied)
			if key == snapshot.LoggingConfig {
				if !reflect.DeepEqual(want[peerCheckID], baseline[peerCheckID]) {
					t.Errorf("undeclared derived denial changed peer: got %+v, baseline %+v", want[peerCheckID], baseline[peerCheckID])
				}
				delete(want, peerCheckID)
			}
			got, gotDefects := changes.RunForDerivedReadChange(t.Context(), denied, key)
			if !reflect.DeepEqual(got, want) || !slices.Equal(gotDefects, fullDefects) {
				t.Errorf("results = %+v, defects = %+v, want %+v and %+v", got, gotDefects, want, fullDefects)
			}
		})
	}
}

func TestRunChecksReadOutcomes(t *testing.T) {
	for _, test := range []struct {
		name    string
		suffix  string
		outcome snapshot.Outcome
		reason  string
	}{
		{"explicit denied read", `, "reads": ["v1/nodes"]`, snapshot.Forbidden, "access denied (HTTP 403) when listing v1/nodes"},
		{"default includes denied need", "", snapshot.Forbidden, "access denied (HTTP 403) when listing v1/nodes"},
		{"default includes omitted need", "", snapshot.NotCollected, "v1/nodes was not collected"},
		{"unsupported read", `, "reads": ["v1/nodes"]`, snapshot.Unsupported, "the cluster does not serve v1/nodes"},
		{"failed read", `, "reads": ["v1/nodes"]`, snapshot.Failed, "the request for v1/nodes failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := "result := {" + wired + `, "installed": true` + test.suffix + "}"
			runner := loadSynthetic(t, syntheticPack(t, body), nil)
			results, defects := runner.Run(t.Context(), syntheticSnapshot(test.outcome))
			got := validResult(t, results, checkID)
			if got.Status != "limitation" || got.Value != "unknown" || got.Reason != test.reason {
				t.Errorf("Run(%s, nodes %s) = %+v, want limitation/unknown with reason %q", body, test.outcome, got, test.reason)
			}
			if got.Installed != nil {
				t.Errorf("installed = %t after read enforcement, want omitted", *got.Installed)
			}
			want := []Defect{{CheckID: checkID, Rule: ruleFile, Reason: test.reason}}
			if !slices.Equal(defects, want) {
				t.Errorf("Run(%s, nodes %s) defects = %+v, want %+v", body, test.outcome, defects, want)
			}
		})
	}
}

func TestRunEnforcesReadsInTheRuleScope(t *testing.T) {
	body := `result := {` + wired + `, "reads": ["apps/v1/deployments"]} if {
		count(input.kubernetes["apps/v1/deployments"].items) <= 1
	}`
	files := syntheticPack(t, body)
	source := strings.Replace(syntheticSource(body), "#     - resource: v1/nodes", `#     - resource: apps/v1/deployments
#       namespaces: anchor:v1/services`, 1)
	files[ruleFile].Data = []byte(source)
	files["checks/mon_049/check.md"] = files["checks/mon_050/check.md"]
	peerSource := strings.ReplaceAll(syntheticSource("result := "+wiredVerdict), "mon_050", "mon_049")
	files[peerRuleFile] = &fstest.MapFile{
		Data: []byte(strings.Replace(peerSource, "#     - resource: v1/services\n", "", 1)),
	}
	runner := loadSynthetic(t, files, nil)

	denied := snapshot.Read{Outcome: snapshot.Forbidden, Items: []any{}}
	object := map[string]any{"metadata": map[string]any{"namespace": "apps", "name": "demo"}}
	snap := snapshot.Snapshot{Cluster: "fixture", Kubernetes: map[string]snapshot.Entry{
		"v1/nodes":    {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{}}},
		"v1/services": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{object}}},
		"apps/v1/deployments": {
			Scope: snapshot.Namespaces,
			Namespaces: map[string]snapshot.Read{
				"apps":  {Outcome: snapshot.OK, Items: []any{object}},
				"other": denied,
			},
		},
	}}
	results, defects, changes := runner.RunWithReadChanges(t.Context(), snap)
	got := validResult(t, results, checkID)
	if got.Status != "ok" || got.Value != "selected and structurally wired" || len(defects) != 0 {
		t.Errorf("Run(deployments forbidden outside apps) = %+v, defects = %v, want wired and no defects", got, defects)
	}

	degraded := snap
	degraded.Kubernetes = maps.Clone(snap.Kubernetes)
	deployments := snap.Kubernetes["apps/v1/deployments"]
	deployments.Namespaces = maps.Clone(deployments.Namespaces)
	deployments.Namespaces["apps"] = denied
	degraded.Kubernetes["apps/v1/deployments"] = deployments
	results, defects = runner.Run(t.Context(), degraded)
	got = validResult(t, results, checkID)
	reason := "access denied (HTTP 403) when listing apps/v1/deployments"
	want := []Defect{{checkID, ruleFile, reason}}
	if got.Status != "limitation" || got.Value != "unknown" || got.Reason != reason || !slices.Equal(defects, want) {
		t.Errorf("Run(deployments forbidden in apps) = %+v, defects = %+v, want limitation/unknown with defects %+v",
			got, defects, want)
	}

	t.Run("a declared read selects the check", func(t *testing.T) {
		selected, selectedDefects := changes.RunForKubernetesReadChange(t.Context(), degraded, "apps/v1/deployments")
		wantResults := map[string]Result{checkID: got}
		if !reflect.DeepEqual(selected, wantResults) || !slices.Equal(selectedDefects, defects) {
			t.Errorf("selected results = %+v, defects = %+v, want results %+v and defects %+v",
				selected, selectedDefects, wantResults, defects)
		}
	})
	t.Run("an anchor selects the check", func(t *testing.T) {
		changed := snap
		changed.Kubernetes = maps.Clone(snap.Kubernetes)
		changed.Kubernetes["v1/services"] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: denied}
		full, fullDefects := runner.Run(t.Context(), changed)
		selected, selectedDefects := changes.RunForKubernetesReadChange(t.Context(), changed, "v1/services")
		wantResult := validResult(t, full, checkID)
		if wantResult.Status != "limitation" {
			t.Errorf("full evaluation after anchor denial = %+v, want a limitation", wantResult)
		}
		wantResults := map[string]Result{checkID: wantResult}
		if !reflect.DeepEqual(selected, wantResults) || !slices.Equal(selectedDefects, fullDefects) {
			t.Errorf("selected results = %+v, defects = %+v, want results %+v and defects %+v",
				selected, selectedDefects, wantResults, fullDefects)
		}
	})
	t.Run("an unrelated read selects no check", func(t *testing.T) {
		selected, selectedDefects := changes.RunForKubernetesReadChange(t.Context(), snap, "v1/configmaps")
		if len(selected) != 0 || len(selectedDefects) != 0 {
			t.Errorf("selected results = %+v, defects = %+v, want both empty", selected, selectedDefects)
		}
	})
}

func TestRunUsesIndependentServiceReads(t *testing.T) {
	const (
		reason       = "access denied (HTTP 403) when listing v1/nodes"
		problemValue = "no ready endpoint"
		wiredValue   = "selected and structurally wired"
	)
	for _, test := range []struct {
		name, cluster, readable, denied string
		wantStatus, wantValue, reason   string
		entryStatus, entryValue         string
	}{
		{"healthy and limited entries", wired, wired, wired, "limitation", "unknown", reason, "ok", wiredValue},
		{"problem and limited entries", unready, unready, wired, "problem", problemValue, "", "problem", problemValue},
		{"only problem depends on denied read", unready, wired, unready, "limitation", "unknown", reason, "ok", wiredValue},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := fmt.Sprintf(`result := {%s,
				"reads": ["v1/services"],
				"services": [
					{%s, %s},
					{"namespace": "apps", "name": "nodes", "monitor": "apps/metrics", %s, "reads": ["v1/nodes"]}
				]
			}`, test.cluster, service, test.readable, test.denied)
			runner := loadSynthetic(t, syntheticPack(t, body), nil)
			results, defects := runner.Run(t.Context(), syntheticSnapshot(snapshot.Forbidden))
			got := validResult(t, results, checkID)
			want := Result{Status: test.wantStatus, Value: test.wantValue, Reason: test.reason,
				reads: []string{"v1/services"}, Services: []ServiceResult{
					{Namespace: "apps", Name: "demo", Monitor: "apps/metrics", Status: test.entryStatus, Value: test.entryValue, reads: []string{"v1/services"}},
					{Namespace: "apps", Name: "nodes", Monitor: "apps/metrics", Status: "limitation", Value: "unknown", Reason: reason, reads: []string{"v1/nodes"}},
				}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Run(%s, nodes forbidden) = %+v, want %+v", test.name, got, want)
			}
			wantDefects := []Defect{{checkID, ruleFile, "Rule services[1]: " + reason}}
			if !slices.Equal(defects, wantDefects) {
				t.Errorf("Run(%s, nodes forbidden) defects = %+v, want %+v", test.name, defects, wantDefects)
			}
		})
	}
}

func TestRunInheritsClusterReadsWhenServiceOmitsReads(t *testing.T) {
	body := `result := {` + wired + `,
		"reads": ["v1/nodes"],
		"services": [
			{` + service + `, ` + wired + `},
			{"namespace": "apps", "name": "explicit-empty", "monitor": "apps/metrics", ` + wired + `, "reads": []}
		]
	}`
	runner := loadSynthetic(t, syntheticPack(t, body), nil)
	results, _ := runner.Run(t.Context(), syntheticSnapshot(snapshot.Forbidden))
	got := validResult(t, results, checkID)
	reason := "access denied (HTTP 403) when listing v1/nodes"
	want := []ServiceResult{
		{Namespace: "apps", Name: "demo", Monitor: "apps/metrics", Status: "limitation", Value: "unknown", Reason: reason, reads: []string{"v1/nodes"}},
		{Namespace: "apps", Name: "explicit-empty", Monitor: "apps/metrics", Status: "ok", Value: "selected and structurally wired", reads: []string{}},
	}
	if got.Status != "limitation" || got.Value != "unknown" || got.Reason != reason ||
		!reflect.DeepEqual(got.Services, want) {
		t.Errorf("Run(%s, nodes forbidden) = %+v, want limitation/unknown with reason %q and services %+v", body, got, reason, want)
	}
}

func TestRunUsesIndependentWorkloadReads(t *testing.T) {
	const (
		reason       = "access denied (HTTP 403) when listing v1/nodes"
		problemValue = "no ready endpoint"
		wiredValue   = "selected and structurally wired"
	)
	for _, test := range []struct {
		name, cluster, readable, denied string
		wantStatus, wantValue, reason   string
		entryStatus, entryValue         string
	}{
		{"healthy and limited entries", wired, wired, wired, "limitation", "unknown", reason, "ok", wiredValue},
		{"problem and limited entries", unready, unready, wired, "problem", problemValue, "", "problem", problemValue},
		{"only problem depends on denied read", unready, wired, unready, "limitation", "unknown", reason, "ok", wiredValue},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := fmt.Sprintf(`result := {%s,
				"reads": ["v1/services"],
				"workloads": [
					{%s, %s},
					{"namespace": "apps", "kind": "DaemonSet", "name": "agent", %s, "reads": ["v1/nodes"]}
				]
			}`, test.cluster, workload, test.readable, test.denied)
			files := syntheticPack(t, body)
			setScope(files, "workload")
			runner := loadSynthetic(t, files, nil)
			results, defects := runner.Run(t.Context(), syntheticSnapshot(snapshot.Forbidden))
			got := validResult(t, results, checkID)
			want := Result{Status: test.wantStatus, Value: test.wantValue, Reason: test.reason,
				reads: []string{"v1/services"}, Workloads: []WorkloadResult{
					{Namespace: "apps", Kind: "Deployment", Name: "demo", Status: test.entryStatus, Value: test.entryValue, reads: []string{"v1/services"}},
					{Namespace: "apps", Kind: "DaemonSet", Name: "agent", Status: "limitation", Value: "unknown", Reason: reason, reads: []string{"v1/nodes"}},
				}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Run(%s, nodes forbidden) = %+v, want %+v", test.name, got, want)
			}
			wantDefects := []Defect{{checkID, ruleFile, "Rule workloads[1]: " + reason}}
			if !slices.Equal(defects, wantDefects) {
				t.Errorf("Run(%s, nodes forbidden) defects = %+v, want %+v", test.name, defects, wantDefects)
			}
		})
	}
}

func TestRunKeepsWorkloadsOfOneNameAndDifferentKinds(t *testing.T) {
	body := `result := {` + wired + `, "workloads": [
		{` + workload + `, ` + wired + `},
		{"namespace": "apps", "kind": "StatefulSet", "name": "demo", ` + wired + `},
		{"namespace": "other", "kind": "Deployment", "name": "demo", ` + wired + `}
	]}`
	files := syntheticPack(t, body)
	setScope(files, "workload")
	results, defects := loadSynthetic(t, files, nil).Run(t.Context(), syntheticSnapshot(snapshot.OK))
	got := validResult(t, results, checkID)
	if got.Status != "ok" || len(got.Workloads) != 3 || len(defects) != 0 {
		t.Errorf("Run(%s) = %+v, defects = %+v, want ok with three workloads and no defects", body, got, defects)
	}
}

func TestRunAllowsRuleLimitationOnUnavailableRead(t *testing.T) {
	body := `result := {"status": "limitation", "value": "unknown", "reason": "Rule could not conclude", "reads": ["v1/nodes"]}`
	runner := loadSynthetic(t, syntheticPack(t, body), nil)
	results, defects := runner.Run(t.Context(), syntheticSnapshot(snapshot.Forbidden))
	got := validResult(t, results, checkID)
	if got.Status != "limitation" || got.Value != "unknown" || got.Reason != "Rule could not conclude" || len(defects) != 0 {
		t.Errorf("Run(%s, nodes forbidden) = %+v, defects = %v, want the rule's limitation/unknown and no defects",
			body, got, defects)
	}
}

type pauseFirstQuery struct{ paused bool }

func (*pauseFirstQuery) Enabled() bool               { return true }
func (*pauseFirstQuery) Config() topdown.TraceConfig { return topdown.TraceConfig{} }
func (p *pauseFirstQuery) TraceEvent(topdown.Event) {
	if !p.paused {
		p.paused = true
		time.Sleep(2 * time.Second)
	}
}

func TestRunDeadlines(t *testing.T) {
	files := syntheticPack(t, "result := "+wiredVerdict)
	files["checks/mon_049/check.md"] = files["checks/mon_050/check.md"]
	files[peerRuleFile] = &fstest.MapFile{
		Data: []byte(strings.ReplaceAll(syntheticSource("result := "+wiredVerdict), "mon_050", "mon_049")),
	}
	runner := loadSynthetic(t, files, nil)
	for _, tc := range []struct {
		name            string
		total, perCheck time.Duration
		wantFast        Result
		wantDefects     []Defect
	}{
		{
			name: "per-check deadline leaves time for next check", total: time.Minute, perCheck: time.Second,
			wantFast:    Result{Status: "ok", Value: "selected and structurally wired", reads: []string{"v1/services", "v1/nodes"}},
			wantDefects: []Defect{{peerCheckID, peerRuleFile, "Rule evaluation timed out"}},
		},
		{
			name: "shared deadline expires before next check", total: time.Second, perCheck: time.Minute,
			wantFast:    Result{Status: "limitation", Value: "unknown", Reason: "Rule evaluation timed out"},
			wantDefects: []Defect{{peerCheckID, peerRuleFile, "Rule evaluation timed out"}, {checkID, ruleFile, "Rule evaluation timed out"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				results, defects := runner.run(t.Context(), syntheticSnapshot(snapshot.OK), tc.total, tc.perCheck,
					snapshot.View, rego.EvalQueryTracer(&pauseFirstQuery{}))
				slow, fast := validResult(t, results, peerCheckID), validResult(t, results, checkID)
				wantSlow := Result{Status: "limitation", Value: "unknown", Reason: "Rule evaluation timed out"}
				if !reflect.DeepEqual(slow, wantSlow) || !reflect.DeepEqual(fast, tc.wantFast) || !slices.Equal(defects, tc.wantDefects) {
					t.Errorf("Run() = %+v and %+v, defects = %+v; want %+v and %+v, defects = %+v",
						slow, fast, defects, wantSlow, tc.wantFast, tc.wantDefects)
				}
			})
		})
	}
}

func TestRunStopsAfterViewReachesDeadline(t *testing.T) {
	runner := sharedReadChecks(t)
	tests := []struct {
		name            string
		total, perCheck time.Duration
		wantViews       []string
		wantConversions int
		wantSecond      Result
		wantDefects     []Defect
	}{
		{
			name: "shared deadline stops both checks", total: time.Second, perCheck: time.Minute,
			wantViews:  []string{"v1/services"},
			wantSecond: Result{Status: "limitation", Value: "unknown", Reason: "Rule evaluation timed out"},
			wantDefects: []Defect{
				{peerCheckID, peerRuleFile, "Rule evaluation timed out"},
				{checkID, ruleFile, "Rule evaluation timed out"},
			},
		},
		{
			name: "per-check deadline leaves the view for the next check", total: time.Minute, perCheck: time.Second,
			wantViews: []string{"v1/services", "v1/nodes"}, wantConversions: 1,
			wantSecond:  Result{Status: "ok", Value: "selected and structurally wired", reads: []string{"v1/services", "v1/nodes"}},
			wantDefects: []Defect{{peerCheckID, peerRuleFile, "Rule evaluation timed out"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var views []string
				var conversions int
				snap := syntheticSnapshot(snapshot.OK)
				snap.Kubernetes["v1/services"] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{
					Outcome: snapshot.OK, Items: []any{marshalItem(func() ([]byte, error) {
						conversions++
						return []byte("{}"), nil
					})},
				}}
				view := func(needs []snapshot.Need, snap snapshot.Snapshot) map[string]any {
					views = append(views, needs[0].Resource)
					if needs[0].Resource == "v1/services" {
						time.Sleep(time.Second + time.Millisecond)
					}
					return snapshot.View(needs, snap)
				}
				results, defects := runner.run(t.Context(), snap, test.total, test.perCheck, view)
				peer, primary := validResult(t, results, peerCheckID), validResult(t, results, checkID)
				wantPeer := Result{Status: "limitation", Value: "unknown", Reason: "Rule evaluation timed out"}
				if !reflect.DeepEqual(peer, wantPeer) || !reflect.DeepEqual(primary, test.wantSecond) || !slices.Equal(defects, test.wantDefects) {
					t.Errorf("Run(%s) = %+v and %+v, defects = %+v, want %+v and %+v, defects = %+v",
						test.name, peer, primary, defects, wantPeer, test.wantSecond, test.wantDefects)
				}
				if !slices.Equal(views, test.wantViews) || conversions != test.wantConversions {
					t.Errorf("Run(%s) built views %v and converted services %d times, want views %v and %d conversions",
						test.name, views, conversions, test.wantViews, test.wantConversions)
				}
			})
		})
	}
}

func TestRunSharesFailedConversion(t *testing.T) {
	runner := sharedReadChecks(t)
	snap := syntheticSnapshot(snapshot.OK)
	var conversions int
	snap.Kubernetes["v1/services"] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{
		Outcome: snapshot.OK, Items: []any{marshalItem(func() ([]byte, error) {
			conversions++
			return nil, errors.New("invalid object")
		})},
	}}
	results, defects := runner.Run(t.Context(), snap)
	const reason = "Cannot convert the read of v1/services to Rego input"
	wantDefects := []Defect{{peerCheckID, peerRuleFile, reason}, {checkID, ruleFile, reason}}
	for _, id := range []string{peerCheckID, checkID} {
		got := validResult(t, results, id)
		want := Result{Status: "limitation", Value: "unknown", Reason: reason}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Run(shared invalid Service object) result %s = %+v, want %+v", id, got, want)
		}
	}
	if !slices.Equal(defects, wantDefects) || conversions != 1 {
		t.Errorf("Run(shared invalid Service object) defects = %+v, conversions = %d, want %+v and one conversion",
			defects, conversions, wantDefects)
	}
}

type marshalItem func() ([]byte, error)

func (item marshalItem) MarshalJSON() ([]byte, error) {
	return item()
}

func sharedReadChecks(t *testing.T) *Evaluator {
	t.Helper()
	body := "result := " + wiredVerdict
	files := syntheticPack(t, body)
	files["checks/mon_049/check.md"] = files["checks/mon_050/check.md"]
	files[peerRuleFile] = &fstest.MapFile{
		Data: []byte(strings.ReplaceAll(syntheticSource(body), "mon_050", "mon_049")),
	}
	return loadSynthetic(t, files, nil)
}

var testIdentity = catalog.Identity{ID: "test-pack", Date: "2026-12-07"}

func loadSynthetic(t *testing.T, files fstest.MapFS, logger *slog.Logger) *Evaluator {
	t.Helper()
	runner, err := Load(t.Context(), files, testIdentity, logger)
	if err != nil {
		t.Fatalf("Load(synthetic pack) = %v, want nil", err)
	}
	return runner
}

func syntheticSource(body string) string {
	return `# METADATA
# custom:
#   needs:
#     - resource: v1/services
#     - resource: v1/nodes
package checks.mon_050

` + body
}

func syntheticPack(t testing.TB, body string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{ruleFile: {Data: []byte(syntheticSource(body))}}
	for _, file := range []string{"nodes.yaml", "checks/mon_050/check.md"} {
		data, err := fs.ReadFile(rules.Embedded(), file)
		if err != nil {
			t.Fatal(err)
		}
		files[file] = &fstest.MapFile{Data: data}
	}
	return files
}

// setScope gives the synthetic check, whose description is MON-050's, another scope.
func setScope(files fstest.MapFS, scope string) {
	description := files["checks/mon_050/check.md"]
	description.Data = bytes.Replace(description.Data, []byte("\nscope: service\n"), []byte("\nscope: "+scope+"\n"), 1)
}

func syntheticSnapshot(nodes snapshot.Outcome) snapshot.Snapshot {
	snap := snapshot.Snapshot{Cluster: "fixture", Kubernetes: map[string]snapshot.Entry{
		"v1/services": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{}}},
		"v1/nodes":    {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: nodes, Items: []any{}}},
	}}
	if nodes == snapshot.NotCollected {
		delete(snap.Kubernetes, "v1/nodes")
	}
	return snap
}

func validResult(t *testing.T, results map[string]Result, id string) Result {
	t.Helper()
	got, found := results[id]
	if !found {
		t.Fatalf("Run results = %+v, want a result for %q", results, id)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal %s result %+v: %v", id, got, err)
	}
	if err := schema.ValidateResult(data); err != nil {
		t.Errorf("ValidateResult(%s) = %v, want nil", data, err)
	}
	return got
}
