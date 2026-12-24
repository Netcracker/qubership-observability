# METADATA
# custom:
#   scope: cluster
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/podmonitors
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/servicemonitors
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmpodscrapes
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: v1/pods
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#       projection:
#         fields: [metadata.labels, spec.containers.name, spec.containers.image, spec.containers.ports]
#     - resource: v1/services
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.mon_011

import data.lib.kubernetes as k8s
import data.lib.monitoring as monitoring
import data.lib.stack_monitors as stack
import rego.v1

pms := k8s.served_version([monitoring.platformmonitorings])

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(pms) if {
	not k8s.readable(pms)
} else := stack.finding("not_applicable", "not applicable", "no PlatformMonitoring installation was observed", [pms]) if {
	count(k8s.items(pms)) == 0
} else := stack.summary(entries, pms)

entries := [{"name": sprintf("%s/%s", [pm.metadata.namespace, pm.metadata.name]), "verdict": operator_verdict(pm)} |
	some pm in k8s.items(pms)
]

operator_verdict(pm) := stack.finding("not_applicable", "not applicable", "VictoriaMetrics operator is not installed", [pms]) if {
	object.get(pm, ["spec", "victoriametrics", "vmOperator", "image"], "") == ""
} else := stack.finding("not_applicable", "not applicable", "VictoriaMetrics operator installation is disabled", [pms]) if {
	pm.spec.victoriametrics.vmOperator.install == false
} else := stack.finding("disabled", "paused", "VictoriaMetrics operator reconciliation is paused", [pms]) if {
	pm.spec.victoriametrics.vmOperator.paused == true
} else := stack.finding("disabled", "paused", "VictoriaMetrics operator ServiceMonitor installation is disabled", [pms]) if {
	pm.spec.victoriametrics.vmOperator.serviceMonitor.install == false
} else := object.union(verdict, {"value": values[verdict.value]}) if {
	ns := pm.metadata.namespace
	ref := {
		"namespace": ns,
		"names": [sprintf("%s-victoriametrics-operator", [ns]), "victoriametrics-operator"],
		"resources": [stack.service_monitors, stack.pod_monitors, stack.service_scrapes, stack.pod_scrapes],
	}
	verdict := stack.check(ref, {
		"namespace": ns, "pod_names": {"victoriametrics-operator"}, "ready": false, "required_paths": set(),
	})
}

values := {"wired": "present", "missing": "missing", "unwired": "missing", "unknown": "unknown"}
