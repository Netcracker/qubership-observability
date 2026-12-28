# METADATA
# custom:
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields:
#           - metadata.labels
#           - spec.selector
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.name
#           - spec.template.spec.containers.image
#     - resource: v1/services
#       projection:
#         fields:
#           - spec.selector
#           - spec.ports
#           - spec.type
#           - spec.externalName
#           - spec.clusterIP
#           - spec.clusterIPs
#           - spec.ipFamilies
#           - spec.ipFamilyPolicy
package checks.trc_013

import data.lib.kubernetes as k8s
import data.lib.tracing
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

services := k8s.served_version(["v1/services"])

collectors := [deployment |
	some deployment in k8s.items(tracing.deployments)
	tracing.jaeger_collector(deployment)
]

result := k8s.limitation_for(tracing.deployments) if not k8s.readable(tracing.deployments)

else := {
	"status": "not_applicable", "value": "not installed", "reads": [tracing.deployments],
} if {
	count(collectors) == 0
}

else := k8s.limitation_for(services) if not k8s.readable(services)

else := {"status": "problem", "value": "service misconfigured", "reason": reason, "evidence": evidence} if {
	faults := sort({sprintf("%s: %s", [tracing.object_name(deployment), service_fault(deployment)]) |
		some deployment in collectors
	})
	count(faults) > 0
	reason := concat("\n", faults)
} else := {"status": "limitation", "value": "unknown", "reason": reason, "evidence": evidence} if {
	unversioned := sort({tracing.object_name(deployment) |
		some deployment in collectors
		tracing.image_version(collector_image(deployment)) == ""
	})
	count(unversioned) > 0
	reason := sprintf("no collector image version in %s", [concat(", ", unversioned)])
} else := {"status": "ok", "value": "installed", "evidence": evidence}

collector_service(deployment) := svc if {
	some svc in k8s.items_in(services, deployment.metadata.namespace)
	svc.metadata.name == deployment.metadata.name
}

service_fault(deployment) := "collector Service is missing" if {
	not collector_service(deployment)
} else := "Service does not select the collector Pod template" if {
	not service_selects(collector_service(deployment), deployment)
}

service_selects(svc, deployment) if {
	svc.spec.type != "ExternalName"
	k8s.match_labels_selects({"matchLabels": svc.spec.selector}, k8s.labels(deployment.spec.template))
}

collector_image(deployment) := container.image if {
	some container in deployment.spec.template.spec.containers
	container.name == "collector"
} else := image if {
	images := {container.image |
		some container in deployment.spec.template.spec.containers
		tracing.image_repository(container.image) in {"jaeger", "jaeger-collector"}
	}
	count(images) == 1
	some image in images
} else := ""

evidence := array.concat(
	[tracing.image_evidence(deployment, image) |
		some deployment in collectors
		image := collector_image(deployment)
		image != ""
	],
	[k8s.evidence(services, svc, "spec.selector", object.get(svc.spec, "selector", {})) |
		some deployment in collectors
		svc := collector_service(deployment)
	],
)
