package checks.mon_050_test

import data.checks.mon_050
import data.checks.mon_050.testdata as fixtures
import rego.v1

entry(snapshot) := e if {
	r := mon_050.result with input as snapshot
	[e] := [x | some x in r.services; x.monitor == "demo-app/demo"]
}

verdict(snapshot) := [e.status, e.value] if e := entry(snapshot)

# The control for the defect tests in this file: the snapshots as written are wired.
test_the_vm_snapshot_is_wired if verdict(fixtures["vm-wired"].snapshot) == ["ok", "selected and structurally wired"]

test_the_prometheus_snapshot_is_wired if verdict(fixtures["prometheus-wired"].snapshot) == ["ok", "selected and structurally wired"]

# D1: the operators' defaults decide for an absent or null spec and selectAllByDefault.
test_a_vmagent_without_spec_leaves_the_monitor_unselected if verdict(fixtures["vmagent-without-spec"].snapshot) == ["problem", "monitor unselected"]

test_a_vmagent_with_null_spec_leaves_the_monitor_unselected if verdict(fixtures["vmagent-null-spec"].snapshot) == ["problem", "monitor unselected"]

test_select_all_by_default_null_leaves_the_monitor_unselected if verdict(fixtures["null-select-all"].snapshot) == ["problem", "monitor unselected"]

test_a_prometheus_without_spec_leaves_the_monitor_unselected if verdict(fixtures["prometheus-without-spec"].snapshot) == ["problem", "monitor unselected"]

test_a_backend_spec_that_is_not_an_object_is_a_limitation if {
	e := entry(fixtures["invalid-backend-spec"].snapshot)
	[e.status, e.reason] == ["limitation", "operator.victoriametrics.com/v1beta1/vmagents monitoring/k8s has a spec that is not an object"]
}

test_select_all_by_default_that_is_not_a_boolean_is_a_limitation if {
	e := entry(fixtures["invalid-select-all"].snapshot)
	[e.status, e.reason] == ["limitation", "selectAllByDefault of VMAgent monitoring/k8s is not a boolean"]
}

# D2: prometheus-operator getNamespacesFromNamespaceSelector (pkg/prometheus/promcfg.go)
# reads an empty or null matchNames as the monitor's own namespace.
test_empty_match_names_select_the_monitors_own_namespace if verdict(fixtures["empty-match-names"].snapshot) == ["ok", "selected and structurally wired"]

test_null_match_names_select_the_monitors_own_namespace if verdict(fixtures["null-match-names"].snapshot) == ["ok", "selected and structurally wired"]

test_match_names_without_the_services_namespace_select_no_service if verdict(fixtures["no-matching-namespace"].snapshot) == ["problem", "no selected service"]

# D3: a monitor that cannot be evaluated still gets an entry.
test_a_monitor_without_selector_gets_a_limitation if {
	e := entry(fixtures["no-selector"].snapshot)
	[e.status, e.reason] == ["limitation", "the monitor's selector is invalid"]
}

test_a_monitor_without_spec_gets_a_limitation if {
	e := entry(fixtures["no-spec"].snapshot)
	[e.status, e.reason] == ["limitation", "the monitor's selector is invalid"]
}

# D4, through the rule: a null matchLabels is absent, so the selector selects every Service.
test_a_monitor_with_null_match_labels_selects_the_service if verdict(fixtures["null-match-labels"].snapshot) == ["ok", "selected and structurally wired"]

# D5: the EndpointSlice API reference reads a nil ready condition as true.
test_an_endpoint_without_a_ready_condition_counts_as_ready if verdict(fixtures["no-ready-condition"].snapshot) == ["ok", "selected and structurally wired"]

test_an_endpoint_without_conditions_counts_as_ready if verdict(fixtures["no-endpoint-conditions"].snapshot) == ["ok", "selected and structurally wired"]

test_an_endpoint_with_ready_false_is_not_ready if verdict(fixtures["unready-endpoint"].snapshot) == ["problem", "no ready endpoint"]

# D6: the limitation names the denied read, as for every other read.
test_a_denied_platformmonitoring_read_is_named if {
	e := entry(fixtures["denied-platformmonitoring"].snapshot)
	[e.status, e.reason] == ["limitation", "access denied (HTTP 403) when listing monitoring.netcracker.com/v1/platformmonitorings"]
}

# D7: an ok read without items is a failed read, not an empty list.
test_endpointslices_without_items_give_a_limitation if {
	e := entry(fixtures["missing-endpointslice-items"].snapshot)
	[e.status, e.reason] == ["limitation", "the request for discovery.k8s.io/v1/endpointslices failed"]
}

test_services_without_items_give_a_limitation if {
	r := mon_050.result with input as fixtures["null-service-items"].snapshot
	[r.status, r.reason] == ["limitation", "the request for v1/services failed"]
}

# D20: the backend is the object the operator created for this PlatformMonitoring, so a
# VMAgent of another owner in the same namespace is not counted.
test_a_vmagent_of_another_owner_is_not_the_backend if {
	e := entry(fixtures["vmagent-other-owner"].snapshot)
	[e.status, e.reason] == ["limitation", "no single operator.victoriametrics.com/v1beta1/vmagents owned by PlatformMonitoring monitoring/platformmonitoring"]
}

test_a_second_vmagent_of_another_owner_leaves_the_backend_selected if verdict(fixtures["second-vmagent-other-owner"].snapshot) == ["ok", "selected and structurally wired"]

# D21: the backend's verdict comes before target wiring, so a monitor that the backend
# does not select and that matches no Service is unselected, not without a Service;
# test_match_names_without_the_services_namespace_select_no_service is the control.

test_an_unselected_monitor_without_a_service_is_unselected if verdict(fixtures["unselected-monitor-without-service"].snapshot) == ["problem", "monitor unselected"]

test_a_monitor_without_a_service_keeps_the_backend_limitation if {
	snapshot := fixtures["denied-backend-without-service"].snapshot
	r := mon_050.result with input as snapshot
	[r.status, r.value] == ["limitation", "unknown"]
	not r.reason
	e := entry(snapshot)
	[e.status, e.reason] == ["limitation", "access denied (HTTP 403) when listing monitoring.netcracker.com/v1/platformmonitorings"]
}

test_an_unselected_monitor_without_selector_is_unselected if verdict(fixtures["unselected-monitor-without-selector"].snapshot) == ["problem", "monitor unselected"]

test_a_cluster_without_monitors_is_not_applicable if {
	r := mon_050.result with input as fixtures["no-monitors"].snapshot
	[r.status, r.value] == ["not_applicable", "not applicable"]
}

test_a_service_without_the_named_port_is_a_problem if verdict(fixtures["missing-port"].snapshot) == ["problem", "named port missing"]

test_a_service_without_the_named_port_is_a_problem_even_when_endpoint_slices_are_denied if {
	inputs := fixtures["missing-port"].snapshot
	denied := {"outcome": "forbidden", "items": []}
	snapshot := json.patch(inputs, [{
		"op": "replace", "path": "/kubernetes/discovery.k8s.io~1v1~1endpointslices", "value": denied,
	}])
	verdict(snapshot) == ["problem", "named port missing"]
}

test_an_endpoint_without_a_named_port_is_a_limitation if verdict(fixtures["endpoint-without-port"].snapshot) == ["limitation", "unknown"]

test_reads_follow_the_active_backend_and_the_service_verdict if {
	pms := "monitoring.netcracker.com/v1/platformmonitorings"
	monitors := "monitoring.coreos.com/v1/servicemonitors"
	services := "v1/services"
	endpoints := "discovery.k8s.io/v1/endpointslices"
	prometheus := "monitoring.coreos.com/v1/prometheuses"
	vmagent := "operator.victoriametrics.com/v1beta1/vmagents"
	vmscrapes := "operator.victoriametrics.com/v1beta1/vmservicescrapes"
	every name, reads in {
		"vm-wired": {pms, monitors, services, endpoints, vmagent, vmscrapes},
		"prometheus-wired": {pms, monitors, services, endpoints, prometheus, "v1/namespaces"},
		"missing-port": {pms, monitors, services, vmagent, vmscrapes},
		"no-monitors": {monitors, services},
	} {
		r := mon_050.result with input as fixtures[name].snapshot
		is_array(r.reads)
		{resource | some resource in r.reads} == reads
		every service in object.get(r, "services", []) {
			is_array(service.reads)
			{resource | some resource in service.reads} == reads
		}
	}
}

test_named_ports_can_be_split_across_selected_services if {
	snapshot := snapshot_with_admin_port({"demo-admin": true})
	r := mon_050.result with input as snapshot
	[r.status, r.value] == ["ok", "selected and structurally wired"]
	service_verdicts(r) == {
		["demo", "ok", "selected and structurally wired"],
		["demo-admin", "ok", "selected and structurally wired"],
	}
}

test_unready_partial_match_is_reported_beside_a_fully_wired_service if {
	snapshot := snapshot_with_admin_port({"demo": true, "demo-admin": false})
	r := mon_050.result with input as snapshot
	[r.status, r.value] == ["problem", "no ready endpoint"]
	service_verdicts(r) == {
		["demo", "ok", "selected and structurally wired"],
		["demo-admin", "problem", "no ready endpoint"],
	}
	r.services[_].reason == `no ready endpoint on ports {"admin"}`
}

test_a_missing_port_is_reported_on_the_only_selected_service if {
	snapshot := snapshot_with_admin_port({})
	r := mon_050.result with input as snapshot
	[r.status, r.value] == ["problem", "named port missing"]
	service_findings(r) == [
		["demo-app", "demo", "demo-app/demo", "problem", "named port missing", `ports {"admin"} are not named ports of the Service`],
	]
}

test_a_missing_port_is_reported_on_both_selected_services if {
	base := snapshot_with_admin_port({})
	snapshot := json.patch(base, [{
		"op": "add", "path": "/kubernetes/v1~1services/items/-", "value": {
			"metadata": {"namespace": "demo-app", "name": "demo-web", "labels": {"app": "demo"}},
			"spec": {"ports": [{"name": "web", "port": 8080}]},
		},
	}])
	r := mon_050.result with input as snapshot
	[r.status, r.value] == ["problem", "named port missing"]
	service_findings(r) == [
		["demo-app", "demo", "demo-app/demo", "problem", "named port missing", `ports {"admin"} are not named ports of the Service`],
		["demo-app", "demo-web", "demo-app/demo", "problem", "named port missing", `ports {"admin"} are not named ports of the Service`],
	]
}

service_findings(result) := sort([[e.namespace, e.name, e.monitor, e.status, e.value, object.get(e, "reason", "")] |
	some e in result.services
])

service_verdicts(result) := {[e.name, e.status, e.value] | some e in result.services}

snapshot_with_admin_port(admin_port_readiness) := snapshot if {
	base := fixtures["prometheus-wired"].snapshot
	admin := {"name": "admin", "port": 9999}
	new_endpoint := {
		"op": "add",
		"path": "/kubernetes/monitoring.coreos.com~1v1~1servicemonitors/items/0/spec/endpoints/-",
		"value": {"port": "admin"},
	}
	demo_patches := [patch |
		admin_port_readiness.demo
		some patch in [
			{"op": "add", "path": "/kubernetes/v1~1services/items/0/spec/ports/-", "value": admin},
			{"op": "add", "path": "/kubernetes/discovery.k8s.io~1v1~1endpointslices/items/0/ports/-", "value": admin},
		]
	]
	admin_patches := [patch |
		ready := admin_port_readiness["demo-admin"]
		some patch in [
			{"op": "add", "path": "/kubernetes/v1~1services/items/-", "value": {
				"metadata": {"namespace": "demo-app", "name": "demo-admin", "labels": {"app": "demo"}},
				"spec": {"ports": [admin]},
			}},
			{"op": "add", "path": "/kubernetes/discovery.k8s.io~1v1~1endpointslices/items/-", "value": {
				"metadata": {"namespace": "demo-app", "name": "demo-admin-abc", "labels": {"kubernetes.io/service-name": "demo-admin"}},
				"ports": [admin],
				"endpoints": [{"conditions": {"ready": ready}}],
			}},
		]
	]
	patches := array.concat([new_endpoint], demo_patches)
	snapshot := json.patch(base, array.concat(patches, admin_patches))
}
