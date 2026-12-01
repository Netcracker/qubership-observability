# METADATA
# title: MON-020 Requested and materialized backend
# custom:
#   check: MON-020
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmsingles
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/prometheuses
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
package fleet.checks.mon_020

import data.fleet.lib.kubernetes as k8s
import data.fleet.lib.monitoring as mon
import rego.v1

pms := mon.platformmonitorings

vmagents := "operator.victoriametrics.com/v1beta1/vmagents"

vmsingles := "operator.victoriametrics.com/v1beta1/vmsingles"

prometheuses := "monitoring.coreos.com/v1/prometheuses"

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

result := {
	"status": "limitation",
	"value": "unknown",
	"reason": sprintf("%d PlatformMonitoring objects; MON-020 reports one installation", [count(k8s.items(pms))]),
} if {
	k8s.readable(pms)
	count(k8s.items(pms)) > 1
}

result := vm_result if mon.vm_requested(mon.the_installation)

result := prometheus_result if mon.prometheus_requested(mon.the_installation)

result := {
	"status": "problem",
	"value": "no backend requested",
	"reason": "PlatformMonitoring requests neither Prometheus nor the VictoriaMetrics operator",
	"evidence": [k8s.evidence(pms, mon.the_installation, "spec.prometheus.install, spec.victoriametrics.vmOperator", "not requested")],
} if {
	pm := mon.the_installation
	not mon.vm_requested(pm)
	not mon.prometheus_requested(pm)
}

# A CR of the backend kind in the PlatformMonitoring namespace, read completely.
materialized(resource) if count(k8s.items_in(resource, mon.namespace)) > 0

missing(resource) if {
	k8s.readable(resource)
	count(k8s.items_in(resource, mon.namespace)) == 0
}

vm_requested_fact := k8s.evidence(
	pms, mon.the_installation, "spec.victoriametrics.vmOperator.image",
	mon.the_installation.spec.victoriametrics.vmOperator.image,
)

# One fact per backend object: the object that exists, or a complete read that found none.
backend_facts(resource, _) := [k8s.evidence(resource, o, "", "exists") |
	some o in k8s.items_in(resource, mon.namespace)
] if materialized(resource)

backend_facts(resource, _) := [k8s.absent(resource, mon.namespace)] if missing(resource)

vm_evidence := array.concat(array.concat([vm_requested_fact], backend_facts(vmagents, "VMAgent")), backend_facts(vmsingles, "VMSingle"))

vm_result := {"status": "ok", "value": "VictoriaMetrics", "evidence": vm_evidence} if {
	materialized(vmagents)
	materialized(vmsingles)
}

vm_result := {"status": "problem", "value": "VMAgent missing", "evidence": array.concat([vm_requested_fact], backend_facts(vmagents, "VMAgent"))} if missing(vmagents)

vm_result := {"status": "problem", "value": "VMSingle missing", "evidence": vm_evidence} if {
	materialized(vmagents)
	missing(vmsingles)
}

vm_result := k8s.limitation_for(vmagents) if not k8s.readable(vmagents)

vm_result := k8s.limitation_for(vmsingles) if {
	k8s.readable(vmagents)
	not missing(vmagents)
	not k8s.readable(vmsingles)
}

prometheus_evidence := array.concat(
	[k8s.evidence(pms, mon.the_installation, "spec.prometheus.install", true)],
	backend_facts(prometheuses, "Prometheus"),
)

prometheus_result := {"status": "ok", "value": "Prometheus", "evidence": prometheus_evidence} if materialized(prometheuses)

prometheus_result := {"status": "problem", "value": "Prometheus missing", "evidence": prometheus_evidence} if missing(prometheuses)

prometheus_result := k8s.limitation_for(prometheuses) if not k8s.readable(prometheuses)
