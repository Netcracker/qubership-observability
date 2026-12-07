// Package snapshot defines the collected Kubernetes data and the reads that rules can see.
package snapshot

import (
	"fmt"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Need declares one Kubernetes resource and the scope in which a rule reads it.
type Need struct {
	Resource string
	Scope    Scope
}

// Scope is cluster-wide when Anchor is empty. Otherwise it covers the namespaces
// of objects from Anchor that match LabelSelector, or all anchor objects if it is empty.
type Scope struct {
	Anchor        string
	LabelSelector string
}

// ParseNeeds reads the rule's custom.needs metadata in declaration order and validates
// its syntax and anchor declarations. Checking Kubernetes resource scope requires discovery.
// The module must be parsed with ast.ParserOptions.ProcessAnnotation enabled.
func ParseNeeds(module *ast.Module) ([]Need, error) {
	file := module.Package.Location.File
	var entries []any
	for _, annotation := range module.Annotations {
		value, found := annotation.Custom["needs"]
		if !found {
			continue
		}
		if entries != nil {
			return nil, fmt.Errorf("%s: repeated custom.needs annotation: %v", file, value)
		}
		entries, _ = value.([]any)
		if len(entries) == 0 {
			return nil, fmt.Errorf("%s: custom.needs = %v, want a non-empty list", file, value)
		}
	}
	if entries == nil {
		return nil, fmt.Errorf("%s: missing custom.needs annotation", file)
	}

	needs := make([]Need, 0, len(entries))
	scopes := make(map[string]Scope, len(entries))
	for _, entry := range entries {
		need, err := parseNeed(entry)
		if err != nil {
			return nil, fmt.Errorf("%s: custom.needs entry %v: %w", file, entry, err)
		}
		if _, exists := scopes[need.Resource]; exists {
			return nil, fmt.Errorf("%s: custom.needs entry %v repeats resource %q", file, entry, need.Resource)
		}
		scopes[need.Resource] = need.Scope
		needs = append(needs, need)
	}
	for i, need := range needs {
		if need.Scope.Anchor == "" {
			continue
		}
		scope, found := scopes[need.Scope.Anchor]
		if !found || scope.Anchor != "" {
			return nil, fmt.Errorf("%s: custom.needs entry %v requires a cluster-wide need for anchor %q",
				file, entries[i], need.Scope.Anchor)
		}
	}
	return needs, nil
}

func parseNeed(entry any) (Need, error) {
	fields, ok := entry.(map[string]any)
	if !ok {
		return Need{}, fmt.Errorf("want an object with a resource and optional namespaces")
	}
	for field := range fields {
		if field != "resource" && field != "namespaces" {
			return Need{}, fmt.Errorf("unknown field %q", field)
		}
	}
	resource, _ := fields["resource"].(string)
	if !validResource(resource) {
		return Need{}, fmt.Errorf("resource must have the form v1/<resource> or <group>/<version>/<resource>")
	}
	need := Need{Resource: resource}
	value, anchored := fields["namespaces"]
	if !anchored {
		return need, nil
	}
	namespaces, _ := value.(string)
	anchorQuery, ok := strings.CutPrefix(namespaces, "anchor:")
	anchor, query, hasQuery := strings.Cut(anchorQuery, "?")
	if !ok || !validResource(anchor) {
		return Need{}, fmt.Errorf("namespaces must have the form anchor:<resource> with an optional ?labelSelector=<selector>")
	}
	need.Scope.Anchor = anchor
	if hasQuery {
		selector, ok := strings.CutPrefix(query, "labelSelector=")
		if !ok || strings.TrimSpace(selector) == "" {
			return Need{}, fmt.Errorf("anchor query must specify a non-empty labelSelector")
		}
		if _, err := labels.Parse(selector); err != nil {
			return Need{}, fmt.Errorf("invalid anchor labelSelector %q: %w", selector, err)
		}
		need.Scope.LabelSelector = selector
	}
	return need, nil
}

func validResource(key string) bool {
	parts := strings.Split(key, "/")
	switch len(parts) {
	case 2:
		return parts[0] == "v1" && len(validation.IsDNS1035Label(parts[1])) == 0
	case 3:
		return len(validation.IsDNS1123Subdomain(parts[0])) == 0 &&
			len(validation.IsDNS1035Label(parts[1])) == 0 && len(validation.IsDNS1035Label(parts[2])) == 0
	default:
		return false
	}
}
