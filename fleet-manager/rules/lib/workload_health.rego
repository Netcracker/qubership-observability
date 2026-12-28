package lib.workload_health

import data.lib.installations
import data.lib.kubernetes as k8s
import data.lib.workload_ownership as ownership
import rego.v1

priorities := ["problem", "limitation", "recorded", "disabled", "ok"]
values := {"problem": "unhealthy", "limitation": "unknown", "recorded": "starting or rolling out", "disabled": "scaled to zero", "ok": "healthy"}

verdict(status, reason) := {"status": status, "value": values[status], "reason": reason}

worst(messages) := priorities[min({i | some m in messages; priorities[i] == m.status})]

failure_reason(messages) := concat("; ", sort({m.reason | some m in messages}))

grace_seconds := 600

age(timestamp) := (time.parse_rfc3339_ns(input.observedAt) - time.parse_rfc3339_ns(timestamp)) / 1000000000

overdue(timestamp, message) := verdict("problem", message) if {
	age(timestamp) > grace_seconds
} else := verdict("recorded", message)

condition(obj, type) := [c | some c in obj.status.conditions; c.type == type][0]

transition_time(pod, type) := timestamp if {
	timestamp := condition(pod, type).lastTransitionTime
	timestamp != null
}

unready_since(pod) := timestamp if {
	timestamp := transition_time(pod, "Ready")
} else := pod.status.startTime if {
	pod.status.startTime
} else := transition_time(pod, "PodScheduled")

container_failure(pod) := {verdict("problem", message) |
	some field in ["initContainerStatuses", "containerStatuses"]
	some c in pod.status[field]
	reason := c.state.waiting.reason
	reason in {"CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError"}
	last := object.get(c, ["lastState", "terminated", "reason"], "none recorded")
	restarts := object.get(c, "restartCount", 0)
	message := sprintf("pod %s container %s: %s (%d restarts, last termination: %s)", [
		pod.metadata.name, c.name, reason, restarts, last,
	])
}

# unschedulable returns the condition that reports the scheduling failure.
unschedulable(pod) := c if {
	pod.status.phase == "Pending"
	c := condition(pod, "PodScheduled")
	c.status == "False"
	c.reason == "Unschedulable"
}

scheduling_failure(pod) := {verdict("problem", message) |
	c := unschedulable(pod)
	message := sprintf("pod %s: Unschedulable: %s", [pod.metadata.name, object.get(c, "message", "")])
}

termination(pod) := {overdue(pod.metadata.deletionTimestamp, message) |
	message := sprintf("pod %s is terminating", [pod.metadata.name])
}

failed_pod(pod) := {verdict("problem", message) |
	pod.status.phase == "Failed"
	message := sprintf("pod %s failed: %s", [
		pod.metadata.name, object.get(pod.status, "reason", "reason unavailable"),
	])
}

pod_ready(pod) if condition(pod, "Ready").status == "True"

unready_pod(pod, rolling) := {unready_finding(pod, rolling, message) |
	pod.status.phase in {"Pending", "Running"}
	not pod_ready(pod)
	not unschedulable(pod)
	not pod.metadata.deletionTimestamp
	message := sprintf("pod %s is not ready (%s)", [pod.metadata.name, pod.status.phase])
}

unready_finding(_, true, message) := verdict("recorded", message)

unready_finding(pod, false, message) := overdue(timestamp, message) if {
	timestamp := unready_since(pod)
} else := verdict("limitation", sprintf("%s; timestamp unavailable", [message]))

pod_findings(pod, rolling) := union({
	container_failure(pod),
	scheduling_failure(pod),
	termination(pod),
	failed_pod(pod),
	unready_pod(pod, rolling),
})

desired(obj) := obj.status.desiredNumberScheduled if obj.kind == "DaemonSet"

else := object.get(obj.spec, "replicas", 1)

ready_count(obj) := obj.status.numberReady if obj.kind == "DaemonSet"

else := object.get(obj, ["status", "readyReplicas"], 0)

generation_pending(obj) if obj.metadata.generation > object.get(obj, ["status", "observedGeneration"], 0)

deployment_rollout(obj) if {
	c := condition(obj, "Progressing")
	c.reason in {"NewReplicaSetCreated", "ReplicaSetUpdated", "FoundNewReplicaSet"}
	age(c.lastUpdateTime) <= object.get(obj.spec, "progressDeadlineSeconds", grace_seconds)
} else := false

revision_pending(obj) if {
	obj.kind == "StatefulSet"
	obj.status.updateRevision != obj.status.currentRevision
}

revision_pending(obj) if {
	obj.kind == "DaemonSet"
	object.get(obj.status, "updatedNumberScheduled", 0) < desired(obj)
}

rolling(obj, pods) if deployment_rollout(obj)

else if {
	revision_pending(obj)
	some pod in pods
	age(pod.status.startTime) <= grace_seconds
} else := false

progress_failure(obj) := {verdict("problem", reason) |
	reason := condition(obj, "Progressing").reason
	reason == "ProgressDeadlineExceeded"
}

misscheduled(obj) := {verdict("problem", sprintf("%d pods misscheduled (numberMisscheduled)", [n])) |
	n := obj.status.numberMisscheduled
	n > 0
}

surplus(obj, rolling) := {verdict("problem", sprintf("%d pods for %d desired", [n, desired(obj)])) |
	not rolling
	not generation_pending(obj)
	n := max([object.get(obj, ["status", "replicas"], 0), ready_count(obj)])
	n > desired(obj)
}

# count_finding is undefined when the desired pods are ready.
count_finding(obj, pod_messages, rolling) := verdict("recorded", "controller has not seen the change yet") if {
	generation_pending(obj)
} else := verdict("recorded", "rollout in progress") if {
	rolling
} else := verdict("disabled", "desired pod count is zero") if {
	desired(obj) == 0
} else := verdict(shortage_status(pod_messages), message) if {
	ready_count(obj) < desired(obj)
	message := sprintf("%d of %d desired pods are ready", [ready_count(obj), desired(obj)])
}

shortage_status(pod_messages) := "limitation" if not k8s.readable(ownership.resources.Pod)

else := worst(pod_messages) if count(pod_messages) > 0

else := "problem"

controller_findings(obj, pod_messages, rolling) := set() if obj.kind == "Pod"

else := union({
	progress_failure(obj),
	misscheduled(obj),
	surplus(obj, rolling),
	{finding | finding := count_finding(obj, pod_messages, rolling)},
})

identity(obj) := {"namespace": obj.metadata.namespace, "kind": obj.kind, "name": obj.metadata.name}

row(obj) := object.union(identity(obj), verdict(status, failure_reason(messages))) if {
	pods := ownership.pods(obj)
	pod_messages := {m | some pod in pods; some m in pod_findings(pod, deployment_rollout(obj))}
	messages := union({
		pod_messages,
		controller_findings(obj, pod_messages, rolling(obj, pods)),
		read_failures({ownership.resources.Pod}),
	})
	status := worst(messages | {verdict("ok", "")})
}

failed_read(resource) if not k8s.outcome(resource) in {"ok", "unsupported"}

failed_read(resource) if {
	resource in ownership.resources
	k8s.outcome(resource) == "unsupported"
}

read_failures(resources) := {verdict("limitation", k8s.reason(resource)) |
	some resource in resources
	failed_read(resource)
}

# The operator can run VMAgent as a Deployment, StatefulSet, or DaemonSet.
backend_workload_kinds := {"VMAgent": ["Deployment", "StatefulSet", "DaemonSet"], "VMSingle": ["Deployment"]}

missing_backends(signal) := {id: object.union(id, verdict("problem", "expected workload missing")) |
	signal == "monitoring"
	some [root, kind, name] in installations.expected_backends
	every workload_kind in backend_workload_kinds[kind] {
		k8s.readable(ownership.resources[workload_kind])
	}
	not failed_read(installations.monitoring_components[kind])
	not installations.backend_found(root, kind)
	id := {"namespace": root.metadata.namespace, "kind": "Deployment", "name": name}
}

# A pod counts as standalone only when every controller list that could select it is readable.
known_workload(obj) if obj.kind != "Pod"

known_workload(_) if {
	every kind in ["Deployment", "StatefulSet", "DaemonSet"] {
		k8s.readable(ownership.resources[kind])
	}
}

result(signal) := object.union(verdict(worst(messages), failure_reason(failures)), {"workloads": sort(rows), "reads": reads}) if {
	resources := installations.resources(signal)
	reads := sort({resource | some resource in resources; k8s.readable(resource)})
	failures := read_failures(resources)
	observed := {identity(obj): row(obj) |
		some obj in installations.health_workloads(signal)
		known_workload(obj)
	}

	# A missing backend replaces the row of a workload with its name that the backend does not own.
	rows := {entry | some entry in object.union(observed, missing_backends(signal))}
	messages := rows | failures
	count(messages) > 0
} else := {"status": "not_applicable", "value": "not applicable", "reads": []}
