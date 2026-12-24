package snapshot_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const ruleFile = "checks/obs_001/rule.rego"

func TestParseNeeds(t *testing.T) {
	for _, test := range []struct {
		name  string
		needs string
		want  []snapshot.Need
	}{
		{
			name:  "core and grouped resources",
			needs: "[{resource: v1/nodes}, {resource: monitoring.coreos.com/v1/podmonitors}]",
			want:  []snapshot.Need{{Resource: "v1/nodes"}, {Resource: "monitoring.coreos.com/v1/podmonitors"}},
		},
		{
			name:  "anchor declared after the namespaced need",
			needs: "[{resource: v1/pods, namespaces: 'anchor:apps/v1/deployments'}, {resource: apps/v1/deployments}]",
			want: []snapshot.Need{
				{Resource: "v1/pods", Scope: snapshot.Scope{Anchor: "apps/v1/deployments"}},
				{Resource: "apps/v1/deployments"},
			},
		},
		{
			name:  "selector with qualified key and set expression",
			needs: "[{resource: v1/pods, namespaces: 'anchor:v1/services?labelSelector=team.io/name in (one,two)'}, {resource: v1/services}]",
			want: []snapshot.Need{
				{Resource: "v1/pods", Scope: snapshot.Scope{Anchor: "v1/services", LabelSelector: "team.io/name in (one,two)"}},
				{Resource: "v1/services"},
			},
		},
		{
			name:  "core resource scope left to discovery",
			needs: "[{resource: v1/nodes, namespaces: 'anchor:v1/services'}, {resource: v1/services}]",
			want: []snapshot.Need{
				{Resource: "v1/nodes", Scope: snapshot.Scope{Anchor: "v1/services"}},
				{Resource: "v1/services"},
			},
		},
		{
			name:  "grouped resource scope left to discovery",
			needs: "[{resource: storage.k8s.io/v1beta1/storageclasses, namespaces: 'anchor:v1/services'}, {resource: v1/services}]",
			want: []snapshot.Need{
				{Resource: "storage.k8s.io/v1beta1/storageclasses", Scope: snapshot.Scope{Anchor: "v1/services"}},
				{Resource: "v1/services"},
			},
		},
		{
			name:  "custom resource scope left to discovery",
			needs: "[{resource: example.com/v1/widgets, namespaces: 'anchor:v1/services'}, {resource: v1/services}]",
			want: []snapshot.Need{
				{Resource: "example.com/v1/widgets", Scope: snapshot.Scope{Anchor: "v1/services"}},
				{Resource: "v1/services"},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := snapshot.ParseNeeds(parseModule(t, needsModule(test.needs)))
			if err != nil {
				t.Fatalf("ParseNeeds for %s: %v", test.needs, err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("ParseNeeds for %s = %+v, want %+v", test.needs, got, test.want)
			}
		})
	}
}

func TestParseNeedsRejectsInvalidMetadata(t *testing.T) {
	for _, test := range []struct {
		name    string
		needs   string
		entry   string
		problem string
	}{
		{"empty list", "[]", "[]", "non-empty list"},
		{"mapping instead of list", "{resource: v1/nodes}", "v1/nodes", "non-empty list"},
		{"non-object entry", "[v1/nodes]", "v1/nodes", "want an object"},
		{"missing resource", "[{namespaces: 'anchor:v1/pods'}]", "anchor:v1/pods", "resource must have the form"},
		{"non-string resource", "[{resource: 123}]", "123", "resource must have the form"},
		{"empty resource", "[{resource: ''}]", "resource:", "resource must have the form"},
		{"unknown field", "[{resource: v1/pods, namespace: 'anchor:v1/services'}]", "v1/pods", "unknown field"},
		{"bare resource", "[{resource: pods}]", "pods", "resource must have the form"},
		{"incorrect core version", "[{resource: v2/pods}]", "v2/pods", "resource must have the form"},
		{"empty group", "[{resource: /v1/daemons}]", "/v1/daemons", "resource must have the form"},
		{"invalid group", "[{resource: Apps/v1/daemons}]", "Apps/v1/daemons", "resource must have the form"},
		{"invalid version", "[{resource: apps/V1/daemons}]", "apps/V1/daemons", "resource must have the form"},
		{"invalid resource label", "[{resource: apps/v1/DaemonSets}]", "apps/v1/DaemonSets", "resource must have the form"},
		{"subresource", "[{resource: apps/v1/deployments/status}]", "apps/v1/deployments/status", "resource must have the form"},
		{"literal namespace", "[{resource: v1/pods, namespaces: monitoring}]", "monitoring", "namespaces must have the form"},
		{"sequence of namespaces", "[{resource: v1/pods, namespaces: [monitoring]}]", "[monitoring]", "namespaces must have the form"},
		{"empty namespaces", "[{resource: v1/pods, namespaces: ''}]", "v1/pods", "namespaces must have the form"},
		{"empty anchor", "[{resource: v1/pods, namespaces: 'anchor:'}]", "anchor:", "namespaces must have the form"},
		{"invalid anchor key", "[{resource: v1/pods, namespaces: 'anchor:apps/deployments'}]", "anchor:apps/deployments", "namespaces must have the form"},
		{"unknown query parameter", "[{resource: v1/pods, namespaces: 'anchor:v1/services?fieldSelector=team=one'}, {resource: v1/services}]", "fieldSelector=team=one", "non-empty labelSelector"},
		{"empty label selector", "[{resource: v1/pods, namespaces: 'anchor:v1/services?labelSelector='}, {resource: v1/services}]", "labelSelector=", "non-empty labelSelector"},
		{"invalid label selector", "[{resource: v1/pods, namespaces: 'anchor:v1/services?labelSelector=team in ('}, {resource: v1/services}]", "team in (", "invalid anchor labelSelector"},
		{"extra query parameter", "[{resource: v1/pods, namespaces: 'anchor:v1/services?labelSelector=team=one&other=x'}, {resource: v1/services}]", "other=x", "invalid anchor labelSelector"},
		{"undeclared anchor", "[{resource: v1/pods, namespaces: 'anchor:v1/services'}]", "v1/pods", "cluster-wide need"},
		{"anchored anchor", "[{resource: v1/pods, namespaces: 'anchor:v1/services'}, {resource: v1/services, namespaces: 'anchor:apps/v1/deployments'}, {resource: apps/v1/deployments}]", "v1/pods", "cluster-wide need"},
		{"self anchor", "[{resource: v1/pods, namespaces: 'anchor:v1/pods'}]", "anchor:v1/pods", "cluster-wide need"},
		{"duplicate resource", "[{resource: v1/pods}, {resource: v1/pods}]", "v1/pods", "repeats resource"},
		{"duplicate resource across scopes", "[{resource: v1/pods}, {resource: v1/pods, namespaces: 'anchor:v1/services'}, {resource: v1/services}]", "anchor:v1/services", "repeats resource"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := parseNeedsError(t, needsModule(test.needs))
			for _, want := range []string{ruleFile, test.entry, test.problem} {
				if !strings.Contains(err, want) {
					t.Errorf("ParseNeeds for %s returned %q, want it to contain %q", test.needs, err, want)
				}
			}
		})
	}
}

func TestParseNeedsRequiresFullVMAgentOwnershipScope(t *testing.T) {
	for _, anchor := range []string{
		"",
		"anchor:monitoring.netcracker.com/v1/platformmonitorings?labelSelector=team=one",
		"anchor:v1/services",
	} {
		t.Run(anchor, func(t *testing.T) {
			source := "[{derived: vmagentScrapeJobs}, {resource: " + snapshot.PlatformMonitorings +
				"}, {resource: v1/services}, {resource: " + snapshot.VMAgents
			if anchor != "" {
				source += ", namespaces: '" + anchor + "'"
			}
			err := parseNeedsError(t, needsModule(source+"}]"))
			if !strings.Contains(err, "anchored to "+snapshot.PlatformMonitorings+" without a label selector") {
				t.Errorf("ParseNeeds() error = %q, want the required VMAgent ownership scope", err)
			}
		})
	}
	t.Run("named get", func(t *testing.T) {
		source := "[{derived: vmagentScrapeJobs}, {resource: " + snapshot.PlatformMonitorings +
			"}, {resource: " + snapshot.VMAgents + ", namespaces: 'anchor:" + snapshot.PlatformMonitorings +
			"', names: [k8s]}]"
		err := parseNeedsError(t, needsModule(source))
		if !strings.Contains(err, "requires a list of "+snapshot.VMAgents) {
			t.Errorf("ParseNeeds() error = %q, want the VMAgent list requirement", err)
		}
	})
}

func TestParseNeedsRequiresOneAnnotation(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
	}{
		{"missing", "package checks.obs_001\n", "missing custom.needs"},
		{
			"repeated",
			needsModule("[{resource: v1/pods}]") +
				"# METADATA\n# custom:\n#   needs: [{resource: v1/services}]\nresult := {}\n",
			"repeated custom.needs annotation: [map[resource:v1/services]]",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := parseNeedsError(t, test.source)
			if !strings.Contains(err, ruleFile) || !strings.Contains(err, test.want) {
				t.Errorf("ParseNeeds for %q returned %q, want it to contain %q and %q", test.source, err, ruleFile, test.want)
			}
		})
	}
}

func needsModule(needs string) string {
	return "# METADATA\n# custom:\n#   needs: " + needs + "\npackage checks.obs_001\n"
}

func parseModule(t *testing.T, source string) *ast.Module {
	t.Helper()
	module, err := ast.ParseModuleWithOpts(ruleFile, source, ast.ParserOptions{
		RegoVersion: ast.RegoV1, ProcessAnnotation: true,
	})
	if err != nil {
		t.Fatalf("parse test module %q: %v", source, err)
	}
	return module
}

func parseNeedsError(t *testing.T, source string) string {
	t.Helper()
	_, err := snapshot.ParseNeeds(parseModule(t, source))
	if err == nil {
		t.Fatalf("ParseNeeds for %q returned no error, want invalid needs to be rejected", source)
	}
	return err.Error()
}
