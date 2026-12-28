# METADATA
# custom:
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: networking.k8s.io/v1/ingresses
#       projection:
#         fields: [metadata.labels, metadata.ownerReferences, spec.ingressClassName, spec.rules.host, spec.rules.http.paths.path, spec.rules.http.paths.pathType, spec.rules.http.paths.backend, spec.defaultBackend]
#     - resource: gateway.networking.k8s.io/v1/httproutes
#       projection:
#         fields: [metadata.labels, metadata.ownerReferences, spec.hostnames, spec.parentRefs, spec.rules.matches.path, spec.rules.backendRefs]
#     - resource: route.openshift.io/v1/routes
#       projection:
#         fields: [metadata.labels, spec.host, spec.path, spec.to, spec.alternateBackends, spec.port.targetPort]
#     - resource: v1/services
#       projection:
#         fields: [metadata.labels, spec.type, spec.externalName, spec.clusterIP, spec.clusterIPs, spec.ipFamilies, spec.ipFamilyPolicy, spec.selector, spec.ports]
#     - resource: discovery.k8s.io/v1/endpointslices
#       projection:
#         fields: [metadata.labels, addressType, endpoints.addresses, endpoints.conditions.ready, ports]
package checks.hlt_005

import data.lib.kubernetes as k8s
import data.lib.service_endpoints as endpoints
import data.lib.workload_ownership as ownership
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

platform := k8s.served_version(["monitoring.netcracker.com/v1/platformmonitorings"])
ingress := k8s.served_version(["networking.k8s.io/v1/ingresses"])
http_route := k8s.served_version(["gateway.networking.k8s.io/v1/httproutes"])
openshift := k8s.served_version(["route.openshift.io/v1/routes"])
route_keys := [ingress, http_route, openshift]

uis := {
	"Grafana": [["grafana"], "grafana"],
	"VMAuth": [["victoriametrics", "vmAuth"], "vmauth-k8s"],
	"VMSingle": [["victoriametrics", "vmSingle"], "vmsingle-k8s"],
	"VMAlert": [["victoriametrics", "vmAlert"], "vmalert-k8s"],
	"VMAlertmanager": [["victoriametrics", "vmAlertManager"], "vmalertmanager-k8s"],
}

route_settings := {
	"ingress": [ingress, ""],
	"httpRoute": [http_route, "-http-route"],
}

rows contains labelled(label, combined("; ", statuses)) if {
	some pm in ownership.typed_objects(platform, "PlatformMonitoring")
	some ui, [path, suffix] in uis
	statuses := {requested_route(pm, ui, resource, name) |
		some setting, [resource, route_suffix] in route_settings
		object.get(pm.spec, array.concat(path, [setting, "install"]), false) == true
		name := sprintf("%s-%s%s", [pm.metadata.namespace, suffix, route_suffix])
	}
	label := sprintf("%s (%s/%s)", [ui, pm.metadata.namespace, pm.metadata.name])
}

requested_route(pm, ui, resource, name) := route_status(resource, route) if {
	some route in k8s.items(resource)
	route.metadata.name == name
	ownership.controller_ref(route, pm)
} else := labelled(name, endpoints.failure(k8s.reason(resource))) if {
	not k8s.readable(resource)
} else := labelled(name, endpoints.problem("Ingress not created while VMAuth is installed; use the VMAuth route")) if {
	resource == ingress
	ui == "VMSingle"
	object.get(pm.spec, ["victoriametrics", "vmAuth", "install"], true) == true
} else := labelled(name, endpoints.problem("requested route is missing"))

rows contains labelled(label, jaeger_status(obj.metadata)) if {
	some resource in array.concat(route_keys, [endpoints.service_key])
	some obj in k8s.items(resource)
	jaeger_query(obj)
	label := sprintf("Jaeger query (%s/%s)", [obj.metadata.namespace, obj.metadata.name])
}

jaeger_query(obj) if {
	endswith(obj.metadata.name, "-query")
	k8s.labels(obj)["app.kubernetes.io/component"] == "query"
	k8s.labels(obj)["app.kubernetes.io/part-of"] == "jaeger"
}

jaeger_status(query) := combined("; ", statuses | read_failures(route_keys)) if {
	statuses := {route_status(resource, route) |
		some resource in route_keys
		some route in k8s.items_in(resource, query.namespace)
		route.metadata.name == query.name
		jaeger_query(route)
	}
} else := {"status": "recorded", "reason": "no route found; the Helm exposure setting is unavailable"}

route_status(resource, route) := labelled(route.metadata.name, combined("; ", statuses)) if {
	statuses := {endpoints.backend_status(ref) |
		some [name, namespace, port] in backends(resource, route)

		# An OpenShift Route names an endpoint port. The other route kinds name a Service port.
		ref := {"name": name, "namespace": namespace, "port": port, "endpoint_port": resource == openshift}
	}
} else := labelled(route.metadata.name, endpoints.problem("route has no Service backend"))

backends(resource, route) := {[backend.service.name, route.metadata.namespace, port] |
	some backend in ingress_backends(route)

	# The API server accepts exactly one of number and name.
	some port in backend.service.port
} if resource == ingress

backends(resource, route) := {[backend.name, namespace, backend.port] |
	some rule in route.spec.rules
	some backend in rule.backendRefs
	object.get(backend, "group", "") == ""
	object.get(backend, "kind", "Service") == "Service"
	object.get(backend, "weight", 1) > 0
	namespace := object.get(backend, "namespace", route.metadata.namespace)
} if resource == http_route

backends(resource, route) := {[backend.name, route.metadata.namespace, port] |
	some backend in array.concat([route.spec.to], object.get(route.spec, "alternateBackends", []))
	object.get(backend, "kind", "Service") == "Service"
	object.get(backend, "weight", 100) > 0
	port := object.get(route.spec, ["port", "targetPort"], null)
} if resource == openshift

ingress_backends(route) := path_backends | {backend | backend := route.spec.defaultBackend} if {
	path_backends := {path.backend | some rule in route.spec.rules; some path in rule.http.paths}
}

labelled(label, message) := object.union(message, {"reason": sprintf("%s: %s", [label, message.reason])})

# The most severe status and every distinct reason. Undefined for an empty set.
combined(separator, messages) := {"status": worst, "reason": reason} if {
	worst := [status | some status in ["problem", "limitation", "recorded", "ok"]; some m in messages; m.status == status][0]
	reason := concat(separator, sort({m.reason | some m in messages}))
}

optional_api_missing(key) if {
	key != endpoints.service_key
	k8s.outcome(key) == "unsupported"
}

read_failures(keys) := {endpoints.failure(k8s.reason(key)) |
	some key in keys
	not k8s.readable(key)
	not optional_api_missing(key)
}

# A failed list can hide the only evidence of a Jaeger UI. Keep confirmed problems from visible routes.
result := {"status": all.status, "value": values[all.status], "reason": all.reason, "reads": []} if {
	all := combined("\n", rows | read_failures(array.concat([platform, endpoints.service_key], route_keys)))
} else := {"status": "not_applicable", "value": "not applicable", "reads": []}

values := {
	"ok": "routes ready",
	"problem": "route broken",
	"limitation": "unknown",
	"recorded": "exposure unconfirmed",
}
