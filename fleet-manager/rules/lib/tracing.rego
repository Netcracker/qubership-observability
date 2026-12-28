package lib.tracing

import data.lib.kubernetes as k8s
import rego.v1

configmaps := k8s.served_version(["v1/configmaps"])

deployments := k8s.served_version(["apps/v1/deployments"])

otec_deployments := [deployment |
	some deployment in k8s.items(deployments)
	k8s.labels(deployment).app == "open-telemetry-collector"
]

otec_image(deployment) := image if {
	some container in deployment.spec.template.spec.containers
	container.name == "opentelemetry-collector"
	image := container.image
	image_repository(image) == "qubership-open-telemetry-collector"
} else := ""

image_repository(image) := name_and_tag(image)[0]

# Use the digest when present because it determines the image Kubernetes pulls.
image_version(image) := digest if {
	[_, digest] := split(image, "@")
} else := tag if {
	[_, tag] := name_and_tag(image)
	tag != "latest"
} else := ""

# The last path segment without the digest, so the port of a registry is not read as a tag.
name_and_tag(image) := split(segments[count(segments) - 1], ":") if {
	segments := split(split(image, "@")[0], "/")
}

image_evidence(deployment, image) := k8s.evidence(deployments, deployment, "spec.template.spec.containers[].image", {
	"image": image,
	"version": image_version(image),
})

object_name(obj) := sprintf("%s/%s", [obj.metadata.namespace, obj.metadata.name])

jaeger_collector(obj) if {
	labels := k8s.labels(obj)
	labels["app.kubernetes.io/part-of"] == "jaeger"
	labels["app.kubernetes.io/component"] == "collector"
}

otec_config(deployment) := {"config": yaml.unmarshal(body), "object": cm} if {
	some volume in deployment.spec.template.spec.volumes
	volume.name == "opentelemetry-collector-vol"
	some cm in k8s.items_in(configmaps, deployment.metadata.namespace)
	cm.metadata.name == volume.configMap.name
	body := cm.data["otel.yaml"]
	yaml.is_valid(body)
}
