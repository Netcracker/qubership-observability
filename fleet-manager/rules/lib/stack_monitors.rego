package lib.stack_monitors

import data.lib.kubernetes as k8s
import data.lib.monitor_chain as chain
import data.lib.scrape
import data.lib.scrape_jobs as jobs
import data.lib.selectors
import rego.v1

pods := k8s.served_version(["v1/pods"])
services := k8s.served_version(["v1/services"])
slices := k8s.served_version(["discovery.k8s.io/v1/endpointslices"])
routes := k8s.served_version(["route.openshift.io/v1/routes"])
pod_monitors := k8s.served_version(["monitoring.coreos.com/v1/podmonitors"])
service_monitors := k8s.served_version(["monitoring.coreos.com/v1/servicemonitors"])
pod_scrapes := k8s.served_version(["operator.victoriametrics.com/v1beta1/vmpodscrapes"])
service_scrapes := k8s.served_version(["operator.victoriametrics.com/v1beta1/vmservicescrapes"])

types := {
	pod_monitors: {"job": "podScrape", "field": "podMetricsEndpoints", "converted": pod_scrapes},
	service_monitors: {"job": "serviceScrape", "field": "endpoints", "converted": service_scrapes},
	pod_scrapes: {"job": "podScrape", "field": "podMetricsEndpoints", "converted": pod_scrapes},
	service_scrapes: {"job": "serviceScrape", "field": "endpoints", "converted": service_scrapes},
}

finding(status, value, reason, reads) := {
	"status": status, "value": value, "reason": reason, "reads": reads, "evidence": [],
}

# An unserved alternative cannot supply a monitor. A failed list leaves its presence unknown.
observed(resource) if k8s.outcome(resource) in {"ok", "unsupported"}

component_check(ref, target) := finding("recorded", "excluded by the platform", "the OpenShift Route API is served", [routes]) if {
	target.routes_exclude
	k8s.readable(routes)
} else := k8s.limitation_for(routes) if {
	target.routes_exclude
	k8s.outcome(routes) != "unsupported"
} else := check(ref, target)

# Older charts rendered this ServiceMonitor independently of the controller's flag.
# Use the actual Helm object as evidence that the path is active.
chart_etcd(namespace) := k8s.limitation_for(service_monitors) if not observed(service_monitors)

else := inspect(service_monitors, monitor, {"ready": true, "required_paths": set()}) if {
	some monitor in k8s.items_in(service_monitors, namespace)
	monitor.metadata.name == "etcd"
	k8s.labels(monitor)["app.kubernetes.io/managed-by"] == "Helm"
	k8s.labels(monitor)["app.kubernetes.io/component"] == "etcd-certs-to-secret"
}

check(ref, target) := choose(candidates, ref) if {
	candidates := [inspect(resource, monitor, target) |
		some resource in ref.resources
		some monitor in k8s.items_in(resource, ref.namespace)
		monitor.metadata.name in ref.names

		# A scrape converted from a monitor is read through that monitor.
		count(chain.monitor_controller_refs(monitor)) == 0
	]
}

choose(candidates, ref) := object.union(good[0], {"reads": common_reads(good)}) if {
	good := [v | some v in candidates; v.status == "ok"]
	count(good) > 0
} else := unknown[0] if {
	unknown := [v | some v in candidates; v.status == "limitation"]
	count(unknown) > 0
} else := k8s.limitation_for(hidden[0]) if {
	hidden := [resource | some resource in ref.resources; not observed(resource)]
	count(hidden) > 0
} else := candidates[0] if {
	count(candidates) > 0
} else := finding("limitation", "unknown", "none of the monitor APIs is readable", []) if {
	every resource in ref.resources { k8s.outcome(resource) == "unsupported" }
} else := finding("problem", "missing", sprintf("no monitor named %s in %s", [concat(" or ", ref.names), ref.namespace]), reads) if {
	reads := [resource | some resource in ref.resources; k8s.readable(resource)]
}

inspect(resource, monitor, target) := object.union(verdict, {"evidence": evidence}) if {
	config := types[resource]
	selection := jobs.selection(config.job, monitor)
	verdict := selected_wiring(resource, monitor, config, selection, target)
	identity := [k8s.evidence(resource, monitor, "metadata.name", monitor.metadata.name)]
	evidence := array.concat(array.concat(identity, selection.evidence), object.get(verdict, "evidence", []))
}

target_source(resource, monitor, resource) := {"object": monitor, "reads": [resource, jobs.fact]}

target_source(resource, monitor, converted) := {"object": effective, "reads": [resource, converted, jobs.fact]} if {
	resource != converted
	some effective in k8s.items_in(converted, monitor.metadata.namespace)
	effective.metadata.name == monitor.metadata.name
	chain.converted_from(effective, monitor)
}

selected_wiring(resource, monitor, config, selection, target) := verdict if {
	verdict := job_finding(selection, [resource, jobs.fact])
} else := k8s.limitation_for(config.converted) if {
	not k8s.readable(config.converted)
} else := source_wiring(source, config, target) if {
	source := target_source(resource, monitor, config.converted)
} else := finding("limitation", "unknown", "no selected scrape object is linked to this monitor", [])

# Undefined when the configured jobs cover the selection.
job_finding(selection, _) := finding("limitation", "unknown", selection.reason, []) if selection.state == "unknown"

job_finding(selection, reads) := finding("problem", "unwired", selection.reason, reads) if selection.state == "unselected"

source_wiring(source, config, target) := verdict if {
	endpoints := scrape.endpoints(source.object, config.field)
	verdict := job_finding(jobs.selection_for_endpoints(config.job, source.object, endpoints), source.reads)
} else := finding("limitation", "unknown", "the monitor's target selector is invalid", []) if {
	not selectors.valid(object.get(source.object, ["spec", "selector"], null))
} else := finding("problem", "unwired", "the required scrape endpoints are missing", source.reads) if {
	endpoints_missing(object.get(source.object, ["spec", config.field], []), target.required_paths)
} else := object.union(verdict, {"reads": array.concat(source.reads, object.get(verdict, "reads", []))}) if {
	verdict := target_wiring(source.object, config, target)
}

endpoints_missing(endpoints, _) if count(endpoints) == 0

endpoints_missing(endpoints, paths) if count(paths - {object.get(ep, "path", "/metrics") | some ep in endpoints}) > 0

target_wiring(monitor, config, target) := k8s.limitation_for(unavailable[0]) if {
	unavailable := [resource | some resource in target_reads(config.job, target); not k8s.readable(resource)]
	count(unavailable) > 0
} else := port_wiring(targets(monitor, config.job, target), ports, target_reads(config.job, target), target) if {
	ports := {object.get(ep, "port", "unnamed") | some ep in scrape.endpoints(monitor, config.field)}
}

target_reads(job, target) := [pods] if {
	job == "podScrape"
} else := [services, slices] if {
	target.ready
} else := [services, pods]

# What the monitor scrapes, each with the ports it offers. A ready target behind a Service
# is the Service with its ready ports; otherwise targets are pods.
targets(monitor, job, target) := [{"resource": pods, "object": pod, "ports": pod_ports(pod)} |
	some pod in k8s.items(pods)
	scrape.target_namespace(monitor, pod.metadata.namespace)
	selectors.matches(monitor.spec.selector, k8s.labels(pod))
	target_pod(target, pod)
] if {
	job == "podScrape"
} else := [{"resource": services, "object": svc, "ports": tcp_port_names(svc) & chain.ready_ports(svc)} |
	some svc in matching_services(monitor)
] if {
	target.ready
} else := [{"resource": pods, "object": pod, "ports": service_pod_ports(svc, pod)} |
	some svc in matching_services(monitor)
	some pod in k8s.items_in(pods, svc.metadata.namespace)
	target_pod(target, pod)
	k8s.match_labels_selects({"matchLabels": svc.spec.selector}, k8s.labels(pod))
]

target_pod(target, pod) if {
	target.ready
	some condition in object.get(pod, ["status", "conditions"], [])
	condition.type == "Ready"
	condition.status == "True"
}

target_pod(target, pod) if {
	not target.ready
	pod.metadata.namespace == target.namespace
	pod_workload(pod) in target.pod_names
}

pod_workload(pod) := object.get(k8s.labels(pod), "app.kubernetes.io/name", "")

pod_ports(pod) := {port |
	some container in object.get(pod, ["spec", "containers"], [])
	some p in object.get(container, "ports", [])
	object.get(p, "protocol", "TCP") == "TCP"
	some port in [p.containerPort, object.get(p, "name", "")]
	port != ""
}

matching_services(monitor) := chain.selected_services(chain.service_target_for(monitor))

tcp_port_names(svc) := {p.name | some p in tcp_ports(svc)}

service_pod_ports(svc, pod) := {p.name |
	some p in tcp_ports(svc)
	object.get(p, "targetPort", p.port) in pod_ports(pod)
}

tcp_ports(svc) := [p | some p in object.get(svc, ["spec", "ports"], []); object.get(p, "protocol", "TCP") == "TCP"]

port_wiring(candidates, ports, reads, target) := finding("problem", "unwired", "the monitor selects no eligible targets", reads) if {
	count(candidates) == 0
} else := finding("problem", "unwired", sprintf("no eligible target has endpoint ports %v", [sort(missing)]), reads) if {
	missing := ports - union({t.ports | some t in candidates})
	count(missing) > 0
} else := finding("problem", "unwired", "the monitor leaves some workload pods without their scrape endpoints", reads) if {
	not target.ready
	some name in target.pod_names
	not completely_scraped(name, target.namespace, candidates, ports)
} else := {
	"status": "ok", "value": "wired", "reason": "", "reads": reads,
	"evidence": sort({k8s.evidence(t.resource, t.object, "metadata.name", t.object.metadata.name) |
		some t in candidates
		count(t.ports & ports) > 0
	}),
}

# The workload has pods, and each of them offers the same scrape ports, at least one.
completely_scraped(name, namespace, candidates, ports) if {
	scraped := {pod_scraped |
		some pod in k8s.items_in(pods, namespace)
		pod_workload(pod) == name
		pod_scraped := ports & union({t.ports | some t in candidates; t.object.metadata.name == pod.metadata.name})
	}
	count(scraped) == 1
	not set() in scraped
}

# The component rows are represented in the reason and evidence of a cluster verdict.
summary(entries, installation) := object.union(worst, {"reason": detail, "reads": reads, "evidence": evidence}) if {
	rank := {"problem": 4, "limitation": 3, "ok": 2, "recorded": 1, "disabled": 1, "not_applicable": 0}
	top := max({rank[e.verdict.status] | some e in entries})
	worst := [e.verdict | some e in entries; rank[e.verdict.status] == top][0]
	detail := concat("; ", [component_detail(e) | some e in entries])
	reads := sort({installation} | summary_reads(entries, worst))
	evidence := [fact | some e in entries; some fact in object.get(e.verdict, "evidence", [])]
}

# Each equivalent problem independently establishes the summary. A healthy
# summary relies on every verdict, including explicit component exclusions.
summary_reads(entries, worst) := common_reads([e.verdict |
	some e in entries
	e.verdict.status == worst.status
	e.verdict.value == worst.value
]) if worst.status == "problem"

else := {r | some e in entries; some r in object.get(e.verdict, "reads", [])}

common_reads(verdicts) := intersection({{r | some r in v.reads} | some v in verdicts})

component_detail(entry) := sprintf("%s: %s (%s)", [entry.name, entry.verdict.value, entry.verdict.reason]) if {
	object.get(entry.verdict, "reason", "") != ""
} else := sprintf("%s: %s", [entry.name, entry.verdict.value])
