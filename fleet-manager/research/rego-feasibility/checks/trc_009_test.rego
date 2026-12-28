package fleet.checks.trc_009_test

import data.fleet.checks.trc_009
import rego.v1

# The collector of the test cluster in short: --config in the container's command, the
# ConfigMap otel-config mounted as a directory at /conf/, and a custom configuration.
collector := {
	"name": "opentelemetry-collector",
	"command": ["/app/qubership-otec", "--config", "/conf/otel.yaml"],
	"volumeMounts": [{"mountPath": "/conf/", "name": "config"}],
}

config_volume := {"name": "config", "configMap": {"name": "otel-config"}}

custom_yaml := "receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"

snapshot(containers, volumes, yaml_text) := {"kubernetes": {
	"apps/v1/deployments": {"outcome": "ok", "items": [{
		"metadata": {"namespace": "otel", "name": "collector", "labels": {"app.kubernetes.io/part-of": "open-telemetry-collector"}},
		"spec": {"template": {"spec": {"containers": containers, "volumes": volumes}}},
	}]},
	"v1/configmaps": {"outcome": "ok", "items": [{
		"metadata": {"namespace": "otel", "name": "otel-config"},
		"data": {"otel.yaml": yaml_text},
	}]},
}}

with_yaml(yaml_text) := r if {
	r := trc_009.result with input as snapshot([collector], [config_volume], yaml_text)
}

with_container(container) := r if {
	r := trc_009.result with input as snapshot([container], [config_volume], custom_yaml)
}

with_volume(volume) := r if {
	r := trc_009.result with input as snapshot([collector], [volume], custom_yaml)
}

# The control for the defect tests in this file: the snapshot as written is read.
test_the_snapshot_is_a_custom_configuration if {
	r := with_yaml(custom_yaml)
	[r.status, r.value] == ["recorded", "custom"]
}

# D9: a section written as a bare key is null in YAML and reads as an empty section.
test_a_bare_connectors_key_still_reports_dangling_references if {
	r := with_yaml("connectors:\nreceivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [jaeger]}}}\n")
	[r.status, r.reason] == ["limitation", `pipelines reference undeclared components: {"traces.exporters: jaeger"}`]
}

test_a_bare_receivers_key_declares_no_receiver if {
	r := with_yaml("receivers:\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n")
	[r.status, r.reason] == ["limitation", `pipelines reference undeclared components: {"traces.receivers: otlp"}`]
}

test_a_pipeline_with_a_bare_receivers_key_stays_in_the_evidence if {
	r := with_yaml("exporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: , exporters: [otlp]}}}\n")
	some e in r.evidence
	[e.field, e.value] == ["service.pipelines.traces", " ->  -> otlp"]
}

test_a_pipeline_written_as_a_bare_key_stays_in_the_evidence if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {logs: , traces: {receivers: [otlp], exporters: [otlp]}}}\n")
	some e in r.evidence
	[e.field, e.value] == ["service.pipelines.logs", " ->  -> "]
}

# D10: args: null reads as no arguments, and --config in command still counts.
test_null_args_leave_the_config_in_command if {
	r := with_container(object.union(collector, {"args": null}))
	[r.status, r.value] == ["recorded", "custom"]
}

# D11: the configuration is on a volume the rule cannot read.
test_a_configuration_on_an_emptydir_volume_is_a_limitation if {
	r := with_volume({"name": "config", "emptyDir": {}})
	[r.status, r.reason] == ["limitation", "the configuration is in the emptyDir volume config, which the rule cannot read"]
}

test_two_containers_with_a_config_argument_are_a_limitation if {
	sidecar := {"name": "sidecar", "args": ["--config", "/tmp/x.yaml"]}
	r := trc_009.result with input as snapshot([sidecar, collector], [config_volume], custom_yaml)
	[r.status, r.reason] == ["limitation", "2 containers of Deployment otel/collector have a --config argument; TRC-009 reads one"]
}

# D12: a ConfigMap volume with items projects only the listed keys, each at its path.
test_items_map_the_path_to_its_key if {
	r := trc_009.result with input as snapshot(
		[object.union(collector, {"command": ["/app/qubership-otec", "--config", "/conf/renamed.yaml"]})],
		[{"name": "config", "configMap": {"name": "otel-config", "items": [{"key": "otel.yaml", "path": "renamed.yaml"}]}}],
		custom_yaml,
	)
	[r.status, r.value] == ["recorded", "custom"]
}

test_a_path_that_items_do_not_list_is_missing if {
	r := with_volume({"name": "config", "configMap": {"name": "otel-config", "items": [{"key": "other", "path": "other.yaml"}]}})
	[r.status, r.value, r.reason] == ["problem", "missing", "volume config projects no key of ConfigMap otel-config to otel.yaml"]
}

test_empty_items_project_every_key if {
	r := with_volume({"name": "config", "configMap": {"name": "otel-config", "items": []}})
	[r.status, r.value] == ["recorded", "custom"]
}

# D13: a number in YAML is printed as written.
test_a_numeric_reference_is_printed_as_written if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [1], exporters: [otlp]}}}\n")
	r.reason == `pipelines reference undeclared components: {"traces.receivers: 1"}`
}

# D7: an ok read without items is a failed read, not an empty list.
test_configmaps_without_items_give_a_limitation if {
	s := snapshot([collector], [config_volume], custom_yaml)
	r := trc_009.result with input as {"kubernetes": object.union(s.kubernetes, {"v1/configmaps": {"outcome": "ok", "items": null}})}
	[r.status, r.reason] == ["limitation", "the request for v1/configmaps failed"]
}

test_deployments_without_items_give_a_limitation if {
	r := trc_009.result with input as {"kubernetes": {"apps/v1/deployments": {"outcome": "ok"}}}
	[r.status, r.reason] == ["limitation", "the request for apps/v1/deployments failed"]
}

# D22: the collector refuses to start without a pipeline, and a pipeline needs a receiver
# and an exporter, so such a configuration is reported rather than given a mode.
test_a_configuration_without_pipelines_has_no_pipeline if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {}\n")
	[r.status, r.value, r.reason] == ["problem", "no pipeline", "service.pipelines has no pipeline with a receiver and an exporter"]
}

test_a_pipeline_without_exporters_is_no_pipeline if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp]}}}\n")
	[r.status, r.value] == ["problem", "no pipeline"]
}

# A mode marker counts only when a pipeline uses it; declared alone, it changes nothing.
test_an_unwired_sentryreceiver_is_custom if {
	r := with_yaml("receivers: {otlp: {}, sentryreceiver: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n")
	[r.status, r.value] == ["recorded", "custom"]
}

test_a_wired_sentryreceiver_is_sentry_envelopes if {
	r := with_yaml("receivers: {sentryreceiver: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [sentryreceiver], exporters: [otlp]}}}\n")
	[r.status, r.value] == ["ok", "Sentry envelopes"]
}

test_an_unwired_spanmetrics_connector_is_custom if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nconnectors: {spanmetrics: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n")
	[r.status, r.value] == ["recorded", "custom"]
}

# A connector joins two pipelines: one exports to it, another receives from it.
test_a_spanmetrics_connector_on_one_side_only_is_custom if {
	r := with_yaml("receivers: {otlp: {}}\nexporters: {otlp: {}}\nconnectors: {spanmetrics: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp, spanmetrics]}}}\n")
	[r.status, r.value] == ["recorded", "custom"]
}

test_a_wired_spanmetrics_connector_is_span_metrics if {
	r := with_yaml(concat("", [
		"receivers: {otlp: {}}\nexporters: {otlp: {}}\nconnectors: {spanmetrics: {}}\n",
		"service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp, spanmetrics]}, metrics: {receivers: [spanmetrics], exporters: [otlp]}}}\n",
	]))
	[r.status, r.value] == ["ok", "span metrics"]
}

# The Sentry marker is checked first, so a configuration with both wired is Sentry envelopes.
test_both_markers_wired_are_sentry_envelopes if {
	r := with_yaml(concat("", [
		"receivers: {sentryreceiver: {}}\nexporters: {otlp: {}}\nconnectors: {spanmetrics: {}}\n",
		"service: {pipelines: {traces: {receivers: [sentryreceiver], exporters: [otlp, spanmetrics]}, metrics: {receivers: [spanmetrics], exporters: [otlp]}}}\n",
	]))
	[r.status, r.value] == ["ok", "Sentry envelopes"]
}
