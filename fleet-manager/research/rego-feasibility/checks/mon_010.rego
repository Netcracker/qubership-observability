# METADATA
# title: MON-010 Monitoring operator self-monitor
# custom:
#   check: MON-010
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: apps/v1/deployments
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/podmonitors
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
package fleet.checks.mon_010

import data.fleet.lib.kubernetes as k8s
import data.fleet.lib.monitoring as mon
import data.fleet.lib.scrape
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
} if {
	k8s.readable(pms)
	count(k8s.items(pms)) == 0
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

# The chart's install flag for the PodMonitor is a Helm value that leaves no trace
# in the cluster, so an absent PodMonitor is "missing", never "intentionally absent".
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

# The container port an endpoint scrapes, by the first of these that is set, as
# prometheus-operator's generatePodMonitorConfig (pkg/prometheus/promcfg.go) reads them:
# port (a name), portNumber, and the deprecated targetPort (a name or a number). An
# endpoint with none of them scrapes every container port and is left out.
endpoint_port(e) := e.port if {
	k8s.field(e, "port", "") != ""
} else := e.portNumber if {
	k8s.field(e, "portNumber", 0) != 0
} else := e.targetPort if {
	not k8s.field(e, "targetPort", 0) in {0, ""}
}

endpoint_ports(pm) := {p | some e in pm.spec.podMetricsEndpoints; p := endpoint_port(e)}

# Named ports match by name, numbers by containerPort.
container_ports(d) := {p.name | some c in d.spec.template.spec.containers; some p in c.ports; p.name} | {p.containerPort |
	some c in d.spec.template.spec.containers
	some p in c.ports
}

missing_ports(d, pm) := endpoint_ports(pm) - container_ports(d)
