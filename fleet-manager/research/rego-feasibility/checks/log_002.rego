# METADATA
# title: LOG-002 Standard container log input
# custom:
#   check: LOG-002
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#     - resource: v1/nodes
package fleet.checks.log_002

import data.fleet.lib.kubernetes as k8s
import data.fleet.lib.logging
import rego.v1

ls := logging.loggingservices

nodes := "v1/nodes"

# Fluent Bit includes its standard container input only for these runtimes.
fluentbit_runtimes := {"containerd", "cri-o", "docker"}

default result := {"status": "limitation", "value": "Unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(ls) if not k8s.readable(ls)

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no LoggingService object in the cluster",
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) == 0
}

result := {
	"status": "limitation",
	"value": "Unknown",
	"reason": sprintf("%d LoggingService objects; LOG-002 reports one installation", [count(k8s.items(ls))]),
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) > 1
}

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "the LoggingService installs no collector",
} if count(logging.collectors(logging.the_service)) == 0

result := combine(states) if {
	svc := logging.the_service
	count(logging.collectors(svc)) > 0
	states := {c: state(svc, c) | some c in logging.collectors(svc)}
}

# Per collector: "Configured", "Not configured", or "Unknown: <reason>".
state(svc, c) := "Not configured" if svc.spec[logging.section[c]].containerLogging == false

state(svc, c) := "Unknown: containerLogging is not set" if not has_flag(svc, c)

state(svc, "FluentD") := "Configured" if svc.spec.fluentd.containerLogging == true

state(svc, c) := fluentbit_state if {
	c != "FluentD"
	svc.spec.fluentbit.containerLogging == true
	fluentbit_state := runtime_state
}

has_flag(svc, c) if is_boolean(svc.spec[logging.section[c]].containerLogging)

runtime_state := "Unknown: node runtimes unreadable" if not k8s.readable(nodes)

runtime_state := "Configured" if {
	k8s.readable(nodes)
	count(unsupported_runtimes) == 0
}

runtime_state := sprintf("Unknown: unsupported container runtime %v", [unsupported_runtimes]) if {
	k8s.readable(nodes)
	count(unsupported_runtimes) > 0
}

unsupported_runtimes := {rt |
	some n in k8s.items(nodes)
	rt := split(n.status.nodeInfo.containerRuntimeVersion, ":")[0]
	not fluentbit_runtimes[rt]
}

evidence_for(svc, states) := [k8s.evidence(ls, svc, sprintf("spec.%s.containerLogging", [logging.section[c]]), s) |
	some c, s in states
]

all_are(states, v) if every _, s in states {
	s == v
}

any_unknown(states) if {
	some _, s in states
	startswith(s, "Unknown")
}

combine(states) := {"status": "ok", "value": "Configured", "evidence": evidence_for(logging.the_service, states)} if all_are(states, "Configured")

combine(states) := {"status": "disabled", "value": "Not configured", "evidence": evidence_for(logging.the_service, states)} if all_are(states, "Not configured")

combine(states) := {
	"status": "limitation",
	"value": "Unknown",
	"reason": concat("; ", [sprintf("%s: %s", [c, s]) | some c, s in states; startswith(s, "Unknown")]),
	"evidence": evidence_for(logging.the_service, states),
} if any_unknown(states)

# One collector configured and another not: the catalog's single enum has no value
# for this; report each collector, which the feasibility notes record as a gap.
combine(states) := {
	"status": "recorded",
	"value": concat("; ", [sprintf("%s: %s", [c, s]) | some c, s in states]),
	"evidence": evidence_for(logging.the_service, states),
} if {
	not any_unknown(states)
	not all_are(states, "Configured")
	not all_are(states, "Not configured")
}
