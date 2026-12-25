# METADATA
# description: |
#   Follow a selected PodMonitor through its converted scrape to pod container ports.
package lib.pod_monitor_chain

import data.lib.kubernetes as k8s
import data.lib.monitor_chain as chain
import data.lib.scrape
import data.lib.scrape_jobs as jobs
import data.lib.selectors
import data.lib.workload_ownership as ownership
import rego.v1

podmonitors := k8s.served_version(["monitoring.coreos.com/v1/podmonitors"])

vmpodscrapes := k8s.served_version(["operator.victoriametrics.com/v1beta1/vmpodscrapes"])

pods := k8s.served_version(["v1/pods"])

pod_entry_for(pm, selection) := object.union(verdict, {
	"namespace": pm.metadata.namespace,
	"name": "",
	"monitor": chain.monitor_id(pm),
	"evidence": array.concat([identity], array.concat(selection.evidence, object.get(verdict, "evidence", []))),
}) if {
	verdict := pod_monitor_verdict_for(pm, selection, null)
	identity := k8s.evidence(podmonitors, pm, "metadata.name", pm.metadata.name)
}

# A null workload checks the converted scrape against every Pod it selects. With a workload, the
# monitor and the converted scrape must each match the Pods of that workload.
pod_monitor_verdict_for(pm, selection, workload) := {
	"status": "limitation", "value": "unknown", "reason": selection.reason, "reads": [podmonitors],
} if selection.state == "unknown"

else := {
	"status": "problem", "value": "monitor unselected", "reason": selection.reason, "reads": [podmonitors, jobs.fact],
} if {
	selection.state == "unselected"
}

else := k8s.limitation_for(vmpodscrapes) if not k8s.readable(vmpodscrapes)

else := k8s.limitation_for(pods) if not k8s.readable(pods)

else := object.union(verdict, {"evidence": array.concat([conversion], object.get(verdict, "evidence", []))}) if {
	target := converted_pod_scrapes[[pm.metadata.namespace, pm.metadata.name]]
	verdict := converted_pod_verdict(pm, target, workload)
	conversion := k8s.evidence(vmpodscrapes, target, "metadata.name", target.metadata.name)
} else := {
	"status": "limitation", "value": "unknown", "reason": sprintf("no VMPodScrape %s", [chain.monitor_id(pm)]),
	"reads": [podmonitors, jobs.fact, vmpodscrapes],
}

converted_pod_scrapes := {[cr.metadata.namespace, cr.metadata.name]: cr |
	some cr in k8s.items(vmpodscrapes)
}

converted_pod_verdict(pm, target, workload) := problem if {
	problem := chain.conversion_owner_problem(target, pm, podmonitors, vmpodscrapes)
} else := pod_target_verdict(target, selected_monitor_pods(target), vmpodscrapes) if {
	workload == null
} else := original if {
	original := workload_target_verdict(pm, workload, podmonitors)
	original.status != "ok"
} else := workload_target_verdict(target, workload, vmpodscrapes)

# An ok verdict has no reason, so the comprehension adds none.
workload_target_verdict(target, workload, resource) := object.union(verdict, {"reason": reason |
	reason := sprintf("%s %s: %s", [target.kind, chain.monitor_id(target), verdict.reason])
}) if {
	workload_pods := [pod | some pod in selected_monitor_pods(target); ownership.selects(workload, pod)]
	verdict := pod_target_verdict(target, workload_pods, resource)
}

pod_target_verdict(target, selected, resource) := {
	"status": "limitation", "value": "unknown", "reason": "the scrape's pod selector is invalid", "reads": pod_target_reads,
} if not selectors.valid(object.get(target, ["spec", "selector"], null))

else := {
	"status": "problem", "value": "no selected pod",
	"reason": "the scrape's namespaceSelector and selector match no Pod", "reads": pod_target_reads,
} if {
	count(selected) == 0
}

else := object.union(verdict, {"reads": pod_target_reads, "evidence": evidence}) if {
	endpoints := scrape.endpoints(target, "podMetricsEndpoints")
	ports := {port | some pod in selected; some port in pod_container_ports(pod)}
	verdict := pod_port_verdict(endpoints, ports)
	evidence := array.concat(
		[k8s.evidence(resource, target, "spec.podMetricsEndpoints", endpoints)],
		[k8s.evidence(pods, pod, "spec containers and init containers: ports", sort(pod_container_ports(pod))) |
			some pod in selected
		],
	)
}

pod_target_reads := [podmonitors, jobs.fact, vmpodscrapes, pods]

selected_monitor_pods(target) := [pod |
	some pod in k8s.items(pods)
	scrape.target_namespace(target, pod.metadata.namespace)
	selectors.matches(target.spec.selector, k8s.labels(pod))
]

pod_container_ports(pod) := {port |
	some field in ["containers", "initContainers"]
	some container in object.get(pod, ["spec", field], [])
	some port in k8s.field(container, "ports", [])
}

pod_port_verdict(endpoints, ports) := {
	"status": "problem", "value": "named port missing",
	"reason": sprintf("no selected Pod declares the named container ports %v", [missing]),
} if {
	missing := {ep.port | some ep in endpoints; ep.mode == "named"} - {port.name | some port in ports}
	count(missing) > 0
} else := {
	"status": "problem", "value": "numbered port missing",
	"reason": sprintf("no selected Pod declares the container port numbers %v", [missing]),
} if {
	missing := {ep.port | some ep in endpoints; ep.mode == "number"} - {port.containerPort | some port in ports}
	count(missing) > 0
} else := {"status": "limitation", "value": "unknown", "reason": "the selected scrape has no endpoints"} if {
	count(endpoints) == 0
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint has no explicit container port"} if {
	some ep in endpoints
	ep.mode == "unnamed"
} else := {"status": "ok", "value": chain.ok_value}
