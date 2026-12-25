package lib.application_profiling

import data.lib.application_tracing as app
import data.lib.effective_env as env
import rego.v1

enablement(container, namespace, technology) := known_mode(mode.value, switch) if {
	mode := env.value(container, namespace, "NC_DIAGNOSTIC_MODE")
	mode.state == "known"
	switch := env.value(container, namespace, "NC_DIAGNOSTIC_ESC_ENABLED")
} else := app.unknown("NC_DIAGNOSTIC_MODE could not be resolved") if {
	env.value(container, namespace, "NC_DIAGNOSTIC_MODE").state == "unknown"
} else := app.verdict("not_applicable", "not applicable", sprintf("Technology: %s; no profiler setting", [technology])) if {
	# Java technology labels are "java" and names such as "java-springboot".
	not split(technology, "-")[0] in {"", "java"}
	every name in ["NC_DIAGNOSTIC_ESC_ENABLED", "NC_DIAGNOSTIC_AGENT_SERVICE", "REMOTE_DUMP_HOST"] {
		env.value(container, namespace, name).state == "unset"
	}
} else := app.verdict("recorded", "not set", unset_reason(technology))

unset_reason(technology) := "NC_DIAGNOSTIC_MODE is not set, depends on the image" if technology == ""

else := sprintf("NC_DIAGNOSTIC_MODE is not set, depends on the image; technology: %s", [technology])

known_mode(mode, switch) := app.verdict("disabled", "disabled", "NC_DIAGNOSTIC_MODE is outside prod or dev") if {
	not mode in {"prod", "dev", ""}
} else := app.unknown("NC_DIAGNOSTIC_ESC_ENABLED could not be resolved") if {
	switch.state == "unknown"
} else := app.verdict("disabled", "disabled", "NC_DIAGNOSTIC_ESC_ENABLED is exactly false") if {
	switch.value == "false"
} else := app.verdict("ok", "enabled", concat(". ", [mode_reason(mode), switch_reason(switch)]))

mode_reason(mode) := "Empty NC_DIAGNOSTIC_MODE is treated as prod in v4.0.11 and earlier; the unreleased main fix treats it as off" if mode == ""

else := sprintf("NC_DIAGNOSTIC_MODE is %s", [mode])

switch_reason(switch) := "An empty or unset NC_DIAGNOSTIC_ESC_ENABLED can be overridden by a properties file the API cannot see" if {
	switch in {env.unset, env.known("")}
} else := "NC_DIAGNOSTIC_ESC_ENABLED does not disable the agent"
