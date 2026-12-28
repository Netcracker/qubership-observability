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
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#     - resource: operator.victoriametrics.com/v1beta1/vmsingles
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences, spec.replicaCount]
#     - resource: operator.victoriametrics.com/v1beta1/vmalerts
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences, spec.datasource]
#     - resource: operator.victoriametrics.com/v1beta1/vmalertmanagers
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences, spec.replicaCount]
#     - resource: operator.victoriametrics.com/v1beta1/vmauths
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences, spec.replicaCount]
#     - resource: integreatly.org/v1alpha1/grafanas
#       projection:
#         fields: [metadata.uid, metadata.ownerReferences, spec.config.log]
package checks.hlt_001

import data.lib.workload_health as health
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := health.result("monitoring")
