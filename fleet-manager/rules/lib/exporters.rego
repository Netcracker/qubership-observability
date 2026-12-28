package lib.exporters

import data.lib.installations
import data.lib.kubernetes as k8s
import data.lib.monitor_chain as chain
import data.lib.scrape
import data.lib.scrape_jobs as jobs
import data.lib.selectors
import data.lib.stack_monitors as stack
import data.lib.workload_health as health
import data.lib.workload_ownership as ownership
import rego.v1

pms := installations.roots.monitoring
services := stack.services
monitors := stack.service_monitors
converted := stack.service_scrapes

# reads is a set until result sorts it into the array the evaluator expects.
finding(status, value, reason, reads) := {
	"status": status, "value": value, "reason": reason, "reads": reads, "evidence": [],
}

unknown(resource) := finding("limitation", "unknown", k8s.reason(resource), set())

# Add the reads and the evidence that lead to a verdict.
supported(verdict, reads, evidence) := object.union(verdict, {
	"reads": (verdict.reads | reads),
	"evidence": array.concat(evidence, verdict.evidence),
})

readable(resources) := {resource | some resource in resources; k8s.readable(resource)}

# config describes one exporter: name is the workload and Service name.
# setting is its PlatformMonitoring section when the operator installs it, and monitor the ServiceMonitor
# name when a chart does.
result(config) := object.union(object.union(verdict, presence(config)), {"reads": reads}) if {
	verdict := discovery_result(config)
	reads := sort(readable(discovery_reads(config)) | verdict.reads)
}

# A visible workload proves installation even if another workload list or the monitor is unavailable.
presence(config) := {"installed": true} if {
	count(workloads(config)) > 0
} else := {"installed": false} if {
	every kind in installations.exporter_kinds[config.name] {
		k8s.readable(ownership.resources[kind])
	}
} else := {}

discovery_reads(config) := {ownership.resources[kind] | some kind in installations.exporter_kinds[config.name]} | {pms}

discovery_result(config) := finding("limitation", "unknown", concat("; ", sort(unavailable)), set()) if {
	unavailable := {k8s.reason(resource) |
		some resource in discovery_reads(config)
		not k8s.readable(resource)

		# A cluster that does not serve PlatformMonitoring has no installation.
		not [resource, k8s.outcome(resource)] == [pms, "unsupported"]
	}
	count(unavailable) > 0
} else := finding("not_applicable", "not applicable", "No PlatformMonitoring installation or exporter workload was observed", set()) if {
	count(installations.installation_roots("monitoring")) == 0
	count(workloads(config)) == 0
} else := finding("recorded", "not requested", "No exporter workload or explicit install setting was observed", set()) if {
	count(namespaces(config)) == 0
} else := summary(config)

workloads(config) := {obj |
	some obj in ownership.controllers
	installations.dedicated_exporter(obj, config.name)
}

namespaces(config) := {obj.metadata.namespace | some obj in workloads(config)} | {pm.metadata.namespace |
	some pm in installations.installation_roots("monitoring")
	pm.spec[config.setting].install == true
}

summary(config) := object.union(worst, {"reason": concat("\n", details), "reads": reads}) if {
	names := sort(namespaces(config))
	entries := [namespace_result(config, ns) | some ns in names]
	status := health.worst(entries)
	worst := [e | some e in entries; e.status == status][0]
	details := [sprintf("%s: %s (%s)", [names[i], e.value, e.reason]) | some i, e in entries]
	reads := union({e.reads | some e in entries})
}

namespace_result(config, ns) := finding("problem", "workload missing", sprintf("No %s workload exists", [config.name]), set()) if {
	count(health_rows(config, ns)) == 0
} else := combine(monitor_result(config, ns), workload_result(health_rows(config, ns)))

health_rows(config, ns) := {health.row(obj) |
	some obj in workloads(config)
	obj.metadata.namespace == ns
}

combine(wiring, workload) := workload if workload.status == "problem"

else := wiring if wiring.status in {"limitation", "problem"}

# The monitor is wired or turned off here. A disabled monitor comes before a workload scaled to zero.
else := supported(wiring, workload.reads, []) if workload.status in {"ok", wiring.status}

else := supported(workload, wiring.reads, [])

workload_result(rows) := finding(status, value, concat("; ", sort(reasons)), readable({ownership.resources.Pod})) if {
	status := workload_status(rows)
	value := {
		"problem": "pods not ready", "limitation": "unknown", "recorded": "workload starting or rolling out",
		"disabled": "workload scaled to zero", "ok": "scraped",
	}[status]
	reasons := {row.reason | some row in rows; row.status == status}
}

# Several workloads can share the exporter Service, as with certificate collection modes.
workload_status(rows) := health.worst(active) if {
	active := {row | some row in rows; row.status != "disabled"}
	count(active) > 0
} else := "disabled"

monitor_result(config, ns) := finding("disabled", "monitor disabled", "PlatformMonitoring turns the ServiceMonitor off", set()) if {
	some pm in installations.installation_roots("monitoring")
	pm.metadata.namespace == ns
	pm.spec[config.setting].serviceMonitor.install == false
} else := unknown(monitors) if {
	not k8s.readable(monitors)
} else := finding("problem", "monitor missing", sprintf("ServiceMonitor %s is absent", [monitor_name(config, ns)]), {monitors}) if {
	not monitor_object(config, ns)
} else := supported(scrape_result(sm, config.name), readable({monitors, services}), identity) if {
	sm := monitor_object(config, ns)
	identity := [k8s.evidence(monitors, sm, "metadata.name", sm.metadata.name)]
}

# The operator prefixes the monitors it creates with the installation namespace.
monitor_name(config, ns) := object.get(config, "monitor", sprintf("%s-%s", [ns, config.name]))

monitor_object(config, ns) := sm if {
	some sm in k8s.items_in(monitors, ns)
	sm.metadata.name == monitor_name(config, ns)
}

scrape_result(sm, name) := unknown(services) if not k8s.readable(services)

else := wiring if {
	wiring := wiring_result(sm, name)
	wiring.status != "ok"
} else := supported(finding(status, value, selection.reason, set()), readable({jobs.fact}), selection.evidence) if {
	selection := endpoint_jobs(sm)
	[status, value] := {
		"unknown": ["limitation", "unknown"],
		"unselected": ["problem", "monitor not wired"],
	}[selection.state]
} else := supported(unknown(converted), {jobs.fact}, []) if {
	not k8s.readable(converted)
} else := finding("limitation", "unknown", "No VMServiceScrape is linked to the ServiceMonitor", {converted, jobs.fact}) if {
	not stack.target_source(monitors, sm, converted)
} else := supported(converted_result(sm, source, name), {converted, jobs.fact}, identity) if {
	source := stack.target_source(monitors, sm, converted).object
	identity := [k8s.evidence(converted, source, "metadata.name", source.metadata.name)]
}

# The VMServiceScrape shares the ServiceMonitor's name, so equal endpoints also mean equal scrape jobs.
converted_result(sm, source, name) := object.union(wiring, {"reason": sprintf("VMServiceScrape: %s", [wiring.reason])}) if {
	wiring := wiring_result(source, name)
	wiring.status != "ok"
} else := supported(mismatch, set(), wiring_result(source, name).evidence) if {
	scrape.endpoints(source, "endpoints") != scrape.endpoints(sm, "endpoints")
	mismatch := finding("problem", "monitor not wired", "VMServiceScrape endpoint ports differ from the ServiceMonitor", set())
} else := supported(scraped, set(), array.concat(wiring_result(source, name).evidence, endpoint_jobs(sm).evidence)) if {
	scraped := finding("ok", "scraped", "Exporter Service ports have generated VMAgent scrape jobs", set())
}

endpoint_jobs(sm) := jobs.selection_for_endpoints("serviceScrape", sm, object.get(sm, ["spec", "endpoints"], []))

wiring_result(sm, name) := finding("limitation", "unknown", "ServiceMonitor selector is invalid", set()) if {
	not selectors.valid(object.get(sm, ["spec", "selector"], null))
} else := finding("problem", "monitor not wired", "ServiceMonitor does not select the exporter Service", set()) if {
	count(chain.expected_services(sm, name)) == 0
} else := finding("problem", "monitor not wired", "ServiceMonitor has no endpoints", set()) if {
	count(scrape.endpoints(sm, "endpoints")) == 0
} else := finding("limitation", "unknown", "A ServiceMonitor endpoint has no named Service port", set()) if {
	some ep in scrape.endpoints(sm, "endpoints")
	ep.mode == "unnamed"
} else := finding("problem", "monitor not wired", sprintf("Exporter Service lacks ports %v", [sort(missing)]), set()) if {
	ports := {ep.port | some ep in scrape.endpoints(sm, "endpoints")}
	missing := ports - chain.service_port_names(chain.expected_services(sm, name)[0])
	count(missing) > 0
} else := supported(finding("ok", "scraped", "", set()), set(), [ports]) if {
	svc := chain.expected_services(sm, name)[0]
	ports := k8s.evidence(services, svc, "spec.ports[].name", sort(chain.service_port_names(svc)))
}
