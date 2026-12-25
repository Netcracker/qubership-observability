package lib.workload_ownership_test

import data.lib.workload_ownership as ownership
import rego.v1

root := {
	"kind": "PlatformMonitoring", "apiVersion": "monitoring.netcracker.com/v1",
	"metadata": {"name": "platform", "namespace": "monitoring", "uid": "root"},
}

component := {
	"kind": "VMAgent", "apiVersion": "operator.victoriametrics.com/v1beta1",
	"metadata": {"name": "k8s", "namespace": "monitoring", "uid": "component", "ownerReferences": [{
		"kind": "PlatformMonitoring", "apiVersion": "monitoring.netcracker.com/v1",
		"name": "platform", "uid": "root", "controller": true,
	}]},
}

deployment := {
	"kind": "Deployment", "apiVersion": "apps/v1",
	"metadata": {"name": "vmagent", "namespace": "monitoring", "uid": "workload", "ownerReferences": [{
		"kind": "VMAgent", "apiVersion": "operator.victoriametrics.com/v1beta1",
		"name": "k8s", "uid": "component", "controller": true,
	}]},
}

test_controller_chain_follows_component_uid if {
	stranger := object.union(deployment, {"metadata": object.union(deployment.metadata, {
		"namespace": "other", "uid": "unrelated",
	})})
	ownership.descendants(root, {component, deployment, stranger}) == {"root", "component", "workload"}
}

test_pod_selection_matches_expressions_in_workload_namespace if {
	controller := object.union(deployment, {"spec": {"selector": {"matchExpressions": [{
		"key": "app", "operator": "In", "values": ["vmagent"],
	}]}}})
	pod := {"metadata": {"namespace": "monitoring", "labels": {"app": "vmagent"}}}
	ownership.selects(controller, pod)
	not ownership.selects(controller, {"metadata": {"namespace": "other", "labels": {"app": "vmagent"}}})
}
