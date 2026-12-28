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
#           - spec.fluentd.excludePath
#           - spec.fluentbit.excludePath
#     - resource: apps/v1/daemonsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - resource: apps/v1/statefulsets
#       projection:
#         fields: [metadata.ownerReferences, spec.template.spec.volumes, spec.template.spec.containers.name, spec.template.spec.containers.volumeMounts]
#     - derived: loggingForwarderConfig
#     - derived: loggingConfig
#     - resource: v1/nodes
#       projection:
#         fields: [status.nodeInfo.containerRuntimeVersion]
#     - resource: v1/pods
#       projection:
#         fields:
#           - metadata.uid
#           - spec.nodeName
#           - status.containerStatuses
#           - status.initContainerStatuses
#           - status.ephemeralContainerStatuses
package checks.log_003

import data.lib.kubernetes as k8s
import data.lib.logging

import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := logging.config_summary([verdict(instance) |
	some instance in logging.config_instances(false)
])

nodes := k8s.served_version(["v1/nodes"])
pods := k8s.served_version(["v1/pods"])

verdict(instance) := logging.config_unknown(instance) if {
	not logging.mounted_config(instance)
} else := logging.config_row(instance, "limitation", "unknown", "Mounted tail exclusion patterns could not be parsed") if {
	not logging.mounted_config(instance).exclusionsKnown
} else := logging.config_row(instance, "ok", "no exclusions", "") if {
	count(mounted(instance) | declared(instance)) == 0
} else := logging.config_row(instance, "limitation", "unknown", k8s.reason(unread[0])) if {
	unread := [key | some key in inventory_reads(instance); not k8s.readable(key)]
	count(unread) > 0
} else := logging.with_config_reads(row, inventory_reads(instance)) if {
	count(exclusion_issues(instance)) > 0
	row := logging.config_row(instance, "limitation", "unknown", details(instance))
} else := logging.with_config_reads(row, inventory_reads(instance)) if {
	row := logging.config_row(instance, "recorded", "exclusions recorded", details(instance))
}

inventory_reads(instance) := [pods, nodes] if instance.runtime == ""

else := [pods]

details(instance) := concat("\n", array.concat(
	sort(exclusion_issues(instance)),
	[pattern_summary(instance, pattern) | some pattern in sort(mounted(instance))],
))

exclusion_issues(instance) := {
sprintf("%s — declared, absent from mounted configuration", [pattern]) |
	some pattern in (declared(instance) - mounted(instance))
} | {
sprintf("Log path runtime is unavailable or conflicts with the mounted container input for %s/%s", [
	pod.metadata.namespace, pod.metadata.name,
]) |
	some pod in k8s.items(pods)
	count(container_statuses(pod)) > 0
	some pattern in mounted(instance)
	not matches_layout(instance, pod, pattern)
}

mounted(instance) := {pattern | some pattern in logging.mounted_config(instance).patterns}

declared(instance) := {pattern |
	some pattern in object.get(instance.settings, "excludePath", [])
} if instance.name == "logging-fluentd"

else := {pattern |
	some part in split(object.get(instance.settings, "excludePath", ""), ",")
	pattern := trim_space(part)
	pattern != ""
}

pattern_summary(instance, pattern) := sprintf("%s — %d matching pods%s", [pattern, count(matches), match_list(matches)]) if {
	matches := sort({sprintf("%s/%s", [pod.metadata.namespace, pod.metadata.name]) |
		some pod in k8s.items(pods)
		matches_layout(instance, pod, pattern)
		some logfile in paths(pod, layout(instance, pod))
		glob.match(pattern, ["/"], logfile)
	})
}

match_list(matches) := sprintf(": %s", [concat(", ", matches)]) if count(matches) > 0

else := ""

matches_layout(instance, pod, pattern) if {
	layout(instance, pod) in logging.mounted_config(instance).excludeLayouts[pattern]
}

# The directory under /var/log that holds the pod's container logs, undefined for an unknown runtime.
layout(instance, pod) := {"docker": "containers", "containerd": "pods", "cri-o": "pods"}[runtime(instance, pod)]

runtime(instance, pod) := instance.runtime if instance.runtime != ""

else := rt if {
	some node in k8s.items(nodes)
	node.metadata.name == pod.spec.nodeName
	rt := split(node.status.nodeInfo.containerRuntimeVersion, "://")[0]
}

container_statuses(pod) := [status |
	some field in ["containerStatuses", "initContainerStatuses", "ephemeralContainerStatuses"]
	some status in pod.status[field]
]

paths(pod, "containers") := {file |
	some status in container_statuses(pod)
	[_, id] := split(status.containerID, "://")
	file := sprintf("/var/log/containers/%s_%s_%s-%s.log", [pod.metadata.name, pod.metadata.namespace, status.name, id])
}

paths(pod, "pods") := {file |
	some status in container_statuses(pod)
	some attempt in {0, object.get(status, "restartCount", 0)}
	file := sprintf("/var/log/pods/%s_%s_%s/%s/%d.log", [
		pod.metadata.namespace, pod.metadata.name, pod.metadata.uid, status.name, attempt,
	])
}
