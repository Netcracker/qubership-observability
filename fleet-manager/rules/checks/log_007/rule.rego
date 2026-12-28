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
#           - spec.fluentd.graylogOutput
#           - spec.fluentd.output.http.enabled
#           - spec.fluentd.output.loki.enabled
#           - spec.fluentd.output.otel.enabled
#           - spec.fluentbit.graylogOutput
#           - spec.fluentbit.output.http.enabled
#           - spec.fluentbit.output.loki.enabled
#           - spec.fluentbit.output.otel.enabled
#           - spec.fluentbit.aggregator.graylogOutput
#           - spec.fluentbit.aggregator.output.http.enabled
#           - spec.fluentbit.aggregator.output.loki.enabled
#           - spec.fluentbit.aggregator.output.otel.enabled
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#         env: [GRAYLOG_HOST, GRAYLOG_PORT]
#     - resource: apps/v1/statefulsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - derived: loggingForwarderConfig
#     - derived: loggingConfig
#     - resource: v1/namespaces
#       projection:
#         fields: [metadata.name]
#     - resource: v1/services
#       projection:
#         fields: [metadata.name]
package checks.log_007

import data.lib.kubernetes as k8s
import data.lib.logging
import data.lib.service_endpoints as endpoints
import rego.v1

namespaces := k8s.served_version(["v1/namespaces"])

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := logging.config_summary([verdict(instance) |
	some instance in logging.config_instances(true)
])

verdict(instance) := logging.config_unknown(instance) if {
	not logging.mounted_config(instance)
} else := logging.with_config_reads(row, destination_reads(instance)) if {
	"problem" in service_statuses(instance)
	row := logging.config_row(instance, "problem", "destination Service missing", details(instance))
} else := logging.config_row(instance, "limitation", "unknown", details(instance)) if {
	"limitation" in service_statuses(instance)
} else := logging.config_row(instance, "limitation", "unknown", details(instance)) if {
	not logging.mounted_config(instance).outputsKnown
} else := logging.config_row(instance, "problem", "no destination", details(instance)) if {
	count(logging.mounted_config(instance).outputs) == 0
} else := logging.with_config_reads(row, destination_reads(instance)) if {
	row := logging.config_row(instance, "recorded", "destinations recorded", details(instance))
}

destination_reads(instance) := array.concat(
	[endpoints.service_key | count(service_refs(instance)) > 0],
	[namespaces | needs_namespace(instance); k8s.readable(namespaces)],
)

needs_namespace(instance) if {
	some output in logging.mounted_config(instance).outputs
	ref := endpoints.service_dns_ref(output.host, instance.namespace)
	output.host == sprintf("%s.%s", [ref.name, ref.namespace])
	not endpoints.service(ref)
}

namespace_failures(instance) := {k8s.reason(namespaces) | needs_namespace(instance); not k8s.readable(namespaces)}

service_statuses(instance) := {endpoints.service_existence(ref).status | some ref in service_refs(instance)} |
	{"limitation" | count(namespace_failures(instance)) > 0}

# Service DNS names with a .svc suffix and the HA forward target always name a Service. A two-label host names one only
# when its second label is a namespace of the cluster.
service_refs(instance) := {ref |
	some output in logging.mounted_config(instance).outputs
	ref := endpoints.service_dns_ref(output.host, instance.namespace)
	names_service(output.host, ref)
}

names_service(host, _) if regex.match(`\.svc(\.[a-z0-9.-]+)?\.?$`, host)
names_service("fluent-bit-aggregator", _)

names_service(host, ref) if {
	host == sprintf("%s.%s", [ref.name, ref.namespace])
	endpoints.service(ref)
}

names_service(host, ref) if {
	host == sprintf("%s.%s", [ref.name, ref.namespace])
	some namespace in k8s.items(namespaces)
	namespace.metadata.name == ref.namespace
}

details(instance) := concat("\n", array.flatten([
	sort({describe(output) | some output in logging.mounted_config(instance).outputs}),
	sort({status.reason |
		some ref in service_refs(instance)
		status := endpoints.service_existence(ref)
		status.status != "ok"
	}),
	sort(namespace_failures(instance)),
	declaration_details(instance),
	["A mounted output type or address could not be determined" | not logging.mounted_config(instance).outputsKnown],
]))

describe(output) := sprintf("%s %s", [output.type, concat(":", [part | some part in [output.host, output.port]; part != ""])])

declared(instance) := sort({kind |
	some [field, kind] in [["loki", "loki"], ["http", "http"], ["otel", "opentelemetry"]]
	object.get(instance.settings, ["output", field, "enabled"], false) == true
} | {"graylog" | object.get(instance.settings, "graylogOutput", true) == true})

declaration_details(instance) := array.concat(
	[sprintf("LoggingService enables: %s", [concat(", ", declared(instance))])],
	[sprintf("Enabled in LoggingService but absent from mounted outputs: %s", [kind]) |
		some kind in declared(instance)
		not kind in {output.type | some output in logging.mounted_config(instance).outputs}
	],
) if instance.name != "logging-fluentbit-forwarder"

else := []
