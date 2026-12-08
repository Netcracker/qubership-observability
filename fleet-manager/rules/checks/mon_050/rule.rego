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
#     - resource: monitoring.coreos.com/v1/prometheuses
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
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
	some e in monitor_entries(sm)
]

# --- Which Services a monitor selects ------------------------------------------------

monitor_entries(sm) := service_entries(sm, selected) if {
	selected := selected_services(sm)
	count(selected) > 0
}

service_entries(sm, selected) := entries_for_ports(sm, selected, matches, ports) if {
	ports := endpoint_ports(sm)
	matches := [[svc, matching] |
		some svc in selected
		matching := ports & service_port_names(svc)
		count(matching) > 0
	]
}

entries_for_ports(sm, selected, matches, ports) := [entry(sm, svc, ports) | some svc in selected] if {
	count(matches) == 0
} else := [entry(sm, svc, missing) | some svc in selected] if {
	not backend_verdict(sm)
	not has_unnamed_port(sm)
	offered := {port | some match in matches; some port in match[1]}
	missing := ports - offered
	count(missing) > 0
} else := [entry(sm, svc, matching) | some [svc, matching] in matches]

# A monitor that selects no Service gets one entry with an empty name. An invalid
# selector selects no Service, because selectors.matches is undefined for it.
monitor_entries(sm) := [object.union(
	{"namespace": sm.metadata.namespace, "name": "", "monitor": monitor_id(sm)},
	monitor_only_verdict(sm),
)] if {
	count(selected_services(sm)) == 0
}

# The backend's verdict first, so that a monitor the backend does not select is reported
# as unselected whatever its own selectors match.
monitor_only_verdict(sm) := v if {
	v := backend_verdict(sm)
} else := {"status": "limitation", "value": "unknown", "reason": "the monitor's selector is invalid"} if {
	not selectors.valid(selector(sm))
} else := {
	"status": "problem", "value": "no selected service",
	"reason": "the monitor's namespaceSelector and selector match no Service",
	"reads": target_reads,
}

# The monitor's selector, null when the monitor has none, so that a monitor without one
# gets an entry with a limitation rather than no entry.
selector(sm) := k8s.field(sm.spec, "selector", null) if {
	is_object(sm.spec)
} else := null

selected_services(sm) := [svc |
	some svc in candidates
	selectors.matches(sel, k8s.labels(svc))
] if {
	sel := selector(sm)
	candidates := candidate_services(sm)
}

service_namespaces := {svc.metadata.namespace | some svc in k8s.items(services)}

# Keep the snapshot index so a monitor spanning namespaces reports Services in snapshot order.
# OPA indexes the inner comprehension on ns when it can bind ns by unification.
services_by_namespace := {ns: indexes |
	some ns in service_namespaces
	indexes := [i | some i, svc in k8s.items(services); svc.metadata.namespace = ns]
}

candidate_services(sm) := [svc |
	some svc in k8s.items(services)
	_ := svc.metadata.namespace
] if scrape.all_target_namespaces(sm)

candidate_services(sm) := [k8s.items(services)[i] |
	some i in sort(indexes)
] if {
	namespaces := scrape.named_target_namespaces(sm)
	indexes := {i |
		some ns in namespaces
		some i in services_by_namespace[ns]
	}
}

# --- One monitor and one Service -------------------------------------------------------

entry(sm, svc, ports) := object.union(
	{"namespace": svc.metadata.namespace, "name": svc.metadata.name, "monitor": monitor_id(sm)},
	verdict(sm, svc, ports),
)

verdict(sm, svc, ports) := v if {
	v := backend_verdict(sm)
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint uses targetPort, which this rule does not evaluate"} if {
	has_unnamed_port(sm)
} else := {
	"status": "problem", "value": "named port missing",
	"reason": sprintf("ports %v are not named ports of the Service", [missing]),
	"reads": target_reads,
} if {
	missing := ports - service_port_names(svc)
	count(missing) > 0
} else := k8s.limitation_for(endpointslices) if {
	not k8s.readable(endpointslices)
} else := {
	"status": "problem", "value": "no ready endpoint",
	"reason": sprintf("no ready endpoint on ports %v", [not_ready]),
	"reads": endpoint_reads,
} if {
	not_ready := ports - ready_ports(svc)
	count(not_ready) > 0
} else := {"status": "ok", "value": ok_value, "reads": endpoint_reads}

# The backend's verdict on the monitor; undefined when the backend selects it.
backend_verdict(sm) := {"status": "limitation", "value": "unknown", "reason": sel.reason} if {
	sel := scrape.selection(sm)
	sel.state == "unknown"
} else := {
	"status": "problem", "value": "monitor unselected",
	"reason": sel.reason,
	"reads": target_reads,
} if {
	sel := scrape.selection(sm)
	sel.state == "unselected"
}

# Even an unselected monitor uses the Service list to decide which entries to report.
target_reads := array.concat([servicemonitors, services], scrape.selection_reads)

endpoint_reads := array.concat(target_reads, [endpointslices])

endpoint_ports(sm) := {ep.port | some ep in sm.spec.endpoints; ep.port}

service_port_names(svc) := {p.name | some p in svc.spec.ports; p.name}

has_unnamed_port(sm) if {
	some ep in sm.spec.endpoints
	not ep.port
}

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
