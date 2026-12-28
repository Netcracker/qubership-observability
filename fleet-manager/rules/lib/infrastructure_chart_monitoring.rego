package lib.infrastructure_chart_monitoring

import data.lib.infrastructure_installations as infra
import data.lib.infrastructure_monitoring as monitoring
import data.lib.kubernetes as k8s
import data.lib.monitor_chain as chain
import data.lib.scrape_jobs as jobs
import data.lib.workload_health as health
import data.lib.workload_ownership as ownership
import rego.v1

parts("rabbitmq", _) := [
	{
		"label": "Standard metrics", "monitor": "rabbitmq-service-monitor", "kind": "StatefulSet",
		"workload": "rmqlocal", "service": "rabbitmq", "port": "15692-tcp", "path": "/metrics",
	},
	{
		"label": "Per-object metrics", "monitor": "rabbitmq-per-object-service-monitor", "kind": "StatefulSet",
		"workload": "rmqlocal", "service": "rabbitmq", "port": "15692-tcp", "path": "/metrics/per-object",
	},
]

parts("clickhouse", _) := [
	{
		"label": "Operator metrics exporter", "monitor": "clickhouse-service-monitor", "kind": "Deployment",
		"container": "metrics-exporter", "service": "clickhouse-metrics", "port": "metrics",
	},
]

parts("opensearch", obj) := [
	{
		"label": "Monitoring agent", "monitor": sprintf("%s-service-monitor", [name]), "kind": "Deployment",
		"workload": agent, "container": "opensearch-monitoring", "service": agent, "port": "prometheus-cli",
	},
] if {
	name := obj.metadata.name
	agent := sprintf("%s-monitoring", [name])
}

result(component) := k8s.limitation_for(resource) if {
	resource := infra.chart_resources[component]
	not k8s.readable(resource)
} else := rabbit_denial(rows) if {
	component == "rabbitmq"
	resource := infra.chart_resources[component]
	roots := k8s.items(resource)
	count(roots) > 0
	not k8s.readable(ownership.resources.StatefulSet)
	rows := [row(obj, part, resource) |
		some obj in roots
		some part in parts(component, obj)
		rabbit_row_known(obj, part)
	]
} else := summarize(rows, sort(reads)) if {
	resource := infra.chart_resources[component]
	roots := k8s.items(resource)
	rows := [row(obj, part, resource) |
		some obj in roots
		not absence_reads(component, obj)
		some part in parts(component, obj)
	]
	reads := {resource} | {r | some obj in roots; some r in absence_reads(component, obj)}
}

rabbit_row_known(obj, part) if monitor(obj, part)

# Either monitor establishes a local chain unless the external Service is present.
# If Services are unreadable, part_verdict reports the limitation for both endpoints.
rabbit_row_known(obj, _) if {
	k8s.readable(chain.servicemonitors)
	not rabbit_absence_source(obj)
}

rabbit_denial(rows) := object.union(k8s.limitation_for(ownership.resources.StatefulSet), {"services": rows}) if {
	count(rows) > 0
} else := k8s.limitation_for(ownership.resources.StatefulSet)

# The reads that show a RabbitMQ custom resource without a local installation.
absence_reads("rabbitmq", obj) := [ownership.resources.StatefulSet, resource] if {
	k8s.readable(ownership.resources.StatefulSet)
	not rabbit_local(obj)
	resource := rabbit_absence_source(obj)
}

# The external metrics Service identifies external mode. Without that Service, a retained monitor
# establishes a broken local chain.
rabbit_absence_source(obj) := chain.services if {
	some svc in k8s.items_in(chain.services, obj.metadata.namespace)
	svc.metadata.name == "rabbitmq-monitoring-service-external"
} else := chain.servicemonitors if {
	k8s.readable(chain.servicemonitors)
	every part in parts("rabbitmq", obj) { not monitor(obj, part) }
}

rabbit_local(obj) if {
	some w in k8s.items_in(ownership.resources.StatefulSet, obj.metadata.namespace)
	w.metadata.name == "rmqlocal"
}

consul_roles := {
	"server": {"kind": "StatefulSet", "workload_suffix": "-server", "service_suffix": "-server"},
	"client": {"kind": "DaemonSet", "workload_suffix": "", "service_suffix": "-client-monitoring"},
}

consul_instances contains [w.metadata.namespace, name, role] if {
	some role, names in consul_roles
	some w in k8s.items(ownership.resources[names.kind])
	infra.consul_agent(w)
	k8s.labels(w).component == role
	name := trim_suffix(w.metadata.name, names.workload_suffix)
}

consul_instances contains [sm.metadata.namespace, name, role] if {
	some sm in k8s.items(chain.servicemonitors)
	k8s.labels(sm)["app.kubernetes.io/part-of"] == "consul-service"
	some role, _ in consul_roles
	suffix := sprintf("-%s-service-monitor", [role])
	endswith(sm.metadata.name, suffix)
	name := trim_suffix(sm.metadata.name, suffix)
}

consul_part(name, role) := {
	"label": sprintf("Consul %s metrics", [role]),
	"kind": names.kind, "workload": concat("", [name, names.workload_suffix]), "container": "consul",
	"monitor": sprintf("%s-%s-service-monitor", [name, role]),
	"service": concat("", [name, names.service_suffix]), "consul": true,
} if {
	names := consul_roles[role]
}

result("consul") := k8s.limitation_for(resource) if {
	count(consul_instances) == 0
	resource := [r | some r in consul_reads; not k8s.readable(r)][0]
} else := summarize(rows, consul_reads) if {
	rows := [row({"metadata": {"namespace": ns, "name": name}}, part, ownership.resources[part.kind]) |
		some [ns, name, role] in sort(consul_inventory)
		part := consul_part(name, role)
	]
}

consul_inventory := consul_instances | {[ns, name, role] |
	some [ns, name, _] in consul_instances
	some role, names in consul_roles
	not k8s.readable(ownership.resources[names.kind])
}

consul_reads := [ownership.resources.StatefulSet, ownership.resources.DaemonSet, chain.servicemonitors]

summarize([], reads) := {
	"status": "not_applicable", "value": "not installed",
	"reason": "no local installation was found", "reads": reads,
}

summarize(rows, _) := object.union(worst, {"services": rows}) if {
	count(rows) > 0
	top := max([monitoring.rank[r.status] | some r in rows])
	winners := [r | some r in rows; monitoring.rank[r.status] == top]
	worst := object.remove(winners[0], {"namespace", "name", "monitor"})
}

row(obj, part, resource) := object.union(v, {
	"namespace": ns, "name": obj.metadata.name, "monitor": sprintf("%s/%s", [ns, part.monitor]),
	"reason": sprintf("%s: %s", [part.label, v.reason]),
	"reads": array.concat([resource], v.reads),
}) if {
	ns := obj.metadata.namespace
	v := part_verdict(obj, part)
}

monitor(obj, part) := sm if {
	some sm in k8s.items_in(chain.servicemonitors, obj.metadata.namespace)
	sm.metadata.name == part.monitor
}

part_verdict(obj, part) := monitoring.unreadable(chain.servicemonitors) if not k8s.readable(chain.servicemonitors)

else := monitoring.unreadable(ownership.resources[part.kind]) if {
	part.consul
	not k8s.readable(ownership.resources[part.kind])
} else := monitoring.unreadable(chain.services) if {
	part.workload == "rmqlocal"
	not rabbit_local(obj)
	not k8s.readable(chain.services)
} else := outcome("recorded", "monitoring not enabled", "the expected ServiceMonitor was not found", missing_monitor_reads(obj, part)) if {
	not monitor(obj, part)
} else := monitoring.unreadable(ownership.resources[part.kind]) if {
	not k8s.readable(ownership.resources[part.kind])
} else := outcome("problem", "workload missing", "the expected workload or metrics container is absent", reads) if {
	reads := array.concat([ownership.resources[part.kind]], missing_monitor_reads(obj, part))
	count(workloads(obj, part)) == 0
} else := outcome("problem", "workload not ready", concat("; ", sort(failures)), workload_reads(part)) if {
	failures := {sprintf("%s: %s", [v.name, monitoring.workload_failure(v)]) |
		some w in workloads(obj, part)
		v := health.row(w)
		v.status in {"problem", "disabled"}
	}
	count(failures) > 0
} else := outcome("limitation", "unknown", health.failure_reason(pending), workload_reads(part)) if {
	pending := {v | some w in workloads(obj, part); v := health.row(w); v.status in {"limitation", "recorded"}}
	count(pending) > 0
} else := monitoring.unreadable(chain.services) if not k8s.readable(chain.services)

else := wiring(monitor(obj, part), part, workloads(obj, part))

# With no local monitoring chain, only the broker proves that the missing monitor matters.
missing_monitor_reads(obj, part) := [chain.servicemonitors, ownership.resources.StatefulSet] if {
	part.workload == "rmqlocal"
	rabbit_local(obj)
	not rabbit_row_known(obj, part)
} else := [chain.servicemonitors, chain.services] if {
	part.workload == "rmqlocal"
	not rabbit_local(obj)
} else := [chain.servicemonitors]

# Health returns a problem without Pod access only for a controller failure.
workload_reads(part) := array.concat([chain.servicemonitors, ownership.resources[part.kind]], [ownership.resources.Pod |
	k8s.readable(ownership.resources.Pod)
])

workloads(obj, part) := [w |
	some w in ownership.typed_objects(ownership.resources[part.kind], part.kind)
	w.metadata.namespace == obj.metadata.namespace
	workload_matches(w, part)
]

workload_matches(w, part) if {
	w.metadata.name == part.workload
	not part.container
}

workload_matches(w, part) if {
	w.metadata.name == part.workload
	monitoring.has_container(w, part.container)
}

workload_matches(w, part) if {
	not part.workload
	k8s.labels(w)["clickhouse.altinity.com/app"] == "chop"
	monitoring.has_container(w, part.container)
}

wiring(sm, part, ws) := outcome("problem", "monitor not wired", reason, wiring_reads(part)) if {
	reason := wiring_problem(sm, part, ws)
} else := outcome("problem", "monitor not wired", "a referenced Consul TLS or ACL Secret is missing", reads) if {
	reads := array.concat(wiring_reads(part), [consul_secrets])
	"missing" in secret_outcomes(sm, part)
} else := outcome("limitation", "unknown", "a referenced Consul TLS or ACL Secret could not be verified", reads) if {
	reads := array.concat(wiring_reads(part), [consul_secrets])
	"unknown" in secret_outcomes(sm, part)
} else := object.union(v, {"reads": reads, "evidence": array.concat(identity, selection.evidence)}) if {
	secret_reads := [consul_secrets | count(secret_outcomes(sm, part)) > 0]
	reads := array.concat(array.concat(wiring_reads(part), [jobs.fact]), secret_reads)
	identity := [k8s.evidence(chain.servicemonitors, sm, "metadata.name", sm.metadata.name)]
	selection := jobs.selection_for_endpoints("serviceScrape", sm, sm.spec.endpoints)
	v := monitoring.job_verdict(selection)
}

wiring_reads(part) := array.concat(workload_reads(part), [chain.services])

wiring_problem(sm, part, ws) := "the Consul endpoint does not pair HTTP or HTTPS with the corresponding Service port" if {
	part.consul
	some ep in sm.spec.endpoints
	object.get(ep, "port", "") != object.get(ep, "scheme", "http")
} else := "the Consul endpoint must use /v1/agent/metrics with format=prometheus" if {
	part.consul
	some ep in sm.spec.endpoints
	not consul_metrics_path(ep)
} else := "the RabbitMQ monitor endpoint does not use the expected metrics path" if {
	part.path
	some ep in sm.spec.endpoints
	object.get(ep, "path", "/metrics") != part.path
} else := sprintf("the ServiceMonitor endpoint must use port %s", [part.port]) if {
	not part.consul
	some ep in sm.spec.endpoints
	object.get(ep, "port", "") != part.port
} else := min(reasons) if {
	reasons := {reason |
		some ep in sm.spec.endpoints
		reason := chain.required_service_wiring(sm, {part.service}, ep.port)
		reason != ""
	}
} else := "the expected Service does not select the monitoring workload" if {
	svc := service(sm, part)
	every w in ws { not service_selects_workload(svc, w) }
} else := "the ClickHouse metrics Service target port does not match the metrics-exporter listener" if {
	part.container == "metrics-exporter"
	svc := service(sm, part)
	some p in svc.spec.ports
	p.name == part.port
	not exporter_port_matches(p, ws)
}

service(sm, part) := svc if {
	some svc in k8s.items_in(chain.services, sm.metadata.namespace)
	svc.metadata.name == part.service
}

service_selects_workload(svc, w) if {
	selector := k8s.field(svc.spec, "selector", {})
	count(selector) > 0
	k8s.match_labels_selects({"matchLabels": selector}, k8s.labels(w.spec.template))
}

exporter_port_matches(p, ws) if {
	some w in ws
	some c in w.spec.template.spec.containers
	c.name == "metrics-exporter"
	some listener in c.ports
	listener.containerPort == 8888
	p.targetPort in {8888, object.get(listener, "name", null)}
}

consul_metrics_path(ep) if {
	ep.path == "/v1/agent/metrics"
	ep.params.format == ["prometheus"]
}

outcome(status, value, reason, reads) := object.union(monitoring.verdict(status, value, reason), {"reads": reads})

consul_secrets := "consulMonitorSecrets"

secret_outcomes(sm, part) := {secret_outcome(sm.metadata.namespace, name) |
	part.consul
	some ep in sm.spec.endpoints
	some path in [["bearerTokenSecret", "name"], ["tlsConfig", "ca", "secret", "name"]]
	name := object.get(ep, path, null)
	name != null
}

secret_outcome(ns, name) := fact.outcome if {
	some fact in k8s.items(consul_secrets)
	fact.namespace == ns
	fact.name == name
} else := "unknown"
