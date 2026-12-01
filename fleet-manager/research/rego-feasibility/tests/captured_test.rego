# The four MVP checks over snapshots built from the test cluster's real API responses
# (docs/tasks/T002), by tools/capture_to_snapshot.py.
package fleet.captured_test

import rego.v1

snapshot(variant) := data.testdata.captured[variant].snapshot

result(check, variant) := r if {
	r := data.fleet.checks[check].result with input as snapshot(variant)
}

test_vm_backend if {
	result("log_001", "vm-backend").value == "FluentD; FluentBit"
	result("log_002", "vm-backend").value == "Configured"
	result("mon_010", "vm-backend").value == "present"
	result("mon_020", "vm-backend").value == "VictoriaMetrics"
}

# The VictoriaMetrics CRs stay after the switch, and MON-020 reports only the requested backend.
test_prometheus_backend if {
	result("mon_020", "prometheus-backend").value == "Prometheus"
	count(data.testdata.captured["prometheus-backend"].snapshot.kubernetes["operator.victoriametrics.com/v1beta1/vmagents"].items) > 0
}

test_denied_reads_are_limitations if {
	result("log_001", "denied").status == "limitation"
	result("log_002", "denied").status == "limitation"
}

test_missing_crds_are_limitations if {
	result("log_001", "no-crd").status == "limitation"
	result("mon_020", "no-crd").status == "limitation"
}

mon_050_entry(variant, monitor) := e if {
	some e in result("mon_050", variant).services
	e.monitor == monitor
}

# The demo monitors: plain, matchExpressions from another namespace, and a wrong port,
# one test per backend and monitor.
test_mon_050_plain_monitor_is_wired if mon_050_entry("vm-backend", "demo-app/demo").status == "ok"

test_mon_050_expression_monitor_from_another_namespace_is_wired if {
	mon_050_entry("vm-backend", "demo-app-other/demo-by-expression").status == "ok"
}

test_mon_050_wrong_port_on_victoriametrics if {
	mon_050_entry("vm-backend", "demo-app/demo-missing-port").value == "named port missing"
}

test_mon_050_wrong_port_on_prometheus if {
	mon_050_entry("prometheus-backend", "demo-app/demo-missing-port").value == "named port missing"
}

# The Kafka JMX monitor selects three broker Services and only kafka-1 has its port; the
# other two are not scrape targets, so they get no entry and no problem.
test_mon_050_kafka_selects_only_the_service_with_the_port if {
	entries := [e | some e in result("mon_050", "vm-backend").services; e.monitor == "kafka/kafka-service-monitor-jmx-exporter"]
	count(entries) == 1
	entries[0].name == "kafka-1"
	entries[0].status == "ok"
}

test_mon_050_denied_monitors if result("mon_050", "denied").status == "limitation"

trc_009(variant) := result("trc_009", variant)

# The real collector: --config sits in command, the ConfigMap is mounted as a directory.
test_trc_009_span_metrics if {
	trc_009("vm-backend").value == "span metrics"
	some e in trc_009("vm-backend").evidence
	e.field == "service.pipelines.traces"
	e.value == "jaeger,otlp,zipkin -> batch,tail_sampling -> otlp,spanmetrics"
}

# The same snapshot with the spanmetrics connector removed from the configuration.
custom_config := json.patch(snapshot("vm-backend"), [{
	"op": "replace",
	"path": sprintf("/kubernetes/v1~1configmaps/items/%d/data/otel.yaml", [otel_cm_index]),
	"value": "receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n",
}])

otel_cm_index := i if {
	some i, cm in snapshot("vm-backend").kubernetes["v1/configmaps"].items
	cm.metadata.name == "opentelemetry-collector-config"
}

test_trc_009_custom if {
	r := data.fleet.checks.trc_009.result with input as custom_config
	r.value == "custom"
	r.status == "recorded"
}

dangling_config := json.patch(custom_config, [{
	"op": "replace",
	"path": sprintf("/kubernetes/v1~1configmaps/items/%d/data/otel.yaml", [otel_cm_index]),
	"value": "receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {pipelines: {traces: {receivers: [otlp], exporters: [jaeger]}}}\n",
}])

test_trc_009_dangling_reference if {
	r := data.fleet.checks.trc_009.result with input as dangling_config
	r.status == "limitation"
	contains(r.reason, "traces.exporters: jaeger")
}
