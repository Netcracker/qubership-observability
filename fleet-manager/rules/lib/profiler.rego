package lib.profiler

import data.lib.kubernetes as k8s
import data.lib.tracing
import rego.v1

collector_layout(resource, workload, container) := "profiler-backend StatefulSet" if {
	current_candidate(resource, workload, container)
	container.args == ["collect"]
}

current_backend(_, container) if tracing.image_repository(container.image) == "profiler-backend"

current_backend(workload, _) if k8s.labels(workload)["app.kubernetes.io/name"] == "profiler-backend"

collector_layout(resource, workload, container) := "archived profiler-stack collector Deployment" if {
	resource == "apps/v1/deployments"
	k8s.labels(workload)["app.kubernetes.io/part-of"] == "cloud-profiler"
	container.name == "collector"
}

current_candidate(resource, workload, container) if {
	resource == "apps/v1/statefulsets"
	endswith(workload.metadata.name, "-collector")
	current_backend(workload, container)
}

confirmed(resource, workload) if {
	some container in workload.spec.template.spec.containers
	collector_layout(resource, workload, container)
}

# A chart label applies to the whole workload, including sidecars without commands.
unresolved(resource, workload) if {
	some container in workload.spec.template.spec.containers
	current_candidate(resource, workload, container)
	not confirmed(resource, workload)
}
