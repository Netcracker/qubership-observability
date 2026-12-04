"""LOG-001, MON-050, and TRC-009 over snapshots built from the test cluster's real API
responses (the relevant cases of tests/captured_test.rego)."""

import unittest

from fleet.checks import log_001, mon_050, trc_009
from tests.fixtures import result, snapshot

CUSTOM = (
    "receivers: {otlp: {}}\n"
    "exporters: {otlp: {}}\n"
    "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
)
DANGLING = (
    "receivers: {otlp: {}}\n"
    "exporters: {otlp: {}}\n"
    "service: {pipelines: {traces: {receivers: [otlp], exporters: [jaeger]}}}\n"
)


def captured(check, variant):
    return result(check, snapshot("captured", variant))


def mon_050_entries(variant, monitor):
    return [e for e in captured(mon_050, variant)["services"] if e["monitor"] == monitor]


def with_otel_yaml(text):
    snap = snapshot("captured", "vm-backend")
    (cm,) = [
        cm
        for cm in snap["kubernetes"]["v1/configmaps"]["items"]
        if cm["metadata"]["name"] == "opentelemetry-collector-config"
    ]
    cm["data"]["otel.yaml"] = text
    return snap


class CapturedTest(unittest.TestCase):
    def test_vm_backend(self):
        self.assertEqual(captured(log_001, "vm-backend")["value"], "FluentD; FluentBit")

    def test_denied_reads_are_limitations(self):
        self.assertEqual(captured(log_001, "denied")["status"], "limitation")

    def test_missing_crds_are_limitations(self):
        self.assertEqual(captured(log_001, "no-crd")["status"], "limitation")

    # The demo monitors: plain, matchExpressions from another namespace, and a wrong port.
    # Each backend and monitor is a subtest, so one run reports every failing pair.
    def test_mon_050_demo_monitors(self):
        cases = [
            ("vm-backend", "demo-app/demo", "status", "ok"),
            ("vm-backend", "demo-app-other/demo-by-expression", "status", "ok"),
            ("vm-backend", "demo-app/demo-missing-port", "value", "named port missing"),
            ("prometheus-backend", "demo-app/demo-missing-port", "value", "named port missing"),
        ]
        for variant, monitor, field, expected in cases:
            with self.subTest(variant=variant, monitor=monitor):
                self.assertEqual([e[field] for e in mon_050_entries(variant, monitor)], [expected])

    # The Kafka JMX monitor selects three broker Services and only kafka-1 has its port; the
    # other two are not scrape targets, so they get no entry and no problem.
    def test_mon_050_kafka_selects_only_the_service_with_the_port(self):
        entries = mon_050_entries("vm-backend", "kafka/kafka-service-monitor-jmx-exporter")
        self.assertEqual([(e["name"], e["status"]) for e in entries], [("kafka-1", "ok")])

    def test_mon_050_denied_monitors(self):
        self.assertEqual(captured(mon_050, "denied")["status"], "limitation")

    # The real collector: --config sits in command, the ConfigMap is mounted as a directory.
    def test_trc_009_span_metrics(self):
        r = captured(trc_009, "vm-backend")
        self.assertEqual(r["value"], "span metrics")
        self.assertIn(
            {
                "field": "service.pipelines.traces",
                "value": "jaeger,otlp,zipkin -> batch,tail_sampling -> otlp,spanmetrics",
            },
            [{"field": e["field"], "value": e["value"]} for e in r["evidence"]],
        )

    # The same snapshot with the spanmetrics connector removed from the configuration.
    def test_trc_009_custom(self):
        r = result(trc_009, with_otel_yaml(CUSTOM))
        self.assertEqual((r["value"], r["status"]), ("custom", "recorded"))

    def test_trc_009_dangling_reference(self):
        r = result(trc_009, with_otel_yaml(DANGLING))
        self.assertEqual(r["status"], "limitation")
        self.assertIn("traces.exporters: jaeger", r["reason"])


if __name__ == "__main__":
    unittest.main()
