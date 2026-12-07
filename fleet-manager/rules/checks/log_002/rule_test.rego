package checks.log_002_test

import data.checks.log_002
import rego.v1

fixture(name) := data.checks.log_002.testdata[name].snapshot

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

# The value is one the description lists; the reason names each collector's state.
test_mixed_is_partly_configured if {
	r := result_of("mixed")
	[r.status, r.value, r.reason] == ["recorded", "Partly configured", "FluentBit: Not configured; FluentD: Configured"]
}

test_no_collector if result_of("no-collector").status == "not_applicable"

test_denied if result_of("denied").status == "limitation"

loggingservice_spec := "/kubernetes/logging.netcracker.com~1v1~1loggingservices/items/0/spec"

# The fixture with v1/nodes holding these items.
with_nodes(name, nodes) := json.patch(fixture(name), [{"op": "replace", "path": "/kubernetes/v1~1nodes/items", "value": nodes}])

# The fixture with spec.<section>.containerLogging set to a value, or removed for "absent".
with_container_logging(name, section, "absent") := json.patch(fixture(name), [{
	"op": "remove",
	"path": sprintf("%s/%s/containerLogging", [loggingservice_spec, section]),
}])

with_container_logging(name, section, value) := json.patch(fixture(name), [{
	"op": "replace",
	"path": sprintf("%s/%s/containerLogging", [loggingservice_spec, section]),
	"value": value,
}]) if value != "absent"

# D16: Fluent Bit includes its container input only for the runtimes it knows, so a node
# that reports no runtime leaves the answer open; test_fluentbit_on is the control.
test_a_node_without_a_runtime_is_a_limitation if {
	r := log_002.result with input as with_nodes("fluentbit-on", [{"metadata": {"name": "worker-1"}, "status": {"nodeInfo": {}}}])
	[r.status, r.value, r.reason] == ["limitation", "unknown", `FluentBit: Unknown: no container runtime reported by nodes {"worker-1"}`]
}

test_no_node_is_a_limitation if {
	r := log_002.result with input as with_nodes("fluentbit-on", [])
	[r.status, r.value, r.reason] == ["limitation", "unknown", "FluentBit: Unknown: no Node object in the cluster"]
}

# D17: the operator's containerLogging is a Go bool, so an absent flag is false and the
# collector gets no container input; test_fluentd_on is the control.
test_an_absent_container_logging_flag_is_not_configured if {
	r := log_002.result with input as with_container_logging("fluentd-on", "fluentd", "absent")
	[r.status, r.value] == ["disabled", "Not configured"]
}

test_a_null_container_logging_flag_is_not_configured if {
	r := log_002.result with input as with_container_logging("fluentbit-on", "fluentbit", null)
	[r.status, r.value] == ["disabled", "Not configured"]
}

test_a_container_logging_flag_that_is_not_a_boolean_is_a_limitation if {
	r := log_002.result with input as with_container_logging("fluentd-on", "fluentd", "yes")
	[r.status, r.value, r.reason] == ["limitation", "unknown", "FluentD: Unknown: containerLogging is not a boolean"]
}

test_reads_nodes_only_for_a_configured_fluentbit_input if {
	ls := "logging.netcracker.com/v1/loggingservices"
	every name, reads in {
		"fluentd-on": [ls],
		"fluentbit-on": [ls, "v1/nodes"],
		"fluentbit-off": [ls],
		"mixed": [ls],
		"no-collector": [ls],
	} {
		result_of(name).reads == reads
	}
}
