# METADATA
# custom:
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields:
#           - spec.containerRuntimeType
#           - spec.fluentd.containerLogging
#           - spec.fluentbit.containerLogging
#           - spec.fluentbit.aggregator.install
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

result := k8s.limitation_for(ls) if {
	not k8s.readable(ls)
} else := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no LoggingService object in the cluster",
	"reads": [ls],
} if {
	count(k8s.items(ls)) == 0
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d LoggingService objects; LOG-002 reports one installation", [count(k8s.items(ls))]),
} if {
	count(k8s.items(ls)) > 1
} else := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "the LoggingService installs no collector",
	"reads": [ls],
} if {
	count(states) == 0
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": concat("; ", unknown_states),
	"evidence": evidence,
} if {
	count(unknown_states) > 0
} else := {"status": "ok", "value": "Configured", "evidence": evidence, "reads": reads} if {
	every s in states { s == "Configured" }
} else := {"status": "disabled", "value": "Not configured", "evidence": evidence, "reads": [ls]} if {
	every s in states { s == "Not configured" }
} else := {
	# One collector configured and another not: the reason names each collector's state.
	"status": "recorded",
	"value": "Partly configured",
	"reason": concat("; ", [sprintf("%s: %s", [c, s]) | some c, s in states]),
	"evidence": evidence,
	"reads": reads,
}

svc := logging.the_service

# Per installed collector: "Configured", "Not configured", or "Unknown: <reason>".
states := {c: state(c) | some c in logging.collectors(svc)}

unknown_states := [sprintf("%s: %s", [c, s]) | some c, s in states; startswith(s, "Unknown")]

# An omitted flag leaves the collector input disabled.
state(c) := "Not configured" if {
	flag(c) != true
} else := "Configured" if {
	c == "FluentD"
} else := "Configured" if {
	runtime_override in fluentbit_runtimes
} else := "Not configured" if {
	runtime_override != ""
} else := node_runtime_state

flag(c) := k8s.field(svc.spec[logging.section[c]], "containerLogging", "not set")

runtime_override := k8s.field(svc.spec, "containerRuntimeType", "")

# Every node must report a runtime in fluentbit_runtimes; a node that reports none
# leaves the answer open.
node_runtime_state := sprintf("Unknown: %s", [k8s.reason(nodes)]) if {
	not k8s.readable(nodes)
} else := "Unknown: no Node object in the cluster" if {
	count(k8s.items(nodes)) == 0
} else := sprintf("Unknown: no container runtime reported by nodes %v", [nodes_without_runtime]) if {
	count(nodes_without_runtime) > 0
} else := sprintf("Unknown: unsupported container runtime %v", [unsupported_runtimes]) if {
	count(unsupported_runtimes) > 0
} else := "Configured"

# The runtime is the part of status.nodeInfo.containerRuntimeVersion before "://",
# empty when the node reports none.
runtime(n) := split(object.get(n, ["status", "nodeInfo", "containerRuntimeVersion"], ""), "://")[0]

nodes_without_runtime := {n.metadata.name | some n in k8s.items(nodes); runtime(n) == ""}

unsupported_runtimes := {runtime(n) | some n in k8s.items(nodes)} - fluentbit_runtimes

evidence := array.concat(
	[k8s.evidence(ls, svc, sprintf("spec.%s.containerLogging", [logging.section[c]]), flag(c)) | some c, _ in states],
	[k8s.evidence(ls, svc, "spec.containerRuntimeType", runtime_override) |
		some c, _ in states
		c != "FluentD"
		flag(c) == true
		runtime_override != ""
	],
)

# Only a configured Fluent Bit or Fluent Bit HA input depends on Node runtimes.
reads := [ls, nodes] if {
	runtime_override == ""
	some c, s in states
	c != "FluentD"
	s == "Configured"
} else := [ls]
