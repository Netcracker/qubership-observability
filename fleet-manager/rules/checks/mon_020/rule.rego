# METADATA
# custom:
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmsingles
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/prometheuses
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
package checks.mon_020

import data.lib.kubernetes as k8s
import data.lib.monitoring as mon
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
	"reads": [pms],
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
	"reads": [pms],
	"evidence": [k8s.evidence(pms, mon.the_installation, "spec.prometheus.install, spec.victoriametrics.vmOperator", "not requested")],
} if {
	pm := mon.the_installation
	not mon.vm_requested(pm)
	not mon.prometheus_requested(pm)
}

# A CR of the backend kind that the operator created for the PlatformMonitoring, read
# completely. A CR of that kind owned by another object does not count.
materialized(resource) if count(mon.owned(resource)) > 0

missing(resource) if count(mon.owned(resource)) == 0

vm_requested_fact := k8s.evidence(
	pms, mon.the_installation, "spec.victoriametrics.vmOperator.image",
	mon.the_installation.spec.victoriametrics.vmOperator.image,
)

# One fact per backend object: the object the installation owns, the objects of that kind
# that another object owns, or a complete read that found none.
backend_facts(resource) := [k8s.evidence(resource, o, "", "exists") |
	some o in mon.owned(resource)
] if materialized(resource)

backend_facts(resource) := [k8s.evidence(resource, o, "metadata.ownerReferences", not_owned_value) |
	some o in k8s.items_in(resource, mon.namespace)
] if {
	missing(resource)
	count(k8s.items_in(resource, mon.namespace)) > 0
}

backend_facts(resource) := [k8s.absent(resource, mon.namespace)] if {
	missing(resource)
	count(k8s.items_in(resource, mon.namespace)) == 0
}

not_owned_value := sprintf("no controller reference to PlatformMonitoring %s", [mon.the_installation.metadata.name])

vm_evidence := array.concat(array.concat([vm_requested_fact], backend_facts(vmagents)), backend_facts(vmsingles))

vm_result := {"status": "ok", "value": "VictoriaMetrics", "evidence": vm_evidence, "reads": [pms, vmagents, vmsingles]} if {
	materialized(vmagents)
	materialized(vmsingles)
}

vm_result := {"status": "problem", "value": "VMAgent missing", "evidence": array.concat([vm_requested_fact], backend_facts(vmagents)), "reads": [pms, vmagents]} if missing(vmagents)

vm_result := {"status": "problem", "value": "VMSingle missing", "evidence": vm_evidence, "reads": [pms, vmagents, vmsingles]} if {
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
	backend_facts(prometheuses),
)

prometheus_result := {"status": "ok", "value": "Prometheus", "evidence": prometheus_evidence, "reads": [pms, prometheuses]} if materialized(prometheuses)

prometheus_result := {"status": "problem", "value": "Prometheus missing", "evidence": prometheus_evidence, "reads": [pms, prometheuses]} if missing(prometheuses)

prometheus_result := k8s.limitation_for(prometheuses) if not k8s.readable(prometheuses)
