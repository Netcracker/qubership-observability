# METADATA
# description: |
#   For each selected monitor, check readiness on the named ports each selected Service
#   exposes. Report ports absent from every selected Service on each selected Service.
#   Report a monitor without any selected Service separately. The cluster result is the worst entry.
# custom:
#   scope: service
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/servicemonitors
#     - resource: v1/services
#     - resource: discovery.k8s.io/v1/endpointslices
#     - resource: v1/namespaces
#     - resource: apps/v1/deployments
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/prometheuses
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
package checks.mon_050

import data.lib.kubernetes as k8s
import data.lib.scrape
import data.lib.selectors
import rego.v1

servicemonitors := "monitoring.coreos.com/v1/servicemonitors"

services := "v1/services"

endpointslices := "discovery.k8s.io/v1/endpointslices"

ok_value := "selected and structurally wired"

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(servicemonitors) if not k8s.readable(servicemonitors)

result := k8s.limitation_for(services) if {
	k8s.readable(servicemonitors)
	not k8s.readable(services)
}

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no ServiceMonitor in the cluster",
	"reads": [servicemonitors, services],
} if {
	k8s.readable(servicemonitors)
	k8s.readable(services)
	count(k8s.items(servicemonitors)) == 0
}

result := {
	"status": worst.status,
	"value": worst.value,
	"services": entries,
	"reads": sort({resource | some e in entries; some resource in e.reads}),
} if {
	k8s.readable(services)
	count(entries) > 0
	worst := worst_entry(entries)
}

entries := [e |
	some sm in k8s.items(servicemonitors)
	some e in monitor_entries(sm, scrape.service_target(sm))
]

# --- Which Services a monitor selects ------------------------------------------------

monitor_entries(sm, target) := service_entries(sm, target, selected) if {
	selected := selected_services(target)
	count(selected) > 0
}

service_entries(sm, target, selected) := entries_for_ports(sm, target, selected, matches, ports) if {
	ports := {ep.port | some ep in target.endpoints; ep.mode == "named"}
	matches := [[svc, matching] |
		some svc in selected
		matching := ports & service_port_names(svc)
		count(matching) > 0
	]
}

entries_for_ports(sm, target, selected, matches, ports) := [entry(sm, target, svc, ports) | some svc in selected] if {
	has_unnamed_port(target)
} else := [entry(sm, target, svc, ports) | some svc in selected] if {
	count(matches) == 0
} else := [entry(sm, target, svc, missing) | some svc in selected] if {
	not backend_verdict(target)
	offered := {port | some match in matches; some port in match[1]}
	missing := ports - offered
	count(missing) > 0
} else := [entry(sm, target, svc, matching) | some [svc, matching] in matches]

# A monitor that selects no Service gets one entry with an empty name.
monitor_entries(sm, target) := [object.union(
	{"namespace": sm.metadata.namespace, "name": "", "monitor": monitor_id(sm)},
	monitor_only_verdict(target),
)] if {
	count(selected_services(target)) == 0
}

monitor_only_verdict(target) := v if {
	v := backend_verdict(target)
} else := no_endpoints(target) if {
	count(target.endpoints) == 0
} else := {"status": "limitation", "value": "unknown", "reason": "the monitor's selector is invalid"} if {
	not selectors.valid(target.selector)
} else := {
	"status": "problem", "value": "no selected service",
	"reason": "the monitor's namespaceSelector and selector match no Service",
	"reads": target_reads(target),
}

selected_services(target) := [svc |
	some svc in candidate_services(target.namespaces)
	selectors.matches(target.selector, k8s.labels(svc))
]

service_namespaces := {svc.metadata.namespace | some svc in k8s.items(services)}

# Keep the snapshot index so a monitor spanning namespaces reports Services in snapshot order.
# OPA indexes the inner comprehension on ns when it can bind ns by unification.
services_by_namespace := {ns: indexes |
	some ns in service_namespaces
	indexes := [i | some i, svc in k8s.items(services); svc.metadata.namespace = ns]
}

candidate_services(policy) := k8s.items(services) if policy.all

candidate_services(policy) := [k8s.items(services)[i] |
	some i in sort(indexes)
] if {
	not policy.all
	indexes := {i |
		some ns in policy.names
		some i in services_by_namespace[ns]
	}
}

entry(sm, target, svc, ports) := object.union(v, {
	"namespace": svc.metadata.namespace, "name": svc.metadata.name, "monitor": monitor_id(sm),
	"evidence": array.concat(port_evidence(target, svc), object.get(v, "evidence", [])),
}) if {
	v := verdict(target, svc, ports)
}

port_evidence(target, svc) := array.concat(monitor, [k8s.evidence(services, svc, "spec.ports[].name", names)]) if {
	eps := object.get(target.object, ["spec", "endpoints"], [])
	monitor := [k8s.evidence(target.resource, target.object, sprintf("spec.endpoints[%d].port", [i]), k8s.field(ep, "port", "not set")) |
		some i, ep in eps
	]
	names := [port.name | some port in svc.spec.ports; port.name]
}

no_endpoints(target) := {
	"status": "problem", "value": "no scrape endpoints",
	"reason": sprintf("The %s has no scrape endpoints", [target.object.kind]),
	"reads": target_reads(target),
}

verdict(target, svc, ports) := v if {
	v := backend_verdict(target)
} else := no_endpoints(target) if {
	count(target.endpoints) == 0
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint has no named port"} if {
	has_unnamed_port(target)
} else := {
	"status": "problem", "value": "named port missing",
	"reason": sprintf("ports %v are not named ports of the Service", [missing]),
	"reads": target_reads(target),
} if {
	missing := ports - service_port_names(svc)
	count(missing) > 0
} else := k8s.limitation_for(endpointslices) if {
	not k8s.readable(endpointslices)
} else := {
	"status": "problem", "value": "no ready endpoint",
	"reason": sprintf("no ready endpoint on ports %v", [not_ready]),
	"reads": endpoint_reads(target), "evidence": slice_evidence(svc),
} if {
	not_ready := ports - ready_ports(svc)
	count(not_ready) > 0
} else := {
	"status": "ok", "value": ok_value, "reads": endpoint_reads(target), "evidence": slice_evidence(svc),
}

backend_verdict(target) := {"status": "limitation", "value": "unknown", "reason": target.selection.reason} if {
	target.selection.state == "unknown"
} else := {
	"status": "problem", "value": "monitor unselected",
	"reason": target.selection.reason,
	"reads": target_reads(target),
} if {
	target.selection.state == "unselected"
}

target_reads(target) := array.concat([servicemonitors, services], target.selection.reads)

endpoint_reads(target) := array.concat(target_reads(target), [endpointslices])

service_port_names(svc) := {p.name | some p in svc.spec.ports; p.name}

has_unnamed_port(target) if {
	some ep in target.endpoints
	ep.mode == "unnamed"
}

slice_evidence(svc) := [fact |
	some slice in slices_by_service[[svc.metadata.namespace, svc.metadata.name]]
	ports := [p.name | some p in k8s.field(slice, "ports", []); p.name]
	readiness := [object.get(ep, ["conditions", "ready"], null) | some ep in k8s.field(slice, "endpoints", [])]
	some fact in [
		k8s.evidence(endpointslices, slice, "ports[].name", ports),
		k8s.evidence(endpointslices, slice, "endpoints[].conditions.ready", readiness),
	]
]

# A port is ready when an EndpointSlice of the Service lists it and has a ready endpoint.
ready_ports(svc) := {p.name |
	some slice in slices_by_service[[svc.metadata.namespace, svc.metadata.name]]
	some e in k8s.field(slice, "endpoints", [])
	ready(e)
	some p in k8s.field(slice, "ports", [])
}

slice_services := {key |
	some slice in k8s.items(endpointslices)
	key := slice_service(slice)
}

slices_by_service := {key: slices |
	some key in slice_services
	slices := [slice | some slice in k8s.items(endpointslices); key = slice_service(slice)]
}

slice_service(slice) := [slice.metadata.namespace, k8s.labels(slice)["kubernetes.io/service-name"]]

# The EndpointSlice API reference: a nil ready condition is to be read as true.
ready(e) if e.conditions.ready == true

ready(e) if not has_ready_condition(e)

has_ready_condition(e) if e.conditions.ready != null

monitor_id(sm) := sprintf("%s/%s", [sm.metadata.namespace, sm.metadata.name])

# --- The cluster result ------------------------------------------------------------

rank := {"problem": 3, "limitation": 2, "ok": 1}

worst_entry(es) := first if {
	top := max({rank[x.status] | some x in es})
	candidates := [e | some e in es; rank[e.status] == top]
	first := candidates[0]

	# A duplicate of the first top-ranked entry leaves worst_entry undefined.
	# MON-050 then returns the default limitation with value "unknown".
	count([e | some e in candidates; e == first]) == 1
}
