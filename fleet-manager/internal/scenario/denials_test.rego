package checks_test

import data.checks.hlt_005 as routes
import data.checks.log_007 as log
import data.checks.mon_050 as mon
import rego.v1

ok(items) := {"outcome": "ok", "items": items}

test_missing_destination_needs_namespace[outcome] if {
	some outcome in ["failed", "forbidden"]
	i := {"namespace": "agents", "installation": "main", "kind": "DaemonSet", "name": "logging-fluentd", "settings": {}}
	fact := {"namespace": "agents", "installation": "main", "workload": "logging-fluentd", "outcome": "ok", "outputsKnown": true, "outputs": [{"host": "sink.logs", "port": "80", "type": "http"}]}
	reads := {"loggingConfig": ok([fact]), "v1/services": ok([]), "v1/namespaces": {"outcome": outcome}}
	row := log.verdict(i) with input.kubernetes as reads
	row.status == "limitation"
}

test_ready_ingress_cannot_confirm_hidden_routes[hidden] if {
	some hidden in [routes.http_route, routes.openshift]
	meta := {"namespace": "tracing", "name": "test-query", "labels": {"app.kubernetes.io/component": "query", "app.kubernetes.io/part-of": "jaeger"}}
	ingress := {"metadata": meta, "spec": {"defaultBackend": {"service": {"name": "ui", "port": {"number": 80}}}}}
	svc := {"metadata": {"namespace": "tracing", "name": "ui"}, "spec": {"ports": [{"port": 80}]}}
	slice := {"metadata": {"namespace": "tracing", "labels": {"kubernetes.io/service-name": "ui"}}, "ports": [{"port": 80}], "endpoints": [{}]}
	reads := object.union({routes.ingress: ok([ingress]), routes.http_route: ok([]), routes.openshift: ok([]), "v1/services": ok([svc]), "discovery.k8s.io/v1/endpointslices": ok([slice])}, {hidden: {"outcome": "forbidden"}})
	got := routes.jaeger_status(meta) with input.kubernetes as reads
	got.status == "limitation"
}

test_conversion_mismatch_survives_service_denial if {
	meta := {"name": "demo", "namespace": "apps", "uid": "current"}
	sm := {"metadata": meta, "kind": "ServiceMonitor", "spec": {}}
	cr := {"metadata": meta, "kind": "VMServiceScrape", "spec": {}}
	fact := {"namespace": "apps", "secret": "jobs", "outcome": "ok", "items": ["serviceScrape/apps/demo/0"]}
	reads := {"monitoring.coreos.com/v1/servicemonitors": ok([sm]), "operator.victoriametrics.com/v1beta1/vmservicescrapes": ok([cr]), "vmagentScrapeJobs": ok([fact]), "v1/services": {"outcome": "forbidden"}}
	got := mon.result with input.kubernetes as reads
	got.value == "conversion owner mismatch"
}

test_cluster_accounts_for_route_discovery[key] if {
	some key in [routes.ingress, routes.http_route, routes.openshift]
	ready := {{"status": "ok", "reason": "Grafana ready"}}
	base := {routes.platform: ok([]), "v1/services": ok([]), routes.ingress: ok([]),
		routes.http_route: ok([]), routes.openshift: ok([])}
	denied := object.union(base, {key: {"outcome": "forbidden"}})
	got := routes.result with routes.rows as ready with input.kubernetes as denied
	got.status == "limitation"
	broken := {{"status": "problem", "reason": "missing Service"}}
	problem := routes.result with routes.rows as broken with input.kubernetes as denied
	problem.status == "problem"
	unsupported := object.union(base, {key: {"outcome": "unsupported"}})
	available := routes.result with routes.rows as ready with input.kubernetes as unsupported
	available.value == "routes ready"
}
