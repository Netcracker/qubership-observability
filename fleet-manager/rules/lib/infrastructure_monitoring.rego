package lib.infrastructure_monitoring

import data.lib.infrastructure_installations as infra
import data.lib.kubernetes as k8s
import data.lib.mongodb_auth
import data.lib.monitor_chain as chain
import data.lib.scrape_jobs as jobs
import data.lib.workload_health as health
import data.lib.workload_ownership as ownership
import rego.v1

workload_kind(part) := object.get(part, "kind", "Deployment")

workload_resource(part) := ownership.resources[workload_kind(part)]

parts("postgresql", _) := [
	{
		"field": ["metricCollector", "image"], "name": "Metric collector", "workload": "monitoring-collector",
		"service": "monitoring-collector", "monitor": "postgres-service-monitor", "port": "prometheus-port",
	},
	{
		"field": ["queryExporter", "install"], "name": "Query exporter", "workload": "query-exporter",
		"service": "query-exporter", "monitor": "query-exporter-service-monitor", "port": "web",
	},
	{
		"field": ["pgBackRestExporter", "install"], "name": "pgBackRest exporter", "workload": "pgbackrest-exporter",
		"service": "backrest-exporter", "monitor": "backrest-exporter-monitor", "port": "brexporter",
	},
]

parts("kafka", cr) := [
	{
		"field": ["monitoring", "dockerImage"], "name": "Monitoring agent", "workload": agent,
		"service": agent, "monitor": sprintf("%s-service-monitor", [name]), "port": "prometheus-cli",
		"container": "kafka-monitoring",
	},
	{
		"field": ["monitoring", "dockerImage"], "name": "Broker JMX metrics",
		"monitor": sprintf("%s-service-monitor-jmx-exporter", [name]), "port": "prometheus-http", "container": "kafka",
	},
	{
		"field": ["monitoring", "lagExporter", "dockerImage"], "name": "Consumer lag exporter", "workload": agent,
		"service": agent, "monitor": sprintf("%s-lag-exporter-service-monitor", [name]), "port": "http",
		"container": "kafka-lag-exporter",
	},
] if {
	name := cr.metadata.name
	agent := sprintf("%s-monitoring", [name])
}

parts("zookeeper", cr) := [
	{
		"field": ["monitoring", "dockerImage"], "name": "Cluster-state monitor", "workload": agent,
		"service": agent, "monitor": sprintf("%s-service-monitor", [name]), "port": "prometheus-cli",
	},
	{
		"field": ["monitoring", "dockerImage"], "name": "JMX exporter monitor",
		"monitor": sprintf("%s-service-monitor-jmx-exporter", [name]), "port": "prometheus-http",
	},
] if {
	name := cr.metadata.name
	agent := sprintf("%s-monitoring", [name])
}

parts("redis", _) := [{
	"field": ["monitoringAgent", "install"], "name": "Telegraf Prometheus exporter",
	"workload": "redis-monitoring-agent", "service": "redis-monitoring-agent",
	"monitor": "redis-prometheus-exporter-service-monitor", "port": "http",
}]

parts("mongodb", _) := [{
	"field": ["prometheusExporter", "install"], "name": "Prometheus exporter", "workload": "mongodb-prometheus-exporter",
	"service": "mongodb-prometheus-exporter", "monitor": "mongodb-prometheus-exporter-service-monitor", "basic_auth": true,
}]

parts("cassandra", _) := [{
	"field": ["monitoringAgent", "install"], "name": "Supplementary services monitor", "kind": "StatefulSet",
	"service": "cassandra-metrics", "monitor": "cassandra-exporter-service-monitor", "port": "metrics",
}]

verdict(status, value, reason) := {"status": status, "value": value, "reason": reason}

result(component) := k8s.limitation_for(resource) if {
	resource := infra.resources[component]
	not k8s.readable(resource)
} else := object.union(verdict("not_applicable", "not installed", "no installation custom resource was found"), {
	"reads": [infra.resources[component]],
}) if {
	count(infra.installations(component)) == 0
}

else := object.union(worst, {"services": rows}) if {
	rows := [row(component, cr, part) |
		some cr in infra.installations(component)
		some part in parts(component, cr)
	]
	top := max([rank[row.status] | some row in rows])
	winners := [row | some row in rows; rank[row.status] == top]
	worst := object.remove(winners[0], {"namespace", "name", "monitor"})
}

rank := {"problem": 3, "limitation": 2, "recorded": 1, "ok": 0}

row(component, cr, part) := object.union(v, {
	"namespace": ns, "name": cr.metadata.name, "monitor": sprintf("%s/%s", [ns, part.monitor]),
	"reason": sprintf("%s: %s%s", [part.name, object.get(request, "mode", ""), v.reason]),
	"reads": array.concat([resource], v.reads),
	"evidence": array.concat([k8s.evidence(resource, cr, request.field, request.value)], object.get(v, "evidence", [])),
}) if {
	ns := cr.metadata.namespace
	resource := infra.resources[component]
	request := intent(component, cr, part)
	v := part_verdict(component, cr, part, request)
}

# What the custom resource requests for the part, and the field that shows it.
intent(component, cr, part) := {
	"enabled": false, "field": "spec.monitoring.monitoringType",
	"value": "influxdb", "reason": "the custom resource requests InfluxDB monitoring",
} if {
	component == "kafka"
	part.name != "Consumer lag exporter"
	cr.spec.monitoring.monitoringType == "influxdb"
} else := {
	"enabled": false, "field": "spec.monitoring.bootstrapServers",
	"value": "configured", "reason": "the custom resource points to external brokers",
} if {
	part.name == "Broker JMX metrics"
	object.get(cr, ["spec", "monitoring", "bootstrapServers"], "") != ""
} else := {
	"enabled": false, "field": "spec.cassandra.install", "value": false,
	"reason": "the custom resource does not request the chart-managed Cassandra installation",
} if {
	component == "cassandra"
	cr.spec.cassandra.install == false
} else := {
	"enabled": false, "field": concat(".", path), "value": value,
	"reason": "the custom resource does not request this metrics endpoint",
} if {
	path := array.concat(["spec"], part.field)
	value := object.get(cr, path, "not set")
	value in {"not set", "", false}
} else := {
	"enabled": true, "field": "spec.monitoring.monitoringType", "value": value, "mode": sprintf("mode %s; ", [value]),
} if {
	component == "zookeeper"
	value := object.get(cr, ["spec", "monitoring", "monitoringType"], "not set")
} else := {"enabled": true, "field": concat(".", path), "value": object.get(cr, path, null)} if {
	path := array.concat(["spec"], part.field)
}

part_verdict(component, cr, part, request) := object.union(verdict("recorded", "monitoring not enabled", request.reason), {
	"reads": [],
}) if {
	not request.enabled
} else := unreadable(workload_resource(part)) if {
	not k8s.readable(workload_resource(part))
} else := workload_verdict(cr, part, workloads(component, cr, part))

workload_verdict(cr, part, ws) := object.union(verdict("problem", "workload missing", "the expected monitoring workload or container is absent"), {
	"reads": [workload_resource(part)],
}) if {
	count(ws) == 0
} else := object.union(verdict("problem", "workload not ready", concat("; ", sort(failures))), {
	"reads": [workload_resource(part)],
}) if {
	failures := {sprintf("%s: %s", [v.name, workload_failure(v)]) |
		some w in ws
		v := health.row(w)
		v.status in {"problem", "disabled"}
	}
	count(failures) > 0
} else := object.union(verdict("limitation", "unknown", health.failure_reason(pending)), {"reads": []}) if {
	pending := {v | some w in ws; v := health.row(w); v.status in {"limitation", "recorded"}}
	count(pending) > 0
} else := monitor_verdict(cr, part, ws)

workloads(component, cr, part) := [w |
	some w in ownership.typed_objects(workload_resource(part), workload_kind(part))
	w.metadata.namespace == cr.metadata.namespace
	workload_matches(component, cr, part, w)
	expected_container(w, part)
]

workload_matches(component, cr, part, w) if {
	w.metadata.name == part.workload
	expected_owner(component, cr, w)
}

# Kafka and ZooKeeper replicas expose JMX metrics from their own Deployments.
workload_matches(component, cr, part, w) if {
	component in {"kafka", "zookeeper"}
	not part.workload
	w.metadata.labels.component == component
	w.metadata.labels.clusterName == cr.metadata.name
}

workload_matches("cassandra", _, _, w) if w.spec.template.metadata.labels.service == "cassandra-cluster"

expected_owner(component, _, _) if component != "postgresql"

expected_owner("postgresql", cr, w) if ownership.controller_ref(w, cr)

expected_container(_, part) if not part.container

expected_container(w, part) if has_container(w, part.container)

has_container(w, name) if {
	some c in w.spec.template.spec.containers
	c.name == name
}

unreadable(resource) := object.union(k8s.limitation_for(resource), {"reads": []})

monitor_verdict(cr, part, ws) := unreadable(chain.servicemonitors) if {
	not k8s.readable(chain.servicemonitors)
} else := object.union(verdict("problem", "monitor missing", "the expected ServiceMonitor is absent"), {
	"reads": [workload_resource(part), ownership.resources.Pod, chain.servicemonitors],
}) if {
	count(monitors(cr, part)) == 0
} else := unreadable(chain.services) if {
	not k8s.readable(chain.services)
} else := wiring_verdict(monitors(cr, part)[0], part, ws)

monitors(cr, part) := [sm |
	some sm in k8s.items_in(chain.servicemonitors, cr.metadata.namespace)
	sm.metadata.name == part.monitor
]

wiring_verdict(sm, part, ws) := object.union(verdict("problem", "monitor not wired", reason), {
	"reads": wiring_reads(part),
}) if {
	reason := service_wiring(sm, part, ws)
	reason != ""
} else := object.union(auth, {"reads": array.concat(wiring_reads(part), auth.reads)}) if {
	part.basic_auth
	auth := mongodb_auth.verdict(sm)
} else := object.union(job_verdict(selection), {
	"reads": array.concat(wiring_reads(part), array.concat([jobs.fact], auth.reads)),
	"evidence": array.concat(selection.evidence, auth.evidence),
}) if {
	selection := jobs.selection_for_endpoints("serviceScrape", sm, sm.spec.endpoints)
	auth := verified_auth(sm, part)
}

service_wiring(sm, part, ws) := chain.required_service_wiring(sm, required_services(part, ws), part.port) if part.port

else := chain.resolved_service_wiring(sm, part.service)

verified_auth(sm, part) := {"reads": [mongodb_auth.fact], "evidence": mongodb_auth.evidence(sm)} if part.basic_auth

else := {"reads": [], "evidence": []}

wiring_reads(part) := [workload_resource(part), ownership.resources.Pod, chain.servicemonitors, chain.services]

required_services(part, ws) := {w.metadata.name | some w in ws} if not part.service

else := {part.service}

job_verdict(selection) := verdict("limitation", "unknown", selection.reason) if selection.state == "unknown"

else := verdict("problem", "scrape job missing", selection.reason) if selection.state == "unselected"

else := verdict("ok", "scraped", "the monitoring workload is healthy and its ServiceMonitor has generated scrape jobs")

workload_failure(v) := "scaled to zero" if v.status == "disabled"

else := v.reason
