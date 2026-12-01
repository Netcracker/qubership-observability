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
