package lib.workload_ownership

import data.lib.kubernetes as k8s
import data.lib.selectors
import rego.v1

resources := {
	"Deployment": k8s.served_version(["apps/v1/deployments"]),
	"StatefulSet": k8s.served_version(["apps/v1/statefulsets"]),
	"DaemonSet": k8s.served_version(["apps/v1/daemonsets"]),
	"Pod": k8s.served_version(["v1/pods"]),
}

# UID edges require a matching controller identity in the same namespace.
controller_ref(obj, owner) if {
	obj.metadata.namespace == owner.metadata.namespace
	some ref in obj.metadata.ownerReferences
	ref.controller == true
	ref.uid == owner.metadata.uid
	ref.name == owner.metadata.name
	ref.kind == owner.kind
	ref.apiVersion == owner.apiVersion
}

typed_objects(resource, kind) := {object.union(obj, {"kind": kind, "apiVersion": api_version(resource)}) |
	some obj in k8s.items(resource)
}

api_version(resource) := concat("/", array.slice(parts, 0, count(parts) - 1)) if {
	parts := split(resource, "/")
}

controllers := {obj |
	some kind, resource in resources
	kind != "Pod"
	some obj in typed_objects(resource, kind)
}

selects(controller, pod) if {
	controller.metadata.namespace == pod.metadata.namespace
	selectors.selects(controller.spec.selector, k8s.labels(pod))
}

pods(controller) := {pod |
	some pod in typed_objects(resources.Pod, "Pod")
	selects(controller, pod)
} if controller.kind != "Pod"

pods(pod) := {pod} if pod.kind == "Pod"

selected(pod) if {
	some controller in controllers
	selects(controller, pod)
}

# Pods selected by a controller are evaluated in that controller's row.
workloads := controllers | {pod |
	some pod in typed_objects(resources.Pod, "Pod")
	not selected(pod)
	object.get(pod, ["status", "phase"], "") != "Succeeded"
}

# descendants returns the reachable owner UIDs, including the installation itself.
descendants(root, candidates) := graph.reachable(edges, {root.metadata.uid}) if {
	owners := {obj.metadata.uid: obj | some obj in (candidates | {root})}
	links := {[ref.uid, child.metadata.uid] |
		some child in candidates
		some ref in child.metadata.ownerReferences
		ref.controller == true
		controller_ref(child, owners[ref.uid])
	}
	edges := {uid: children |
		some uid in object.keys(owners)
		children := {child | some [parent, child] in links; parent == uid}
	}
}
