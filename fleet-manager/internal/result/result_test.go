package result_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestBuildWritesCallerMetadataAndRequiredArrays(t *testing.T) {
	in := resultInput()
	in.Cluster = "production"
	in.Context = "prod-context"
	in.VerificationTarget = result.VerificationTarget{Context: "prod-context", ExplicitKubeconfig: true}
	in.Snapshot.Cluster = "snapshot-name"
	in.Run.Outcome = "partial"
	in.Results["MON-010"] = evaluate.Result{
		Status: "ok", Value: "installed",
		Evidence: []evaluate.Evidence{{
			Resource: "v1/services", Namespace: "monitoring", Name: "operator",
			Field: "spec.ports[0].port", Value: json.Number("9007199254740993"),
		}},
	}

	got := resultJSON(t, build(t, in))
	want := `{
		"schemaVersion": "0.3.0",
		"catalog": {"id": "test-pack", "date": "2026-12-07"},
		"cluster": {"name": "production", "context": "prod-context"},
		"services": [],
		"tools": [],
		"runs": [{
			"id": "run-1",
			"verificationTarget": {"context": "prod-context", "explicitKubeconfig": true},
			"outcome": "partial",
			"started": "2026-12-07T08:30:00Z",
			"observed": "2026-12-07T08:30:04.25Z",
			"limitations": [],
			"results": {"MON-010": {
				"status": "ok",
				"value": "installed",
				"evidence": [{
					"resource": "v1/services", "namespace": "monitoring", "name": "operator",
					"field": "spec.ports[0].port", "value": 9007199254740993
				}]
			}}
		}]
	}`
	assertResultJSON(t, got, want)
}

func TestBuildDefaultsClusterNameToContext(t *testing.T) {
	in := resultInput()
	in.Cluster = ""
	in.Context = "staging"
	got := build(t, in).Cluster
	if got.Name != "staging" || got.Context != "staging" {
		t.Errorf("Build with empty cluster name and context %q gave cluster %+v, want name and context %q",
			in.Context, got, "staging")
	}
}

func TestBuildIncludesCountsOnlyFromSuccessfulClusterReads(t *testing.T) {
	items := []any{map[string]any{"metadata": map[string]any{"name": "first"}},
		map[string]any{"metadata": map[string]any{"name": "second"}}}
	for _, test := range []struct {
		name  string
		entry snapshot.Entry
		want  string
	}{
		{"populated cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: items},
		}, "2"},
		{"empty cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{}},
		}, "0"},
		{"forbidden cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Forbidden},
		}, ""},
		{"unsupported cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Unsupported},
		}, ""},
		{"failed cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Failed},
		}, ""},
		{"uncollected cluster list", snapshot.Entry{
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.NotCollected},
		}, ""},
		{"successful namespace list", snapshot.Entry{
			Scope: snapshot.Namespaces, Namespaces: map[string]snapshot.Read{"monitoring": {Outcome: snapshot.OK, Items: items}},
		}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, counts := range []struct{ resource, field, other string }{
				{"v1/nodes", "nodeCount", "namespaceCount"},
				{"v1/namespaces", "namespaceCount", "nodeCount"},
			} {
				t.Run(counts.field, func(t *testing.T) {
					in := resultInput()
					in.Snapshot.Kubernetes = map[string]snapshot.Entry{counts.resource: test.entry}
					data := resultJSON(t, build(t, in).Cluster)
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(data, &fields); err != nil {
						t.Fatalf("decode cluster %s: %v", data, err)
					}
					if got := string(fields[counts.field]); got != test.want {
						t.Errorf("Build with %s read serializes %s as %q, want %q (empty means omitted)",
							counts.resource, counts.field, got, test.want)
					}
					if other, present := fields[counts.other]; present {
						t.Errorf("Build with %s read serializes %s as %s, want it omitted",
							counts.resource, counts.other, other)
					}
				})
			}
		})
	}
}

func TestBuildDeduplicatesNamedServicesFromServiceChecks(t *testing.T) {
	in := resultInput()
	in.Catalog.Checks = []catalog.Check{
		{ID: "MON-052", Scope: "service", Node: "applications.infrastructure.postgresql"},
		{ID: "MON-050", Scope: "service"}, {ID: "MON-051", Scope: "service"}, {ID: "MON-010", Scope: "cluster"},
	}
	in.Snapshot.Kubernetes = map[string]snapshot.Entry{
		"v1/services": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK, Items: []any{
			map[string]any{"metadata": map[string]any{"namespace": "apps", "name": "unmonitored"}},
		}}},
	}
	in.Results = map[string]evaluate.Result{
		"MON-052": {Status: "ok", Value: "scraped", Services: []evaluate.ServiceResult{
			serviceVerdict("postgres", "patroni-services", "postgres/monitor"),
		}},
		"MON-050": {Status: "ok", Value: "wired", Services: []evaluate.ServiceResult{
			serviceVerdict("monitoring", "demo", "monitoring/prom"),
			serviceVerdict("apps", "demo", "monitoring/prom"),
			serviceVerdict("apps", "demo", "monitoring/vm"),
			{Namespace: "apps", Monitor: "monitoring/no-target", Status: "problem", Value: "no Service"},
		}},
		"MON-051": {Status: "ok", Value: "wired", Services: []evaluate.ServiceResult{
			serviceVerdict("apps", "demo", "monitoring/other"),
			serviceVerdict("apps", "api", "monitoring/other"),
		}},
		"MON-010": {Status: "ok", Value: "installed", Services: []evaluate.ServiceResult{
			serviceVerdict("apps", "from-cluster-check", "monitoring/prom"),
		}},
	}
	doc := build(t, in)
	want := []result.Service{
		{Namespace: "apps", Name: "api"},
		{Namespace: "apps", Name: "demo"},
		{Namespace: "monitoring", Name: "demo"},
	}
	if !slices.Equal(doc.Services, want) {
		t.Errorf("Build services = %+v, want %+v", doc.Services, want)
	}
}

func TestBuildListsLimitationsPerUnavailableRead(t *testing.T) {
	in := resultInput()
	in.Snapshot.Kubernetes = map[string]snapshot.Entry{
		"apps/v1/deployments": {
			Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Forbidden},
			Namespaces: map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.Failed, Error: "HTTP 500\nretry failed"},
				"tracing":    {Outcome: snapshot.OK},
			},
		},
		"v1/nodes": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Unsupported}},
		"v1/pods": {Scope: snapshot.Namespaces, Namespaces: map[string]snapshot.Read{
			"staging": {Outcome: snapshot.Forbidden, Error: "HTTP 403\naccess denied"},
			"prod":    {Outcome: snapshot.Forbidden, Error: "HTTP 403\naccess denied"},
			"dev":     {Outcome: snapshot.OK},
		}},
		"v1/services": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}},
		"v1/secrets":  {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.NotCollected}},
		"v1/events":   {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Failed, Error: "HTTP 500"}},
	}
	in.Results["MON-010"] = evaluate.Result{Status: "limitation", Value: "unknown", Reason: "rule result is invalid"}

	run := build(t, in).Runs[0]
	want := []string{
		"apps/v1/deployments (forbidden)",
		`apps/v1/deployments in namespace "monitoring" (failed): HTTP 500 retry failed`,
		"v1/events (failed): HTTP 500",
		"v1/nodes (unsupported)",
		`v1/pods in namespace "prod" (forbidden): HTTP 403 access denied`,
		`v1/pods in namespace "staging" (forbidden): HTTP 403 access denied`,
		"v1/secrets (not_collected)",
	}
	if !slices.Equal(run.Limitations, want) {
		t.Errorf("Build limitations = %q, want %q", run.Limitations, want)
	}
	if run.Outcome != "completed" {
		t.Errorf("Build outcome with an uncollected read = %q, want %q", run.Outcome, "completed")
	}
	if got := run.Results["MON-010"].Reason; got != "rule result is invalid" {
		t.Errorf("Build MON-010 reason = %q, want %q", got, "rule result is invalid")
	}
}

func TestBuildProducesIdenticalJSONAcrossMapIterations(t *testing.T) {
	in := resultInput()
	in.Results["MON-020"] = evaluate.Result{Status: "ok", Value: "installed"}
	in.Results["LOG-002"] = evaluate.Result{Status: "limitation", Value: "unknown"}
	in.Snapshot.Kubernetes = map[string]snapshot.Entry{
		"v1/nodes": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.Failed}},
		"v1/pods": {Scope: snapshot.Namespaces, Namespaces: map[string]snapshot.Read{
			"prod": {Outcome: snapshot.Forbidden},
			"dev":  {Outcome: snapshot.Forbidden},
		}},
		"v1/secrets": {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.NotCollected}},
	}
	want := resultJSON(t, build(t, in))
	for range 20 {
		got := resultJSON(t, build(t, in))
		if !bytes.Equal(got, want) {
			t.Fatalf("Build JSON = %s, want the same bytes as the first build %s", got, want)
		}
	}
}

func TestBuildReportsInvalidCheckStatusAtItsJSONPointer(t *testing.T) {
	in := resultInput()
	in.Results["MON-010"] = evaluate.Result{Status: "invalid", Value: "unknown"}
	got, err := result.Build(in)
	requireSchemaErrorAt(t, err, "/runs/0/results/MON-010/status")
	if got.SchemaVersion != "" || got.Runs != nil {
		t.Errorf("Build with status %q returned document %+v, want a zero ClusterResult", "invalid", got)
	}
}

func resultInput() result.Input {
	started := time.Date(2026, 12, 7, 9, 30, 0, 0, time.FixedZone("local", 3600))
	return result.Input{
		Cluster: "test-cluster",
		Catalog: &catalog.Catalog{
			Catalog: catalog.Identity{ID: "test-pack", Date: "2026-12-07"},
			Checks:  []catalog.Check{{ID: "MON-010", Scope: "cluster"}},
		},
		Results: map[string]evaluate.Result{"MON-010": {Status: "ok", Value: "installed"}},
		Run: result.RunInfo{
			ID: "run-1", Outcome: "completed", Started: started, Observed: started.Add(4250 * time.Millisecond),
		},
	}
}

func serviceVerdict(namespace, name, monitor string) evaluate.ServiceResult {
	return evaluate.ServiceResult{Namespace: namespace, Name: name, Monitor: monitor, Status: "ok", Value: "wired"}
}

func build(t *testing.T, in result.Input) result.ClusterResult {
	t.Helper()
	got, err := result.Build(in)
	if err != nil {
		t.Fatalf("Build for cluster %q and run %q: %v", in.Cluster, in.Run.ID, err)
	}
	return got
}

func resultJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode result JSON from %+v: %v", value, err)
	}
	return data
}

func assertResultJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotDoc, wantDoc map[string]any
	if err := jsondiff.Decode(got, &gotDoc); err != nil {
		t.Fatalf("decode output %s: %v", got, err)
	}
	if err := jsondiff.Decode([]byte(want), &wantDoc); err != nil {
		t.Fatalf("decode expected output %s: %v", want, err)
	}
	for _, difference := range jsondiff.Compare(wantDoc, gotDoc) {
		t.Error(difference)
	}
}

func requireSchemaErrorAt(t *testing.T, err error, pointer string) {
	t.Helper()
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) || !strings.Contains(validation.Error(), pointer) {
		t.Errorf("error = %v, want a schema violation at %s", err, pointer)
	}
}

func TestBuildIncludesUnavailableNamedReads(t *testing.T) {
	in := resultInput()
	in.Snapshot.Derived = map[string]snapshot.Read{
		snapshot.ScrapeJobs: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "metrics", "secret": "vmagent", "outcome": "forbidden"},
			map[string]any{"namespace": "metrics", "secret": "vmagent-other", "outcome": "failed"},
			map[string]any{"namespace": "metrics", "secret": "vmagent-gone", "outcome": "absent"},
			map[string]any{"namespace": "metrics", "secret": "vmagent-ready", "outcome": "ok"},
		}},
		snapshot.ConsulMonitorSecrets: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "db", "name": "consul", "outcome": "unknown"},
		}},
		snapshot.MongoDBAuth: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "db", "name": "mongo", "outcome": "unavailable"},
		}},
		snapshot.LoggingConfig: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "logs", "workload": "logging-fluentd", "outcome": "forbidden"},
		}},
		snapshot.LoggingForwarderConfig: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "logs", "workload": "forwarder", "outcome": "failed"},
			map[string]any{"namespace": "logs", "workload": "gone", "outcome": "absent"},
		}},
		snapshot.ProfilingConfigs: {Outcome: snapshot.OK, Items: []any{
			map[string]any{"namespace": "profiles", "workload": "alloy", "outcome": "failed"},
			map[string]any{"namespace": "profiles", "workload": "gone", "outcome": "absent"},
			map[string]any{"namespace": "profiles", "workload": "alloy", "forbidden": true},
		}},
	}
	want := []string{
		"ConfigMap for logs/forwarder (failed)",
		"ConfigMap for profiles/alloy (failed)",
		"ConfigMap for profiles/alloy (forbidden)",
		"Secret db/consul (unknown)",
		"Secret db/mongo (unavailable)",
		"Secret for logs/logging-fluentd (forbidden)",
		"Secret metrics/vmagent (forbidden)",
		"Secret metrics/vmagent-other (failed)",
	}
	if got := build(t, in).Runs[0].Limitations; !slices.Equal(got, want) {
		t.Errorf("limitations = %q, want %q", got, want)
	}
}
