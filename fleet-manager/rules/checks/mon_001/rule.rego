# METADATA
# custom:
#   scope: cluster
#   needs:
#     - resource: apps/v1/deployments
#       projection:
#         fields: [spec.selector, spec.template.spec.containers.name]
#         env: [SKIP_METRICS_SERVICE]
#     - resource: monitoring.coreos.com/v1/podmonitors
#       projection:
#         fields:
#           - metadata.uid
#           - spec.selector
#           - spec.namespaceSelector
#           - spec.podMetricsEndpoints.port
#           - spec.podMetricsEndpoints.portNumber
#           - spec.podMetricsEndpoints.targetPort
#     - resource: operator.victoriametrics.com/v1beta1/vmpodscrapes
#       projection:
#         fields:
#           - metadata.ownerReferences
#           - spec.selector
#           - spec.namespaceSelector
#           - spec.podMetricsEndpoints.port
#           - spec.podMetricsEndpoints.portNumber
#           - spec.podMetricsEndpoints.targetPort
#     - resource: v1/pods
#       projection:
#         fields:
#           - metadata.labels
#           - spec.containers.ports.name
#           - spec.containers.ports.containerPort
#           - spec.initContainers.ports.name
#           - spec.initContainers.ports.containerPort
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.mon_001

import data.lib.effective_env as env
import data.lib.kubernetes as k8s
import data.lib.pod_monitor_chain as chain
import data.lib.scrape
import data.lib.scrape_jobs as jobs
import data.lib.stack_monitors as stack
import rego.v1

deployments := k8s.served_version(["apps/v1/deployments"])

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(deployments) if not k8s.readable(deployments)

else := stack.finding("not_applicable", "not applicable", "no logging-operator Deployment was observed", [deployments]) if {
	count(operators) == 0
} else := stack.summary(entries, deployments)

operators := [d | some d in k8s.items(deployments); d.metadata.name == "logging-operator"]

entries := [{"name": sprintf("%s/%s", [d.metadata.namespace, d.metadata.name]), "verdict": operator_verdict(d)} |
	some d in operators
]

operator_verdict(d) := stack.finding("disabled", "skipped", "SKIP_METRICS_SERVICE=true", [deployments]) if {
	skip_setting(d) == env.known("true")
} else := stack.finding("limitation", "unknown", "SKIP_METRICS_SERVICE uses an environment reference", [deployments]) if {
	skip_setting(d) == env.unknown
} else := k8s.limitation_for(chain.podmonitors) if {
	not k8s.readable(chain.podmonitors)
} else := stack.finding("problem", "monitor missing", "PodMonitor logging-operator-metrics is absent", [chain.podmonitors]) if {
	not self_monitor(d)
} else := object.union(verdict, {"value": value, "evidence": evidence}) if {
	pm := self_monitor(d)
	selection := jobs.selection_for_endpoints("podScrape", pm, scrape.endpoints(pm, "podMetricsEndpoints"))
	verdict := chain.pod_monitor_verdict_for(pm, selection, d)
	value := object.get(value_for, verdict.value, verdict.value)
	identity := k8s.evidence(chain.podmonitors, pm, "metadata.name", pm.metadata.name)
	evidence := array.concat([identity], array.concat(selection.evidence, object.get(verdict, "evidence", [])))
}

# The check does not read ConfigMaps, so a setting taken from one is unknown.
skip_setting(d) := env.value(c, d.metadata.namespace, "SKIP_METRICS_SERVICE") if {
	some c in d.spec.template.spec.containers
	c.name == "operator"
}

self_monitor(d) := pm if {
	some pm in k8s.items_in(chain.podmonitors, d.metadata.namespace)
	pm.metadata.name == "logging-operator-metrics"
}

# Values of the shared PodMonitor chain that this check names differently.
value_for := {
	"selected and structurally wired": "present",
	"monitor unselected": "job missing",
	"named port missing": "port mismatch",
	"numbered port missing": "port mismatch",
	"no selected pod": "no operator pod selected",
}
