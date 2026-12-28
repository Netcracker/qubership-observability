# METADATA
# description: |
#   Follow a ServiceMonitor through the selected scrape object to Services and ready endpoints.
package lib.monitor_chain

import data.lib.kubernetes as k8s
import data.lib.scrape
import data.lib.scrape_jobs as jobs
import data.lib.selectors
import rego.v1

servicemonitors := "monitoring.coreos.com/v1/servicemonitors"

services := "v1/services"

endpointslices := "discovery.k8s.io/v1/endpointslices"

vmservicescrapes := k8s.served_version(["operator.victoriametrics.com/v1beta1/vmservicescrapes"])

ok_value := "selected and structurally wired"

monitor_controller_refs(scrape_object) := {ref |
	some ref in object.get(scrape_object, ["metadata", "ownerReferences"], [])
	ref.controller == true
	ref.kind in {"PodMonitor", "ServiceMonitor"}
	startswith(ref.apiVersion, "monitoring.coreos.com/")
}

converted_from(scrape_object, monitor) if {
	scrape_object.metadata.namespace == monitor.metadata.namespace
	some ref in monitor_controller_refs(scrape_object)
	ref.kind == monitor.kind
	ref.name == monitor.metadata.name
	ref.uid == monitor.metadata.uid
}

conversion_owner_problem(scrape_object, monitor, source_resource, target_resource) := {
	"status": "problem",
	"value": "conversion owner mismatch",
	"reason": sprintf("the %s controller reference does not identify %s %s by name and UID", [
		scrape_object.kind, monitor.kind, monitor_id(monitor),
	]),
	"reads": [source_resource, target_resource, jobs.fact],
} if not converted_from(scrape_object, monitor)

service_entries_for(sm, selection) := [object.union(e, {"evidence": evidence}) |
	target := service_target(sm, selection)
	some e in monitor_entries(sm, target)
	identity := [k8s.evidence(servicemonitors, sm, "metadata.name", sm.metadata.name)]
	conversion := [k8s.evidence(vmservicescrapes, target.object, "metadata.name", target.object.metadata.name) |
		target.resource == vmservicescrapes
	]
	evidence := array.flatten([identity, conversion, selection.evidence, object.get(e, "evidence", [])])
]

service_target(sm, selection) := object.union(service_target_for(source.object), {
	"object": source.object,
	"resource": source.resource,
	"endpoints": scrape.endpoints(source.object, "endpoints"),
	"selection": selection,
}) if {
	source := target_source(sm)
}

target_source(sm) := {"object": converted, "resource": vmservicescrapes} if {
	converted := converted_scrapes[[sm.metadata.namespace, sm.metadata.name]]
} else := {"object": sm, "resource": servicemonitors}

converted_scrapes := {[cr.metadata.namespace, cr.metadata.name]: cr |
	some cr in k8s.items(vmservicescrapes)
}

# --- Which Services a monitor selects ------------------------------------------------

monitor_entries(sm, target) := [monitor_entry(sm, mismatch)] if {
	target.selection.state == "selected"
	target.resource == vmservicescrapes
	owner := conversion_owner_problem(target.object, sm, servicemonitors, vmservicescrapes)
	selected := selected_services(target)
	evidence := [k8s.evidence(services, svc, "metadata.name", svc.metadata.name) | some svc in selected]
	reason := sprintf("%s; %s", [owner.reason, selection_summary(target, selected)])
	mismatch := object.union(owner, {"reason": reason, "evidence": evidence})
} else := [monitor_entry(sm, k8s.limitation_for(services))] if {
	not k8s.readable(services)
} else := service_entries(sm, target, selected) if {
	selected := selected_services(target)
	count(selected) > 0
} else := [monitor_entry(sm, no_service_verdict(target))]

# The ownership verdict belongs to the monitor even when a denied list hides its Services.
selection_summary(target, selected) := sprintf("selector matches %s", [concat(", ", names)]) if {
	count(selected) > 0
	names := sort([monitor_id(svc) | some svc in selected])
} else := selection_gap(target)

selection_gap(target) := k8s.reason(services) if not k8s.readable(services)

else := "the monitor's selector is invalid" if not selectors.valid(target.selector)

else := "the monitor's namespaceSelector and selector match no Service"

monitor_entry(sm, verdict) := object.union(
	{"namespace": sm.metadata.namespace, "name": "", "monitor": monitor_id(sm)},
	verdict,
)

# A verdict that does not depend on one Service goes to every reported Service. Without one,
# each Service that exposes a port of the scrape object gets the verdict on its endpoints.
service_entries(sm, target, selected) := [entry(sm, target, svc, verdict) | some svc in reported] if {
	verdict := shared_verdict(target, selected)
	reported := reported_services(target, selected)
} else := [entry(sm, target, svc, endpoint_verdict(svc, ports)) |
	some svc in selected
	ports := matching_ports(target, svc)
	count(ports) > 0
]

# When target_verdict decides, leave out the selected Services without a matching port,
# unless no Service has one or an endpoint has no named port to match.
reported_services(target, selected) := matching if {
	target_verdict(target)
	not has_unnamed_port(target)
	matching := [svc | some svc in selected; count(matching_ports(target, svc)) > 0]
	count(matching) > 0
} else := selected

# The verdict on the generated jobs and the scrape object, before any Service is considered.
target_verdict(target) := {"status": "limitation", "value": "unknown", "reason": target.selection.reason} if {
	target.selection.state == "unknown"
} else := {
	"status": "problem", "value": "monitor unselected",
	"reason": target.selection.reason,
	"reads": [servicemonitors, services, jobs.fact],
} if {
	target.selection.state == "unselected"
} else := k8s.limitation_for(vmservicescrapes) if {
	not k8s.readable(vmservicescrapes)
} else := {
	"status": "limitation", "value": "unknown",
	"reason": sprintf("no VMServiceScrape %s", [monitor_id(target.object)]),
} if {
	target.resource != vmservicescrapes
} else := {
	"status": "problem", "value": "no scrape endpoints",
	"reason": sprintf("The %s has no scrape endpoints", [target.object.kind]),
	"reads": target_reads,
} if {
	count(target.endpoints) == 0
}

no_service_verdict(target) := v if {
	v := target_verdict(target)
} else := {"status": "limitation", "value": "unknown", "reason": selection_gap(target)} if {
	not selectors.valid(target.selector)
} else := {
	"status": "problem", "value": "no selected service",
	"reason": selection_gap(target),
	"reads": target_reads,
}

shared_verdict(target, selected) := v if {
	v := target_verdict(target)
} else := {"status": "limitation", "value": "unknown", "reason": "an endpoint has no named port"} if {
	has_unnamed_port(target)
} else := {
	"status": "problem", "value": "named port missing",
	"reason": sprintf("ports %v are not named ports of the Service", [missing]),
	"reads": target_reads,
} if {
	missing := named_ports(target) - {port | some svc in selected; some port in service_port_names(svc)}
	count(missing) > 0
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

# --- What each Service entry says ----------------------------------------------------

entry(sm, target, svc, verdict) := object.union(verdict, {
	"namespace": svc.metadata.namespace, "name": svc.metadata.name, "monitor": monitor_id(sm),
	"evidence": array.flatten([endpoint_ports, service_ports, object.get(verdict, "evidence", [])]),
}) if {
	endpoint_ports := [k8s.evidence(target.resource, target.object, sprintf("spec.endpoints[%d].port", [i]), k8s.field(ep, "port", "not set")) |
		some i, ep in object.get(target.object, ["spec", "endpoints"], [])
	]
	names := [port.name | some port in svc.spec.ports; port.name]
	service_ports := k8s.evidence(services, svc, "spec.ports[].name", names)
}

endpoint_verdict(svc, ports) := k8s.limitation_for(endpointslices) if {
	not k8s.readable(endpointslices)
} else := {
	"status": "problem", "value": "no ready endpoint",
	"reason": sprintf("no ready endpoint on ports %v", [not_ready]),
	"reads": endpoint_reads, "evidence": slice_evidence(svc),
} if {
	not_ready := ports - ready_ports(svc)
	count(not_ready) > 0
} else := {"status": "ok", "value": ok_value, "reads": endpoint_reads, "evidence": slice_evidence(svc)}

target_reads := [servicemonitors, services, jobs.fact, vmservicescrapes]

endpoint_reads := array.concat(target_reads, [endpointslices])

named_ports(target) := {ep.port | some ep in target.endpoints; ep.mode == "named"}

has_unnamed_port(target) if {
	some ep in target.endpoints
	ep.mode == "unnamed"
}

service_port_names(svc) := {p.name | some p in svc.spec.ports; p.name}

matching_ports(target, svc) := named_ports(target) & service_port_names(svc)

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
# The EndpointSlice API reference: a nil ready condition is to be read as true.
ready_ports(svc) := {p.name |
	some slice in slices_by_service[[svc.metadata.namespace, svc.metadata.name]]
	some e in k8s.field(slice, "endpoints", [])
	object.get(e, ["conditions", "ready"], null) != false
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

monitor_id(sm) := sprintf("%s/%s", [sm.metadata.namespace, sm.metadata.name])

# Check the expected Services directly. A monitor can select other Services, such as a
# Kafka bootstrap Service, which intentionally do not expose the metrics port.
required_service_wiring(sm, names, port) := "the ServiceMonitor selector is invalid" if {
	not selectors.valid(sm.spec.selector)
} else := sprintf("the ServiceMonitor has no endpoint for port %s", [port]) if {
	not port in {ep.port | some ep in scrape.endpoints(sm, "endpoints"); ep.mode == "named"}
} else := sprintf("the ServiceMonitor does not select expected Services %v", [sort(missing)]) if {
	missing := names - {svc.metadata.name | some svc in local_services(sm)}
	count(missing) > 0
} else := sprintf("expected Services %v do not expose port %s", [sort(missing), port]) if {
	missing := names - {svc.metadata.name | some svc in local_services(sm); port in service_port_names(svc)}
	count(missing) > 0
} else := ""

service_target_for(sm) := {
	"selector": object.get(sm, ["spec", "selector"], null),
	"namespaces": scrape.target_namespaces(sm),
}

# A ServiceMonitor without a chart-fixed port uses the ports declared by its endpoints.
resolved_service_wiring(sm, name) := "the ServiceMonitor selector is invalid" if {
	not selectors.valid(sm.spec.selector)
} else := sprintf("the ServiceMonitor does not select expected Service %s", [name]) if {
	count(expected_services(sm, name)) == 0
} else := "the ServiceMonitor has no endpoints" if {
	count(scrape.endpoints(sm, "endpoints")) == 0
} else := sprintf("endpoint indexes %v do not resolve to Service %s ports", [sort(missing), name]) if {
	svc := expected_services(sm, name)[0]
	missing := {i |
		some i, endpoint in sm.spec.endpoints
		not resolves_to_service_port(endpoint, svc)
	}
	count(missing) > 0
} else := ""

expected_services(sm, name) := [svc | some svc in local_services(sm); svc.metadata.name == name]

# The selected Services in the monitor's own namespace.
local_services(sm) := [svc |
	some svc in selected_services(service_target_for(sm))
	svc.metadata.namespace == sm.metadata.namespace
]

resolves_to_service_port(endpoint, svc) if {
	endpoint.port != ""
	endpoint.port in service_port_names(svc)
} else if {
	object.get(endpoint, "port", "") == ""
	target := endpoint.targetPort
	some port in svc.spec.ports
	target == object.get(port, "targetPort", port.port)
} else if {
	object.get(endpoint, "port", "") == ""
	object.get(endpoint, "targetPort", "") in {"", 0}
	count(object.get(svc.spec, "ports", [])) > 0
}
