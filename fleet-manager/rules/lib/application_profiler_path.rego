package lib.application_profiler_path

import data.lib.application_profiling as profiling
import data.lib.application_trace_path as svc_path
import data.lib.application_tracing as app
import data.lib.effective_env as env
import data.lib.profiler
import data.lib.service_endpoints as endpoints
import data.lib.tracing
import data.lib.workload_ownership as ownership
import rego.v1

path(container, namespace, technology) := svc_path.mark_default(target, finding) if {
	profiling.enablement(container, namespace, technology).status == "ok"
	target := configured_target(container, namespace)
	finding := application_destination(destination(target, namespace))
} else := app.unknown(sprintf("Profiler enablement could not be determined: %s", [enablement.reason])) if {
	enablement := profiling.enablement(container, namespace, technology)
	enablement.status == "limitation"
} else := app.not_applicable

configured_target(container, namespace) := normalized_host(setting) if {
	setting := first_nonempty(container, namespace, ["NC_DIAGNOSTIC_AGENT_SERVICE", "REMOTE_DUMP_HOST"])
} else := {"state": "known", "value": "nc-diagnostic-agent", "default": true}

# An unreadable setting counts as nonempty. Undefined when every setting is empty or unset.
first_nonempty(container, namespace, names) := settings[0] if {
	settings := [setting |
		some name in names
		setting := env.value(container, namespace, name)
		not setting in {env.unset, env.known("")}
	]
}

# The bootstrap strips the configured port and rewrites the legacy static Service name.
normalized_host(target) := env.known(replace(host, "esc-static-service", "esc-collector-service")) if {
	host := regex.replace(svc_path.authority(target.value), `:[0-9]+$`, "")
} else := env.unknown

# The agent and the diag proxy send profiles to port 1715 by default.
destination(target, namespace) := object.union(dest, {"port": 1715}) if {
	dest := svc_path.destination(target, namespace)
	dest.port == null
} else := svc_path.destination(target, namespace)

application_destination(dest) := finding if {
	finding := resolution(dest, "Profiler destination")
} else := collector_destination(dest) if {
	collector_containers(dest.service) != []
} else := collector_destination(dest) if {
	unresolved_collector(dest.service)
} else := proxy_destination(dest) if {
	svc_path.diag_service(dest.service)
} else := broken("Profiler destination", dest.service, "Service selects no profiler collector or diag proxy")

resolution(dest, step) := app.unknown(sprintf("%s could not be resolved", [step])) if {
	dest.state == "unknown"
} else := app.verdict("problem", "broken path", sprintf("%s %s: Service not found", [step, dest.address])) if {
	dest.state == "missing"
} else := app.verdict("recorded", "external destination", sprintf("%s: %s", [step, dest.address])) if {
	dest.state == "external"
}

collector_destination(dest) := finding if {
	finding := resolution(dest, "Profiler collector upstream")
} else := broken("Profiler collector", dest.service, "Service has no matching TCP port") if {
	listeners(dest) == []
} else := app.unknown("Profiler collector command is unavailable") if {
	unresolved_collector(dest.service)
} else := broken("Profiler collector upstream", dest.service, "Service selects no profiler collector") if {
	collector_containers(dest.service) == []
} else := app.verdict("ok", "reaches profiler", tracing.object_name(dest.service)) if {
	some container in collector_containers(dest.service)
	targets_collector_port(dest, container)
} else := broken("Profiler collector", dest.service, "TCP listener does not target the collector agent port")

proxy_destination(dest) := broken("Diag proxy", dest.service, "Service has no matching TCP port") if {
	listeners(dest) == []
} else := object.union(upstream, {"reason": sprintf("%s → %s", [tracing.object_name(dest.service), upstream.reason])}) if {
	[container] := proxy_containers(dest.service)
	upstream := proxy_upstream(dest, container)
} else := broken("Diag proxy", dest.service, "Service must select one identifiable diag proxy container")

proxy_upstream(dest, container) := broken("Diag proxy", dest.service, "TCP listener does not target the profiler proxy port") if {
	not targets_agent_port(dest, container)
} else := collector_destination(destination(proxy_target(container, namespace), namespace)) if {
	namespace := dest.service.metadata.namespace
} else := broken("Diag proxy upstream", dest.service, "No collector host or namespace configured")

# Undefined when neither setting names an upstream.
proxy_target(container, namespace) := env.unknown if {
	host := first_nonempty(container, namespace, ["ESC_COLLECTOR_HOST"])
	regex.match(`:[0-9]+$`, svc_path.authority(host.value))
} else := host if {
	host := first_nonempty(container, namespace, ["ESC_COLLECTOR_HOST"])
} else := env.known(sprintf("esc-collector-service.%s.svc", [setting.value])) if {
	setting := first_nonempty(container, namespace, ["ESC_COLLECTOR_NS"])
} else := env.unknown if first_nonempty(container, namespace, ["ESC_COLLECTOR_NS"])

unresolved_collector(svc) if {
	some workload in ownership.controllers
	svc_path.backs(svc, workload)
	profiler.unresolved(ownership.resources[workload.kind], workload)
}

collector_containers(svc) := [container |
	some [workload, container] in selected_containers(svc)
	profiler.collector_layout(ownership.resources[workload.kind], workload, container)
]

proxy_containers(svc) := [container |
	some [_, container] in selected_containers(svc)
	tracing.image_repository(container.image) == "diag-proxy"
]

selected_containers(svc) := [[workload, container] |
	some workload in ownership.controllers
	svc_path.backs(svc, workload)
	some container in workload.spec.template.spec.containers
]

listeners(dest) := [listener |
	some listener in dest.service.spec.ports
	object.get(listener, "protocol", "TCP") == "TCP"
	endpoints.port_matches(dest.port, listener)
]

# The chart maps the Service to the named agent listener, whose number is configurable.
targets_collector_port(dest, container) if targets_agent_port(dest, container)

targets_collector_port(dest, container) if {
	some listener in listeners(dest)
	listener.targetPort == "agent"
	some port in container.ports
	port.name == "agent"
	object.get(port, "protocol", "TCP") == "TCP"
}

targets_agent_port(dest, container) if {
	some listener in listeners(dest)
	agent_port(listener.targetPort, container)
}

agent_port(1715, _)

agent_port(target, container) if {
	some port in container.ports
	port.name == target
	port.containerPort == 1715
	object.get(port, "protocol", "TCP") == "TCP"
}

broken(step, svc, reason) := app.verdict("problem", "broken path", sprintf("%s %s: %s", [step, tracing.object_name(svc), reason]))
