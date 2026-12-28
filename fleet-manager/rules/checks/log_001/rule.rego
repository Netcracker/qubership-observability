# METADATA
# custom:
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields:
#           - spec.fluentd.containerLogging
#           - spec.fluentbit.containerLogging
#           - spec.fluentbit.aggregator.install
package checks.log_001

import data.lib.kubernetes as k8s
import data.lib.logging
import rego.v1

ls := logging.loggingservices

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(ls) if {
	not k8s.readable(ls)
} else := {
	# No LoggingService anywhere: the Qubership logging operator manages no collector.
	"status": "problem",
	"value": "none",
	"reason": "no LoggingService object in the cluster",
} if {
	count(k8s.items(ls)) == 0
} else := {
	# Several LoggingService objects: the catalog defines no value per installation.
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d LoggingService objects; LOG-001 reports one installation", [count(k8s.items(ls))]),
} if {
	count(k8s.items(ls)) > 1
} else := {
	"status": "problem",
	"value": "none",
	"reason": "the LoggingService has neither a fluentd nor a fluentbit section",
	"evidence": [k8s.evidence(ls, logging.the_service, "spec.fluentd, spec.fluentbit", "absent")],
} if {
	count(collectors) == 0
} else := {
	"status": "ok",
	"value": concat("; ", collectors),
	"evidence": [k8s.evidence(ls, logging.the_service, field, observed) |
		some c in collectors
		[field, observed] := installed_by[c]
	],
}

collectors := logging.collectors(logging.the_service)

# The field that shows each collector is installed, with its value.
installed_by := {
	"FluentD": ["spec.fluentd", "present"],
	"FluentBit": ["spec.fluentbit", "present"],
	"FluentBit HA": ["spec.fluentbit.aggregator.install", true],
}
