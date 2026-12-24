// Package rbac builds Kubernetes manifests for the read permissions declared by the rule pack.
package rbac

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const apiVersion = "rbac.authorization.k8s.io/v1"

type policyRule struct {
	APIGroups     []string `yaml:"apiGroups"`
	Resources     []string `yaml:"resources"`
	Verbs         []string `yaml:"verbs"`
	ResourceNames []string `yaml:"resourceNames,omitempty"`
}

type resource struct {
	group  string
	plural string
}

type access struct {
	list  bool
	get   bool
	names map[string]struct{}
}

type manifest struct {
	APIVersion string         `yaml:"apiVersion"`
	Kind       string         `yaml:"kind"`
	Metadata   map[string]any `yaml:"metadata"`
	Fields     map[string]any `yaml:",inline"`
}

// ResourceRead resolves a validated need to its API group, resource and fixed object names.
// The core API group is empty, as in a ClusterRole.
func ResourceRead(need snapshot.Need) (group, plural string, names []string) {
	key, names := need.Resource, need.Names
	if need.Derived != nil {
		key, names = need.Derived.Resource, need.Derived.ResourceNames
	}
	parts := strings.Split(key, "/")
	if len(parts) == 3 {
		group = parts[0]
	}
	return group, parts[len(parts)-1], names
}

// Manifests returns the ClusterRole for validated rule needs. If account is set, it
// also returns a ServiceAccount and ClusterRoleBinding, optionally followed by a token Secret.
func Manifests(needs map[string][]snapshot.Need, name, account, namespace string, tokenSecret bool) []manifest {
	permissions := make(map[resource]access)
	for _, rule := range needs {
		for _, need := range rule {
			if need.Derived != nil && need.Derived.ExternalGrant {
				continue
			}
			group, plural, names := ResourceRead(need)
			key := resource{group, plural}
			grants := permissions[key]
			if need.Derived != nil && need.Derived.Get {
				grants.get = true
			} else if len(names) == 0 {
				grants.list = true
			} else {
				if grants.names == nil {
					grants.names = make(map[string]struct{})
				}
				for _, object := range names {
					grants.names[object] = struct{}{}
				}
			}
			permissions[key] = grants
		}
	}
	keys := slices.SortedFunc(maps.Keys(permissions), func(a, b resource) int {
		return cmp.Or(cmp.Compare(a.group, b.group), cmp.Compare(a.plural, b.plural))
	})
	rules := make([]policyRule, 0, len(keys))
	for _, key := range keys {
		grants := permissions[key]
		rule := policyRule{APIGroups: []string{key.group}, Resources: []string{key.plural}}
		if grants.list {
			rule.Verbs = []string{"list"}
			rules = append(rules, rule)
		}
		if grants.get || len(grants.names) > 0 {
			rule.Verbs = []string{"get"}
			if !grants.get {
				rule.ResourceNames = slices.Sorted(maps.Keys(grants.names))
			}
			rules = append(rules, rule)
		}
	}
	role := manifest{apiVersion, "ClusterRole", map[string]any{"name": name}, map[string]any{"rules": rules}}
	if account == "" {
		return []manifest{role}
	}
	objects := []manifest{
		role,
		{"v1", "ServiceAccount", map[string]any{"name": account, "namespace": namespace}, nil},
		{apiVersion, "ClusterRoleBinding", map[string]any{"name": name}, map[string]any{
			"roleRef":  map[string]string{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": name},
			"subjects": []map[string]string{{"kind": "ServiceAccount", "name": account, "namespace": namespace}},
		}},
	}
	if tokenSecret {
		objects = append(objects, manifest{"v1", "Secret", map[string]any{
			"name": account, "namespace": namespace,
			"annotations": map[string]string{"kubernetes.io/service-account.name": account},
		}, map[string]any{"type": "kubernetes.io/service-account-token"}})
	}
	return objects
}
