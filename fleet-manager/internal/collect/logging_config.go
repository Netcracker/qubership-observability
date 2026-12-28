package collect

import (
	"encoding/json"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/gobwas/glob"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

type loggingLayout struct {
	name, resource, main, directory string
	forwarder                       bool
}

var loggingLayouts = []loggingLayout{
	{"logging-fluentd", "apps/v1/daemonsets", "fluent.conf", "/fluentd/etc", false},
	{"logging-fluentbit", "apps/v1/daemonsets", "fluent-bit.conf", "/fluent-bit/etc", false},
	{"logging-fluentbit-forwarder", "apps/v1/daemonsets", "fluent-bit.conf", "/fluent-bit/etc", true},
	{"logging-fluentbit-aggregator", "apps/v1/statefulsets", "fluent-bit.conf", "/fluent-bit/etc", false},
}

// LoggingConfigFacts reads mounted configurations for owned logging collector workloads.
func LoggingConfigFacts(snap snapshot.Snapshot, forwarder bool, read func(string, string, bool) (int, map[string][]byte)) snapshot.Read {
	facts := result(snapshot.OK, "")
	view := snapshot.View([]snapshot.Need{{Resource: snapshot.LoggingServices}}, snap)
	installations := view[snapshot.LoggingServices].(map[string]any)["items"].([]any)
	for _, layout := range loggingLayouts {
		if layout.forwarder != forwarder {
			continue
		}
		for _, installation := range installations {
			owner := &unstructured.Unstructured{Object: installation.(map[string]any)}
			ns := owner.GetNamespace()
			if len(validation.IsDNS1123Label(ns)) != 0 {
				continue
			}
			for _, workload := range loggingObjects(snap, layout.resource, ns) {
				if workload.GetName() != layout.name || !ownsLoggingWorkload(owner, workload) {
					continue
				}
				source := mountedLoggingConfig(workload, layout)
				if source == "" {
					continue
				}
				status, files := read(ns, source, forwarder)
				fact := loggingConfigFact(status, files, layout, graylogEnvironment(workload))
				if status == http.StatusOK && files != nil {
					fact["customKeys"], fact["luaCollisions"] = loggingCustomKeys(owner, layout, files)
				}
				fact["namespace"], fact["installation"], fact["workload"] = ns, owner.GetName(), layout.name
				facts.Items = append(facts.Items, fact)
			}
		}
	}
	return facts
}

func loggingConfigFact(status int, files map[string][]byte, layout loggingLayout, env map[string]string) map[string]any {
	switch status {
	case http.StatusNotFound:
		return map[string]any{"outcome": "absent", "reason": "Mounted configuration object is missing (HTTP 404)"}
	case http.StatusForbidden:
		return map[string]any{"outcome": "forbidden", "reason": "Reading the mounted configuration is forbidden (HTTP 403)"}
	case http.StatusOK:
		parsed, ok := parseLoggingConfig(files, layout, env)
		if ok {
			parsed["outcome"] = "ok"
			return parsed
		}
		return map[string]any{"outcome": "failed", "reason": "Mounted configuration is invalid, incomplete, or oversized"}
	default:
		return map[string]any{"outcome": "failed", "reason": "The mounted configuration could not be read"}
	}
}

func loggingConfigMapFiles(data map[string]string) map[string][]byte {
	files := make(map[string][]byte, len(data))
	for key, value := range data {
		files[key] = []byte(value)
	}
	return files
}

func loggingObjects(snap snapshot.Snapshot, resource, ns string) []*unstructured.Unstructured {
	entry := snap.Kubernetes[resource]
	read := entry.Cluster
	if read.Outcome == "" {
		read = entry.Namespaces[ns]
	}
	var objects []*unstructured.Unstructured
	if read.Outcome == snapshot.OK {
		for _, item := range read.Items {
			object := &unstructured.Unstructured{Object: item.(map[string]any)}
			if object.GetNamespace() == ns {
				objects = append(objects, object)
			}
		}
	}
	return objects
}

func ownsLoggingWorkload(owner, workload *unstructured.Unstructured) bool {
	for _, ref := range workload.GetOwnerReferences() {
		if ref.APIVersion == owner.GetAPIVersion() && ref.Kind == "LoggingService" &&
			ref.Name == owner.GetName() && ref.UID != "" && ref.UID == owner.GetUID() &&
			ref.Controller != nil && *ref.Controller {
			return true
		}
	}
	return false
}

func mountedLoggingConfig(workload *unstructured.Unstructured, layout loggingLayout) string {
	spec := []string{"spec", "template", "spec"}
	containers, _, _ := unstructured.NestedSlice(workload.Object, append(spec, "containers")...)
	volumes, _, _ := unstructured.NestedSlice(workload.Object, append(spec, "volumes")...)
	for _, item := range containers {
		container := item.(map[string]any)
		if container["name"] != layout.name {
			continue
		}
		mounts, _, _ := unstructured.NestedSlice(container, "volumeMounts")
		for _, item := range mounts {
			mount := item.(map[string]any)
			if mount["mountPath"] != layout.directory || mount["subPath"] != nil || mount["subPathExpr"] != nil {
				continue
			}
			for _, item := range volumes {
				volume := item.(map[string]any)
				if volume["name"] != mount["name"] {
					continue
				}
				source, key := "secret", "secretName"
				if layout.forwarder {
					source, key = "configMap", "name"
				}
				name, _, _ := unstructured.NestedString(volume, source, key)
				_, remapped, _ := unstructured.NestedFieldNoCopy(volume, source, "items")
				if name == layout.name && !remapped {
					return name
				}
			}
		}
	}
	return ""
}

func graylogEnvironment(workload *unstructured.Unstructured) map[string]string {
	containers, _, _ := unstructured.NestedSlice(workload.Object, "spec", "template", "spec", "containers")
	values := make(map[string]string)
	for _, item := range containers {
		container := item.(map[string]any)
		if container["name"] != "logging-fluentd" {
			continue
		}
		env, _, _ := unstructured.NestedSlice(container, "env")
		for _, item := range env {
			entry := item.(map[string]any)
			name, _ := entry["name"].(string)
			value, _ := entry["value"].(string)
			if name == "GRAYLOG_HOST" || name == "GRAYLOG_PORT" {
				values[name] = value
			}
		}
	}
	return values
}

// Only active includes below the mounted directory are traversed. Configuration text never leaves this parser.
func parseLoggingConfig(files map[string][]byte, layout loggingLayout, graylogEnv map[string]string) (map[string]any, bool) {
	patterns, inputs, outputs, systemTypes := []any{}, []any{}, []any{}, []any{}
	visited := make(map[string]bool)
	excludeLayouts := make(map[string]any)
	exclusionsKnown, outputsKnown := true, true
	var visit func(string) bool
	visit = func(key string) bool {
		if visited[key] {
			return true
		}
		visited[key] = true
		body, exists := files[key]
		if !exists {
			return false
		}
		for _, line := range strings.Split(string(body), "\n") {
			directive, value := loggingDirective(line)
			if directive != "@include" {
				continue
			}
			value = strings.Trim(value, "\"'")
			dir, filename := path.Split(value)
			if dir != "" && dir != layout.directory+"/" {
				return false
			}
			if strings.Contains(filename, "*") {
				for _, match := range slices.Sorted(maps.Keys(files)) {
					if matched, _ := path.Match(filename, match); matched && !visit(match) {
						return false
					}
				}
			} else if !visit(filename) {
				return false
			}
		}
		blocks, ok := loggingBlocks(string(body), layout.main == "fluent.conf")
		if !ok {
			return false
		}
		for _, block := range blocks {
			switch block.kind {
			case "input":
				plugin := block.values["name"]
				if layout.main == "fluent.conf" {
					plugin = block.values["@type"]
				}
				if plugin == "tail" && (strings.Contains(block.values["path"], "/var/log/pods/") ||
					strings.Contains(block.values["path"], "/var/log/containers/")) {
					values, valid := loggingPatterns(block.values["exclude_path"], layout.main == "fluent.conf")
					patterns = append(patterns, values...)
					for _, value := range values {
						pattern := value.(string)
						for _, family := range []string{"pods", "containers"} {
							if strings.Contains(block.values["path"], "/var/log/"+family+"/") {
								layouts, _ := excludeLayouts[pattern].([]any)
								excludeLayouts[pattern] = append(layouts, family)
							}
						}
					}
					exclusionsKnown = exclusionsKnown && valid
				}
				if source := loggingInputSource(key, plugin, block.values["path"]); source != "" {
					inputs = append(inputs, source)
					if source == "systemLogging" {
						systemType := map[string]string{
							"/var/log/messages": "varlogmessages", "/var/log/syslog": "varlogsyslog",
						}[block.values["path"]]
						if plugin == "systemd" {
							systemType = "systemd"
						}
						systemTypes = append(systemTypes, systemType)
					}
				}
			case "output":
				// FluentD uses check.conf for its Graylog connectivity probe.
				if layout.main == "fluent.conf" && key == "check.conf" {
					continue
				}
				destination, known := loggingDestination(block.values, graylogEnv)
				outputsKnown = outputsKnown && known
				if destination != nil {
					outputs = append(outputs, destination)
				}
			}
		}
		return true
	}
	if !visit(layout.main) {
		return nil, false
	}
	return map[string]any{
		"patterns": patterns, "excludeLayouts": excludeLayouts,
		"sources": inputs, "systemTypes": systemTypes, "outputs": outputs,
		"exclusionsKnown": exclusionsKnown, "outputsKnown": outputsKnown,
	}, true
}

func loggingDirective(line string) (string, string) {
	line = strings.TrimSpace(line)
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return strings.ToLower(line), ""
	}
	return strings.ToLower(line[:i]), strings.TrimSpace(line[i:])
}

type loggingBlock struct {
	kind   string
	values map[string]string
}

func loggingBlocks(body string, fluentd bool) ([]loggingBlock, bool) {
	var blocks []loggingBlock
	stack := []loggingBlock{}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !fluentd && strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			blocks = append(blocks, loggingBlock{strings.ToLower(strings.Trim(line, "[]")), map[string]string{}})
			stack = blocks[len(blocks)-1:]
			continue
		}
		if fluentd && strings.HasPrefix(line, "<") {
			if !strings.HasSuffix(line, ">") {
				return nil, false
			}
			tag := line[1 : len(line)-1]
			if closing, ok := strings.CutPrefix(tag, "/"); ok {
				if len(stack) == 0 || stack[len(stack)-1].kind != closing {
					return nil, false
				}
				block := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				switch block.kind {
				case "source":
					block.kind = "input"
				case "match", "store":
					block.kind = "output"
				default:
					continue
				}
				blocks = append(blocks, block)
			} else {
				name, _ := loggingDirective(tag)
				stack = append(stack, loggingBlock{name, map[string]string{}})
			}
			continue
		}
		if len(stack) > 0 {
			key, value := loggingDirective(line)
			switch key {
			case "name", "@type", "path", "exclude_path", "host", "port", "endpoint", "url":
				stack[len(stack)-1].values[key] = value
			}
		}
	}
	return blocks, !fluentd || len(stack) == 0
}

func loggingPatterns(value string, fluentd bool) ([]any, bool) {
	if value == "" {
		return nil, true
	}
	patterns := strings.Split(value, ",")
	if fluentd && json.Unmarshal([]byte(value), &patterns) != nil {
		return nil, false
	}
	safe := []any{}
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if !strings.HasPrefix(pattern, "/var/log/") && !strings.HasPrefix(pattern, "/var/lib/docker/containers/") {
			return safe, false
		}
		if strings.ContainsAny(pattern, "\r\n\t @${}") && !fluentd {
			return safe, false
		}
		if _, err := glob.Compile(pattern, '/'); err != nil {
			return safe, false
		}
		safe = append(safe, pattern)
	}
	return safe, true
}

func loggingInputSource(key, plugin, filename string) string {
	switch {
	case plugin == "systemd" && (key == "input-os-messages.conf" || key == "input-messages-systemd.conf"):
		return "systemLogging"
	case plugin != "tail":
		return ""
	}
	switch key {
	case "input-os-messages.conf", "input-messages-var-log-messages.conf", "input-messages-var-log-syslog.conf":
		if filename == "/var/log/messages" || filename == "/var/log/syslog" {
			return "systemLogging"
		}
	case "input-os-audit.conf", "input-audit.conf":
		if filename == "/var/log/audit/audit.log" {
			return "systemAuditLogging"
		}
	case "input-k8s-audit.conf", "input-kube-audit.conf":
		if filename == "/var/log/kubernetes/audit/audit.log" || filename == "/var/log/kubernetes/kube-apiserver-audit.log" {
			return "kubeAuditLogging"
		}
	case "input-k8s-apiserver-audit.conf", "input-kube-apiserver-audit.conf":
		if filename == "/var/log/kube-apiserver/audit.log" || filename == "/var/log/kubernetes/kube-apiserver-audit.log" ||
			filename == "/var/log/openshift-apiserver/audit.log" {
			return "kubeApiserverAuditLogging"
		}
	}
	return ""
}

func loggingDestination(fields, graylogEnv map[string]string) (map[string]any, bool) {
	plugin := fields["name"]
	if plugin == "" {
		plugin = fields["@type"]
	}
	switch plugin {
	case "copy", "relabel", "stdout", "null", "prometheus", "prometheus_exporter",
		"prometheus_remote_write", "file", "detect_exceptions", "fields_parser", "":
		return nil, true
	case "gelf":
		plugin = "graylog"
	case "http", "loki", "opentelemetry", "forward":
	default:
		return nil, false
	}
	address := fields["host"]
	for _, key := range []string{"endpoint", "url"} {
		if value := fields[key]; value != "" {
			address = value
		}
	}
	port := fields["port"]
	if address == `"#{ENV['GRAYLOG_HOST']}"` && port == `"#{ENV['GRAYLOG_PORT']}"` {
		address, port = graylogEnv["GRAYLOG_HOST"], graylogEnv["GRAYLOG_PORT"]
	}
	host, port := snapshot.DestinationAddress(address, port)
	if port == "" && plugin == "loki" && fields["host"] != "" {
		port = "3100"
	}
	if host == "" {
		return nil, false
	}
	return map[string]any{"type": plugin, "host": host, "port": port}, true
}
