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

vmagents := mon.vmagents

vmsingles := mon.vmsingles

prometheuses := mon.prometheuses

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

result := requested_result(mon.the_installation)

requested_result(pm) := {
	"status": "recorded",
	"value": "both backends requested",
	"reason": "PlatformMonitoring explicitly requests Prometheus and VictoriaMetrics",
	"evidence": array.concat(vm_requested_facts, [prometheus_requested_fact]),
	"reads": [pms],
} if {
	count(vm_requested_fields) > 0
	mon.prometheus_requested(pm)
} else := vm_result(pm) if {
	count(vm_requested_fields) > 0
} else := prometheus_result if {
	mon.prometheus_requested(pm)
} else := observed_result

backend_resources := [vmagents, vmsingles, prometheuses]

observed_result := k8s.limitation_for(unavailable[0]) if {
	unavailable := [resource | some resource in backend_resources; not mon.observable(resource)]
	count(unavailable) > 0
} else := {
	"status": "recorded",
	"value": observed_backend,
	"reason": "PlatformMonitoring explicitly requests neither backend",
	"evidence": [fact | some resource in mon.observed_reads(backend_resources); some fact in backend_facts(resource)],
	"reads": array.concat([pms], mon.observed_reads(backend_resources)),
}

observed_backend := "both backends observed" if {
	vm_observed
	mon.materialized(prometheuses)
} else := "VictoriaMetrics observed" if {
	vm_observed
} else := "Prometheus observed" if {
	mon.materialized(prometheuses)
} else := "no backend observed"

vm_observed if mon.materialized(vmagents)

vm_observed if mon.materialized(vmsingles)

missing(resource) if count(mon.owned(resource)) == 0

vm_requested_fields contains "spec.victoriametrics.vmAgent.install" if mon.vm_agent_requested(mon.the_installation)

vm_requested_fields contains "spec.victoriametrics.vmSingle.install" if mon.vm_single_requested(mon.the_installation)

vm_requested_facts := [k8s.evidence(pms, mon.the_installation, field, true) |
	some field in sort(vm_requested_fields)
]

prometheus_requested_fact := k8s.evidence(pms, mon.the_installation, "spec.prometheus.install", true)

# One fact per backend object: the object the installation owns, the objects of that kind
# that another object owns, or a complete read that found none.
backend_facts(resource) := [k8s.evidence(resource, o, "", "exists") |
	some o in mon.owned(resource)
] if mon.materialized(resource)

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

vm_evidence := array.concat(array.concat(vm_requested_facts, backend_facts(vmagents)), backend_facts(vmsingles))

vm_result(pm) := vm_pair_result if {
	mon.vm_agent_requested(pm)
	mon.vm_single_requested(pm)
} else := vm_agent_only if {
	mon.vm_agent_requested(pm)
} else := vm_storage_only if {
	mon.vm_single_requested(pm)
}

vmagent_missing := {"status": "problem", "value": "VMAgent missing", "evidence": array.concat(vm_requested_facts, backend_facts(vmagents)), "reads": [pms, vmagents]}

vm_agent_only := k8s.limitation_for(vmagents) if {
	not k8s.readable(vmagents)
} else := vmagent_missing if {
	missing(vmagents)
} else := {
	"status": "recorded", "value": "VictoriaMetrics observed",
	"reason": vm_agent_only_reason,
	"evidence": array.concat(vm_requested_facts, backend_facts(vmagents)),
	"reads": [pms, vmagents],
}

vm_agent_only_reason := "VMAgent has a remote-write destination configured. Local VMSingle was not requested." if {
	some agent in mon.owned(vmagents)
	some destination in agent.spec.remoteWrite
	destination.url != ""
} else := "VMAgent exists. Local VMSingle was not requested."

vm_storage_only := k8s.limitation_for(vmsingles) if {
	not k8s.readable(vmsingles)
} else := {
	"status": "problem", "value": "VMSingle missing",
	"evidence": array.concat(vm_requested_facts, backend_facts(vmsingles)),
	"reads": [pms, vmsingles],
} if {
	missing(vmsingles)
} else := {
	"status": "recorded", "value": "VictoriaMetrics observed",
	"reason": "VMSingle exists. VMAgent was not requested.",
	"evidence": array.concat(vm_requested_facts, backend_facts(vmsingles)),
	"reads": [pms, vmsingles],
}

vm_pair_result := {"status": "ok", "value": "VictoriaMetrics", "evidence": vm_evidence, "reads": [pms, vmagents, vmsingles]} if {
	mon.materialized(vmagents)
	mon.materialized(vmsingles)
}

vm_pair_result := vmagent_missing if missing(vmagents)

vm_pair_result := {"status": "problem", "value": "VMSingle missing", "evidence": vm_evidence, "reads": [pms, vmagents, vmsingles]} if {
	mon.materialized(vmagents)
	missing(vmsingles)
}

vm_pair_result := k8s.limitation_for(vmagents) if not k8s.readable(vmagents)

vm_pair_result := k8s.limitation_for(vmsingles) if {
	k8s.readable(vmagents)
	not missing(vmagents)
	not k8s.readable(vmsingles)
}

prometheus_evidence := array.concat(
	[prometheus_requested_fact],
	backend_facts(prometheuses),
)

prometheus_result := {"status": "ok", "value": "Prometheus", "evidence": prometheus_evidence, "reads": [pms, prometheuses]} if mon.materialized(prometheuses)

prometheus_result := {"status": "problem", "value": "Prometheus missing", "evidence": prometheus_evidence, "reads": [pms, prometheuses]} if missing(prometheuses)

prometheus_result := k8s.limitation_for(prometheuses) if not k8s.readable(prometheuses)
