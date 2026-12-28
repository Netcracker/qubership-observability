# METADATA
# custom:
#   scope: service
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.generation, spec.selector, spec.replicas, spec.progressDeadlineSeconds, spec.serviceName, spec.template.metadata.labels, spec.template.spec.containers.name, spec.template.spec.containers.image, spec.template.spec.initContainers.name, spec.template.spec.initContainers.image, status]
#     - resource: v1/pods
#       projection:
#         fields: [metadata.uid, metadata.labels, metadata.ownerReferences, metadata.deletionTimestamp, spec.nodeName, spec.containers.name, spec.containers.image, spec.containers.ports, spec.initContainers.name, spec.initContainers.image, spec.initContainers.ports, status.phase, status.reason, status.startTime, status.conditions, status.containerStatuses, status.initContainerStatuses]
#     - resource: netcracker.com/v1/zookeeperservices
#       projection:
#         fields: [spec.monitoring.dockerImage, spec.monitoring.monitoringType]
#     - resource: netcracker.com/v1alpha1/zookeeperservices
#       projection:
#         fields: [spec.monitoring.dockerImage, spec.monitoring.monitoringType]
#     - resource: v1/services
#     - resource: monitoring.coreos.com/v1/servicemonitors
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.mon_054

import data.lib.infrastructure_monitoring as monitoring
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := monitoring.result("zookeeper")
