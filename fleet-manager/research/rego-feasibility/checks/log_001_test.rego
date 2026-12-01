package fleet.checks.log_001_test

import data.fleet.checks.log_001
import rego.v1

fixture(name) := data.testdata["log-001"][name].snapshot

value_of(name) := v if {
	v := log_001.result.value with input as fixture(name)
}

status_of(name) := s if {
	s := log_001.result.status with input as fixture(name)
}

test_fluentd if value_of("fluentd") == "FluentD"

test_fluentbit if value_of("fluentbit") == "FluentBit"

test_fluentbit_ha if value_of("fluentbit-ha") == "FluentBit HA"

test_fluentd_and_fluentbit if value_of("fluentd-and-fluentbit") == "FluentD; FluentBit"

# Not in the catalog's value list; see the feasibility notes.
test_fluentd_and_fluentbit_ha if value_of("fluentd-and-fluentbit-ha") == "FluentD; FluentBit HA"

test_no_collector_section if {
	value_of("no-collector-section") == "none"
	status_of("no-collector-section") == "problem"
}

test_no_loggingservice if value_of("no-loggingservice") == "none"

test_two_loggingservices_is_a_limitation if status_of("two-loggingservices") == "limitation"

test_denied if {
	status_of("denied") == "limitation"
	log_001.result.reason == "access denied (HTTP 403) when listing logging.netcracker.com/v1/loggingservices" with input as fixture("denied")
}

test_no_crd if status_of("no-crd") == "limitation"

test_evidence_names_the_field if {
	some e in log_001.result.evidence with input as fixture("fluentbit-ha")
	e.field == "spec.fluentbit.aggregator.install"
	e.name == "logging"
}

# The fluentbit-ha fixture with spec.fluentbit.aggregator.install set to a value.
with_aggregator_install(value) := json.patch(fixture("fluentbit-ha"), [{
	"op": "replace",
	"path": "/kubernetes/logging.netcracker.com~1v1~1loggingservices/items/0/spec/fluentbit/aggregator/install",
	"value": value,
}])

# The API server drops a null install, so null reads as unset: Fluent Bit without the aggregator.
test_aggregator_install_null_is_fluentbit if {
	log_001.result.value == "FluentBit" with input as with_aggregator_install(null)
}

test_aggregator_install_false_is_fluentbit if {
	log_001.result.value == "FluentBit" with input as with_aggregator_install(false)
}
