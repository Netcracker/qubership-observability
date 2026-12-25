package lib.logging_test

import data.lib.logging
import rego.v1

test_duplicate_collector_declarations_are_ambiguous[collector] if {
	some collector in ["fluentd", "fluentbit"]
	items := [{"metadata": {"namespace": ns, "name": name}, "spec": {collector: {}}} |
		some [ns, name] in [["logs", "first"], ["logs", "second"], ["other", "first"]]
	]
	read := {"outcome": "ok", "items": items}
	got := logging.config_instances(true) with input.kubernetes as {logging.loggingservices: read}
	count(got) == 2
	some instance in got
	instance.namespace == "logs"
	contains(logging.config_unknown(instance).reason, "Multiple LoggingServices")
}

test_mounted_fact_identifies_the_owner_among_duplicate_declarations if {
	items := [{"metadata": {"namespace": "logs", "name": name}, "spec": {"fluentd": {}}} |
		some name in ["first", "second"]
	]
	fact := {"namespace": "logs", "installation": "second", "workload": "logging-fluentd", "outcome": "ok"}
	reads := {
		logging.loggingservices: {"outcome": "ok", "items": items},
		"loggingConfig": {"outcome": "ok", "items": [fact]},
	}
	got := logging.config_instances(true) with input.kubernetes as reads
	{instance.installation | some instance in got} == {"second"}
}
