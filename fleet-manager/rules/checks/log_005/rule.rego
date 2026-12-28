# METADATA
# custom:
#   scope: workload
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields:
#           - metadata.uid
#           - spec.containerRuntimeType
#           - spec.fluentd.containerLogging
#           - spec.fluentbit.containerLogging
#           - spec.fluentbit.aggregator.install
#           - spec.fluentd.systemLogging
#           - spec.fluentd.systemLogType
#           - spec.fluentd.systemAuditLogging
#           - spec.fluentd.kubeAuditLogging
#           - spec.fluentd.kubeApiserverAuditLogging
#           - spec.fluentbit.systemLogging
#           - spec.fluentbit.systemLogType
#           - spec.fluentbit.systemAuditLogging
#           - spec.fluentbit.kubeAuditLogging
#           - spec.fluentbit.kubeApiserverAuditLogging
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - resource: apps/v1/statefulsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - derived: loggingForwarderConfig
#     - derived: loggingConfig
package checks.log_005

import data.lib.logging

import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := logging.config_summary([verdict(instance) |
	some instance in logging.config_instances(false)
])

sources := ["systemLogging", "systemAuditLogging", "kubeAuditLogging", "kubeApiserverAuditLogging"]

verdict(instance) := logging.config_unknown(instance) if {
	not logging.mounted_config(instance)
} else := logging.config_row(instance, "limitation", "unknown", details(instance)) if {
	"unknown" in source_states(instance)
} else := logging.config_row(instance, "recorded", "sources not collected", details(instance)) if {
	"not collected" in source_states(instance)
} else := logging.config_row(instance, "ok", "all sources collected", details(instance))

details(instance) := concat("\n", [sprintf("%s: %s (%s)", [source, state, declared(instance, source)]) |
	some source in sources
	state := source_states(instance)[source]
])

source_states(instance) := {source: source_state(instance, source) | some source in sources}

source_state(instance, source) := "not collected" if {
	not source in logging.mounted_config(instance).sources
} else := "unknown" if {
	instance.settings[source] == false
} else := "unknown" if {
	source == "systemLogging"
	expected := instance.settings.systemLogType
	expected != ""
	not expected in logging.mounted_config(instance).systemTypes
} else := "collected"

declared(instance, source) := sprintf("enabled in LoggingService for %s", [expected]) if {
	source == "systemLogging"
	instance.settings.systemLogging
	expected := instance.settings.systemLogType
	expected != ""
} else := "enabled in LoggingService" if instance.settings[source]

else := "not enabled in LoggingService"
