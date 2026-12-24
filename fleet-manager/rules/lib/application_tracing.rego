package lib.application_tracing

import data.lib.applications
import data.lib.effective_env as env
import data.lib.installations
import data.lib.kubernetes as k8s
import data.lib.workload_health as health
import data.lib.workload_ownership as ownership
import rego.v1

verdict(status, value, reason) := {"status": status, "value": value, "reason": reason}
unknown(reason) := verdict("limitation", "unknown", reason)
unresolved(name) := unknown(sprintf("%s could not be resolved", [name]))
not_applicable := verdict("not_applicable", "not applicable", "")

enabled(container, namespace) := "unset" if {
	env.value(container, namespace, "TRACING_ENABLED").state == "unset"
} else := state if {
	setting := env.value(container, namespace, "TRACING_ENABLED")
	state := {"true": "enabled", "false": "disabled"}[lower(setting.value)]
} else := "unknown"

enablement := {
	"enabled": verdict("ok", "enabled", "TRACING_ENABLED is true"),
	"disabled": verdict("disabled", "disabled", "TRACING_ENABLED is false"),
	"unset": verdict("recorded", "not set", "TRACING_ENABLED is unset"),
	"unknown": unknown("TRACING_ENABLED could not be resolved as true or false"),
}

sampling(container, namespace) := configured_sampling(settings) if {
	enabled(container, namespace) == "enabled"
	settings := {name: sampler_setting(name, env.value(container, namespace, name)) | some name in sampler_settings}
} else := unresolved("TRACING_ENABLED") if {
	enabled(container, namespace) == "unknown"
} else := not_applicable

sampler_setting(name, setting) := env.unset if {
	startswith(name, "OTEL_")
	setting == env.known("")
} else := setting

sampler_settings := [
	"TRACING_SAMPLER_PROBABILISTIC", "TRACING_SAMPLER_RATELIMITING",
	"OTEL_TRACES_SAMPLER", "OTEL_TRACES_SAMPLER_ARG",
]

configured_sampling(settings) := fraction(settings.TRACING_SAMPLER_PROBABILISTIC.value) if {
	settings.TRACING_SAMPLER_PROBABILISTIC.state == "known"
} else := unresolved("TRACING_SAMPLER_PROBABILISTIC") if {
	settings.TRACING_SAMPLER_PROBABILISTIC.state == "unknown"
} else := sampler_fraction(settings.OTEL_TRACES_SAMPLER.value, settings.OTEL_TRACES_SAMPLER_ARG) if {
	settings.OTEL_TRACES_SAMPLER.state == "known"
} else := unresolved("OTEL_TRACES_SAMPLER") if {
	settings.OTEL_TRACES_SAMPLER.state == "unknown"
} else := verdict("recorded", "sampler recorded", "Rate-limiting sampler; no fixed fraction") if {
	settings.TRACING_SAMPLER_RATELIMITING.state == "known"
} else := unknown("Sampler settings could not be resolved") if {
	"unknown" in {settings.TRACING_SAMPLER_RATELIMITING.state, settings.OTEL_TRACES_SAMPLER_ARG.state}
} else := verdict("recorded", "sampler recorded", "OpenTelemetry defaults to parentbased_always_on; the standalone argument is ignored") if {
	settings.OTEL_TRACES_SAMPLER_ARG.state == "known"
} else := verdict("recorded", "0.01 (default)", "Contract default: 0.01")

sampler_fraction(name, arg) := ratio_fraction(arg) if name in {"traceidratio", "parentbased_traceidratio"}
else := fraction("0") if name == "always_off"
else := fraction("1") if name == "always_on"
else := verdict("recorded", "sampler recorded", sprintf("%s; no fixed fraction", [name])) if {
	name in {"parentbased_always_on", "parentbased_always_off", "jaeger_remote", "parentbased_jaeger_remote"}
} else := unknown("Unrecognized OTEL_TRACES_SAMPLER")

ratio_fraction(arg) := fraction(arg.value) if arg.state == "known"
else := unresolved("OTEL_TRACES_SAMPLER_ARG") if arg.state == "unknown"
else := verdict("recorded", "default fraction", "OpenTelemetry ratio sampler default: 1")

fraction(value) := verdict("recorded", "fraction recorded", sprintf("Sampling fraction: %v", [number])) if {
	# Normalize decimal shorthand before parsing. to_number raises a strict builtin error on overflow.
	regex.match(`^[+]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`, value)
	decimal := regex.replace(trim_prefix(value, "+"), `^0*([0-9])`, "$1")
	leading := regex.replace(decimal, `^\.`, "0.")
	number := json.unmarshal(regex.replace(leading, `\.([eE]|$)`, ".0$1"))
	number >= 0.01
	number <= 1
} else := verdict("problem", "invalid fraction", "Sampling fraction must be a number from 0.01 to 1")

# Verdicts in the order they decide a workload: one container that reports ok is enough.
container_priorities := ["problem", "limitation", "ok", "recorded", "disabled", "not_applicable"]

# Verdicts in the order they decide the cluster result: one recorded or disabled workload prevents ok.
workload_priorities := ["problem", "limitation", "recorded", "disabled", "ok", "not_applicable"]

worst(findings) := [status | some status in container_priorities; some f in findings; f.status == status][0]

row(workload, findings) := object.union_n([health.identity(workload), verdict(status, value, reason), {"reads": readable_inputs}]) if {
	status := worst(findings)
	value := min({f.value | some f in findings; f.status == status})
	reason := concat("; ", sort({sprintf("%s: %s (%s)", [name, f.value, f.reason]) |
		some name, f in findings
		f.reason != ""
	}))
}

workload_reads := {resource | some kind, resource in ownership.resources; kind != "Pod"}

discovery_reads := (workload_reads | applications.infrastructure_resources) |
	{resource | some signal in applications.signals; some resource in installations.discovery_resources(signal)}

result(rows) := object.union(unknown(reason), {"workloads": sort(limited_rows), "reads": []}) if {
	failures := {k8s.reason(key) |
		some key in discovery_reads
		not k8s.readable(key)
		required_read(key)
	}
	count(failures) > 0
	reason := concat("; ", sort(failures))
	limited_rows := {object.union_n([row, unknown(reason), {"reads": readable_discovery}]) | some row in rows}
} else := object.union(verdict(selected.status, selected.value, ""), {"workloads": ordered, "reads": readable_inputs}) if {
	ordered := sort(rows)
	selected := [row | some status in workload_priorities; some row in ordered; row.status == status][0]
} else := object.union(not_applicable, {"reads": readable_discovery})

readable_discovery := sort({key | some key in discovery_reads; k8s.readable(key)})

readable_inputs := sort({key | some key in object.keys(input.kubernetes); k8s.readable(key)})

required_read(key) if key in workload_reads

required_read(key) if k8s.outcome(key) != "unsupported"
