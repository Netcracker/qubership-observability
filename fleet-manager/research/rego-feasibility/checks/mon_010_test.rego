package fleet.checks.mon_010_test

import data.fleet.checks.mon_010
import rego.v1

fixture(name) := data.testdata["mon-010"][name].snapshot

result_of(name) := r if {
	r := mon_010.result with input as fixture(name)
}

test_present if {
	r := result_of("present")
	r.status == "ok"
	r.value == "present"
}

test_missing if {
	r := result_of("missing")
	r.status == "problem"
	r.value == "missing"
}

test_selector_mismatch if result_of("selector-mismatch").value == "selector mismatch"

test_port_mismatch if {
	r := result_of("port-mismatch")
	r.value == "selector mismatch"
	contains(r.reason, "metrics")
}

test_match_expressions_is_a_limitation if {
	r := result_of("match-expressions")
	r.status == "limitation"
	contains(r.reason, "matchExpressions")
}

test_podmonitor_denied if result_of("podmonitor-denied").status == "limitation"

test_no_crd if result_of("no-crd").status == "limitation"

test_no_operator_deployment if result_of("no-operator-deployment").status == "limitation"

test_no_platformmonitoring if result_of("no-platformmonitoring").status == "not_applicable"

# A null matchExpressions is absent, so the matchLabels selector is evaluated;
# test_match_expressions_is_a_limitation is the control with expressions present.
test_null_match_expressions_is_read_as_absent if {
	pms := "monitoring.coreos.com/v1/podmonitors"
	patched := json.patch(fixture("present"), [{
		"op": "add",
		"path": sprintf("/kubernetes/%s/items/0/spec/selector/matchExpressions", [replace(pms, "/", "~1")]),
		"value": null,
	}])
	r := mon_010.result with input as patched
	[r.status, r.value] == ["ok", "present"]
}

podmonitor_spec := sprintf("/kubernetes/%s/items/0/spec", [replace("monitoring.coreos.com/v1/podmonitors", "/", "~1")])

# The present fixture with spec.<key> of the operator's PodMonitor set to a value.
with_podmonitor(key, value) := json.patch(fixture("present"), [{
	"op": "add",
	"path": sprintf("%s/%s", [podmonitor_spec, key]),
	"value": value,
}])

# D18: prometheus-operator getNamespacesFromNamespaceSelector (pkg/prometheus/promcfg.go)
# scrapes only the namespaces a non-empty matchNames lists.
test_match_names_without_the_operator_namespace_is_a_mismatch if {
	r := mon_010.result with input as with_podmonitor("namespaceSelector", {"matchNames": ["other"]})
	[r.status, r.value, r.reason] == ["problem", "selector mismatch", "spec.namespaceSelector does not select namespace monitoring"]
}

test_match_names_with_the_operator_namespace_is_present if {
	r := mon_010.result with input as with_podmonitor("namespaceSelector", {"matchNames": ["other", "monitoring"]})
	[r.status, r.value] == ["ok", "present"]
}

# D19: an endpoint without port selects the container port by portNumber, or by the
# deprecated targetPort; the operator's container exposes 8080 only.
test_a_port_number_the_pod_does_not_expose_is_a_mismatch if {
	r := mon_010.result with input as with_podmonitor("podMetricsEndpoints", [{"portNumber": 9090}])
	[r.status, r.value, r.reason] == ["problem", "selector mismatch", "endpoint ports {9090} are not container ports of Deployment monitoring-operator"]
}

test_a_port_number_the_pod_exposes_is_present if {
	r := mon_010.result with input as with_podmonitor("podMetricsEndpoints", [{"portNumber": 8080}])
	[r.status, r.value] == ["ok", "present"]
}

test_a_numeric_target_port_the_pod_does_not_expose_is_a_mismatch if {
	r := mon_010.result with input as with_podmonitor("podMetricsEndpoints", [{"targetPort": 9090}])
	[r.status, r.value, r.reason] == ["problem", "selector mismatch", "endpoint ports {9090} are not container ports of Deployment monitoring-operator"]
}

# A non-empty port wins over portNumber, as in generatePodMonitorConfig.
test_a_port_name_takes_precedence_over_the_port_number if {
	r := mon_010.result with input as with_podmonitor("podMetricsEndpoints", [{"port": "http", "portNumber": 9090}])
	[r.status, r.value] == ["ok", "present"]
}
