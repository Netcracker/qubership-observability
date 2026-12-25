package lib.workload_health_test

import data.lib.workload_health as health
import rego.v1

observed := {
	"observedAt": "2026-12-17T13:49:07Z",
	"kubernetes": {"v1/pods": {"outcome": "ok", "items": []}},
}

terminating(timestamp) := {
	"kind": "Pod",
	"metadata": {"name": "collector", "namespace": "telemetry", "deletionTimestamp": timestamp},
	"status": {"phase": "Running", "conditions": [{"type": "Ready", "status": "True"}]},
}

test_termination_past_grace if {
	pod := terminating("2026-12-17T13:39:06Z")
	result := health.row(pod) with input as observed
	result.status == "problem"
	result.reason == "pod collector is terminating"
}

test_termination_at_grace if {
	pod := terminating("2026-12-17T13:39:07Z")
	result := health.row(pod) with input as observed
	result.status == "recorded"
}

test_controller_has_not_seen_change if {
	obj := {
		"kind": "Deployment",
		"metadata": {"generation": 5},
		"spec": {"replicas": 3},
		"status": {"observedGeneration": 4, "readyReplicas": 0},
	}
	health.count_finding(obj, set(), false) == health.verdict("recorded", "controller has not seen the change yet")
}

test_misscheduled_counts_even_during_rollout if {
	obj := {"kind": "DaemonSet", "status": {"numberMisscheduled": 2}}
	findings := health.controller_findings(obj, set(), true)
	health.verdict("problem", "2 pods misscheduled (numberMisscheduled)") in findings
}

test_init_container_failure_names_details if {
	pod := {"metadata": {"name": "collector"}, "status": {"initContainerStatuses": [{
		"name": "setup",
		"restartCount": 4,
		"lastState": {"terminated": {"reason": "OOMKilled"}},
		"state": {"waiting": {"reason": "CrashLoopBackOff"}},
	}]}}
	health.container_failure(pod) == {
		health.verdict("problem", "pod collector container setup: CrashLoopBackOff (4 restarts, last termination: OOMKilled)"),
	}
}

test_startup_uses_status_and_snapshot_time if {
	pod := {
		"metadata": {"creationTimestamp": "2026-12-17T13:48:07Z"},
		"status": {"startTime": "2026-12-17T13:39:06Z"},
	}
	result := health.unready_finding(pod, false, "starting") with input as observed
	result.status == "problem"
}

test_old_unready_pod_during_deployment_rollout_is_recorded if {
	pod := {"status": {"startTime": "2026-12-17T13:39:06Z"}}
	result := health.unready_finding(pod, true, "starting") with input as observed
	result.status == "recorded"
}

test_waiting_container_failures_have_no_grace if {
	every reason in {"ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError"} {
		pod := {
			"kind": "Pod",
			"metadata": {"name": "collector", "namespace": "telemetry"},
			"status": {"phase": "Pending", "containerStatuses": [{
				"name": "collector", "state": {"waiting": {"reason": reason}},
			}]},
		}
		result := health.row(pod) with input as observed
		result.status == "problem"
		contains(result.reason, reason)
	}
}

test_daemonset_ready_surplus_is_a_problem if {
	obj := {"kind": "DaemonSet", "status": {"desiredNumberScheduled": 1, "numberReady": 2}}
	health.verdict("problem", "2 pods for 1 desired") in health.controller_findings(obj, set(), false)
}

test_deployment_uses_its_progress_deadline if {
	obj := {
		"kind": "Deployment",
		"spec": {"progressDeadlineSeconds": 60},
		"status": {"conditions": [{
			"type": "Progressing", "status": "True", "reason": "ReplicaSetUpdated",
			"lastUpdateTime": "2026-12-17T13:48:07Z",
		}]},
	}
	health.rolling(obj, set()) with input as observed
	later := {"observedAt": "2026-12-17T13:49:08Z"}
	health.rolling(obj, set()) == false with input as later
}

test_statefulset_rollout_does_not_hide_old_unready_pod if {
	store := {
		"kind": "StatefulSet",
		"metadata": {"name": "store", "namespace": "telemetry"},
		"spec": {"selector": {"matchLabels": {"app": "store"}}, "replicas": 2},
		"status": {"currentRevision": "old", "updateRevision": "new", "readyReplicas": 1},
	}
	old := {
		"metadata": {"name": "store-0", "namespace": "telemetry", "labels": {"app": "store"}},
		"status": {"phase": "Running", "startTime": "2026-12-17T13:30:07Z"},
	}
	recent := {
		"metadata": {"name": "store-1", "namespace": "telemetry", "labels": {"app": "store"}},
		"status": {
			"phase": "Running", "startTime": "2026-12-17T13:48:07Z",
			"conditions": [{"type": "Ready", "status": "True"}],
		},
	}
	snapshot := object.union(observed, {"kubernetes": {"v1/pods": {"outcome": "ok", "items": [old, recent]}}})
	result := health.row(store) with input as snapshot
	result.status == "problem"
	contains(result.reason, "pod store-0 is not ready")
}

test_denied_statefulsets_keeps_confirmed_deployment_problem if {
	deployment := {
		"metadata": {
			"name": "jaeger-query", "namespace": "telemetry",
			"labels": {"app.kubernetes.io/part-of": "jaeger"},
		},
		"spec": {"replicas": 1, "selector": {"matchLabels": {"app": "jaeger-query"}}},
		"status": {"conditions": [{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}]},
	}
	snapshot := {"kubernetes": {
		"apps/v1/deployments": {"outcome": "ok", "items": [deployment]},
		"apps/v1/statefulsets": {"outcome": "forbidden"},
		"apps/v1/daemonsets": {"outcome": "ok", "items": []},
		"v1/pods": {"outcome": "ok", "items": []},
	}}
	result := health.result("tracing") with input as snapshot
	result.status == "problem"
	contains(result.reason, "access denied")
	count(result.workloads) == 1
	contains(result.workloads[0].reason, "ProgressDeadlineExceeded")
}

# backend_snapshot holds a PlatformMonitoring that requests VMAgent and VMSingle, whose workloads are absent.
backend_snapshot := {"kubernetes": {
	"apps/v1/deployments": {"outcome": "ok", "items": []},
	"apps/v1/statefulsets": {"outcome": "ok", "items": []},
	"apps/v1/daemonsets": {"outcome": "ok", "items": []},
	"v1/pods": {"outcome": "ok", "items": []},
	"monitoring.netcracker.com/v1/platformmonitorings": {"outcome": "ok", "items": [{
		"metadata": {"name": "platform", "namespace": "monitoring", "uid": "root"},
		"spec": {"victoriametrics": {"vmAgent": {"install": true}, "vmSingle": {"install": true}}},
	}]},
	"operator.victoriametrics.com/v1beta1/vmagents": {"outcome": "ok", "items": []},
	"operator.victoriametrics.com/v1beta1/vmsingles": {"outcome": "ok", "items": []},
}}

missing_names(denied) := {id.name | some id, _ in missing} if {
	snapshot := object.union(backend_snapshot, {"kubernetes": {key: {"outcome": "forbidden"} | some key in denied}})
	missing := health.missing_backends("monitoring") with input as snapshot
}

test_absent_backend_is_missing_only_when_its_reads_succeed if {
	missing_names([]) == {"vmagent-k8s", "vmsingle-k8s"}
	missing_names(["apps/v1/deployments"]) == set()
	missing_names(["apps/v1/statefulsets"]) == {"vmsingle-k8s"}
	missing_names(["apps/v1/daemonsets"]) == {"vmsingle-k8s"}
	missing_names(["operator.victoriametrics.com/v1beta1/vmagents"]) == {"vmsingle-k8s"}
	missing_names(["operator.victoriametrics.com/v1beta1/vmsingles"]) == {"vmagent-k8s"}
}

test_missing_backend_replaces_row_of_unowned_workload_with_its_name if {
	unowned := {
		"metadata": {
			"name": "vmsingle-k8s", "namespace": "monitoring", "uid": "workload",
			"labels": {"app.kubernetes.io/part-of": "monitoring"},
		},
		"spec": {"replicas": 1, "selector": {"matchLabels": {"app": "vmsingle"}}},
		"status": {"readyReplicas": 1, "replicas": 1},
	}
	snapshot := object.union(backend_snapshot, {"kubernetes": {"apps/v1/deployments": {"items": [unowned]}}})
	result := health.result("monitoring") with input as snapshot
	reasons := [w.reason | some w in result.workloads; w.name == "vmsingle-k8s"]
	reasons == ["expected workload missing"]
}

short_deployment := {
	"kind": "Deployment",
	"metadata": {"name": "collector", "namespace": "telemetry"},
	"spec": {"replicas": 2, "selector": {"matchLabels": {"app": "collector"}}},
	"status": {"readyReplicas": 1},
}

collector_pod(status) := {
	"metadata": {"name": "collector-1", "namespace": "telemetry", "labels": {"app": "collector"}},
	"status": status,
}

with_pods(pods) := object.union(observed, {"kubernetes": {"v1/pods": {"outcome": "ok", "items": pods}}})

test_shortage_without_pod_findings_is_a_problem if {
	result := health.row(short_deployment) with input as observed
	result.status == "problem"
	result.reason == "1 of 2 desired pods are ready"
}

test_shortage_with_a_starting_pod_is_recorded if {
	starting := collector_pod({"phase": "Pending", "startTime": "2026-12-17T13:48:07Z"})
	result := health.row(short_deployment) with input as with_pods([starting])
	result.status == "recorded"
}

test_shortage_with_denied_pods_is_a_limitation if {
	snapshot := {"observedAt": observed.observedAt, "kubernetes": {"v1/pods": {"outcome": "forbidden"}}}
	result := health.row(short_deployment) with input as snapshot
	result.status == "limitation"
}

test_statefulset_revision_change_is_a_rollout_while_a_pod_is_recent if {
	store := object.union(short_deployment, {
		"kind": "StatefulSet",
		"status": {"currentRevision": "old", "updateRevision": "new"},
	})
	ready := [{"type": "Ready", "status": "True"}]
	recent := collector_pod({"phase": "Running", "startTime": "2026-12-17T13:39:07Z", "conditions": ready})
	during := health.row(store) with input as with_pods([recent])
	during.reason == "rollout in progress"
	old := collector_pod({"phase": "Running", "startTime": "2026-12-17T13:39:06Z", "conditions": ready})
	after := health.row(store) with input as with_pods([old])
	after.reason == "1 of 2 desired pods are ready"
}

test_evicted_pod_is_a_problem if {
	pod := object.union(collector_pod({"phase": "Failed", "reason": "Evicted"}), {"kind": "Pod"})
	result := health.row(pod) with input as observed
	result.status == "problem"
	result.reason == "pod collector-1 failed: Evicted"
}

test_unready_age_starts_at_the_ready_transition if {
	pod := collector_pod({
		"startTime": "2026-12-17T13:30:07Z",
		"conditions": [{"type": "Ready", "status": "False", "lastTransitionTime": "2026-12-17T13:48:07Z"}],
	})
	result := health.unready_finding(pod, false, "not ready") with input as observed
	result.status == "recorded"
}

test_unready_age_of_a_pod_with_no_kubelet_status_starts_at_scheduling if {
	pod := collector_pod({"conditions": [{
		"type": "PodScheduled", "status": "True", "lastTransitionTime": "2026-12-17T13:39:06Z",
	}]})
	result := health.unready_finding(pod, false, "not ready") with input as observed
	result.status == "problem"
}

test_unready_pod_with_no_timestamp_is_a_limitation if {
	result := health.unready_finding(collector_pod({}), false, "not ready") with input as observed
	result.status == "limitation"
	result.reason == "not ready; timestamp unavailable"
}

test_denied_component_list_is_reported if {
	denied := {"kubernetes": {"operator.victoriametrics.com/v1beta1/vmalerts": {"outcome": "forbidden"}}}
	result := health.result("monitoring") with input as object.union(backend_snapshot, denied)
	contains(result.reason, "access denied (HTTP 403) when listing operator.victoriametrics.com/v1beta1/vmalerts")
}
