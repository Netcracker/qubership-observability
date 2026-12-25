# METADATA
# custom:
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, spec.template.spec.containers.image, spec.template.metadata.labels, spec.template.spec.volumes]
#         env: [TRACING_ENABLED, TRACING_HOST, OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, OTEL_EXPORTER_OTLP_ENDPOINT, JAEGER_COLLECTOR_HOST, ZIPKIN_COLLECTOR_HOST, JAEGER_NS]
#     - resource: apps/v1/statefulsets
#       projection:
#         args: [collect]
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, spec.template.spec.containers.image, spec.template.metadata.labels, spec.template.spec.volumes]
#         env: [TRACING_ENABLED, TRACING_HOST, OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, OTEL_EXPORTER_OTLP_ENDPOINT, JAEGER_COLLECTOR_HOST, ZIPKIN_COLLECTOR_HOST, JAEGER_NS]
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, spec.template.spec.containers.image, spec.template.metadata.labels, spec.template.spec.volumes]
#         env: [TRACING_ENABLED, TRACING_HOST, OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, OTEL_EXPORTER_OTLP_ENDPOINT, JAEGER_COLLECTOR_HOST, ZIPKIN_COLLECTOR_HOST, JAEGER_NS]
#     - resource: v1/configmaps
#       projection:
#         keys: [TRACING_ENABLED, TRACING_HOST, OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, OTEL_EXPORTER_OTLP_ENDPOINT, JAEGER_COLLECTOR_HOST, ZIPKIN_COLLECTOR_HOST, JAEGER_NS, otel.yaml]
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: operator.victoriametrics.com/v1beta1/vmsingles
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: operator.victoriametrics.com/v1beta1/vmalerts
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: operator.victoriametrics.com/v1beta1/vmalertmanagers
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: operator.victoriametrics.com/v1beta1/vmauths
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: integreatly.org/v1alpha1/grafanas
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences]
#     - resource: netcracker.com/v1/patronicores
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1/patroniservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v7/kafkaservices
#       projection:
#         fields: [metadata.name]
#     - resource: v1/namespaces
#       projection:
#         fields: [metadata.name]
#     - resource: v1/services
#       projection:
#         fields: [metadata.labels, spec.selector, spec.ports, spec.clusterIP, spec.clusterIPs, spec.type, spec.externalName]
#     - resource: netcracker.com/v2/dbaasredisadapters
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1/dbaasredisadapters
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v2/rabbitmqservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1/rabbitmqservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1alpha/rabbitmqservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1alpha1/cassandrasupplservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1alpha1/mongodbsupplservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1/zookeeperservices
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1alpha1/zookeeperservices
#       projection:
#         fields: [metadata.name]
#     - resource: clickhouse.altinity.com/v1/clickhouseinstallations
#       projection:
#         fields: [metadata.name]
#     - resource: netcracker.com/v1/opensearchservices
#       projection:
#         fields: [metadata.name]

package checks.trc_004

import data.lib.application_trace_path as trace_path
import data.lib.application_tracing as app
import data.lib.applications
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := app.result(rows)

rows contains row if {
	some workload in applications.controllers
	namespace := workload.metadata.namespace
	findings := {container.name: finding |
		some container in workload.spec.template.spec.containers
		finding := trace_path.path(container, namespace)
	}
	row := app.row(workload, findings)
}
