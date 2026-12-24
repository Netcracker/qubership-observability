package lib.application_trace_path

import data.lib.application_tracing as app
import data.lib.applications
import data.lib.effective_env as env
import data.lib.kubernetes as k8s
import data.lib.selectors
import data.lib.service_endpoints as endpoints
import data.lib.tracing
import data.lib.workload_ownership as ownership
import rego.v1

namespaces := k8s.served_version(["v1/namespaces"])

path(container, namespace) := mark_default(target, finding) if {
	app.enabled(container, namespace) == "enabled"
	target := configured_target(container, namespace)
	finding := application_destination(destination(target, namespace))
} else := app.unknown("TRACING_ENABLED could not be resolved") if {
	app.enabled(container, namespace) == "unknown"
} else := app.not_applicable

mark_default(target, finding) := object.union(finding, {"reason": sprintf("Default nc-diagnostic-agent; %s", [finding.reason])}) if {
	object.get(target, "default", false)
} else := finding

configured_target(container, namespace) := first_setting(container, namespace, names, fallback) if {
	names := ["TRACING_HOST", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"]
	fallback := object.union(env.known("nc-diagnostic-agent"), {"default": true})
}

first_setting(container, namespace, names, fallback) := settings[0] if {
	configured := [setting |
		some name in names
		setting := env.value(container, namespace, name)
		setting.state != "unset"
	]
	settings := array.concat(configured, [fallback])
}

# Keep the authority only. Userinfo, path and query may carry credentials.
authority(value) := lower(matches[0][1]) if {
	matches := regex.find_all_string_submatch_n(
		`^(?:[a-zA-Z][a-zA-Z0-9+.-]*://)?(?:[^/@?#\s]*@)?(\[[0-9a-fA-F:]+\](?::[0-9]+)?|[^/@?#\s]+)(?:[/?#].*)?$`,
		trim_space(value), 1,
	)
}

# An unset or unreadable target carries no value, so its state is unknown.
destination(target, namespace) := host_destination(authority(target.value), namespace) if {
	k8s.readable(endpoints.service_key)
} else := {"state": "unknown"}

host_destination(host, namespace) := {"state": "external", "address": alias} if {
	svc := endpoints.service(endpoints.service_dns_ref(host, namespace))
	svc.spec.type == "ExternalName"
	alias := authority(svc.spec.externalName)
	not cluster_dns(alias, namespace)
} else := {"state": "service", "service": svc, "port": ref.port, "address": host} if {
	ref := endpoints.service_dns_ref(host, namespace)
	svc := endpoints.service(ref)
} else := {"state": "service", "service": svc, "port": port, "address": host} if {
	[svc, port] := service_by_ip(host)
} else := {"state": "missing", "address": host} if {
	cluster_dns(host, namespace)
} else := {"state": "unknown"} if {
	qualified_short_name(host)
	not k8s.readable(namespaces)
} else := {"state": "external", "address": host}

# A two-label hostname can be an external domain or Kubernetes' name.namespace shorthand.
qualified_short_name(host) if {
	count(split(trim_suffix(split(host, ":")[0], "."), ".")) == 2
}

cluster_dns(host, _) if regex.match(`\.svc(?:\.|:|$)`, host)

cluster_dns(host, namespace) if {
	not qualified_short_name(host)
	endpoints.service_dns_ref(host, namespace)
}

cluster_dns(host, namespace) if {
	qualified_short_name(host)
	ref := endpoints.service_dns_ref(host, namespace)
	some item in k8s.items(namespaces)
	item.metadata.name == ref.namespace
}

service_by_ip(host) := [svc, endpoints.parse_port(port)] if {
	[_, address, port] := regex.find_all_string_submatch_n(`^(.+?)(?::([0-9]+))?$`, host, 1)[0]
	some svc in k8s.items(endpoints.service_key)
	some ip in object.get(svc.spec, "clusterIPs", [object.get(svc.spec, "clusterIP", "")])
	address == ip_literal(ip)
}

ip_literal(ip) := sprintf("[%s]", [ip]) if contains(ip, ":")

else := ip

application_destination(dest) := finding if {
	finding := unresolved(dest)
} else := missing_port(dest) if {
	recognized_proxy(dest.service)
	not port_available(dest)
} else := otel_path(dest.service) if {
	otel_service(dest.service)
} else := diag_path(dest.service, diag_upstream(dest.port)) if {
	diag_service(dest.service)
} else := app.verdict("problem", "bypasses the proxy", dest.address)

unresolved(dest) := app.unknown("Trace destination could not be resolved") if dest.state == "unknown"

unresolved(dest) := app.verdict("problem", "destination not found", dest.address) if dest.state == "missing"

port_available(dest) if dest.port == null

port_available(dest) if {
	some listener in object.get(dest.service.spec, "ports", [])
	object.get(listener, "protocol", "TCP") == "TCP"
	endpoints.port_matches(dest.port, listener)
}

missing_port(dest) := app.verdict("problem", "destination port not found", dest.address)

upstream_failure(dest) := finding if {
	finding := unresolved(dest)
} else := app.verdict("recorded", "external destination", dest.address) if {
	dest.state == "external"
} else := missing_port(dest) if {
	not port_available(dest)
}

recognized_proxy(svc) if otel_service(svc)
recognized_proxy(svc) if diag_service(svc)

otel_service(svc) if k8s.labels(svc)["app.kubernetes.io/name"] == "qubership-open-telemetry-collector"
otel_service(svc) if count(otel_workloads(svc)) > 0

otel_workloads(svc) := {workload |
	some workload in tracing.otec_deployments
	backs(svc, workload)
}

diag_service(svc) if applications.diagnostic_proxy(svc)

diag_service(svc) if {
	some workload in ownership.controllers
	applications.diagnostic_proxy(workload)
	backs(svc, workload)
}

backs(svc, workload) if {
	svc.metadata.namespace == workload.metadata.namespace
	selector := object.get(svc.spec, "selector", {})
	count(selector) > 0
	selectors.selects({"matchLabels": selector}, k8s.labels(workload.spec.template))
}

# Helm's diag-proxy workload and Service share their name, even if the selectors are miswired.
diag_workloads(svc) := {workload |
	some workload in ownership.controllers
	applications.diagnostic_proxy(workload)
	workload.metadata.namespace == svc.metadata.namespace
	diag_association(svc, workload)
}

diag_association(svc, workload) if backs(svc, workload)
diag_association(svc, workload) if svc.metadata.name == workload.metadata.name

diag_upstream(port) := "ZIPKIN_COLLECTOR_HOST" if port in {9411, "zipkin"}

else := "JAEGER_COLLECTOR_HOST"

diag_path(svc, upstream_name) := finding if {
	workloads := diag_workloads(svc)
	count(workloads) == 1
	some workload in workloads
	some container in workload.spec.template.spec.containers
	tracing.image_repository(container.image) == "diag-proxy"
	namespace := workload.metadata.namespace
	target := first_setting(container, namespace, [upstream_name], diag_default(container, namespace))
	upstream := diag_destination(destination(target, namespace))
	finding := object.union(upstream, {"reason": sprintf("%s → %s", [tracing.object_name(svc), upstream.reason])})
} else := app.unknown("Cannot identify the diag proxy container or read its configuration")

diag_default(container, namespace) := env.known(sprintf("jaeger-collector.%s.svc", [setting.value])) if {
	setting := first_setting(container, namespace, ["JAEGER_NS"], env.known("jaeger"))
	setting.value != ""
} else := env.unknown

diag_destination(dest) := finding if {
	finding := upstream_failure(dest)
} else := app.verdict("ok", "diag proxy to Jaeger", tracing.object_name(dest.service)) if {
	tracing.jaeger_collector(dest.service)
} else := app.verdict("ok", "diag proxy to OpenTelemetry Collector to Jaeger", next.reason) if {
	otel_service(dest.service)
	next := otel_path(dest.service)
	next.status == "ok"
} else := otel_path(dest.service) if {
	otel_service(dest.service)
} else := app.verdict("problem", "destination is not Jaeger", tracing.object_name(dest.service))

otel_statuses := ["problem", "limitation", "recorded", "ok"]

# Without a trace exporter, min over the empty set is undefined and the path is unknown.
otel_path(svc) := finding if {
	workloads := otel_workloads(svc)
	count(workloads) == 1
	some workload in workloads
	config := tracing.otec_config(workload).config
	findings := {otel_destination(destination(target, svc.metadata.namespace)) |
		some name in trace_exporters(config)
		target := exporter_target(workload, config, name)
	}
	[rank, value] := min({[i, f.value] | some f in findings; some i; otel_statuses[i] == f.status})
	addresses := concat("; ", sort({f.reason | some f in findings}))
	finding := app.verdict(otel_statuses[rank], value, sprintf("%s → %s", [tracing.object_name(svc), addresses]))
} else := app.unknown("Cannot read the OpenTelemetry Collector trace exporters in otel.yaml")

trace_exporters(config) := {name |
	some pipeline, settings in config.service.pipelines
	split(pipeline, "/")[0] == "traces"
	some name in settings.exporters
	split(name, "/")[0] in {"otlp", "otlphttp"}
}

exporter_target(workload, config, name) := setting if {
	exporter := config.exporters[name]
	is_object(exporter)
	endpoint := object.get(exporter, "traces_endpoint", object.get(exporter, "endpoint", ""))
	setting := expanded_target(workload, endpoint)
} else := env.unknown

expanded_target(workload, endpoint) := setting if {
	is_string(endpoint)
	matches := regex.find_all_string_submatch_n(`^\$\{(?:env:)?([A-Z_][A-Z_0-9]*)(?::-([^}]*))?\}$`, endpoint, 1)
	[_, name, fallback] := matches[0]
	name in {"JAEGER_COLLECTOR_HOST", "TRACING_HOST", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"}
	some container in workload.spec.template.spec.containers
	container.name == "opentelemetry-collector"
	setting := first_setting(container, workload.metadata.namespace, [name], env.known(fallback))
} else := env.known(endpoint) if {
	is_string(endpoint)
	not contains(endpoint, "$")
} else := env.unknown

otel_destination(dest) := finding if {
	finding := upstream_failure(dest)
} else := app.verdict("ok", "OpenTelemetry Collector to Jaeger", tracing.object_name(dest.service)) if {
	tracing.jaeger_collector(dest.service)
} else := app.verdict("problem", "destination is not Jaeger", tracing.object_name(dest.service))
