# METADATA
# custom:
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: apps/v1/deployments
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/podmonitors
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
package checks.mon_010

import data.lib.kubernetes as k8s
import data.lib.monitoring as mon
import data.lib.scrape
import rego.v1

pms := mon.platformmonitorings

deployments := "apps/v1/deployments"

podmonitors := "monitoring.coreos.com/v1/podmonitors"

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(pms) if not k8s.readable(pms)

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no PlatformMonitoring object in the cluster",
	"reads": [pms],
} if {
	k8s.readable(pms)
	count(k8s.items(pms)) == 0
}

result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d PlatformMonitoring objects; MON-010 reports one installation", [count(k8s.items(pms))]),
} if {
	k8s.readable(pms)
	count(k8s.items(pms)) > 1
}

result := k8s.limitation_for(deployments) if {
	mon.the_installation
	not k8s.readable(deployments)
}

result := k8s.limitation_for(podmonitors) if {
	mon.the_installation
	k8s.readable(deployments)
	not k8s.readable(podmonitors)
}

result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("no monitoring operator Deployment in namespace %s", [mon.namespace]),
} if {
	k8s.readable(deployments)
	k8s.readable(podmonitors)
	count(operator_deployments) == 0
}

result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d monitoring operator Deployments in namespace %s", [count(operator_deployments), mon.namespace]),
} if {
	k8s.readable(podmonitors)
	count(operator_deployments) > 1
}

result := from_podmonitor(d) if {
	k8s.readable(podmonitors)
	count(operator_deployments) == 1
	some d in operator_deployments
}

# The operator's Deployment, found by the component label the chart sets; its name
# follows monitoringOperator.name and may differ between installations.
operator_deployments := [d |
	some d in k8s.items_in(deployments, mon.namespace)
	k8s.labels(d)["app.kubernetes.io/component"] == "qubership-monitoring-operator"
]

# The chart names the PodMonitor after the operator.
self_monitors(d) := [pm | some pm in k8s.items_in(podmonitors, mon.namespace); pm.metadata.name == d.metadata.name]

# The objects this check reads do not carry the Helm release's PodMonitor install flag.
from_podmonitor(d) := {
	"status": "problem",
	"value": "missing",
	"reason": sprintf("no PodMonitor %s in namespace %s", [d.metadata.name, mon.namespace]),
} if count(self_monitors(d)) == 0

from_podmonitor(d) := r if {
	some pm in self_monitors(d)
	r := judge(d, pm)
}

# The steps in order; the first that fails decides.
judge(d, pm) := {
	"status": "problem",
	"value": "selector mismatch",
	"reason": sprintf("spec.namespaceSelector does not select namespace %s", [mon.namespace]),
	"evidence": [k8s.evidence(podmonitors, pm, "spec.namespaceSelector", pm.spec.namespaceSelector)],
} if {
	not scrape.target_namespace(pm, d.metadata.namespace)
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": "the PodMonitor selector uses matchExpressions, which this rule does not evaluate",
	"evidence": [k8s.evidence(podmonitors, pm, "spec.selector", pm.spec.selector)],
} if {
	not k8s.match_labels_only(pm.spec.selector)
} else := {
	"status": "problem",
	"value": "selector mismatch",
	"reason": sprintf("spec.selector %v does not select the pod labels of Deployment %s", [pm.spec.selector, d.metadata.name]),
	"evidence": [k8s.evidence(podmonitors, pm, "spec.selector", pm.spec.selector)],
} if {
	not k8s.match_labels_selects(pm.spec.selector, d.spec.template.metadata.labels)
} else := {
	"status": "problem",
	"value": "selector mismatch",
	"reason": "The PodMonitor has no scrape endpoints",
	"evidence": [k8s.evidence(podmonitors, pm, "spec.podMetricsEndpoints", [])],
} if {
	count(scrape.endpoints(pm, "podMetricsEndpoints")) == 0
} else := {
	"status": "problem",
	"value": "selector mismatch",
	"reason": sprintf("endpoint ports %v are not container ports of Deployment %s", [missing_ports(d, pm), d.metadata.name]),
	"evidence": [k8s.evidence(podmonitors, pm, "spec.podMetricsEndpoints[].port, portNumber, targetPort", endpoint_ports(pm))],
} if {
	count(missing_ports(d, pm)) > 0
} else := {
	"status": "ok",
	"value": "present",
	"evidence": [
		k8s.evidence(podmonitors, pm, "spec.selector", pm.spec.selector),
		k8s.evidence(podmonitors, pm, "spec.podMetricsEndpoints[].port, portNumber, targetPort", endpoint_ports(pm)),
	],
}

endpoint_ports(pm) := {e.port | some e in scrape.endpoints(pm, "podMetricsEndpoints"); e.mode != "unnamed"}

# Named ports match by name, numbers by containerPort.
container_ports(d) := {p.name | some c in d.spec.template.spec.containers; some p in c.ports; p.name} | {p.containerPort |
	some c in d.spec.template.spec.containers
	some p in c.ports
}

missing_ports(d, pm) := endpoint_ports(pm) - container_ports(d)
