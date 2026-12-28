# METADATA
# custom:
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: apps/v1/statefulsets
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: v1/pods
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.deletionTimestamp, spec.nodeName, spec.containers.name, spec.containers.image, spec.containers.ports, spec.initContainers.name, spec.initContainers.image, spec.initContainers.ports, status.phase, status.reason, status.startTime, status.conditions, status.containerStatuses, status.initContainerStatuses]
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields:
#           - metadata.uid
#           - spec.containerRuntimeType
#           - spec.fluentd.containerLogging
#           - spec.fluentbit.containerLogging
#           - spec.fluentbit.aggregator.install
package checks.hlt_002

import data.lib.workload_health as health
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := health.result("logging")
