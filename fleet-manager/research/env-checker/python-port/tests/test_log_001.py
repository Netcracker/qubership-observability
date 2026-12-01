import unittest

from fleet.checks import log_001
from tests.fixtures import result, snapshot


def value_of(case):
    return result(log_001, snapshot("log-001", case))["value"]


def status_of(case):
    return result(log_001, snapshot("log-001", case))["status"]


class Log001Test(unittest.TestCase):
    def test_fluentd(self):
        self.assertEqual(value_of("fluentd"), "FluentD")

    def test_fluentbit(self):
        self.assertEqual(value_of("fluentbit"), "FluentBit")

    def test_fluentbit_ha(self):
        self.assertEqual(value_of("fluentbit-ha"), "FluentBit HA")

    def test_fluentd_and_fluentbit(self):
        self.assertEqual(value_of("fluentd-and-fluentbit"), "FluentD; FluentBit")

    # Not in the catalog's value list; see the feasibility notes.
    def test_fluentd_and_fluentbit_ha(self):
        self.assertEqual(value_of("fluentd-and-fluentbit-ha"), "FluentD; FluentBit HA")

    def test_no_collector_section(self):
        self.assertEqual(value_of("no-collector-section"), "none")
        self.assertEqual(status_of("no-collector-section"), "problem")

    def test_no_loggingservice(self):
        self.assertEqual(value_of("no-loggingservice"), "none")

    def test_two_loggingservices_is_a_limitation(self):
        self.assertEqual(status_of("two-loggingservices"), "limitation")

    def test_denied(self):
        r = result(log_001, snapshot("log-001", "denied"))
        self.assertEqual(r["status"], "limitation")
        self.assertEqual(r["reason"], "access denied (HTTP 403) when listing logging.netcracker.com/v1/loggingservices")

    def test_no_crd(self):
        self.assertEqual(status_of("no-crd"), "limitation")

    def test_evidence_names_the_field(self):
        evidence = result(log_001, snapshot("log-001", "fluentbit-ha"))["evidence"]
        self.assertIn(("spec.fluentbit.aggregator.install", "logging"), [(e["field"], e["name"]) for e in evidence])


if __name__ == "__main__":
    unittest.main()
