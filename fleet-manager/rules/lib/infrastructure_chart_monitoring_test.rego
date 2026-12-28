package lib.infrastructure_chart_monitoring_test

import data.lib.infrastructure_chart_monitoring as monitoring
import rego.v1

rabbit_reads := {
	"netcracker.com/v2/rabbitmqservices": {"outcome": "ok", "items": [{"metadata": {"namespace": "mq", "name": "sample"}}]},
	"apps/v1/statefulsets": {"outcome": "forbidden"},
	"monitoring.coreos.com/v1/servicemonitors": {"outcome": "ok", "items": []},
}

test_rabbitmq_installation_unknown_when_statefulsets_denied if {
	actual := monitoring.result("rabbitmq") with input.kubernetes as rabbit_reads
	actual == {
		"status": "limitation",
		"value": "unknown",
		"reason": "access denied (HTTP 403) when listing apps/v1/statefulsets",
	}
}

rabbit_monitor_reads := reads if {
	sm := {"metadata": {"namespace": "mq", "name": "rabbitmq-per-object-service-monitor"}}
	reads := object.union(rabbit_reads, {"monitoring.coreos.com/v1/servicemonitors": {"outcome": "ok", "items": [sm]}})
}

test_rabbitmq_denial_with_external_service_keeps_only_the_observed_monitor if {
	external := {"metadata": {"namespace": "mq", "name": "rabbitmq-monitoring-service-external"}}
	reads := object.union(rabbit_monitor_reads, {"v1/services": {"outcome": "ok", "items": [external]}})
	actual := monitoring.result("rabbitmq") with input.kubernetes as reads
	actual.status == "limitation"
	actual.value == "unknown"
	contains(actual.reason, "apps/v1/statefulsets")
	count(actual.services) == 1
	service := actual.services[0]
	service.namespace == "mq"
	service.name == "sample"
	service.monitor == "mq/rabbitmq-per-object-service-monitor"
	service.status == "limitation"
	service.value == "unknown"
}

test_rabbitmq_denial_without_external_service_keeps_both_local_rows if {
	reads := object.union(rabbit_monitor_reads, {"v1/services": {"outcome": "ok", "items": []}})
	actual := monitoring.result("rabbitmq") with input.kubernetes as reads
	actual.status == "limitation"
	actual.value == "unknown"
	contains(actual.reason, "apps/v1/statefulsets")
	{[r.monitor, r.status, r.value] | some r in actual.services} == {
		["mq/rabbitmq-service-monitor", "recorded", "monitoring not enabled"],
		["mq/rabbitmq-per-object-service-monitor", "limitation", "unknown"],
	}
}

test_rabbitmq_denial_with_services_denied_limits_both_rows if {
	reads := object.union(rabbit_monitor_reads, {"v1/services": {"outcome": "forbidden"}})
	actual := monitoring.result("rabbitmq") with input.kubernetes as reads
	contains(actual.reason, "apps/v1/statefulsets")
	count(actual.services) == 2
	every r in actual.services {
		r.status == "limitation"
		r.value == "unknown"
		contains(r.reason, "v1/services")
	}
}

test_empty_service_monitor_endpoints_without_a_job_report_scrape_job_missing if {
	part := monitoring.parts("rabbitmq", {})[0]
	sm := {"metadata": {"namespace": "mq", "name": part.monitor}, "spec": {"endpoints": []}}
	svc := {"metadata": {"namespace": "mq", "name": part.service}, "spec": {"selector": {"app": "rabbitmq"}}}
	broker := {"spec": {"template": {"metadata": {"labels": {"app": "rabbitmq"}}}}}
	config := {"namespace": "monitoring", "secret": "vmagent", "outcome": "ok", "items": []}
	reads := {
		"v1/services": {"outcome": "ok", "items": [svc]},
		"vmagentScrapeJobs": {"outcome": "ok", "items": [config]},
	}
	actual := monitoring.wiring(sm, part, [broker]) with input.kubernetes as reads
	actual.status == "problem"
	actual.value == "scrape job missing"
}

test_failed_broker_read_does_not_establish_a_local_installation if {
	reads := object.union(rabbit_reads, {
		"apps/v1/statefulsets": {"outcome": "failed"},
		"v1/services": {"outcome": "ok", "items": [{"metadata": {"namespace": "mq", "name": "rabbitmq-monitoring-service-external"}}]},
	})
	actual := monitoring.result("rabbitmq") with input.kubernetes as reads
	actual.status == "limitation"
}

test_controller_failure_does_not_require_pods[reason] if {
	some reason, [kind, status] in {
		"deadline": ["Deployment", {"conditions": [{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}]}],
		"misscheduled": ["DaemonSet", {"numberMisscheduled": 1}],
	}
	obj := {"metadata": {"namespace": "apps", "name": "app"}}
	part := {"monitor": "app", "workload": "app", "kind": kind}
	reads := {
		"monitoring.coreos.com/v1/servicemonitors": {"outcome": "ok", "items": [obj]},
		sprintf("apps/v1/%ss", [lower(kind)]): {"outcome": "ok", "items": [object.union(obj, {"status": status})]},
		"v1/pods": {"outcome": "forbidden"},
	}
	got := monitoring.part_verdict(obj, part) with input.kubernetes as reads
	got.value == "workload not ready"
	not "v1/pods" in got.reads
}
