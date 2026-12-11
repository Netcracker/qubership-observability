# METADATA
# custom:
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#     - resource: v1/nodes
package checks.log_002

import data.lib.kubernetes as k8s
import data.lib.logging
import rego.v1

ls := logging.loggingservices

nodes := "v1/nodes"

# Fluent Bit includes its standard container input only for these runtimes.
fluentbit_runtimes := {"containerd", "cri-o", "docker"}

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(ls) if not k8s.readable(ls)

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no LoggingService object in the cluster",
	"reads": [ls],
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) == 0
}

result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d LoggingService objects; LOG-002 reports one installation", [count(k8s.items(ls))]),
} if {
	k8s.readable(ls)
	count(k8s.items(ls)) > 1
}

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "the LoggingService installs no collector",
	"reads": [ls],
} if count(logging.collectors(logging.the_service)) == 0

result := combine(states) if {
	svc := logging.the_service
	count(logging.collectors(svc)) > 0
	states := {c: state(svc, c) | some c in logging.collectors(svc)}
}

# Per collector: "Configured", "Not configured", or "Unknown: <reason>".
state(svc, c) := "Not configured" if {
	flag(svc, c) == false
} else := "Configured" if {
	c == "FluentD"
} else := "Configured" if {
	fluentbit_runtimes[runtime_override(svc)]
} else := "Not configured" if {
	runtime_override(svc) != ""
} else := runtime_state

runtime_override(svc) := k8s.field(svc.spec, "containerRuntimeType", "")

# An omitted flag leaves the collector input disabled.
flag(svc, c) := k8s.field(svc.spec[logging.section[c]], "containerLogging", false)

# Every node must report a runtime in fluentbit_runtimes; a node that reports none
# leaves the answer open.
runtime_state := sprintf("Unknown: %s", [k8s.reason(nodes)]) if {
	not k8s.readable(nodes)
} else := "Unknown: no Node object in the cluster" if {
	count(k8s.items(nodes)) == 0
} else := sprintf("Unknown: no container runtime reported by nodes %v", [nodes_without_runtime]) if {
	count(nodes_without_runtime) > 0
} else := sprintf("Unknown: unsupported container runtime %v", [unsupported_runtimes]) if {
	count(unsupported_runtimes) > 0
} else := "Configured"

# The runtime is the part of status.nodeInfo.containerRuntimeVersion before "://".
runtime(n) := split(n.status.nodeInfo.containerRuntimeVersion, "://")[0] if {
	is_string(n.status.nodeInfo.containerRuntimeVersion)
	n.status.nodeInfo.containerRuntimeVersion != ""
}

nodes_without_runtime := {n.metadata.name |
	some n in k8s.items(nodes)
	not runtime(n)
}

unsupported_runtimes := {rt |
	some n in k8s.items(nodes)
	rt := runtime(n)
	not fluentbit_runtimes[rt]
}

evidence_for(svc, states) := array.concat(flags, overrides) if {
	flags := [k8s.evidence(ls, svc, sprintf("spec.%s.containerLogging", [logging.section[c]]), observed) |
		some c, _ in states
		observed := k8s.field(svc.spec[logging.section[c]], "containerLogging", "not set")
	]
	overrides := [k8s.evidence(ls, svc, "spec.containerRuntimeType", rt) |
		some c in ["FluentBit", "FluentBit HA"]
		states[c]
		flag(svc, c) == true
		rt := runtime_override(svc)
		rt != ""
	]
}

all_are(states, v) if every _, s in states {
	s == v
}

any_unknown(states) if {
	some _, s in states
	startswith(s, "Unknown")
}

# Only a configured Fluent Bit or Fluent Bit HA input depends on Node runtimes.
configured_reads(states) := [ls, nodes] if {
	runtime_override(logging.the_service) == ""
	some collector, state_value in states
	collector != "FluentD"
	state_value == "Configured"
} else := [ls]

combine(states) := {
	"status": "ok", "value": "Configured",
	"evidence": evidence_for(logging.the_service, states),
	"reads": configured_reads(states),
} if all_are(states, "Configured")

combine(states) := {
	"status": "disabled", "value": "Not configured",
	"evidence": evidence_for(logging.the_service, states),
	"reads": [ls],
} if all_are(states, "Not configured")

combine(states) := {
	"status": "limitation",
	"value": "unknown",
	"reason": concat("; ", [sprintf("%s: %s", [c, s]) | some c, s in states; startswith(s, "Unknown")]),
	"evidence": evidence_for(logging.the_service, states),
} if any_unknown(states)

# One collector configured and another not: the value says so, and the reason names
# each collector's state.
combine(states) := {
	"status": "recorded",
	"value": "Partly configured",
	"reads": configured_reads(states),
	"reason": concat("; ", [sprintf("%s: %s", [c, s]) | some c, s in states]),
	"evidence": evidence_for(logging.the_service, states),
} if {
	not any_unknown(states)
	not all_are(states, "Configured")
	not all_are(states, "Not configured")
}
