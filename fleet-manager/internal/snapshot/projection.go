package snapshot

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// Projection selects object fields by dotted path and Kubernetes env and ConfigMap data entries by exact name.
type Projection struct {
	Fields []string
	Env    []string
	Args   []string
	Keys   []string
}

func parseProjection(resource string, raw any) (*Projection, error) {
	fields, ok := raw.(map[string]any)
	if !ok || len(fields) == 0 {
		return nil, fmt.Errorf("projection must be a non-empty object")
	}
	var p Projection
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		list, ok := fields[field].([]any)
		if !ok || len(list) == 0 {
			return nil, fmt.Errorf("projection.%s must be a non-empty list of strings", field)
		}
		for _, item := range list {
			name, ok := item.(string)
			if !ok || name == "" || strings.TrimSpace(name) != name {
				return nil, fmt.Errorf("projection.%s must contain non-empty strings without surrounding whitespace", field)
			}
			switch field {
			case "fields":
				for _, segment := range strings.Split(name, ".") {
					if segment == "" || strings.ContainsAny(segment, "*[]") {
						return nil, fmt.Errorf("projection.fields path %q must use dotted field names without wildcards or indexes", name)
					}
				}
				p.Fields = append(p.Fields, name)
			case "env":
				if podSpecPath(resource) == "" || len(validation.IsRelaxedEnvVarName(name)) != 0 {
					return nil, fmt.Errorf("projection.env requires a pod or workload resource and valid environment variable names")
				}
				p.Env = append(p.Env, name)
			case "args":
				if podSpecPath(resource) == "" || (name != "collect" && name != "run") {
					return nil, fmt.Errorf("projection.args requires a pod or workload resource and a supported subcommand")
				}
				p.Args = append(p.Args, name)
			case "keys":
				if resource != "v1/configmaps" || len(validation.IsConfigMapKey(name)) != 0 {
					return nil, fmt.Errorf("projection.keys requires v1/configmaps and valid ConfigMap keys")
				}
				p.Keys = append(p.Keys, name)
			default:
				return nil, fmt.Errorf("unknown projection field %q", field)
			}
		}
	}
	return &p, nil
}

func podSpecPath(resource string) string {
	switch resource {
	case "v1/pods":
		return "spec"
	case "apps/v1/deployments", "apps/v1/statefulsets", "apps/v1/daemonsets", "apps/v1/replicasets",
		"batch/v1/jobs", "v1/replicationcontrollers":
		return "spec.template.spec"
	case "batch/v1/cronjobs":
		return "spec.jobTemplate.spec.template.spec"
	default:
		return ""
	}
}

type fieldSelection struct {
	children       map[string]*fieldSelection
	keep           bool
	preserveObject bool
	filter         func(any) any
}

func (s *fieldSelection) path(path string) *fieldSelection {
	for _, part := range strings.Split(path, ".") {
		if s.children == nil {
			s.children = make(map[string]*fieldSelection)
		}
		if s.children[part] == nil {
			s.children[part] = &fieldSelection{}
		}
		s = s.children[part]
	}
	return s
}

// The recorder and snapshot collector share spec paths for embedded configuration.
//
//go:embed embedded-config.json
var embeddedConfigJSON []byte

var configFields map[string]struct{ Paths []string }

func init() {
	if err := json.Unmarshal(embeddedConfigJSON, &configFields); err != nil {
		panic(err)
	}
}

func configSelection(resource string) *fieldSelection {
	root := &fieldSelection{}
	for _, path := range configFields[resource].Paths {
		root.path("spec." + path).filter = configPresence
	}
	if resource == LoggingServices {
		for _, section := range []string{"spec.fluentd.", "spec.fluentbit.", "spec.fluentbit.aggregator."} {
			for _, name := range []string{"customInputConf", "customFilterConf", "customOutputConf"} {
				root.path(section + name).filter = configText
			}
			root.path(section + "customLuaScriptConf").filter = loggingCustomScripts
		}
	}
	return root
}

func configPresence(value any) any {
	switch v := value.(type) {
	case string:
		return configText(v)
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = configPresence(item)
		}
		return items
	case map[string]any:
		fields := make(map[string]any, len(v))
		for key, item := range v {
			fields[key] = configPresence(item)
		}
		return fields
	}
	return value
}

func compileProjection(resource string, p *Projection, anchorLabels bool) *fieldSelection {
	root := configSelection(resource)
	for _, path := range []string{"apiVersion", "kind", "metadata.name", "metadata.namespace"} {
		root.path(path).keep = true
	}
	if anchorLabels {
		root.path("metadata.labels").keep = true
	}
	for _, path := range p.Fields {
		root.path(path).keep = true
	}
	if resource == LoggingServices {
		// An empty collector section still declares an installation.
		root.path("spec.fluentd").preserveObject = true
		root.path("spec.fluentbit").preserveObject = true
	}
	if resource == "v1/configmaps" {
		data := root.path("data")
		data.keep = len(p.Keys) > 0
		data.filter = func(value any) any {
			source, _ := value.(map[string]any)
			kept := make(map[string]any)
			for _, key := range p.Keys {
				if item, ok := source[key]; ok {
					kept[key] = item
				}
			}
			if len(kept) == 0 {
				return nil
			}
			return kept
		}
	}
	if spec := podSpecPath(resource); spec != "" {
		for _, list := range []string{"containers", "initContainers", "ephemeralContainers"} {
			if len(p.Args) > 0 {
				args := root.path(spec + "." + list + ".args")
				args.keep = true
				args.filter = func(value any) any { return projectArgs(value, p.Args) }
			}

			path := spec + "." + list
			env := root.path(path + ".env")
			env.keep = len(p.Env) > 0
			env.filter = func(value any) any { return projectEnv(value, p.Env) }
			if len(p.Env) > 0 {
				root.path(path + ".name").keep = true
				root.path(path + ".envFrom").keep = true
			}
		}
	}
	return root
}

var configFileArg = regexp.MustCompile(`^/[[:alnum:]_./-]+$`)

func projectArgs(value any, commands []string) any {
	args, _ := value.([]any)
	if len(args) == 1 && args[0] == "collect" && slices.Contains(commands, "collect") {
		return args
	}
	if len(args) >= 2 && args[0] == "run" && slices.Contains(commands, "run") {
		path, _ := args[1].(string)
		if configFileArg.MatchString(path) {
			return args[:2]
		}
	}
	return nil
}

// Project keeps the fields selected by the merged need. The returned object may
// share values with the original, so callers must treat both as read-only.
func (p PlannedRead) Project(object map[string]any) map[string]any {
	if p.projection == nil {
		return object
	}
	if p.environmentRefs != nil {
		return p.projectConfigMap(object)
	}
	selected, _ := p.projection.selectValue(object, false)
	if selected == nil {
		return map[string]any{}
	}
	return selected.(map[string]any)
}

func (s *fieldSelection) selectValue(value any, keep bool) (any, bool) {
	keep = keep || s.keep
	if s.filter != nil {
		if keep {
			filtered := s.filter(value)
			return filtered, filtered != nil
		}
		return nil, false
	}
	if keep && len(s.children) == 0 {
		return value, true
	}
	switch value := value.(type) {
	case map[string]any:
		selected := make(map[string]any)
		if keep {
			selected = maps.Clone(value)
		}
		for key, child := range s.children {
			if field, ok := value[key]; ok {
				if kept, present := child.selectValue(field, keep); present {
					selected[key] = kept
				} else {
					delete(selected, key)
				}
			}
		}
		return selected, keep || s.preserveObject || len(selected) > 0
	case []any:
		selected := make([]any, 0, len(value))
		matched := keep || (len(value) == 0 && s.selectsFields())
		for _, item := range value {
			kept, present := s.selectValue(item, keep)
			if !present {
				// Keep the element's position when another field in the same list matches.
				kept = map[string]any{}
			}
			matched = matched || present
			selected = append(selected, kept)
		}
		return selected, matched
	default:
		return value, keep
	}
}

func (s *fieldSelection) selectsFields() bool {
	if s.keep {
		return true
	}
	for _, child := range s.children {
		if child.selectsFields() {
			return true
		}
	}
	return false
}

// Config text can embed credentials. Keep only the distinction between empty and nonempty strings.
func configText(value any) any {
	if text, ok := value.(string); ok && text != "" {
		// Keep the CRD field type so recorded objects can be admitted on replay.
		return "present"
	}
	return ""
}

func loggingCustomScripts(value any) any {
	scripts, _ := value.(map[string]any)
	presence := make(map[string]any, len(scripts))
	for key, script := range scripts {
		presence[key] = configText(script)
	}
	return presence
}

func projectEnv(value any, names []string) any {
	entries, _ := value.([]any)
	kept := make([]any, 0)
	for _, item := range entries {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		if !slices.Contains(names, name) {
			continue
		}
		projected := map[string]any{"name": name}
		if ref, ok := entry["valueFrom"]; ok {
			projected["valueFrom"] = ref
		}
		if literal, ok := entry["value"].(string); ok {
			switch name {
			case "GRAYLOG_HOST":
				host, port := DestinationAddress(literal, "")
				if host != "" {
					if port != "" {
						host = net.JoinHostPort(host, port)
					}
					projected["value"] = host
				}
			case "GRAYLOG_PORT":
				if port := destinationPort(literal); port != "" {
					projected["value"] = port
				}
			default:
				projected["value"] = stripURLUserinfo(literal)
			}
		}
		kept = append(kept, projected)
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// DestinationAddress returns only the hostname and numeric port of an output address.
func DestinationAddress(address, port string) (string, string) {
	address = strings.Trim(address, "\"'")
	if !strings.Contains(address, "://") {
		if net.ParseIP(address) != nil {
			return address, destinationPort(port)
		}
		address = "//" + address
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) == nil && (host == "" || len(validation.IsDNS1123Subdomain(strings.TrimSuffix(host, "."))) != 0) {
		return "", ""
	}
	if port == "" {
		port = u.Port()
	}
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return host, destinationPort(port)
}

func destinationPort(port string) string {
	if number, err := strconv.Atoi(port); err == nil && number >= 1 && number <= 65535 {
		return strconv.Itoa(number)
	}
	return ""
}

func stripURLUserinfo(value string) string {
	if endpoint, err := url.Parse(value); err == nil && endpoint.Host != "" && endpoint.User != nil {
		endpoint.User = nil
		return endpoint.String()
	}
	return value
}
