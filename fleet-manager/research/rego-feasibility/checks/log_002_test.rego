package fleet.checks.log_002_test

import data.fleet.checks.log_002
import rego.v1

fixture(name) := data.testdata["log-002"][name].snapshot

result_of(name) := r if {
	r := log_002.result with input as fixture(name)
}

test_fluentd_on if result_of("fluentd-on").value == "Configured"

test_fluentd_off if {
	r := result_of("fluentd-off")
	r.value == "Not configured"
	r.status == "disabled"
}

test_fluentbit_on if result_of("fluentbit-on").value == "Configured"

test_fluentbit_off if result_of("fluentbit-off").value == "Not configured"

# containerLogging=true alone must not give Configured on an unsupported runtime.
test_fluentbit_odd_runtime if {
	r := result_of("fluentbit-odd-runtime")
	r.status == "limitation"
	contains(r.reason, "kata")
}

test_fluentbit_nodes_denied if {
	r := result_of("fluentbit-nodes-denied")
	r.status == "limitation"
	contains(r.reason, "node runtimes unreadable")
}

test_mixed_is_reported_per_collector if {
	r := result_of("mixed")
	r.status == "recorded"
	r.value == "FluentBit: Not configured; FluentD: Configured"
}

test_no_collector if result_of("no-collector").status == "not_applicable"

test_denied if result_of("denied").status == "limitation"
