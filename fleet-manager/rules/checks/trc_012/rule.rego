# METADATA
# custom:
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields:
#           - metadata.labels
#           - spec.selector
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.name
#           - spec.template.spec.containers.image
#           - spec.template.spec.volumes
#     - resource: v1/configmaps
#       namespaces: anchor:apps/v1/deployments?labelSelector=app=open-telemetry-collector
#       projection:
#         keys: [otel.yaml]
package checks.trc_012

import data.lib.kubernetes as k8s
import data.lib.tracing
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(tracing.deployments) if not k8s.readable(tracing.deployments)

else := {
	"status": "not_applicable", "value": "not installed", "reads": [tracing.deployments],
} if {
	count(tracing.otec_deployments) == 0
}

else := k8s.limitation_for(tracing.configmaps) if not k8s.readable(tracing.configmaps)

else := {"status": "limitation", "value": "unknown", "reason": reason, "evidence": evidence} if {
	unreadable := {tracing.object_name(deployment) |
		some deployment in tracing.otec_deployments
		not config_evidence(deployment)
	}
	count(unreadable) > 0
	reason := sprintf("cannot read sampling configuration from otel.yaml for %s", [concat(", ", unreadable)])
} else := {"status": "recorded", "value": "policies and filters recorded", "evidence": evidence} if {
	some entry in evidence
	count(entry.value) > 0
} else := {"status": "recorded", "value": "none", "evidence": evidence}

evidence := [config_evidence(deployment) | some deployment in tracing.otec_deployments]

config_evidence(deployment) := k8s.evidence(tracing.configmaps, source.object, "data.otel.yaml", processors) if {
	source := tracing.otec_config(deployment)
	processors := trace_processors(source.config)
}

trace_processors(config) := {name: processor_evidence(settings) | some name, settings in configured} if {
	pipelines := config.service.pipelines
	is_object(pipelines)
	processors := object.get(config, "processors", {})
	is_object(processors)
	trace_pipelines := [pipeline |
		some name, pipeline in pipelines
		split(name, "/")[0] == "traces"
	]
	every pipeline in trace_pipelines {
		is_object(pipeline)
		names := object.get(pipeline, "processors", [])
		is_array(names)
		every name in names {
			is_string(name)
		}
	}
	configured := {name: object.get(processors, name, null) |
		some pipeline in trace_pipelines
		some name in object.get(pipeline, "processors", [])
		split(name, "/")[0] in {"tail_sampling", "probabilistic_sampler", "filter"}
	}
	every name, settings in configured {
		is_object(settings)
		valid_processor(split(name, "/")[0], settings)
	}
}

# Keep only known paths, including policies nested under composite, and, or not.
processor_evidence(settings) := json.filter(settings, paths) if {
	paths := [parts |
		walk(settings, [path, value])
		parts := [sprintf("%v", [part]) | some part in path]
		every part in parts { not contains(part, "/") }
		safe_setting(concat("/", parts), value)
	]
}

# The settings to keep by the JSON type of their value. A value of any other type is left out.
processor_settings := {
	"number": `sampling_percentage|hash_seed|num_traces|expected_new_traces_per_sec|decision_cache/(non_sampled|sampled)_cache_size`,
	"string": `decision_wait|decision_wait_after_root_received|sampling_precision|mode|error_mode`,
}

policy_path := `policies/[0-9]+/((composite/composite_sub_policy|and/and_sub_policy|not/not_sub_policy)/[0-9]+/)*`

policy_settings := {
	"number": `probabilistic/sampling_percentage|rate_limiting/(spans_per_second|burst_size)|bytes_limiting/(bytes_per_second|burst_capacity)|latency/(upper_)?threshold_ms|span_count/(min|max)_spans|composite/(max_total_spans_per_second|rate_allocation/[0-9]+/percent)`,
	"string": `name|type|(string|numeric|boolean)_attribute/key|status_code/status_codes/[0-9]+|ottl_condition/error_mode|composite/(policy_order/[0-9]+|rate_allocation/[0-9]+/policy)`,
	"boolean": `string_attribute/enabled_regex_matching|(string_attribute|numeric_attribute|boolean_attribute|status_code)/invert_match`,
}

safe_setting(path, value) if regex.match(sprintf(`^(%s)$`, [processor_settings[type_name(value)]]), path)

safe_setting(path, value) if {
	regex.match(sprintf(`^%s(%s)$`, [policy_path, policy_settings[type_name(value)]]), path)
}

# This chart predicate has a fixed, public comparison value. Other expressions can contain credentials.
safe_setting(path, value) if {
	regex.match(`^traces/span/[0-9]+$`, path)
	value == `attributes["sentry.envelop.type"] == "session"`
}

valid_processor(kind, _) if kind != "tail_sampling"

valid_processor("tail_sampling", settings) if {
	is_array(settings.policies)
	every policy in settings.policies {
		is_string(policy.name)
		is_string(policy.type)
	}
}
