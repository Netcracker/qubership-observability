# METADATA
# custom:
#   needs:
#     - resource: apps/v1/daemonsets
#       projection:
#         env: [BEYLA_CONFIG_PATH]
#         args: [run]
#         fields:
#           - metadata.labels
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.image
#           - spec.template.spec.containers.volumeMounts
#           - spec.template.spec.volumes.name
#           - spec.template.spec.volumes.configMap
#           - status.desiredNumberScheduled
#     - resource: apps/v1/deployments
#       projection:
#         env: [BEYLA_CONFIG_PATH]
#         args: [run]
#         fields:
#           - metadata.labels
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.image
#           - spec.template.spec.containers.volumeMounts
#           - spec.template.spec.volumes.name
#           - spec.template.spec.volumes.configMap
#           - spec.replicas
#     - resource: apps/v1/statefulsets
#       projection:
#         env: [BEYLA_CONFIG_PATH]
#         args: [run]
#         fields:
#           - metadata.labels
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.image
#           - spec.template.spec.containers.volumeMounts
#           - spec.template.spec.volumes.name
#           - spec.template.spec.volumes.configMap
#           - spec.replicas
#     - derived: profilingConfigs
#       projection:
#         keys: [config.alloy, beyla-config.yml]
package checks.prf_ebpf_001

import data.lib.kubernetes as k8s
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

daemonsets := k8s.served_version(["apps/v1/daemonsets"])
deployments := k8s.served_version(["apps/v1/deployments"])
statefulsets := k8s.served_version(["apps/v1/statefulsets"])
configs := "profilingConfigs"

result := object.union(k8s.limitation_for(missing[0]), {"evidence": inventory}) if {
	missing := [resource |
		some resource in [daemonsets, deployments, statefulsets, configs]
		not k8s.readable(resource)
	]
	count(missing) > 0
}

else := {"status": "not_applicable", "value": "not installed"} if count(inventory) == 0

else := {
	"status": "limitation",
	"value": "unknown",
	"reason": "access denied (HTTP 403) when reading profiling ConfigMaps",
	"evidence": inventory,
} if {
	some item in k8s.items(configs)
	item.forbidden
}

else := {"status": "limitation", "value": "unknown", "reason": reason, "evidence": inventory} if {
	unreadable := {sprintf("%s/%s/%s", [entry.resource, entry.namespace, entry.name]) |
		some entry in inventory
		entry.value.signals == "unknown"
	}
	count(unreadable) > 0
	reason := sprintf("cannot determine configured signals for %s", [concat(", ", unreadable)])
} else := {"status": "recorded", "value": "inventory recorded", "evidence": inventory}

inventory := sort({k8s.evidence(item.resource, workload, "spec.template.spec.containers[].image", {
	"tool": item.tool,
	"image": container.image,
	"scale": scale(item.resource, workload),
	"signals": object.get(item, "signals", "unknown"),
}) |
	some item in k8s.items(configs)
	some workload in k8s.items_in(item.resource, item.namespace)
	workload.metadata.name == item.workload
	some container in workload.spec.template.spec.containers
	container.name == item.container
})

scale(resource, workload) := {"desired nodes": workload.status.desiredNumberScheduled} if {
	resource == daemonsets
} else := {"replicas": workload.spec.replicas}
