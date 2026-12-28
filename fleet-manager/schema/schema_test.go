package schema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	jsonpatch "github.com/evanphx/json-patch/v5"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func TestValidateReport(t *testing.T) {
	report := readFixture(t, "report.json")
	if err := schema.ValidateReport(report); err != nil {
		t.Errorf("ValidateReport(report.json) = %v, want nil", err)
	}
}

func TestValidateReportAcceptsNestedListsAndMixedInlines(t *testing.T) {
	operation := patchOperation{
		Op:   "replace",
		Path: "/catalog/checks/0/summary",
		Value: json.RawMessage(`[
			{"type":"list","ordered":false,"items":[[
				{"type":"paragraph","content":[
					{"type":"link","href":"https://example.com","content":[{"type":"bold","content":[{"type":"text","text":"Documentation"}]}]},
					{"type":"bold","content":[{"type":"link","href":"http://example.com","content":[{"type":"code","text":"kubectl"}]}]}
				]},
				{"type":"list","ordered":true,"items":[[
					{"type":"paragraph","content":[{"type":"text","text":"Find the LoggingService"}]}
				]]}
			]]}
		]`),
	}
	report := patchFixture(t, readFixture(t, "report.json"), operation)
	if err := schema.ValidateReport(report); err != nil {
		t.Errorf("ValidateReport(report.json with summary %s) = %v, want nil", operation.Value, err)
	}
}

func TestValidateReportRejectsInvalidDocuments(t *testing.T) {
	const (
		check       = "/catalog/checks/0"
		paragraph   = check + "/summary/0"
		inline      = paragraph + "/content/0"
		target      = "/clusters/0/runs/0/verificationTarget"
		connection  = target + "/connection"
		results     = "/clusters/0/runs/0/results"
		logEvidence = results + "/LOG-001/evidence/0"
		monService  = results + "/MON-050/services/0"
	)

	tests := []struct {
		name      string
		operation patchOperation
		location  string
		message   string
	}{
		{
			"duplicate connection flag",
			patchOperation{"add", target, json.RawMessage(`{"context":"prod","connection":{"flags":["as","as"]}}`)},
			connection + "/flags", "items at 0 and 1 are equal",
		},
		{
			"connection flag with a value",
			patchOperation{"add", target, json.RawMessage(`{"context":"prod","connection":{"flags":["token=sentinel"]}}`)},
			connection + "/flags/0", "'token=sentinel' does not match pattern",
		},
		{
			"unexpected connection value",
			patchOperation{"add", target, json.RawMessage(`{"context":"prod","connection":{"token":"sentinel"}}`)},
			connection, "additional properties 'token' not allowed",
		},
		{
			"proxy environment variable with a value",
			patchOperation{"add", target, json.RawMessage(`{"context":"prod","connection":{"proxyEnvironment":["HTTPS_PROXY=sentinel"]}}`)},
			connection + "/proxyEnvironment/0", "value must be one of",
		},
		{
			"legacy commands field",
			patchOperation{"add", check + "/commands", json.RawMessage(`[]`)},
			check, "additional properties 'commands' not allowed",
		},
		{
			"legacy report schema version",
			patchOperation{"replace", "/schemaVersion", json.RawMessage(`"0.2.0"`)},
			"/schemaVersion", "value must be",
		},
		{
			"legacy catalog schema version",
			patchOperation{"replace", "/catalog/schemaVersion", json.RawMessage(`"0.2.0"`)},
			"/catalog/schemaVersion", "value must be",
		},
		{
			"unknown block type",
			patchOperation{"replace", paragraph + "/type", json.RawMessage(`"heading"`)},
			paragraph + "/type", "value must be",
		},
		{
			"javascript link",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"link","href":"javascript:void(0)","content":[{"type":"text","text":"Open"}]}`)},
			inline + "/href", "'javascript:void(0)' does not match pattern",
		},
		{
			"bold inside bold",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"bold","content":[{"type":"bold","content":[{"type":"text","text":"Installed"}]}]}`)},
			inline + "/content/0", "'oneOf' failed",
		},
		{
			"link inside link",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"link","href":"https://example.com","content":[{"type":"link","href":"https://example.net","content":[{"type":"text","text":"Open"}]}]}`)},
			inline + "/content/0", "'oneOf' failed",
		},
		{
			"bold inside a bold link",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"bold","content":[{"type":"link","href":"https://example.com","content":[{"type":"bold","content":[{"type":"text","text":"Installed"}]}]}]}`)},
			inline + "/content/0/content/0/type", "value must be one of",
		},
		{
			"link inside a bold child of a link",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"link","href":"https://example.com","content":[{"type":"bold","content":[{"type":"link","href":"https://example.net","content":[{"type":"text","text":"Open"}]}]}]}`)},
			inline + "/content/0/content/0/type", "value must be one of",
		},
		{
			"empty text field",
			patchOperation{"replace", check + "/limits", json.RawMessage(`[]`)},
			check + "/limits", "minItems: got 0, want 1",
		},
		{
			"empty paragraph content",
			patchOperation{"replace", paragraph + "/content", json.RawMessage(`[]`)},
			paragraph + "/content", "minItems: got 0, want 1",
		},
		{
			"empty list items",
			patchOperation{"replace", paragraph, json.RawMessage(`{"type":"list","ordered":false,"items":[]}`)},
			paragraph + "/items", "minItems: got 0, want 1",
		},
		{
			"empty list item",
			patchOperation{"replace", paragraph, json.RawMessage(`{"type":"list","ordered":false,"items":[[]]}`)},
			paragraph + "/items/0", "minItems: got 0, want 1",
		},
		{
			"empty inline code",
			patchOperation{"replace", paragraph + "/content/1/text", json.RawMessage(`""`)},
			paragraph + "/content/1/text", "minLength: got 0, want 1",
		},
		{
			"evidence without resource",
			patchOperation{"remove", logEvidence + "/resource", nil},
			logEvidence, "missing property 'resource'",
		},
		{
			"evidence resource is not a snapshot key",
			patchOperation{"replace", logEvidence + "/resource", json.RawMessage(`"loggingservices"`)},
			logEvidence + "/resource", "'loggingservices' does not match pattern",
		},
		{
			"service without monitor",
			patchOperation{"remove", monService + "/monitor", nil},
			monService, "missing property 'monitor'",
		},
		{
			"run-level workloads",
			patchOperation{"add", "/clusters/0/runs/0/workloads", json.RawMessage(
				`[{"namespace":"monitoring","kind":"Deployment","name":"vmagent","ready":1,"desired":1}]`)},
			"/clusters/0/runs/0", "additional properties 'workloads' not allowed",
		},

		{
			"check without summary",
			patchOperation{"remove", check + "/summary", nil},
			check, "missing property 'summary'",
		},
		{
			"check without steps",
			patchOperation{"remove", check + "/steps", nil},
			check, "missing property 'steps'",
		},
		{
			"check without values",
			patchOperation{"remove", check + "/values", nil},
			check, "missing property 'values'",
		},
		{
			"check without limits",
			patchOperation{"remove", check + "/limits", nil},
			check, "missing property 'limits'",
		},
		{
			"check without rule",
			patchOperation{"remove", check + "/rule", nil},
			check, "missing property 'rule'",
		},
		{
			"check without sources",
			patchOperation{"remove", check + "/sources", nil},
			check, "missing property 'sources'",
		},
		{
			"step without title",
			patchOperation{"remove", check + "/steps/0/title", nil},
			check + "/steps/0", "missing property 'title'",
		},
		{
			"step without command",
			patchOperation{"remove", check + "/steps/0/command", nil},
			check + "/steps/0", "missing property 'command'",
		},
		{
			"step without shows",
			patchOperation{"remove", check + "/steps/0/shows", nil},
			check + "/steps/0", "missing property 'shows'",
		},
		{
			"value without when",
			patchOperation{"remove", check + "/values/0/when", nil},
			check + "/values/0", "missing property 'when'",
		},
		{
			"value without meaning",
			patchOperation{"remove", check + "/values/0/meaning", nil},
			check + "/values/0", "missing property 'meaning'",
		},
		{
			"rule without source",
			patchOperation{"remove", check + "/rule/source", nil},
			check + "/rule", "missing property 'source'",
		},
		{
			"summary as a Markdown string",
			patchOperation{"replace", check + "/summary", json.RawMessage(`"Which log collectors run."`)},
			check + "/summary", "got string, want array",
		},
		{
			"limits as a Markdown string",
			patchOperation{"replace", check + "/limits", json.RawMessage(`"Which log collectors run."`)},
			check + "/limits", "got string, want array",
		},
		{
			"step shows as a Markdown string",
			patchOperation{"replace", check + "/steps/0/shows", json.RawMessage(`"Which log collectors run."`)},
			check + "/steps/0/shows", "got string, want array",
		},
		{
			"value when as a Markdown string",
			patchOperation{"replace", check + "/values/0/when", json.RawMessage(`"Which log collectors run."`)},
			check + "/values/0/when", "got string, want array",
		},
		{
			"value meaning as a Markdown string",
			patchOperation{"replace", check + "/values/0/meaning", json.RawMessage(`"Which log collectors run."`)},
			check + "/values/0/meaning", "got string, want array",
		},
		{
			"rule as a string",
			patchOperation{"replace", check + "/rule", json.RawMessage(`"Deployment env proves startup creation was skipped."`)},
			check + "/rule", "got string, want object",
		},
		{
			"rule file with a parent directory",
			patchOperation{"replace", check + "/rule/file", json.RawMessage(`"../rules/checks/log_001/rule.rego"`)},
			check + "/rule/file", "'not' failed",
		},
		{
			"rule file with an absolute path",
			patchOperation{"replace", check + "/rule/file", json.RawMessage(`"/checks/log_001/rule.rego"`)},
			check + "/rule/file", "'/checks/log_001/rule.rego' does not match pattern",
		},
		{
			"rule file with a current directory segment",
			patchOperation{"replace", check + "/rule/file", json.RawMessage(`"checks/./log_001/rule.rego"`)},
			check + "/rule/file", "'not' failed",
		},
		{
			"legacy repository field",
			patchOperation{"add", check + "/repository", json.RawMessage(`"Netcracker/qubership-logging-operator"`)},
			check, "additional properties 'repository' not allowed",
		},
		{
			"legacy chart field",
			patchOperation{"add", check + "/chart", json.RawMessage(`"qubership-logging-operator"`)},
			check, "additional properties 'chart' not allowed",
		},
		{
			"legacy setting field",
			patchOperation{"add", check + "/setting", json.RawMessage(`"values.yaml"`)},
			check, "additional properties 'setting' not allowed",
		},
		{
			"legacy valueType field",
			patchOperation{"add", check + "/valueType", json.RawMessage(`"enum"`)},
			check, "additional properties 'valueType' not allowed",
		},
		{
			"legacy expected field",
			patchOperation{"add", check + "/expected", json.RawMessage(`"FluentD"`)},
			check, "additional properties 'expected' not allowed",
		},
		{
			"legacy evidence field",
			patchOperation{"add", check + "/evidence", json.RawMessage(`"LoggingService spec"`)},
			check, "additional properties 'evidence' not allowed",
		},
		{
			"legacy document field",
			patchOperation{"add", check + "/document", json.RawMessage(`"LOG-001.md"`)},
			check, "additional properties 'document' not allowed",
		},
		{
			"empty bold content",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"bold","content":[]}`)},
			inline, "'oneOf' failed",
		},
		{
			"empty link content",
			patchOperation{"replace", inline, json.RawMessage(`{"type":"link","href":"https://example.com","content":[]}`)},
			inline, "'oneOf' failed",
		},
		{
			"monitor empty",
			patchOperation{"replace", monService + "/monitor", json.RawMessage(`""`)},
			monService + "/monitor", "'' does not match pattern '^[^/]+/[^/]+$'",
		},
		{
			"monitor without a name",
			patchOperation{"replace", monService + "/monitor", json.RawMessage(`"monitoring"`)},
			monService + "/monitor", "'monitoring' does not match pattern '^[^/]+/[^/]+$'",
		},
		{
			"monitor with three segments",
			patchOperation{"replace", monService + "/monitor", json.RawMessage(`"monitoring/a/b"`)},
			monService + "/monitor", "'monitoring/a/b' does not match pattern '^[^/]+/[^/]+$'",
		},
		{
			"service evidence without resource",
			patchOperation{"add", monService + "/evidence", json.RawMessage(`[{"namespace":"apps","name":"example-app","field":"spec.selector","value":{}}]`)},
			monService + "/evidence/0", "missing property 'resource'",
		},
		{
			"absent evidence with a value",
			patchOperation{"replace", logEvidence, json.RawMessage(`{"resource":"logging.netcracker.com/v1/loggingservices","namespace":"logging","name":"","field":"","value":true}`)},
			logEvidence + "/value", "value must be",
		},
		{
			"absent evidence with a field",
			patchOperation{"replace", logEvidence, json.RawMessage(`{"resource":"logging.netcracker.com/v1/loggingservices","namespace":"logging","name":"","field":"spec.fluentd","value":"none"}`)},
			logEvidence + "/field", "value must be",
		},
	}

	report := readFixture(t, "report.json")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := patchFixture(t, report, tt.operation)
			err := schema.ValidateReport(doc)
			want := "at '" + tt.location + "': " + tt.message
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("ValidateReport(report.json with %s %s %s) = %v, want error containing %q",
					tt.operation.Op, tt.operation.Path, tt.operation.Value, err, want)
			}
		})
	}
}

func TestValidateReportAcceptsEvidenceForms(t *testing.T) {
	const logEvidence = "/clusters/0/runs/0/results/LOG-001/evidence/0"
	tests := []struct {
		name  string
		entry string
	}{
		{"absent object", `{"resource":"apps/v1/daemonsets","namespace":"logging","name":"","field":"","value":"none"}`},
		{"existing object", `{"resource":"operator.victoriametrics.com/v1beta1/vmagents","namespace":"monitoring","name":"k8s","field":"","value":"exists"}`},
		{"object value", `{"resource":"monitoring.coreos.com/v1/podmonitors","namespace":"monitoring","name":"monitoring-operator","field":"spec.selector","value":{"matchLabels":{"app":"operator"}}}`},
	}
	report := readFixture(t, "report.json")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := patchFixture(t, report, patchOperation{"replace", logEvidence, json.RawMessage(tt.entry)})
			if err := schema.ValidateReport(doc); err != nil {
				t.Errorf("ValidateReport(report.json with evidence %s) = %v, want nil", tt.entry, err)
			}
		})
	}
}

func TestValidateClusterResult(t *testing.T) {
	doc := readFixture(t, "cluster-result.json")
	if err := schema.ValidateClusterResult(doc); err != nil {
		t.Errorf("ValidateClusterResult(cluster-result.json) = %v, want nil", err)
	}
}

func TestValidateClusterResultRejectsLegacyVersion(t *testing.T) {
	operation := patchOperation{"replace", "/schemaVersion", json.RawMessage(`"0.2.0"`)}
	doc := patchFixture(t, readFixture(t, "cluster-result.json"), operation)
	err := schema.ValidateClusterResult(doc)
	want := "at '/schemaVersion': value must be"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("ValidateClusterResult(cluster-result.json with schemaVersion %s) = %v, want error containing %q",
			operation.Value, err, want)
	}
}

func TestValidateProgramVersionFields(t *testing.T) {
	for _, field := range []struct {
		validator, fixture, path string
		validate                 func([]byte) error
	}{
		{"ValidateClusterResult", "cluster-result.json", "/runs/0/collectorVersion", schema.ValidateClusterResult},
		{"ValidateReport", "report.json", "/report/rendererVersion", schema.ValidateReport},
		{"ValidateReport", "report.json", "/clusters/0/runs/0/collectorVersion", schema.ValidateReport},
	} {
		t.Run(field.validator+field.path, func(t *testing.T) {
			base := readFixture(t, field.fixture)
			t.Run("one character", func(t *testing.T) {
				value := json.RawMessage(`"v"`)
				doc := patchFixture(t, base, patchOperation{"add", field.path, value})
				if err := field.validate(doc); err != nil {
					t.Errorf("%s(%s with %s = %s) = %v, want nil", field.validator, field.fixture, field.path, value, err)
				}
			})
			for _, test := range []struct {
				name, value, reason string
			}{
				{"empty string", `""`, "minLength: got 0, want 1"},
				{"null", `null`, "got null, want string"},
				{"number", `42`, "got number, want string"},
			} {
				t.Run(test.name, func(t *testing.T) {
					doc := patchFixture(t, base, patchOperation{"add", field.path, json.RawMessage(test.value)})
					err := field.validate(doc)
					want := "at '" + field.path + "': " + test.reason
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Errorf("%s(%s with %s = %s) = %v, want error containing %q",
							field.validator, field.fixture, field.path, test.value, err, want)
					}
				})
			}
		})
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type patchOperation struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value,omitempty"`
}

func patchFixture(t *testing.T, fixture []byte, operation patchOperation) []byte {
	t.Helper()
	encoded, err := json.Marshal([]patchOperation{operation})
	if err != nil {
		t.Fatalf("marshal patch %+v: %v", operation, err)
	}
	patch, err := jsonpatch.DecodePatch(encoded)
	if err != nil {
		t.Fatalf("decode patch %s: %v", encoded, err)
	}
	doc, err := patch.Apply(fixture)
	if err != nil {
		t.Fatalf("apply patch %s: %v", encoded, err)
	}
	return doc
}

func TestValidateCatalog(t *testing.T) {
	if err := schema.ValidateCatalog(catalogFixture(t)); err != nil {
		t.Errorf("ValidateCatalog(report.json catalog) = %v, want nil", err)
	}
}

func TestValidateCatalogRejectsInvalidDocuments(t *testing.T) {
	catalog := catalogFixture(t)
	for _, test := range []struct {
		name      string
		operation patchOperation
		location  string
		message   string
	}{
		{
			"legacy schema version",
			patchOperation{"replace", "/schemaVersion", json.RawMessage(`"0.2.0"`)},
			"/schemaVersion", "value must be",
		},
		{
			"date with time",
			patchOperation{"replace", "/catalog/date", json.RawMessage(`"2026-12-07T00:00:00Z"`)},
			"/catalog/date", "is not valid date",
		},
		{
			"empty checks",
			patchOperation{"replace", "/checks", json.RawMessage(`[]`)},
			"/checks", "minItems",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := schema.ValidateCatalog(patchFixture(t, catalog, test.operation))
			if err == nil || !strings.Contains(err.Error(), test.location) || !strings.Contains(err.Error(), test.message) {
				t.Errorf("ValidateCatalog(%+v) = %v, want %q at %s", test.operation, err, test.message, test.location)
			}
		})
	}
}

func TestValidateNodeAcceptsTheFixedRootsAndAreas(t *testing.T) {
	for _, node := range []string{
		`{"id":"applications","parent":null,"name":"Applications"}`,
		`{"id":"monitoring.health","parent":"monitoring","name":"Health"}`,
		`{"id":"logging.health","parent":"logging","name":"Health"}`,
		`{"id":"profiling.health","parent":"profiling","name":"Health"}`,
		`{"id":"tracing.health","parent":"tracing","name":"Health"}`,
		`{"id":"applications.metrics","parent":"applications","name":"Metrics"}`,
		`{"id":"applications.infrastructure","parent":"applications","name":"Infrastructure components"}`,
		`{"id":"applications.tracing","parent":"applications","name":"Tracing"}`,
		`{"id":"applications.profiling","parent":"applications","name":"Profiling"}`,
		`{"id":"monitoring.health.workloads","parent":"monitoring.health","name":"Workloads","draft":true}`,
	} {
		if err := schema.ValidateNode([]byte(node)); err != nil {
			t.Errorf("ValidateNode(%s) = %v, want nil", node, err)
		}
	}
}

func TestValidateNodeRejectsARootOrAreaTheSchemaDoesNotFix(t *testing.T) {
	for _, node := range []string{
		`{"id":"metrics","parent":null,"name":"Metrics"}`,
		`{"id":"monitoring.infrastructure","parent":"monitoring","name":"Infrastructure"}`,
		`{"id":"applications.health","parent":"applications","name":"Health"}`,
	} {
		err := schema.ValidateNode([]byte(node))
		if err == nil || !strings.Contains(err.Error(), "/id") {
			t.Errorf("ValidateNode(%s) = %v, want an error at /id", node, err)
		}
	}
}

func catalogFixture(t *testing.T) json.RawMessage {
	t.Helper()
	var report struct {
		Catalog json.RawMessage `json:"catalog"`
	}
	if err := json.Unmarshal(readFixture(t, "report.json"), &report); err != nil {
		t.Fatal(err)
	}
	return report.Catalog
}

func TestValidateResult(t *testing.T) {
	doc := []byte(`{
		"status":"ok",
		"value":"selected and structurally wired",
		"services":[{
			"namespace":"apps","name":"demo","monitor":"apps/metrics",
			"status":"ok","value":"selected and structurally wired"
		}]
	}`)
	if err := schema.ValidateResult(doc); err != nil {
		t.Errorf("ValidateResult(%s) = %v, want nil", doc, err)
	}
}

func TestValidateResultAcceptsWorkloadEntriesOfEachKind(t *testing.T) {
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet", "Pod"} {
		doc := []byte(`{"status":"problem","value":"CrashLoopBackOff","workloads":[
			{"namespace":"monitoring","kind":"` + kind + `","name":"vmagent","status":"problem","value":"CrashLoopBackOff",
				"reason":"37 restarts","evidence":[]}
		]}`)
		if err := schema.ValidateResult(doc); err != nil {
			t.Errorf("ValidateResult(%s) = %v, want nil", doc, err)
		}
	}
}

func TestValidateResultRejectsIncompleteWorkloads(t *testing.T) {
	base := []byte(`{"status":"ok","value":"ready","workloads":[
		{"namespace":"monitoring","kind":"Deployment","name":"vmagent","status":"ok","value":"ready"}
	]}`)
	for _, test := range []struct {
		name      string
		operation patchOperation
		want      string
	}{
		{
			"reads on workload result",
			patchOperation{"add", "/workloads/0/reads", json.RawMessage(`["apps/v1/deployments"]`)},
			"at '/workloads/0': additional properties 'reads' not allowed",
		},
		{
			"workload without kind",
			patchOperation{"remove", "/workloads/0/kind", nil},
			"at '/workloads/0': missing property 'kind'",
		},
		{
			"workload kind that is not a controller or a pod",
			patchOperation{"replace", "/workloads/0/kind", json.RawMessage(`"ReplicaSet"`)},
			"at '/workloads/0/kind': value must be one of",
		},
		{
			"workload without a namespace",
			patchOperation{"replace", "/workloads/0/namespace", json.RawMessage(`""`)},
			"at '/workloads/0/namespace': minLength",
		},
		{
			"workload without a name",
			patchOperation{"replace", "/workloads/0/name", json.RawMessage(`""`)},
			"at '/workloads/0/name': minLength",
		},
		{
			"service and workload entries in one result",
			patchOperation{"add", "/services", json.RawMessage(`[]`)},
			"at '': 'not' failed",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := patchFixture(t, base, test.operation)
			if err := schema.ValidateResult(doc); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("ValidateResult(%s) = %v, want error containing %q", doc, err, test.want)
			}
		})
	}
}

func TestValidateResultRejectsRuleOnlyFieldsAndIncompleteServices(t *testing.T) {
	base := []byte(`{"status":"ok","value":"selected and structurally wired","services":[
		{"namespace":"apps","name":"demo","monitor":"apps/metrics","status":"ok","value":"selected and structurally wired"}
	]}`)
	for _, test := range []struct {
		name      string
		operation patchOperation
		want      string
	}{
		{
			"reads on cluster result",
			patchOperation{"add", "/reads", json.RawMessage(`["v1/services"]`)},
			"at '': additional properties 'reads' not allowed",
		},
		{
			"reads on service result",
			patchOperation{"add", "/services/0/reads", json.RawMessage(`["v1/services"]`)},
			"at '/services/0': additional properties 'reads' not allowed",
		},
		{
			"service without monitor",
			patchOperation{"remove", "/services/0/monitor", nil},
			"at '/services/0': missing property 'monitor'",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := patchFixture(t, base, test.operation)
			if err := schema.ValidateResult(doc); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("ValidateResult(%s) = %v, want error containing %q", doc, err, test.want)
			}
		})
	}
}
