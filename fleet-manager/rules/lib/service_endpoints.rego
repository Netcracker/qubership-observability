package lib.service_endpoints

import data.lib.kubernetes as k8s
import rego.v1

service_key := k8s.served_version(["v1/services"])
slice_key := k8s.served_version(["discovery.k8s.io/v1/endpointslices"])

# Resolve Kubernetes Service DNS forms in a caller's namespace, with an optional port.
service_ref(host, namespace) := parse_service_dns(host, namespace, `cluster\.local`)

# Destination hostnames can use the configured cluster DNS suffix.
service_dns_ref(host, namespace) := parse_service_dns(host, namespace, `[a-z0-9][a-z0-9.-]*`)

parse_service_dns(host, namespace, domain_pattern) := ref if {
	matches := regex.find_all_string_submatch_n(
		sprintf(`^([a-z0-9][a-z0-9-]*)(?:\.([a-z0-9][a-z0-9-]*)(?:\.svc(?:\.%s)?)?)?\.?(?::([a-z0-9][a-z0-9-]*))?$`, [
			domain_pattern,
		]),
		host, 1,
	)
	[_, name, ns, port] := matches[0]
	ref := {"name": name, "namespace": nonempty(ns, namespace), "port": parse_port(port), "endpoint_port": false}
}

# Check whether the resolved Service exists, independently of ports and endpoint readiness.
service_existence(ref) := failure(k8s.reason(service_key)) if {
	not k8s.readable(service_key)
} else := problem(sprintf("Service %s/%s is missing", [ref.namespace, ref.name])) if {
	not service(ref)
} else := {"status": "ok", "reason": ""}

nonempty(value, fallback) := value if value != ""

else := fallback

parse_port(port) := null if port == ""

else := to_number(port) if regex.match("^[0-9]+$", port)

else := port

backend_status(ref) := existence if {
	existence := service_existence(ref)
	existence.status != "ok"
} else := problem(sprintf("Service %s/%s has no matching TCP port (%v)", [ref.namespace, ref.name, ref.port])) if {
	not ref.endpoint_port
	count(service_ports(ref)) == 0
} else := failure(k8s.reason(slice_key)) if {
	not k8s.readable(slice_key)
} else := {
	"status": "ok",
	"reason": sprintf("Service %s/%s has ready endpoints (port %v)", [ref.namespace, ref.name, ref.port]),
} if {
	some slice in k8s.items_in(slice_key, ref.namespace)
	k8s.labels(slice)["kubernetes.io/service-name"] == ref.name
	some endpoint in slice.endpoints
	object.get(endpoint, ["conditions", "ready"], true) != false
	some port in slice.ports
	endpoint_port_matches(ref, port)
} else := problem(sprintf("Service %s/%s has no ready endpoints for port %v", [ref.namespace, ref.name, ref.port]))

problem(reason) := {"status": "problem", "reason": reason}
failure(reason) := {"status": "limitation", "reason": reason}

service(ref) := svc if {
	some svc in k8s.items_in(service_key, ref.namespace)
	svc.metadata.name == ref.name
}

service_ports(ref) := [port |
	some port in object.get(service(ref).spec, "ports", [])
	object.get(port, "protocol", "TCP") == "TCP"
	port_matches(ref.port, port)
]

port_matches(null, _)
port_matches(wanted, port) if wanted == port.port
port_matches(wanted, port) if wanted == port.name

endpoint_port_matches(ref, port) if {
	is_number(port.port)
	object.get(port, "protocol", "TCP") == "TCP"
	matches_slice_port(ref, port)
}

matches_slice_port(ref, port) if {
	ref.endpoint_port
	port_matches(ref.port, port)
}

matches_slice_port(ref, port) if {
	not ref.endpoint_port
	some service_port in service_ports(ref)
	object.get(service_port, "name", "") == k8s.field(port, "name", "")
}
