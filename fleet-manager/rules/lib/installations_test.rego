package lib.installations_test

import data.lib.installations
import rego.v1

test_exporter_belongs_to_dedicated_check if {
	obj := {"metadata": {"labels": {"app.kubernetes.io/name": "blackbox-exporter"}}}
	installations.exporter(obj)
}

test_otel_proxy_and_beyla_belong_to_different_signals if {
	proxy := {"metadata": {"labels": {"app.kubernetes.io/name": "qubership-open-telemetry-collector"}}}
	beyla := {"metadata": {"labels": {"app.kubernetes.io/name": "beyla"}}}
	installations.classified_installations("tracing", proxy)
	installations.classified_installations("profiling", beyla)
	not installations.classified_installations("tracing", beyla)
}

test_health_excludes_identified_exporters_and_infrastructure_agents if {
	obj := {"metadata": {
		"name": "blackbox-exporter", "namespace": "monitoring",
		"labels": {"app.kubernetes.io/part-of": "monitoring", "app.kubernetes.io/name": "blackbox-exporter"},
	}}
	agent := {"metadata": {
		"name": "redis-monitoring-agent", "namespace": "monitoring",
		"labels": {"app.kubernetes.io/part-of": "monitoring", "app": "redis-monitoring-agent"},
	}}
	snapshot := {"kubernetes": {"apps/v1/deployments": {"outcome": "ok", "items": [obj, agent]}}}
	discovered := installations.installation_workloads("monitoring") with input as snapshot
	count(discovered) == 2
	healthy := installations.health_workloads("monitoring") with input as snapshot
	count(healthy) == 0
}

test_backend_requires_explicit_install[setting] if {
	some setting, kind in {"vmAgent": "VMAgent", "vmSingle": "VMSingle"}
	api := "monitoring.netcracker.com/v1/platformmonitorings"
	meta := {"name": "platform", "namespace": "monitoring"}
	every config in [{}, {setting: {}}, {setting: {"install": false}}, {setting: {"install": true}}] {
		root := {"metadata": meta, "spec": {"victoriametrics": config}}
		expected := installations.expected_backends with input.kubernetes as {api: {"outcome": "ok", "items": [root]}}
		{backend | some [_, backend, _] in expected} == {kind | config[setting].install == true}
	}
}

test_health_uses_dedicated_exporter_identity[name] if {
	some name in ["blackbox-exporter", "json-exporter"]
	labels := {"app.kubernetes.io/part-of": "monitoring"}
	prefixed := {"metadata": {"name": concat("", ["release-", name]), "namespace": "metrics",
		"labels": object.union(labels, {"app.kubernetes.io/name": name})}}
	exact := {"metadata": {"name": name, "namespace": "metrics",
		"labels": object.union(labels, {"platform.monitoring.app": concat("", ["metrics-", name])})}}
	reads := {"apps/v1/deployments": {"outcome": "ok", "items": [prefixed, exact]}}
	got := installations.health_workloads("monitoring") with input.kubernetes as reads
	{w.metadata.name | some w in got} == {prefixed.metadata.name}
}
