package collect

import (
	"net/http"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/grafana/alloy/syntax/ast"
	"github.com/grafana/alloy/syntax/parser"
	"go.yaml.in/yaml/v4"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

// ProfilingConfigFacts reads the allowlisted files referenced by Alloy and Beyla workloads.
func ProfilingConfigFacts(snap snapshot.Snapshot, keys map[string]bool, get func(namespace, name string) (int, map[string]string)) snapshot.Read {
	read := result(snapshot.OK, "")
	type configRef struct{ namespace, name, key, tool string }
	type configData struct {
		status  int
		signals []any
	}
	cache := make(map[configRef]configData)
	for _, resource := range []string{"apps/v1/daemonsets", "apps/v1/deployments", "apps/v1/statefulsets"} {
		for _, raw := range snap.Kubernetes[resource].Cluster.Items {
			workload := &unstructured.Unstructured{Object: raw.(map[string]any)}
			pod, _, _ := unstructured.NestedMap(workload.Object, "spec", "template")
			labels, _, _ := unstructured.NestedStringMap(pod, "metadata", "labels")
			containers, _, _ := unstructured.NestedSlice(pod, "spec", "containers")
			for _, rawContainer := range containers {
				container := rawContainer.(map[string]any)
				tool := profilingTool(container, workload.GetLabels(), labels)
				if tool == "" {
					continue
				}
				namespace := workload.GetNamespace()
				name, key := mountedProfilingConfig(pod, container, profilingPath(tool, container))
				item := map[string]any{
					"resource": resource, "namespace": namespace, "workload": workload.GetName(),
					"container": container["name"], "tool": tool,
				}
				ref := configRef{namespace, name, key, tool}
				if profilingKeyAllowed(tool, key, keys) && len(validation.IsDNS1123Label(namespace)) == 0 &&
					len(validation.IsDNS1123Subdomain(name)) == 0 {
					config, found := cache[ref]
					if !found {
						status, data := get(namespace, name)
						config.status = status
						if body, ok := data[key]; ok && status == http.StatusOK {
							config.signals, _ = profilingSignals(tool, body)
						}
						cache[ref] = config
					}
					if config.signals != nil {
						item["signals"] = config.signals
					} else if config.status == http.StatusForbidden {
						item["forbidden"] = true
					} else if config.status != http.StatusOK && config.status != http.StatusNotFound {
						item["outcome"] = string(snapshot.Failed)
					}
				}
				read.Items = append(read.Items, item)
			}
		}
	}
	return read
}

// The Alloy chart's custom key is the single file selected by its command and mount.
func profilingKeyAllowed(tool, key string, keys map[string]bool) bool {
	return keys[key] || (tool == "alloy" && keys["config.alloy"] && len(validation.IsConfigMapKey(key)) == 0)
}

func profilingTool(container map[string]any, workloadLabels, podLabels map[string]string) string {
	image, _, _ := unstructured.NestedString(container, "image")
	repository, _, _ := strings.Cut(image, "@")
	parts := strings.Split(repository, "/")
	name, _, _ := strings.Cut(parts[len(parts)-1], ":")
	if len(parts) >= 2 && parts[len(parts)-2] == "grafana" && (name == "alloy" || name == "beyla") {
		return name
	}
	name, _, _ = unstructured.NestedString(container, "name")
	if name != "alloy" && name != "beyla" {
		return ""
	}
	for _, labels := range []map[string]string{workloadLabels, podLabels} {
		if labels["app.kubernetes.io/name"] == name || labels["app"] == name {
			return name
		}
	}
	return ""
}

func profilingPath(tool string, container map[string]any) string {
	if tool == "alloy" {
		args, _, _ := unstructured.NestedStringSlice(container, "args")
		if len(args) > 1 && args[0] == "run" {
			return args[1]
		}
		return ""
	}
	env, _, _ := unstructured.NestedSlice(container, "env")
	var path string
	for _, raw := range env {
		entry := raw.(map[string]any)
		if entry["name"] == "BEYLA_CONFIG_PATH" {
			path, _, _ = unstructured.NestedString(entry, "value")
		}
	}
	return path
}

func mountedProfilingConfig(pod, container map[string]any, path string) (string, string) {
	if !strings.HasPrefix(path, "/") {
		return "", ""
	}
	volumes, _, _ := unstructured.NestedSlice(pod, "spec", "volumes")
	mounts, _, _ := unstructured.NestedSlice(container, "volumeMounts")
	var volumeName, file string
	var longest int
	for _, raw := range mounts {
		mount := raw.(map[string]any)
		point, _, _ := unstructured.NestedString(mount, "mountPath")
		point = strings.TrimSuffix(point, "/")
		relative, within := strings.CutPrefix(path, point+"/")
		if (within || path == point) && len(point)+1 > longest {
			longest = len(point) + 1
			volumeName, _, _ = unstructured.NestedString(mount, "name")
			file = ""
			if within {
				file = relative
			}
			subPath, _, _ := unstructured.NestedString(mount, "subPath")
			if mount["subPathExpr"] != nil {
				volumeName = ""
			} else if subPath != "" && file != "" {
				file = subPath + "/" + file
			} else if subPath != "" {
				file = subPath
			}
		}
	}
	for _, raw := range volumes {
		volume := raw.(map[string]any)
		if volume["name"] != volumeName {
			continue
		}
		name, _, _ := unstructured.NestedString(volume, "configMap", "name")
		items, _, _ := unstructured.NestedSlice(volume, "configMap", "items")
		if len(items) == 0 {
			return name, file
		}
		for _, rawItem := range items {
			item := rawItem.(map[string]any)
			if item["path"] == file {
				key, _, _ := unstructured.NestedString(item, "key")
				return name, key
			}
		}
	}
	return "", ""
}

func profilingSignals(tool, body string) ([]any, bool) {
	if tool == "alloy" {
		return alloySignals(body)
	}
	signals := make([]any, 0, 2)

	type exporter struct {
		Endpoint string `yaml:"endpoint"`
	}
	var config *struct {
		Metrics    exporter `yaml:"otel_metrics_export"`
		Traces     exporter `yaml:"otel_traces_export"`
		Prometheus struct {
			Port int `yaml:"port"`
		} `yaml:"prometheus_export"`
	}
	if err := yaml.Unmarshal([]byte(body), &config); err != nil || config == nil {
		return nil, false
	}
	if strings.TrimSpace(config.Metrics.Endpoint) != "" || config.Prometheus.Port > 0 {
		signals = append(signals, "metrics")
	}
	if strings.TrimSpace(config.Traces.Endpoint) != "" {
		signals = append(signals, "traces")
	}
	return signals, true
}

func alloySignals(body string) ([]any, bool) {
	file, err := parser.ParseFile("config.alloy", []byte(body))
	if err != nil {
		return nil, false
	}
	var metrics, profiles, traces bool
	for _, stmt := range file.Body {
		component, ok := stmt.(*ast.BlockStmt)
		if !ok || len(component.Name) < 2 {
			continue
		}
		switch component.Name[0] {
		case "pyroscope":
			profiles = true
		case "prometheus":
			metrics = true
		case "otelcol", "beyla":
			traces = traces || alloyTraceOutput(component)
		}
	}
	signals := make([]any, 0, 3)
	if metrics {
		signals = append(signals, "metrics")
	}
	if profiles {
		signals = append(signals, "profiles")
	}
	if traces {
		signals = append(signals, "traces")
	}
	return signals, true
}

func alloyTraceOutput(component *ast.BlockStmt) bool {
	for _, stmt := range component.Body {
		output, ok := stmt.(*ast.BlockStmt)
		if !ok || len(output.Name) != 1 || output.Name[0] != "output" {
			continue
		}
		for _, stmt := range output.Body {
			attr, ok := stmt.(*ast.AttributeStmt)
			if !ok || attr.Name.Name != "traces" {
				continue
			}
			targets, ok := attr.Value.(*ast.ArrayExpr)
			if !ok {
				continue
			}
			for _, target := range targets.Elements {
				if access, ok := target.(*ast.AccessExpr); ok && alloyTraceReceiver(access) {
					return true
				}
			}
		}
	}
	return false
}

func alloyTraceReceiver(access *ast.AccessExpr) bool {
	for {
		switch target := access.Value.(type) {
		case *ast.IdentifierExpr:
			return target.Ident.Name == "otelcol"
		case *ast.AccessExpr:
			access = target
		default:
			return false
		}
	}
}
