# METADATA
# custom:
#   scope: cluster
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: v1/pods
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.deletionTimestamp, spec.nodeName, spec.containers.name, spec.containers.image, spec.containers.ports, spec.initContainers.name, spec.initContainers.image, spec.initContainers.ports, status.phase, status.reason, status.startTime, status.conditions, status.containerStatuses, status.initContainerStatuses]
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#       projection:
#         fields: [metadata.uid]
#     - resource: monitoring.coreos.com/v1/servicemonitors
#       projection:
#         fields: [metadata.uid, spec.selector, spec.namespaceSelector, spec.endpoints.port, spec.endpoints.targetPort]
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
#       projection:
#         fields: [metadata.ownerReferences, spec.selector, spec.namespaceSelector, spec.endpoints.port, spec.endpoints.targetPort]
#     - resource: v1/services
#       projection:
#         fields: [metadata.labels, spec.ports.name]
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.mon_040

import data.lib.exporters
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := exporters.result({
	"name": "blackbox-exporter",
	"monitor": "blackbox-exporter",
})
