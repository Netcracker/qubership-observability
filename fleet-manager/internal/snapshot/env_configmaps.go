package snapshot

import (
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

var environmentWorkloads = []string{"apps/v1/deployments", "apps/v1/statefulsets", "apps/v1/daemonsets"}

type configMapRef struct {
	namespace string
	name      string
}

// WithEnvironmentReferences limits environment keys in ConfigMap data to references
// from collected workload templates. Direct references and prefixes can rename keys.
func (p PlannedRead) WithEnvironmentReferences(snap Snapshot) PlannedRead {
	if len(p.environmentKeys) == 0 {
		return p
	}
	p.environmentRefs = make(map[configMapRef]map[string]bool)
	for _, resource := range environmentWorkloads {
		read := snap.Kubernetes[resource].Cluster
		if read.Outcome != OK {
			continue
		}
		for _, raw := range read.Items {
			workload, _ := raw.(map[string]any)
			namespace, _, _ := unstructured.NestedString(workload, "metadata", "namespace")
			for _, kind := range []string{"containers", "initContainers"} {
				containers, _, _ := unstructured.NestedSlice(workload, "spec", "template", "spec", kind)
				for _, item := range containers {
					container, _ := item.(map[string]any)
					p.addEnvironmentReferences(namespace, container)
				}
			}
		}
	}
	return p
}

func (p PlannedRead) addEnvironmentReferences(namespace string, container map[string]any) {
	add := func(name, key string) {
		if name == "" || key == "" {
			return
		}
		ref := configMapRef{namespace: namespace, name: name}
		if p.environmentRefs[ref] == nil {
			p.environmentRefs[ref] = make(map[string]bool)
		}
		p.environmentRefs[ref][key] = true
	}

	entries, _, _ := unstructured.NestedSlice(container, "env")
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		name, _, _ := unstructured.NestedString(entry, "name")
		if !slices.Contains(p.environmentKeys, name) {
			continue
		}
		configMap, _, _ := unstructured.NestedString(entry, "valueFrom", "configMapKeyRef", "name")
		key, _, _ := unstructured.NestedString(entry, "valueFrom", "configMapKeyRef", "key")
		add(configMap, key)
	}
	sources, _, _ := unstructured.NestedSlice(container, "envFrom")
	for _, raw := range sources {
		source, _ := raw.(map[string]any)
		configMap, _, _ := unstructured.NestedString(source, "configMapRef", "name")
		prefix, _, _ := unstructured.NestedString(source, "prefix")
		for _, name := range p.environmentKeys {
			if key, matches := strings.CutPrefix(name, prefix); matches {
				add(configMap, key)
			}
		}
	}
}

func (p PlannedRead) projectConfigMap(object map[string]any) map[string]any {
	selected, _ := p.projection.selectValue(object, false)
	if selected == nil {
		return map[string]any{}
	}
	projected := selected.(map[string]any)
	data, _, _ := unstructured.NestedMap(projected, "data")
	if data == nil {
		data = make(map[string]any)
	}
	for _, key := range p.environmentKeys {
		delete(data, key)
	}
	namespace, _, _ := unstructured.NestedString(object, "metadata", "namespace")
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	raw, _, _ := unstructured.NestedStringMap(object, "data")
	for key := range p.environmentRefs[configMapRef{namespace: namespace, name: name}] {
		if value, ok := raw[key]; ok {
			data[key] = stripURLUserinfo(value)
		}
	}
	if len(data) == 0 {
		delete(projected, "data")
	} else {
		projected["data"] = data
	}
	return projected
}
