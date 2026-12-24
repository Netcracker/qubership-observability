# METADATA
# custom:
#   needs:
#     - resource: apps/v1/statefulsets
#       projection:
#         args: [collect]
#         fields: [metadata.labels, spec.template.spec.containers.image]
#     - resource: apps/v1/deployments
#       projection:
#         fields: [metadata.labels, spec.template.spec.containers.image]
package checks.prf_qub_001

import data.lib.kubernetes as k8s
import data.lib.profiler
import data.lib.tracing
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

statefulsets := k8s.served_version(["apps/v1/statefulsets"])
deployments := k8s.served_version(["apps/v1/deployments"])

result := k8s.limitation_for(statefulsets) if not k8s.readable(statefulsets)

else := k8s.limitation_for(deployments) if not k8s.readable(deployments)

else := {"status": "limitation", "value": "unknown", "reason": "profiler collector command is unavailable", "evidence": collectors} if {
	some workload in k8s.items(statefulsets)
	profiler.unresolved(statefulsets, workload)
}

else := {"status": "not_applicable", "value": "not installed"} if count(collectors) == 0

else := {"status": "limitation", "value": "unknown", "reason": reason, "evidence": collectors} if {
	unversioned := {sprintf("%s/%s", [entry.namespace, entry.name]) |
		some entry in collectors
		entry.value.version == ""
	}
	count(unversioned) > 0
	reason := sprintf("no collector image tag or digest in %s", [concat(", ", unversioned)])
} else := {"status": "ok", "value": "present", "evidence": collectors}

collectors := sort({k8s.evidence(resource, workload, "spec.template.spec.containers[].image", {
	"image": container.image,
	"version": version(container.image),
	"layout": layout,
}) |
	some resource in [statefulsets, deployments]
	some workload in k8s.items(resource)
	some container in workload.spec.template.spec.containers
	layout := profiler.collector_layout(resource, workload, container)
})

# An explicit latest tag is still the tag in the Pod template.
version(image) := "latest" if endswith(image, ":latest")

else := tracing.image_version(image)
