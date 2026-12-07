# METADATA
# description: |
#   The chain: the active backend selects the monitor (lib/scrape.rego); the monitor's
#   namespaceSelector and selector select the Service; every endpoint port names a
#   Service port; an EndpointSlice of the Service has a ready endpoint on that port. The
#   cluster result is the worst entry.
#
#   A monitor gets one of two kinds of entries:
#
#   - One entry per selected Service that has every endpoint port, with that Service's
#     name. When no selected Service has the ports, every selected Service gets an entry
#     instead, so that the result can report "named port missing" for each.
#   - One entry with an empty name when the monitor selects no Service, an invalid or
#     absent selector included. It carries the backend's verdict when the backend does
#     not select the monitor or cannot be evaluated; otherwise "the monitor's selector
#     is invalid" (a limitation) or "no selected service" (a problem).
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

# A Service without the endpoint ports is not a scrape target: the backend builds
# targets only from selected Services that have the named port. Such a Service is left
# out, and "named port missing" is reported only when no selected Service has the ports.
monitor_entries(sm) := [entry(sm, svc) | some svc in wired_services(sm)] if {
	count(wired_services(sm)) > 0
}

monitor_entries(sm) := [entry(sm, svc) | some svc in selected_services(sm)] if {
	count(selected_services(sm)) > 0
	count(wired_services(sm)) == 0
}

wired_services(sm) := [svc |
	some svc in selected_services(sm)
	count(missing_ports(sm, svc)) == 0
]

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

entry(sm, svc) := object.union(
	{"namespace": svc.metadata.namespace, "name": svc.metadata.name, "monitor": monitor_id(sm)},
	verdict(sm, svc),
)

verdict(sm, svc) := v if {
	v := backend_verdict(sm)
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint uses targetPort, which this rule does not evaluate"} if {
	some ep in sm.spec.endpoints
	not ep.port
} else := {
	"status": "problem", "value": "named port missing",
	"reason": sprintf("ports %v are not named ports of the Service", [missing_ports(sm, svc)]),
	"reads": target_reads,
} if {
	count(missing_ports(sm, svc)) > 0
} else := k8s.limitation_for(endpointslices) if {
	not k8s.readable(endpointslices)
} else := {
	"status": "problem", "value": "no ready endpoint",
	"reason": sprintf("no ready endpoint on ports %v", [not_ready_ports(sm, svc)]),
	"reads": endpoint_reads,
} if {
	count(not_ready_ports(sm, svc)) > 0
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

missing_ports(sm, svc) := endpoint_ports(sm) - service_port_names(svc)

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

not_ready_ports(sm, svc) := endpoint_ports(sm) - ready_ports(svc)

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
