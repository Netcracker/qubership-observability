package cli

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v4"
)

func TestRBACPrintsEmbeddedRuleAccess(t *testing.T) {
	checkRBACGolden(t, "rbac.yaml", "rbac")
}

func TestRBACPrintsServiceAccountBundle(t *testing.T) {
	checkRBACGolden(t, "rbac-service-account.golden",
		"rbac", "--name", "observer:reader", "--service-account", "collector", "--namespace", "observability")
}

func TestRBACServiceAccountUsesDefaultNamespace(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"rbac", "--service-account", "fleet-manager"}
	if code := Run(t.Context(), args, &stdout, &stderr); code != 0 || stderr.Len() > 0 {
		t.Fatalf("fleet-manager %v exited %d, stderr = %q, want exit 0 and empty stderr", args, code, stderr.String())
	}
	decoder := yaml.NewDecoder(&stdout)
	type identity struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	}
	type manifestIdentity struct {
		Kind     string   `yaml:"kind"`
		Metadata identity `yaml:"metadata"`
	}
	want := []manifestIdentity{
		{"ClusterRole", identity{Name: "fleet-manager-reader"}},
		{"ServiceAccount", identity{"fleet-manager", "fleet-manager"}},
		{"ClusterRoleBinding", identity{Name: "fleet-manager-reader"}},
	}
	for _, object := range want {
		var got manifestIdentity
		if err := decoder.Decode(&got); err != nil {
			t.Fatalf("decode %s: %v", object.Kind, err)
		}
		if got != object {
			t.Errorf("manifest kind and identity = %+v, want %+v", got, object)
		}
	}
	if err := decoder.Decode(new(manifestIdentity)); err != io.EOF {
		t.Errorf("expected EOF after ClusterRoleBinding, got %v", err)
	}
}

func checkRBACGolden(t *testing.T, file string, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), args, &stdout, &stderr); code != 0 || stderr.Len() > 0 {
		t.Fatalf("fleet-manager %v exited %d, stderr = %q, want exit 0 and empty stderr", args, code, stderr.String())
	}
	want, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, stdout.Bytes()) {
		t.Errorf("fleet-manager %v YAML:\n%s\nwant:\n%s", args, &stdout, want)
	}
}

func TestRBACDerivesNamedGrantsFromAddedRules(t *testing.T) {
	pack := fstest.MapFS{
		"checks/test_001/rule.rego": {Data: []byte(`# METADATA
# custom:
#   needs:
#     - resource: v1/secrets
#     - resource: apps/v1/deployments
package checks.test_001
`)},
		"checks/test_002/rule.rego": {Data: []byte(`# METADATA
# custom:
#   needs:
#     - resource: apps/v2/deployments
#     - resource: v1/secrets
#       namespaces: anchor:apps/v2/deployments
#       names: [vmagent-k8s, vmagent]
package checks.test_002
`)},
		"checks/test_003/rule.rego": {Data: []byte(`# METADATA
# custom:
#   needs:
#     - resource: apps/v1/deployments
#     - resource: v1/secrets
#       namespaces: anchor:apps/v1/deployments
#       names: [vmagent-k8s, alternate]
#     - resource: example.com/v1/widgets
#       namespaces: anchor:apps/v1/deployments
#       names: [one]
package checks.test_003
`)},
	}
	cmd := newRBACCommand(pack)
	cmd.SetArgs([]string{})
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	type policyRule struct {
		APIGroups     []string `yaml:"apiGroups"`
		Resources     []string `yaml:"resources"`
		Verbs         []string `yaml:"verbs"`
		ResourceNames []string `yaml:"resourceNames"`
	}
	var role struct {
		Rules []policyRule `yaml:"rules"`
	}
	if err := yaml.Unmarshal(stdout.Bytes(), &role); err != nil {
		t.Fatal(err)
	}
	want := []policyRule{
		{[]string{""}, []string{"secrets"}, []string{"list"}, nil},
		{[]string{""}, []string{"secrets"}, []string{"get"}, []string{"alternate", "vmagent", "vmagent-k8s"}},
		{[]string{"apps"}, []string{"deployments"}, []string{"list"}, nil},
		{[]string{"example.com"}, []string{"widgets"}, []string{"get"}, []string{"one"}},
	}
	if !reflect.DeepEqual(role.Rules, want) {
		t.Errorf("ClusterRole rules = %+v, want %+v", role.Rules, want)
	}
}

func TestRBACRejectsInvalidFlagsWithoutPrintingManifests(t *testing.T) {
	for _, tc := range []struct {
		name       string
		flags      []string
		diagnostic string
	}{
		{"empty role name", []string{"--name="}, "--name"},
		{"invalid role name", []string{"--name=observability/reader"}, "invalid --name"},
		{"empty service account", []string{"--service-account="}, "--service-account"},
		{"namespace without an account", []string{"--namespace=monitoring"}, "--namespace requires --service-account"},
		{"token secret without an account", []string{"--token-secret"}, "--token-secret requires --service-account"},
		{"invalid namespace", []string{"--service-account=collector", "--namespace=monitoring.prod"}, "--namespace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{"rbac"}, tc.flags...)
			code := Run(t.Context(), args, &stdout, &stderr)
			if code != 1 || stdout.Len() > 0 || !strings.Contains(stderr.String(), tc.diagnostic) {
				t.Errorf("fleet-manager %v = exit %d, stdout %q, stderr %q; want exit 1, empty stdout, and stderr mentioning %q",
					args, code, stdout.String(), stderr.String(), tc.diagnostic)
			}
		})
	}
}

func TestRBACRejectsInvalidNamedNeeds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		fields     string
		diagnostic string
	}{
		{"empty names", "       names: []\n", "non-empty list"},
		{"scalar name", "       names: vmagent\n", "non-empty list"},
		{"wildcard name", "       names: ['*']\n", "invalid Kubernetes object name"},
		{"duplicate name", "       names: [vmagent, vmagent]\n", "repeats object name"},
		{"no anchor", "       names: [vmagent]\n", "requires namespaces: anchor:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := "# METADATA\n# custom:\n#   needs:\n#     - resource: v1/secrets\n#" + tc.fields +
				"package checks.test_001\n"
			pack := fstest.MapFS{"checks/test_001/rule.rego": {Data: []byte(rule)}}
			cmd := newRBACCommand(pack)
			cmd.SetArgs([]string{})
			cmd.SilenceUsage = true
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(io.Discard)
			err := cmd.ExecuteContext(t.Context())
			if stdout.Len() > 0 || err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Errorf("rbac with %q returned %v and printed %q, want an error containing %q and empty stdout",
					tc.fields, err, stdout.String(), tc.diagnostic)
			}
		})
	}
}
