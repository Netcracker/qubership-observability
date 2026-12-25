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
package checks.trc_008

import data.lib.kubernetes as k8s
import data.lib.tracing
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(tracing.deployments) if not k8s.readable(tracing.deployments)

else := {"status": "not_applicable", "value": "not installed"} if count(tracing.otec_deployments) == 0

else := {"status": "limitation", "value": "unknown", "reason": reason, "evidence": images} if {
	unversioned := sort({tracing.object_name(deployment) |
		some deployment in tracing.otec_deployments
		tracing.image_version(tracing.otec_image(deployment)) == ""
	})
	count(unversioned) > 0
	reason := sprintf("no recognized collector image with a version in %s", [concat(", ", unversioned)])
} else := {"status": "ok", "value": "installed", "evidence": images}

images := [tracing.image_evidence(deployment, image) |
	some deployment in tracing.otec_deployments
	image := tracing.otec_image(deployment)
	image != ""
]
