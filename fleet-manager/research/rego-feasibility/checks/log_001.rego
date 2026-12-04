# METADATA
# title: LOG-001 Installed collectors
# custom:
#   check: LOG-001
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
package fleet.checks.log_001

import data.fleet.lib.kubernetes as k8s
import data.fleet.lib.logging
import rego.v1

ls := "logging.netcracker.com/v1/loggingservices"

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(ls) if not k8s.readable(ls)

# No LoggingService anywhere: the Qubership logging operator manages no collector.
result := {
	"status": "problem",
	"value": "none",
	"reason": "no LoggingService object in the cluster",
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) == 0
}

# Several LoggingService objects: the catalog defines no value per installation.
result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d LoggingService objects; LOG-001 reports one installation", [count(k8s.items(ls))]),
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) > 1
}

result := r if {
	k8s.readable(ls)
	count(k8s.items(ls)) == 1
	some svc in k8s.items(ls)
	r := one(svc)
}

one(svc) := {
	"status": "problem",
	"value": "none",
	"reason": "the LoggingService has neither a fluentd nor a fluentbit section",
	"evidence": [k8s.evidence(ls, svc, "spec.fluentd, spec.fluentbit", "absent")],
} if count(logging.collectors(svc)) == 0

one(svc) := {
	"status": "ok",
	"value": concat("; ", cs),
	"evidence": [k8s.evidence(ls, svc, field_of[c], value_of[c]) | some c in cs],
} if {
	cs := logging.collectors(svc)
	count(cs) > 0
}

value_of := {"FluentD": "present", "FluentBit": "present", "FluentBit HA": true}

field_of := {
	"FluentD": "spec.fluentd",
	"FluentBit": "spec.fluentbit",
	"FluentBit HA": "spec.fluentbit.aggregator.install",
}
