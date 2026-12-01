# METADATA
# title: MON-050 ServiceMonitor wiring
# description: |
#   One entry per ServiceMonitor and scrape target Service, or per ServiceMonitor that
#   selects no Service. The chain: the active backend selects the monitor
#   (lib/scrape.rego); the monitor's namespaceSelector and selector select the
#   Service; every endpoint port names a Service port; an EndpointSlice of the Service
#   has a ready endpoint on that port. The cluster result is the worst entry.
# custom:
#   check: MON-050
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
package fleet.checks.mon_050

import data.fleet.lib.kubernetes as k8s
import data.fleet.lib.scrape
import data.fleet.lib.selectors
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

result := {"status": "not_applicable", "value": "not applicable", "reason": "no ServiceMonitor in the cluster"} if {
	k8s.readable(servicemonitors)
	k8s.readable(services)
	count(k8s.items(servicemonitors)) == 0
}

result := {"status": worst.status, "value": worst.value, "services": entries} if {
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
	selectors.valid(selector(sm))
	count(wired_services(sm)) > 0
}

monitor_entries(sm) := [entry(sm, svc) | some svc in selected_services(sm)] if {
	selectors.valid(selector(sm))
	count(selected_services(sm)) > 0
	count(wired_services(sm)) == 0
}

wired_services(sm) := [svc |
	some svc in selected_services(sm)
	count(missing_ports(sm, svc)) == 0
]

monitor_entries(sm) := [{
	"namespace": sm.metadata.namespace, "name": "", "monitor": monitor_id(sm),
	"status": "problem", "value": "no selected service",
	"reason": "the monitor's namespaceSelector and selector match no Service",
}] if {
	selectors.valid(selector(sm))
	count(selected_services(sm)) == 0
}

monitor_entries(sm) := [{
	"namespace": sm.metadata.namespace, "name": "", "monitor": monitor_id(sm),
	"status": "limitation", "value": "unknown", "reason": "the monitor's selector is invalid",
}] if not selectors.valid(selector(sm))

# The monitor's selector, null when the monitor has none, so that a monitor without one
# gets an entry with a limitation rather than no entry.
selector(sm) := k8s.field(sm.spec, "selector", null) if {
	is_object(sm.spec)
} else := null

selected_services(sm) := [svc |
	some svc in k8s.items(services)
	target_namespace(sm, svc.metadata.namespace)
	selectors.matches(selector(sm), k8s.labels(svc))
]

# namespaceSelector, as prometheus-operator's getNamespacesFromNamespaceSelector
# (pkg/prometheus/promcfg.go) reads it: any selects every namespace, matchNames lists
# them, and an absent, null, or empty matchNames means the monitor's own namespace.
target_namespace(sm, _) if sm.spec.namespaceSelector.any == true

target_namespace(sm, ns) if {
	not sm.spec.namespaceSelector.any == true
	ns in match_names(sm)
}

target_namespace(sm, ns) if {
	not sm.spec.namespaceSelector.any == true
	count(match_names(sm)) == 0
	ns == sm.metadata.namespace
}

match_names(sm) := k8s.field(sm.spec.namespaceSelector, "matchNames", []) if {
	is_object(sm.spec.namespaceSelector)
} else := []

# --- One monitor and one Service -------------------------------------------------------

entry(sm, svc) := object.union(
	{"namespace": svc.metadata.namespace, "name": svc.metadata.name, "monitor": monitor_id(sm)},
	verdict(sm, svc),
)

verdict(sm, svc) := {"status": "limitation", "value": "unknown", "reason": sel.reason} if {
	sel := scrape.selection(sm)
	sel.state == "unknown"
} else := {"status": "problem", "value": "monitor unselected", "reason": sel.reason} if {
	sel := scrape.selection(sm)
	sel.state == "unselected"
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint uses targetPort, which this rule does not evaluate"} if {
	some ep in sm.spec.endpoints
	not ep.port
} else := {"status": "problem", "value": "named port missing", "reason": sprintf("ports %v are not named ports of the Service", [missing_ports(sm, svc)])} if {
	count(missing_ports(sm, svc)) > 0
} else := k8s.limitation_for(endpointslices) if {
	not k8s.readable(endpointslices)
} else := {"status": "problem", "value": "no ready endpoint", "reason": sprintf("no ready endpoint on ports %v", [not_ready_ports(sm, svc)])} if {
	count(not_ready_ports(sm, svc)) > 0
} else := {"status": "ok", "value": ok_value}

endpoint_ports(sm) := {ep.port | some ep in sm.spec.endpoints; ep.port}

service_port_names(svc) := {p.name | some p in svc.spec.ports; p.name}

missing_ports(sm, svc) := endpoint_ports(sm) - service_port_names(svc)

# A port is ready when an EndpointSlice of the Service lists it and has a ready endpoint.
ready_ports(svc) := {p.name |
	some slice in k8s.items_in(endpointslices, svc.metadata.namespace)
	k8s.labels(slice)["kubernetes.io/service-name"] == svc.metadata.name
	some e in k8s.field(slice, "endpoints", [])
	ready(e)
	some p in k8s.field(slice, "ports", [])
}

# The EndpointSlice API reference: a nil ready condition is to be read as true.
ready(e) if e.conditions.ready == true

ready(e) if not has_ready_condition(e)

has_ready_condition(e) if e.conditions.ready != null

not_ready_ports(sm, svc) := endpoint_ports(sm) - ready_ports(svc)

monitor_id(sm) := sprintf("%s/%s", [sm.metadata.namespace, sm.metadata.name])

# --- The cluster result ------------------------------------------------------------

rank := {"problem": 3, "limitation": 2, "ok": 1}

worst_entry(es) := e if {
	top := max({rank[x.status] | some x in es})
	some e in es
	rank[e.status] == top
	not earlier_with_rank(es, e, top)
}

earlier_with_rank(es, e, top) if {
	some i, x in es
	some j, y in es
	y == e
	i < j
	rank[x.status] == top
}
