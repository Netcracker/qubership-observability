package collect

import (
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// loggingCustomKeys inspects presence without parsing custom configuration.
func loggingCustomKeys(owner *unstructured.Unstructured, layout loggingLayout, files map[string][]byte) (map[string]any, map[string]string) {
	keys := make(map[string]any)
	collisions := make(map[string]string)
	slots := map[string]string{
		"input-custom.conf": "customInputConf", "filter-custom.conf": "customFilterConf", "output-custom.conf": "customOutputConf",
	}
	for key := range slots {
		if body, exists := files[key]; exists {
			keys[key] = len(body) != 0
		}
	}
	if layout.name == "logging-fluentd" {
		return keys, collisions
	}

	section := []string{"spec", "fluentbit"}
	if layout.name == "logging-fluentbit-aggregator" {
		section = append(section, "aggregator")
	}
	settings, _, _ := unstructured.NestedMap(owner.Object, section...)
	scripts, _, _ := unstructured.NestedMap(settings, "customLuaScriptConf")
	generated := fluentBitGeneratedKeys[layout.name]
	for key, body := range files {
		_, declared := scripts[key]
		builtIn := slices.Contains(generated, key)
		if declared || (strings.HasSuffix(key, ".lua") && !builtIn) {
			keys[key] = len(body) != 0
		}
	}
	for key := range scripts {
		if note := luaCollision(settings, layout, key, slots[key], slices.Contains(generated, key)); note != "" {
			collisions[key] = note
		}
	}
	return keys, collisions
}

func luaCollision(settings map[string]any, layout loggingLayout, key, field string, builtIn bool) string {
	switch {
	case key == "loki-labels.json" && layout.name == "logging-fluentbit":
		return "generated Loki labels take precedence when label mapping is enabled"
	case key == "loki-labels.json" && layout.name == "logging-fluentbit-aggregator":
		return "Lua key takes precedence over generated Loki labels when label mapping is enabled"
	case builtIn:
		return "Lua key overrides a generated configuration key when applied"
	}
	value, _ := settings[field].(string)
	if value == "" {
		return ""
	}
	switch field {
	case "customOutputConf":
		switch layout.name {
		case "logging-fluentbit":
			return "customOutputConf takes precedence over the Lua key in standalone mode"
		case "logging-fluentbit-forwarder":
			return ""
		}
	case "customInputConf":
		if layout.name == "logging-fluentbit-aggregator" {
			return ""
		}
	}
	return "Lua key overrides a generated configuration key when applied"
}

// Generated keys in logging operator commit 09bcea09 and the count_fields.lua script
// shipped by the lab's v14.33.0 operator. The script was removed from later templates.
var fluentBitGeneratedKeys = map[string][]string{
	"logging-fluentbit": {
		"count_fields.lua", "filter-add-stream.conf", "filter-audit.conf", "filter-concat.conf",
		"filter-define-format.conf", "filter-empty-log.conf", "filter-enrich-fields.conf",
		"filter-events-reader.conf", "filter-generic.conf", "filter-http-routing.conf",
		"filter-kubernetes-mock.conf", "filter-nonsupported-levels.conf", "filter-post-generic.conf",
		"filter-rewrite-tag.conf", "filter-system.conf", "filter-unparsed-log-counter.conf",
		"filter-validate.conf", "fluent-bit.conf", "input-audit.conf",
		"input-containerd.conf", "input-docker.conf", "input-kube-apiserver-audit.conf",
		"input-kube-audit.conf", "input-messages-systemd.conf", "input-messages-var-log-messages.conf",
		"input-messages-var-log-syslog.conf", "input-ocp-audit.conf", "output-graylog.conf",
		"output-http.conf", "output-loki.conf", "output-opentelemetry.conf",
		"output-prometheus-log-to-metrics.conf", "parse_key_value.lua", "parsers.conf",
		"update_level_syslog.lua",
	},
	"logging-fluentbit-forwarder": {
		"filter-concat.conf", "filter-enrich-fields.conf", "filter-kubernetes-mock.conf",
		"filter-kubernetes.conf", "filter-rewrite-tag.conf", "fluent-bit.conf",
		"input-audit.conf", "input-containerd.conf", "input-docker.conf",
		"input-kube-apiserver-audit.conf", "input-kube-audit.conf", "input-messages-systemd.conf",
		"input-messages-var-log-messages.conf", "input-messages-var-log-syslog.conf", "input-ocp-audit.conf",
		"output-forward.conf", "parsers.conf", "upstream-forward.conf",
	},
	"logging-fluentbit-aggregator": {
		"extract_hostname.lua", "count_fields.lua", "filter-add-stream.conf", "filter-audit.conf",
		"filter-define-format.conf", "filter-empty-log.conf", "filter-enrich-fields.conf",
		"filter-events-reader.conf", "filter-generic.conf", "filter-http-routing.conf",
		"filter-nonsupported-levels.conf", "filter-post-generic.conf", "filter-system.conf",
		"filter-unparsed-log-counter.conf", "filter-validate.conf", "fluent-bit.conf",
		"input-forward.conf", "output-graylog.conf", "output-http.conf",
		"output-loki.conf", "output-opentelemetry.conf", "output-prometheus-log-to-metrics.conf",
		"parse_key_value.lua", "parsers.conf", "update_level_syslog.lua",
	},
}
