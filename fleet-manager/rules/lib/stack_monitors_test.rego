package lib.stack_monitors_test

import data.lib.monitor_chain as chain
import data.lib.stack_monitors as stack
import rego.v1

pod := {
	"metadata": {"name": "collector-0", "namespace": "logs", "labels": {"app.kubernetes.io/name": "logging-fluentd"}},
	"spec": {"containers": [{"ports": [{"name": "metrics", "containerPort": 24232}]}]},
	"status": {"conditions": [{"type": "Ready", "status": "False"}]},
}

monitor := {
	"kind": "PodMonitor",
	"metadata": {"name": "collector-metrics", "namespace": "logs", "uid": "podmonitor-uid"},
	"spec": {
		"selector": {"matchExpressions": [{"key": "app.kubernetes.io/name", "operator": "In", "values": ["logging-fluentd"]}]},
		"podMetricsEndpoints": [{"port": "metrics"}, {"portNumber": 24232}],
	},
}

converted := object.union(monitor, {
	"kind": "VMPodScrape",
	"metadata": object.union(monitor.metadata, {"ownerReferences": [{
		"apiVersion": "monitoring.coreos.com/v1", "kind": "PodMonitor", "name": "collector-metrics",
		"uid": "podmonitor-uid", "controller": true,
	}]}),
})

target := {"ready": false, "namespace": "logs", "pod_names": {"logging-fluentd"}, "required_paths": set()}
ready_target := {"ready": true, "required_paths": set()}
ref := {"namespace": "logs", "names": ["collector-metrics"], "resources": ["monitoring.coreos.com/v1/podmonitors"]}
fixture := {"kubernetes": {
	"v1/pods": {"outcome": "ok", "items": [pod]},
	"monitoring.coreos.com/v1/podmonitors": {"outcome": "ok", "items": [monitor]},
	"operator.victoriametrics.com/v1beta1/vmpodscrapes": {"outcome": "ok", "items": [converted]},
	"vmagentScrapeJobs": {"outcome": "ok", "items": [{
		"namespace": "monitoring", "secret": "vmagent-k8s", "outcome": "ok",
		"items": ["podScrape/logs/collector-metrics/0", "podScrape/logs/collector-metrics/1"],
	}]},
}}

service := {
	"metadata": {"name": "collector", "namespace": "logs", "labels": {"role": "metrics"}},
	"spec": {
		"selector": {"app.kubernetes.io/name": "logging-fluentd"},
		"ports": [{"name": "scrape", "port": 9090, "targetPort": "metrics"}],
	},
}

native_service_scrape := {
	"metadata": monitor.metadata,
	"spec": {"selector": {"matchLabels": {"role": "metrics"}}, "endpoints": [{"port": "scrape"}]},
}

service_ref := object.union(ref, {
	"resources": ["monitoring.coreos.com/v1/servicemonitors", "operator.victoriametrics.com/v1beta1/vmservicescrapes"],
})

service_fixture := object.union(fixture, {"kubernetes": {
	"v1/services": {"outcome": "ok", "items": [service]},
	"monitoring.coreos.com/v1/servicemonitors": {"outcome": "unsupported"},
	"operator.victoriametrics.com/v1beta1/vmservicescrapes": {"outcome": "ok", "items": [native_service_scrape]},
	"vmagentScrapeJobs": {"outcome": "ok", "items": [{
		"outcome": "ok", "namespace": "monitoring", "secret": "vmagent-k8s",
		"items": ["serviceScrape/logs/collector-metrics/0"],
	}]},
}})

test_pod_readiness_depends_on_check[mode] if {
	some mode, example in {
		"collector pod readiness is ignored": [target, "wired"],
		"component pod must be ready": [ready_target, "unwired"],
	}
	got := stack.check(ref, example[0]) with input as fixture
	got.value == example[1]
}

test_job_lookup_does_not_infer_selection[reason] if {
	some reason, example in {
		"readable job list without this monitor": [
			{"outcome": "ok", "items": [{
				"namespace": "monitoring", "secret": "vmagent-k8s", "outcome": "ok", "items": ["podScrape/logs/sibling/0"],
			}]},
			"unwired",
		],
		"unreadable job list": [{"outcome": "forbidden"}, "unknown"],
	}
	got := stack.check(ref, target) with input as fixture with input.kubernetes.vmagentScrapeJobs as example[0]
	got.value == example[1]
}

test_wiring_uses_converted_selector if {
	effective := json.patch(converted, [{
		"op": "replace", "path": "/spec/selector/matchExpressions/0/values/0", "value": "different",
	}])
	got := stack.check(ref, target) with input as fixture
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"].items as [effective]
	got.value == "unwired"
	got.reason == "the monitor selects no eligible targets"
}

test_each_endpoint_needs_a_matching_port if {
	effective := json.patch(converted, [{"op": "replace", "path": "/spec/podMetricsEndpoints/1/portNumber", "value": 9999}])
	got := stack.check(ref, target) with input as fixture
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"].items as [effective]
	got.value == "unwired"
	got.reason == "no eligible target has endpoint ports [9999]"
}

test_ready_component_pod if {
	ready_pod := json.patch(pod, [{"op": "replace", "path": "/status/conditions/0/status", "value": "True"}])
	got := stack.check(ref, ready_target) with input as fixture with input.kubernetes["v1/pods"].items as [ready_pod]
	got.value == "wired"
}

test_service_monitor_must_reach_pod_target_port if {
	other_port := json.patch(service, [{"op": "replace", "path": "/spec/ports/0/targetPort", "value": "other"}])
	got := stack.check(service_ref, target) with input as service_fixture
		with input.kubernetes["v1/services"].items as [other_port]
	got.value == "unwired"
	got.reason == `no eligible target has endpoint ports ["scrape"]`
}

test_partial_job_list_cannot_establish_full_wiring[index] if {
	some index in [0, 99]
	jobs := [sprintf("podScrape/logs/collector-metrics/%d", [index])]
	actual := json.patch(fixture, [{"op": "replace", "path": "/kubernetes/vmagentScrapeJobs/items/0/items", "value": jobs}])
	got := stack.check(ref, target) with input as actual
	got.value == "unwired"
}

test_unreadable_conversion_keeps_selection_unknown if {
	got := stack.check(ref, target) with input as fixture
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"] as {"outcome": "forbidden"}
	got.value == "unknown"
	got.reason == "access denied (HTTP 403) when listing operator.victoriametrics.com/v1beta1/vmpodscrapes"
}

test_stale_conversion_owner_does_not_match_recreated_monitor if {
	stale := json.patch(converted, [{"op": "replace", "path": "/metadata/ownerReferences/0/uid", "value": "old-uid"}])
	got := stack.check(ref, target) with input as fixture
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"].items as [stale]
	got.value == "unknown"
	got.reason == "no selected scrape object is linked to this monitor"
}

test_native_scrape_works_when_podmonitor_is_unserved if {
	native_ref := object.union(ref, {
		"resources": ["monitoring.coreos.com/v1/podmonitors", "operator.victoriametrics.com/v1beta1/vmpodscrapes"],
	})
	native := json.remove(converted, {"/metadata/ownerReferences"})
	got := stack.check(native_ref, target) with input as fixture
		with input.kubernetes["monitoring.coreos.com/v1/podmonitors"] as {"outcome": "unsupported"}
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"].items as [native]
	got.value == "wired"
}

test_nginx_excluded_when_route_api_is_served if {
	target := object.union(ready_target, {"routes_exclude": true})
	got := stack.component_check(ref, target) with input as fixture
		with input.kubernetes["route.openshift.io/v1/routes"] as {"outcome": "ok", "items": []}
	got.status == "recorded"
	got.value == "excluded by the platform"
}

test_workload_replicas_cannot_split_required_ports if {
	first := json.patch(pod, [{"op": "replace", "path": "/spec/containers/0/ports", "value": [
		{"name": "metrics", "containerPort": 24231},
	]}])
	second := json.patch(pod, [
		{"op": "replace", "path": "/metadata/name", "value": "collector-1"},
		{"op": "replace", "path": "/spec/containers/0/ports", "value": [
			{"name": "service", "containerPort": 24232},
		]},
	])
	got := stack.check(ref, target) with input as fixture with input.kubernetes["v1/pods"].items as [first, second]
	got.value == "unwired"
	got.reason == "the monitor leaves some workload pods without their scrape endpoints"
}

test_pod_monitor_wiring[condition] if {
	some condition, example in {
		"converted scrape without endpoints": {
			"patch": [{"op": "replace", "path": sprintf("%s/spec/podMetricsEndpoints", [converted_path]), "value": []}],
			"value": "unwired", "reason": "the required scrape endpoints are missing",
		},
		"selector without values": {
			"patch": [{"op": "replace", "path": sprintf("%s/spec/selector/matchExpressions/0/values", [converted_path]), "value": []}],
			"value": "unknown", "reason": "the monitor's target selector is invalid",
		},
		"selected pod of another workload": {
			"patch": [
				{"op": "replace", "path": "/kubernetes/v1~1pods/items/0/metadata/labels", "value": {"app.kubernetes.io/name": "other"}},
				{"op": "replace", "path": sprintf("%s/spec/selector", [converted_path]), "value": {}},
			],
			"value": "unwired", "reason": "the monitor selects no eligible targets",
		},
		"UDP container port": {
			"patch": [{"op": "add", "path": "/kubernetes/v1~1pods/items/0/spec/containers/0/ports/0/protocol", "value": "UDP"}],
			"value": "unwired", "reason": `no eligible target has endpoint ports [24232, "metrics"]`,
		},
		"unserved monitor API": {
			"patch": [{"op": "replace", "path": "/kubernetes/monitoring.coreos.com~1v1~1podmonitors", "value": {"outcome": "unsupported"}}],
			"value": "unknown", "reason": "none of the monitor APIs is readable",
		},
	}
	got := stack.check(ref, target) with input as json.patch(fixture, example.patch)
	got.value == example.value
	got.reason == example.reason
}

converted_path := "/kubernetes/operator.victoriametrics.com~1v1beta1~1vmpodscrapes/items/0"

test_monitor_must_reach_every_workload[condition] if {
	some condition, others in {
		"workload without pods": [],
		"workload whose pod has no ports": [json.patch(pod, [
			{"op": "replace", "path": "/metadata/name", "value": "aggregator-0"},
			{"op": "replace", "path": "/metadata/labels", "value": {"app.kubernetes.io/name": "logging-aggregator"}},
			{"op": "replace", "path": "/spec/containers/0/ports", "value": []},
		])],
	}
	any_pod := json.patch(converted, [{"op": "replace", "path": "/spec/selector", "value": {}}])
	workloads := object.union(target, {"pod_names": {"logging-fluentd", "logging-aggregator"}})
	got := stack.check(ref, workloads) with input as fixture
		with input.kubernetes["v1/pods"].items as array.concat([pod], others)
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmpodscrapes"].items as [any_pod]
	got.value == "unwired"
	got.reason == "the monitor leaves some workload pods without their scrape endpoints"
}

test_unknown_monitor_outranks_an_unwired_one if {
	both := object.union(ref, {"resources": array.concat(ref.resources, service_ref.resources)})
	invalid := json.patch(native_service_scrape, [{"op": "remove", "path": "/spec/selector"}])
	got := stack.check(both, target) with input as service_fixture
		with input.kubernetes["operator.victoriametrics.com/v1beta1/vmservicescrapes"].items as [invalid]
	got.value == "unknown"
	got.reason == "the monitor's target selector is invalid"
}

test_udp_service_port_is_not_a_scrape_target if {
	udp := json.patch(service, [{"op": "add", "path": "/spec/ports/0/protocol", "value": "UDP"}])
	got := stack.check(service_ref, target) with input as service_fixture
		with input.kubernetes["v1/services"].items as [udp]
	got.value == "unwired"
	got.reason == `no eligible target has endpoint ports ["scrape"]`
}

test_equivalent_monitors_keep_their_common_reads if {
	both := object.union(ref, {"resources": array.concat(ref.resources, service_ref.resources)})
	jobs := ["podScrape/logs/collector-metrics/0", "podScrape/logs/collector-metrics/1", "serviceScrape/logs/collector-metrics/0"]
	got := stack.check(both, target) with input as service_fixture
		with input.kubernetes.vmagentScrapeJobs.items as [object.union(
			service_fixture.kubernetes.vmagentScrapeJobs.items[0],
			{"items": jobs},
		)]
	got.value == "wired"
	{read | some read in got.reads} == {"v1/pods", "vmagentScrapeJobs"}
}

test_chart_etcd_needs_the_chart_component_label if {
	etcd := {
		"kind": "ServiceMonitor",
		"metadata": {"name": "etcd", "namespace": "logs", "uid": "etcd-uid", "labels": {
			"app.kubernetes.io/managed-by": "Helm", "app.kubernetes.io/component": "etcd-certs-to-secret",
		}},
	}
	other := json.patch(etcd, [{"op": "replace", "path": "/metadata/labels/app.kubernetes.io~1component", "value": "other"}])
	stack.chart_etcd("logs").value == "unwired" with input as service_fixture
		with input.kubernetes["monitoring.coreos.com/v1/servicemonitors"] as {"outcome": "ok", "items": [etcd]}
	not stack.chart_etcd("logs") with input as service_fixture
		with input.kubernetes["monitoring.coreos.com/v1/servicemonitors"] as {"outcome": "ok", "items": [other]}
}

test_chart_etcd_is_unknown_when_servicemonitors_are_denied if {
	got := stack.chart_etcd("logs") with input as service_fixture
		with input.kubernetes["monitoring.coreos.com/v1/servicemonitors"] as {"outcome": "forbidden"}
	got.value == "unknown"
}

test_summary_reports_a_problem_beside_an_unknown_component if {
	got := stack.summary(
		[
			{"name": "first", "verdict": stack.finding("limitation", "unknown", "", ["v1/services"])},
			{"name": "second", "verdict": stack.finding("problem", "missing", "", ["v1/pods"])},
		],
		"installation",
	)
	got.status == "problem"
	got.reads == ["installation", "v1/pods"]
}

test_summary_of_equal_problems_keeps_their_common_reads if {
	got := stack.summary(
		[
			{"name": "first", "verdict": stack.finding("problem", "missing", "", ["v1/pods", "v1/services"])},
			{"name": "second", "verdict": stack.finding("problem", "missing", "", ["v1/pods"])},
		],
		"installation",
	)
	got.reads == ["installation", "v1/pods"]
}

test_native_service_scrape_qualifies_when_alternate_api_is_denied if {
	got := stack.check(service_ref, target) with input as service_fixture
		with input.kubernetes["monitoring.coreos.com/v1/servicemonitors"] as {"outcome": "forbidden"}
	got.value == "wired"
}

test_monitor_conversion_rejects_incorrect_controller_reference[condition] if {
	some condition, patch in {
		"missing reference": [{"op": "remove", "path": "/metadata/ownerReferences"}],
		"non-controller reference": [{"op": "replace", "path": "/metadata/ownerReferences/0/controller", "value": false}],
		"different source name": [{"op": "replace", "path": "/metadata/ownerReferences/0/name", "value": "another-monitor"}],
		"different source kind": [{"op": "replace", "path": "/metadata/ownerReferences/0/kind", "value": "ServiceMonitor"}],
		"different API group": [{"op": "replace", "path": "/metadata/ownerReferences/0/apiVersion", "value": "example.org/v1"}],
	}
	scrape := json.patch(converted, patch)
	not chain.converted_from(scrape, monitor)
}
