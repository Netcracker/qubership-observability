// Package snapshot defines the collected Kubernetes data and the reads that rules can see.
package snapshot

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Need declares a Kubernetes list, a named get, or a registered derived read.
type Need struct {
	Resource   string
	Names      []string // Empty for a list. A named get requires an anchor namespace.
	Scope      Scope
	Projection *Projection
	Derived    *NamedConfigurationNeed
}

// NameScope describes whether configuration object names vary across installations.
type NameScope uint8

const (
	FixedNames NameScope = iota + 1
	InstallationSpecificNames
)

// NamedConfigurationNeed describes the names and namespace source of a registered configuration extractor.
type NamedConfigurationNeed struct {
	Resource        string
	NamespaceSource string
	NamePattern     string
	ResourceNames   []string
	NameScope       NameScope
	Get             bool // Allow named gets for runtime-discovered names.
	ExternalGrant   bool // Names must be granted by installation-specific Roles.
}

const (
	LoggingForwarderConfig = "loggingForwarderConfig"
	LoggingConfig          = "loggingConfig"
	LoggingServices        = "logging.netcracker.com/v1/loggingservices"
	ScrapeJobs             = "vmagentScrapeJobs"
	MongoDBAuth            = "mongodbMonitorAuth"
	MongoDBServices        = "netcracker.com/v1alpha1/mongodbsupplservices"
	ServiceMonitors        = "monitoring.coreos.com/v1/servicemonitors"

	ConsulMonitorSecrets = "consulMonitorSecrets"
	PlatformMonitorings  = "monitoring.netcracker.com/v1/platformmonitorings"
	VMAgents             = "operator.victoriametrics.com/v1beta1/vmagents"
	ProfilingConfigs     = "profilingConfigs"
)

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
	byResource := make(map[string]Need, len(entries))
	for _, entry := range entries {
		need, err := parseNeed(entry)
		if err != nil {
			return nil, fmt.Errorf("%s: custom.needs entry %v: %w", file, entry, err)
		}
		if _, exists := byResource[need.Resource]; exists {
			return nil, fmt.Errorf("%s: custom.needs entry %v repeats resource %q", file, entry, need.Resource)
		}
		byResource[need.Resource] = need
		needs = append(needs, need)
	}
	for i, need := range needs {
		if need.Resource == ProfilingConfigs {
			for _, workload := range []string{"apps/v1/daemonsets", "apps/v1/deployments", "apps/v1/statefulsets"} {
				if anchor, found := byResource[workload]; !found || (anchor.Scope != (Scope{}) || len(anchor.Names) != 0) {
					return nil, fmt.Errorf("%s: %s requires a cluster-wide need for %s", file, need.Resource, workload)
				}
			}
		}
		if need.Resource == MongoDBAuth {
			for _, resource := range []string{MongoDBServices, ServiceMonitors} {
				if anchor, found := byResource[resource]; !found || anchor.Scope != (Scope{}) {
					return nil, fmt.Errorf("%s: %s requires a cluster-wide need for %s", file, MongoDBAuth, resource)
				}
			}
		}
		if need.Resource == ScrapeJobs {
			if installation, found := byResource[PlatformMonitorings]; !found || installation.Scope != (Scope{}) {
				return nil, fmt.Errorf("%s: %s requires a cluster-wide need for %s", file, need.Resource, PlatformMonitorings)
			}
			if agent, found := byResource[VMAgents]; !found ||
				agent.Scope != (Scope{Anchor: PlatformMonitorings}) || len(agent.Names) != 0 {
				return nil, fmt.Errorf("%s: %s requires a list of %s anchored to %s without a label selector",
					file, need.Resource, VMAgents, PlatformMonitorings)
			}
		}
		if need.Scope.Anchor == "" {
			continue
		}
		anchor, found := byResource[need.Scope.Anchor]
		if !found || anchor.Scope.Anchor != "" {
			return nil, fmt.Errorf("%s: custom.needs entry %v requires a cluster-wide need for anchor %q",
				file, entries[i], need.Scope.Anchor)
		}
	}
	return needs, nil
}

func parseNeed(entry any) (Need, error) {
	fields, ok := entry.(map[string]any)
	if !ok {
		return Need{}, fmt.Errorf("want an object declaring a resource with optional namespaces, names, and projection, or a derived fact")
	}
	if derived, found := fields["derived"]; found {
		name, _ := derived.(string)
		if len(fields) == 1 && name == LoggingForwarderConfig {
			return Need{Resource: name, Derived: &NamedConfigurationNeed{
				NameScope: FixedNames,
				Resource:  "v1/configmaps", NamespaceSource: LoggingServices,
				NamePattern:   "mounted Fluent Bit forwarder configuration",
				ResourceNames: []string{"logging-fluentbit-forwarder"},
			}}, nil
		}
		if len(fields) == 1 && name == LoggingConfig {
			return Need{Resource: name, Derived: &NamedConfigurationNeed{
				NameScope: FixedNames,
				Resource:  "v1/secrets", NamespaceSource: LoggingServices,
				NamePattern:   "mounted logging collector configuration",
				ResourceNames: []string{"logging-fluentd", "logging-fluentbit", "logging-fluentbit-aggregator"},
			}}, nil
		}
		if name == ProfilingConfigs {
			if len(fields) != 2 || fields["projection"] == nil {
				return Need{}, fmt.Errorf("profilingConfigs requires a ConfigMap keys projection")
			}
			const resource = "v1/configmaps"
			projection, err := parseProjection(resource, fields["projection"])
			if err != nil {
				return Need{}, err
			}
			if len(projection.Keys) == 0 || len(projection.Fields) != 0 {
				return Need{}, fmt.Errorf("profilingConfigs requires a ConfigMap keys projection")
			}
			return Need{Resource: name, Projection: projection, Derived: &NamedConfigurationNeed{
				NameScope: InstallationSpecificNames,
				Resource:  resource, Get: true,
			}}, nil
		}
		if name == MongoDBAuth && len(fields) == 1 {
			return Need{Resource: name, Derived: &NamedConfigurationNeed{
				NameScope: InstallationSpecificNames,
				Resource:  "v1/secrets", NamespaceSource: ServiceMonitors,
				NamePattern: "basicAuth Secret references of mongodb-prometheus-exporter-service-monitor", ExternalGrant: true,
			}}, nil
		}
		if len(fields) == 1 && name == ConsulMonitorSecrets {
			return Need{Resource: name, Derived: &NamedConfigurationNeed{
				NameScope: InstallationSpecificNames,
				Resource:  "v1/secrets", NamePattern: "Consul ServiceMonitor TLS and ACL references",
				ResourceNames: []string{"consul-bootstrap-acl-token", "consul-ca-cert", "consul-outer-ca-cert"},
			}}, nil
		}
		if name != ScrapeJobs || len(fields) != 1 {
			return Need{}, fmt.Errorf("want a registered derived fact without list options")
		}
		return Need{Resource: ScrapeJobs, Derived: &NamedConfigurationNeed{
			NameScope: InstallationSpecificNames,
			Resource:  "v1/secrets", NamespaceSource: VMAgents,
			NamePattern:   "vmagent-<name> (vmagent for legacy agent vmagent)",
			ResourceNames: []string{"vmagent-k8s", "vmagent"},
		}}, nil
	}
	for field := range fields {
		if field != "resource" && field != "namespaces" && field != "projection" && field != "names" {
			return Need{}, fmt.Errorf("unknown field %q", field)
		}
	}
	resource, _ := fields["resource"].(string)
	if !validResource(resource) {
		return Need{}, fmt.Errorf("resource must have the form v1/<resource> or <group>/<version>/<resource>")
	}
	need := Need{Resource: resource}
	if value, found := fields["projection"]; found {
		projection, err := parseProjection(resource, value)
		if err != nil {
			return Need{}, err
		}
		need.Projection = projection
	}
	if value, found := fields["names"]; found {
		names, ok := value.([]any)
		if !ok || len(names) == 0 {
			return Need{}, fmt.Errorf("names must be a non-empty list of Kubernetes object names")
		}
		for _, value := range names {
			name, ok := value.(string)
			if !ok || len(validation.IsDNS1123Subdomain(name)) != 0 {
				return Need{}, fmt.Errorf("names contains an invalid Kubernetes object name %v", value)
			}
			if slices.Contains(need.Names, name) {
				return Need{}, fmt.Errorf("names repeats object name %q", name)
			}
			need.Names = append(need.Names, name)
		}
	}
	value, anchored := fields["namespaces"]
	if !anchored {
		if len(need.Names) != 0 {
			return Need{}, fmt.Errorf("names requires namespaces: anchor:<resource>")
		}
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

// RuleNeeds reads the shipped needs annotations from a rule pack filesystem by check ID.
func RuleNeeds(pack fs.FS) (map[string][]Need, error) {
	paths, err := fs.Glob(pack, "checks/*/rule.rego")
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("rule pack has no checks/*/rule.rego files")
	}
	out := make(map[string][]Need, len(paths))
	for _, path := range paths {
		body, err := fs.ReadFile(pack, path)
		if err != nil {
			return nil, err
		}
		module, err := ast.ParseModuleWithOpts(path, string(body), ast.ParserOptions{ProcessAnnotation: true})
		if err != nil {
			return nil, err
		}
		id := strings.ToUpper(strings.ReplaceAll(strings.Split(path, "/")[1], "_", "-"))
		needs, err := ParseNeeds(module)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		out[id] = needs
	}
	return out, nil
}
