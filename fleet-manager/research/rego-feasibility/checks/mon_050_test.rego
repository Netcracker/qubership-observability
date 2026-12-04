package fleet.checks.mon_050_test

import data.fleet.checks.mon_050
import rego.v1

platformmonitorings := "monitoring.netcracker.com/v1/platformmonitorings"

prometheuses := "monitoring.coreos.com/v1/prometheuses"

vmagents := "operator.victoriametrics.com/v1beta1/vmagents"

# A VictoriaMetrics installation in namespace monitoring whose VMAgent selects every
# VMServiceScrape, and the monitor demo-app/demo on the Service demo, port http, with one
# ready endpoint. A test replaces whole reads of this snapshot.
vm_reads := {
	platformmonitorings: ok([{
		"metadata": {"namespace": "monitoring", "name": "platformmonitoring"},
		"spec": {"victoriametrics": {"vmOperator": {"image": "vm-operator"}}},
	}]),
	vmagents: ok([vmagent({"selectAllByDefault": true})]),
	"operator.victoriametrics.com/v1beta1/vmservicescrapes": ok([{"metadata": {"namespace": "demo-app", "name": "demo"}}]),
	prometheuses: ok([]),
	"monitoring.coreos.com/v1/servicemonitors": ok([monitor({"selector": {"matchLabels": {"app": "demo"}}, "endpoints": [{"port": "http"}]})]),
	"v1/services": ok([{
		"metadata": {"namespace": "demo-app", "name": "demo", "labels": {"app": "demo"}},
		"spec": {"ports": [{"name": "http", "port": 9898}]},
	}]),
	"discovery.k8s.io/v1/endpointslices": ok([endpointslice([{"conditions": {"ready": true}}])]),
	"v1/namespaces": ok([{"metadata": {"name": "demo-app"}}, {"metadata": {"name": "monitoring"}}]),
}

# The same cluster with Prometheus as the backend, selecting every ServiceMonitor.
prometheus_reads := object.union(vm_reads, {
	platformmonitorings: ok([{
		"metadata": {"namespace": "monitoring", "name": "platformmonitoring"},
		"spec": {"prometheus": {"install": true}},
	}]),
	prometheuses: ok([prometheus({"serviceMonitorSelector": {}, "serviceMonitorNamespaceSelector": {}})]),
})

ok(items) := {"outcome": "ok", "items": items}

# The backend objects the operator creates: named k8s, with a controller reference to the
# PlatformMonitoring.
backend_metadata := {
	"namespace": "monitoring", "name": "k8s",
	"ownerReferences": [{"controller": true, "kind": "PlatformMonitoring", "name": "platformmonitoring"}],
}

vmagent(spec) := {"metadata": backend_metadata, "spec": spec}

prometheus(spec) := {"metadata": backend_metadata, "spec": spec}

monitor(spec) := {"metadata": {"namespace": "demo-app", "name": "demo"}, "spec": spec}

endpointslice(endpoints) := {
	"metadata": {"namespace": "demo-app", "name": "demo-abc", "labels": {"kubernetes.io/service-name": "demo"}},
	"endpoints": endpoints,
	"ports": [{"name": "http", "port": 9898}],
}

# The one entry for the monitor demo-app/demo, with the reads of base replaced by reads.
entry(base, reads) := e if {
	snapshot := {"kubernetes": object.union(object.remove(base, object.keys(reads)), reads)}
	r := mon_050.result with input as snapshot
	[e] := [x | some x in r.services; x.monitor == "demo-app/demo"]
}

verdict(base, reads) := [e.status, e.value] if e := entry(base, reads)

# The control for the defect tests in this file: the snapshots as written are wired.
test_the_vm_snapshot_is_wired if verdict(vm_reads, {}) == ["ok", "selected and structurally wired"]

test_the_prometheus_snapshot_is_wired if verdict(prometheus_reads, {}) == ["ok", "selected and structurally wired"]

# D1: the operators' defaults decide for an absent or null spec and selectAllByDefault.
test_a_vmagent_without_spec_leaves_the_monitor_unselected if {
	verdict(vm_reads, {vmagents: ok([{"metadata": backend_metadata}])}) == ["problem", "monitor unselected"]
}

test_a_vmagent_with_null_spec_leaves_the_monitor_unselected if {
	verdict(vm_reads, {vmagents: ok([vmagent(null)])}) == ["problem", "monitor unselected"]
}

test_select_all_by_default_null_leaves_the_monitor_unselected if {
	verdict(vm_reads, {vmagents: ok([vmagent({"selectAllByDefault": null})])}) == ["problem", "monitor unselected"]
}

test_a_prometheus_without_spec_leaves_the_monitor_unselected if {
	verdict(prometheus_reads, {prometheuses: ok([{"metadata": backend_metadata}])}) == ["problem", "monitor unselected"]
}

test_a_backend_spec_that_is_not_an_object_is_a_limitation if {
	e := entry(vm_reads, {vmagents: ok([vmagent("")])})
	[e.status, e.reason] == ["limitation", "operator.victoriametrics.com/v1beta1/vmagents monitoring/k8s has a spec that is not an object"]
}

test_select_all_by_default_that_is_not_a_boolean_is_a_limitation if {
	e := entry(vm_reads, {vmagents: ok([vmagent({"selectAllByDefault": "true"})])})
	[e.status, e.reason] == ["limitation", "selectAllByDefault of VMAgent monitoring/k8s is not a boolean"]
}

# D2: prometheus-operator getNamespacesFromNamespaceSelector (pkg/prometheus/promcfg.go)
# reads an empty or null matchNames as the monitor's own namespace.
test_empty_match_names_select_the_monitors_own_namespace if {
	verdict(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([monitor({
		"selector": {"matchLabels": {"app": "demo"}}, "endpoints": [{"port": "http"}],
		"namespaceSelector": {"matchNames": []},
	})])}) == ["ok", "selected and structurally wired"]
}

test_null_match_names_select_the_monitors_own_namespace if {
	verdict(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([monitor({
		"selector": {"matchLabels": {"app": "demo"}}, "endpoints": [{"port": "http"}],
		"namespaceSelector": {"matchNames": null},
	})])}) == ["ok", "selected and structurally wired"]
}

test_match_names_without_the_services_namespace_select_no_service if {
	verdict(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([monitor({
		"selector": {"matchLabels": {"app": "demo"}}, "endpoints": [{"port": "http"}],
		"namespaceSelector": {"matchNames": ["other"]},
	})])}) == ["problem", "no selected service"]
}

# D3: a monitor that cannot be evaluated still gets an entry.
test_a_monitor_without_selector_gets_a_limitation if {
	e := entry(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([monitor({"endpoints": [{"port": "http"}]})])})
	[e.status, e.reason] == ["limitation", "the monitor's selector is invalid"]
}

test_a_monitor_without_spec_gets_a_limitation if {
	e := entry(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([{"metadata": {"namespace": "demo-app", "name": "demo"}}])})
	[e.status, e.reason] == ["limitation", "the monitor's selector is invalid"]
}

# D4, through the rule: a null matchLabels is absent, so the selector selects every Service.
test_a_monitor_with_null_match_labels_selects_the_service if {
	verdict(vm_reads, {"monitoring.coreos.com/v1/servicemonitors": ok([monitor({
		"selector": {"matchLabels": null}, "endpoints": [{"port": "http"}],
	})])}) == ["ok", "selected and structurally wired"]
}

# D5: the EndpointSlice API reference reads a nil ready condition as true.
test_an_endpoint_without_a_ready_condition_counts_as_ready if {
	verdict(vm_reads, {"discovery.k8s.io/v1/endpointslices": ok([endpointslice([{"conditions": {}}])])}) == ["ok", "selected and structurally wired"]
}

test_an_endpoint_without_conditions_counts_as_ready if {
	verdict(vm_reads, {"discovery.k8s.io/v1/endpointslices": ok([endpointslice([{"addresses": ["10.0.0.1"]}])])}) == ["ok", "selected and structurally wired"]
}

test_an_endpoint_with_ready_false_is_not_ready if {
	verdict(vm_reads, {"discovery.k8s.io/v1/endpointslices": ok([endpointslice([{"conditions": {"ready": false}}])])}) == ["problem", "no ready endpoint"]
}

# D6: the limitation names the denied read, as for every other read.
test_a_denied_platformmonitoring_read_is_named if {
	e := entry(vm_reads, {platformmonitorings: {"outcome": "forbidden", "items": []}})
	[e.status, e.reason] == ["limitation", "access denied (HTTP 403) when listing monitoring.netcracker.com/v1/platformmonitorings"]
}

# D7: an ok read without items is a failed read, not an empty list.
test_endpointslices_without_items_give_a_limitation if {
	e := entry(vm_reads, {"discovery.k8s.io/v1/endpointslices": {"outcome": "ok"}})
	[e.status, e.reason] == ["limitation", "the request for discovery.k8s.io/v1/endpointslices failed"]
}

test_services_without_items_give_a_limitation if {
	r := mon_050.result with input as {"kubernetes": object.union(vm_reads, {"v1/services": {"outcome": "ok", "items": null}})}
	[r.status, r.reason] == ["limitation", "the request for v1/services failed"]
}

# D20: the backend is the object the operator created for this PlatformMonitoring, so a
# VMAgent of another owner in the same namespace is not counted.
test_a_vmagent_of_another_owner_is_not_the_backend if {
	other := json.patch(vmagent({"selectAllByDefault": true}), [{"op": "replace", "path": "/metadata/ownerReferences/0/name", "value": "other"}])
	e := entry(vm_reads, {vmagents: ok([other])})
	[e.status, e.reason] == ["limitation", "no single operator.victoriametrics.com/v1beta1/vmagents owned by PlatformMonitoring monitoring/platformmonitoring"]
}

test_a_second_vmagent_of_another_owner_leaves_the_backend_selected if {
	other := json.patch(vmagent({"selectAllByDefault": false}), [
		{"op": "replace", "path": "/metadata/name", "value": "other"},
		{"op": "replace", "path": "/metadata/ownerReferences/0/name", "value": "other"},
	])
	verdict(vm_reads, {vmagents: ok([vmagent({"selectAllByDefault": true}), other])}) == ["ok", "selected and structurally wired"]
}

# D21: the backend's verdict comes before target wiring, so a monitor that the backend
# does not select and that matches no Service is unselected, not without a Service;
# test_match_names_without_the_services_namespace_select_no_service is the control.
monitor_in_other_namespaces := monitor({
	"selector": {"matchLabels": {"app": "demo"}}, "endpoints": [{"port": "http"}],
	"namespaceSelector": {"matchNames": ["other"]},
})

test_an_unselected_monitor_without_a_service_is_unselected if {
	verdict(vm_reads, {
		vmagents: ok([vmagent({"selectAllByDefault": false})]),
		"monitoring.coreos.com/v1/servicemonitors": ok([monitor_in_other_namespaces]),
	}) == ["problem", "monitor unselected"]
}

test_a_monitor_without_a_service_keeps_the_backend_limitation if {
	e := entry(vm_reads, {
		platformmonitorings: {"outcome": "forbidden", "items": []},
		"monitoring.coreos.com/v1/servicemonitors": ok([monitor_in_other_namespaces]),
	})
	[e.status, e.reason] == ["limitation", "access denied (HTTP 403) when listing monitoring.netcracker.com/v1/platformmonitorings"]
}

test_an_unselected_monitor_without_selector_is_unselected if {
	verdict(vm_reads, {
		vmagents: ok([vmagent({"selectAllByDefault": false})]),
		"monitoring.coreos.com/v1/servicemonitors": ok([monitor({"endpoints": [{"port": "http"}]})]),
	}) == ["problem", "monitor unselected"]
}
