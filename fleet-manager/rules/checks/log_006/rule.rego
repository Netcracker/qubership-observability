# METADATA
# custom:
#   scope: workload
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields:
#           - metadata.uid
#           - spec.fluentd.customInputConf
#           - spec.fluentd.customFilterConf
#           - spec.fluentd.customOutputConf
#           - spec.fluentbit.customInputConf
#           - spec.fluentbit.customFilterConf
#           - spec.fluentbit.customOutputConf
#           - spec.fluentbit.customLuaScriptConf
#           - spec.fluentbit.aggregator.customFilterConf
#           - spec.fluentbit.aggregator.customOutputConf
#           - spec.fluentbit.aggregator.customLuaScriptConf
#           - spec.fluentbit.aggregator.install
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - resource: apps/v1/statefulsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - derived: loggingForwarderConfig
#     - derived: loggingConfig
package checks.log_006

import data.lib.kubernetes as k8s
import data.lib.logging

import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := logging.config_summary([verdict(instance) |
	some instance in logging.config_instances(true)
])

workload_resource := {"DaemonSet": "apps/v1/daemonsets", "StatefulSet": "apps/v1/statefulsets"}

verdict(instance) := logging.config_row(instance, "limitation", "unknown", k8s.reason(resource)) if {
	resource := workload_resource[instance.kind]
	not k8s.readable(resource)
} else := logging.config_unknown(instance) if {
	not custom_config(instance)
} else := custom_row(instance, "ok", "no custom parts", "No custom pipeline settings or non-empty custom keys.") if {
	count(details(instance)) == 0
} else := custom_row(instance, "recorded", "custom parts recorded", concat("\n", details(instance)))

custom_config(instance) := fact if {
	fact := logging.config_record(instance)
	fact.customKeys
}

custom_row(instance, status, value, reason) := object.union(row, {
	"reads": [logging.configuration_installations, workload_resource[instance.kind], key],
	"evidence": [k8s.evidence(logging.config_resource(key), identity, "mounted custom keys", "readable")],
}) if {
	row := logging.config_row(instance, status, value, reason)
	key := logging.config_key(instance)
	identity := {"metadata": {"namespace": instance.namespace, "name": instance.name}}
}

slots := {
	"customInputConf": "input-custom.conf",
	"customFilterConf": "filter-custom.conf",
	"customOutputConf": "output-custom.conf",
}

# The custom slot the operator does not generate for an HA workload.
excluded_slot := {
	"logging-fluentbit-forwarder": "customOutputConf",
	"logging-fluentbit-aggregator": "customInputConf",
}

details(instance) := sort(slot_lines | script_lines | unapplied | outside_layout) if {
	config := custom_config(instance)
	excluded := object.get(excluded_slot, instance.name, "")
	declared := {field | some field, _ in slots; object.get(instance.settings, field, "") != ""}
	slot_lines := {line |
		some field, key in slots
		field != excluded
		line := part_line(field, key, config.customKeys, field in declared)
	}
	scripts := object.keys(object.get(instance.settings, "customLuaScriptConf", {}))
	mounted_scripts := {key | some key, _ in config.customKeys; endswith(key, ".lua")}
	script_lines := {concat("; ", array.concat([line], collision)) |
		some key in (scripts | mounted_scripts)
		line := part_line("customLuaScriptConf", key, config.customKeys, key in scripts)
		collision := [note | note := config.luaCollisions[key]]
	}
	unapplied := {"customOutputConf set in LoggingService, not applied in HA forwarder mode" |
		excluded == "customOutputConf"
		excluded in declared
	}
	outside_layout := {sprintf("%s: mounted, non-empty (outside this layout's generated custom slots)", [slots[excluded]]) |
		config.customKeys[slots[excluded]]
	}
}

# Undefined for a part that is neither declared nor mounted with content.
part_line(field, key, keys, declared) := sprintf("%s %s: %s (%s)", [field, key, mounted_state[mounted], declared_state[declared]]) if {
	mounted := object.get(keys, key, "missing")
	true in {declared, mounted}
}

mounted_state := {
	true: "mounted, non-empty",
	false: "mounted, empty",
	"missing": "missing from mounted configuration",
}

declared_state := {true: "set in LoggingService", false: "unset in LoggingService"}
