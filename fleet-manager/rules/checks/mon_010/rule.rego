# METADATA
# custom:
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: apps/v1/deployments
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#       projection:
#         fields:
#           - metadata.labels
#           - spec.selector
#           - spec.template.metadata.labels
#           - spec.template.spec.containers.name
#           - spec.template.spec.containers.image
#           - spec.template.spec.containers.ports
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

result := k8s.limitation_for(pms) if {
	not k8s.readable(pms)
} else := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no PlatformMonitoring object in the cluster",
	"reads": [pms],
} if {
	count(k8s.items(pms)) == 0
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d PlatformMonitoring objects; MON-010 reports one installation", [count(k8s.items(pms))]),
} if {
	count(k8s.items(pms)) > 1
} else := object.union(installation_verdict, {"evidence": evidence}) if {
	pm := mon.the_installation
	evidence := array.concat(
		[k8s.evidence(pms, pm, "metadata.name", pm.metadata.name)],
		array.concat(deployment_evidence, object.get(installation_verdict, "evidence", [])),
	)
}

installation_verdict := k8s.limitation_for(deployments) if {
	not k8s.readable(deployments)
} else := k8s.limitation_for(podmonitors) if {
	not k8s.readable(podmonitors)
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("no monitoring operator Deployment in namespace %s", [mon.namespace]),
} if {
	count(operator_deployments) == 0
} else := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d monitoring operator Deployments in namespace %s", [count(operator_deployments), mon.namespace]),
} if {
	count(operator_deployments) > 1
} else := podmonitor_verdict(operator_deployments[0])

deployment_evidence := [k8s.evidence(deployments, d, "metadata.name", d.metadata.name) |
	some d in operator_deployments
]

# The operator's Deployment, found by the component label the chart sets; its name
# follows monitoringOperator.name and may differ between installations.
operator_deployments := [d |
	some d in k8s.items_in(deployments, mon.namespace)
	k8s.labels(d)["app.kubernetes.io/component"] == "qubership-monitoring-operator"
]

# The chart names the PodMonitor after the operator. The objects this check reads do not
# carry the Helm release's PodMonitor install flag.
podmonitor_verdict(d) := judge(d, pm) if {
	some pm in k8s.items_in(podmonitors, mon.namespace)
	pm.metadata.name == d.metadata.name
} else := {
	"status": "problem",
	"value": "missing",
	"reason": sprintf("no PodMonitor %s in namespace %s", [d.metadata.name, mon.namespace]),
}

# The steps in order; the first that fails decides.
judge(d, pm) := {
	"status": "problem",
	"value": "selector mismatch",
	"reason": sprintf("spec.namespaceSelector does not select namespace %s", [mon.namespace]),
	"evidence": [k8s.evidence(podmonitors, pm, "spec.namespaceSelector", pm.spec.namespaceSelector)],
} if {
	not scrape.target_namespace(pm, mon.namespace)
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

# An endpoint that sets no port scrapes every port, so it adds none here.
endpoint_ports(pm) := {e.port | some e in scrape.endpoints(pm, "podMetricsEndpoints")}

# Named ports match by name, numbers by containerPort.
container_ports(d) := {p[key] |
	some c in d.spec.template.spec.containers
	some p in c.ports
	some key in ["name", "containerPort"]
}

missing_ports(d, pm) := endpoint_ports(pm) - container_ports(d)
