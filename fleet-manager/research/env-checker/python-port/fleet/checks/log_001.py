"""LOG-001 Installed collectors (port of checks/log_001.rego)."""

from fleet.lib import logging
from fleet.lib.kubernetes import evidence

CHECK = "LOG-001"
NEEDS = [logging.LOGGINGSERVICES]

LS = logging.LOGGINGSERVICES

VALUE_OF = {"FluentD": "present", "FluentBit": "present", "FluentBit HA": True}

FIELD_OF = {
    "FluentD": "spec.fluentd",
    "FluentBit": "spec.fluentbit",
    "FluentBit HA": "spec.fluentbit.aggregator.install",
}


def result(snap):
    if not snap.readable(LS):
        return snap.limitation_for(LS)
    items = snap.items(LS)
    # No LoggingService anywhere: the Qubership logging operator manages no collector.
    if not items:
        return {"status": "problem", "value": "none", "reason": "no LoggingService object in the cluster"}
    # Several LoggingService objects: the catalog defines no value per installation.
    if len(items) > 1:
        return {
            "status": "limitation",
            "value": "unknown",
            "reason": f"{len(items)} LoggingService objects; LOG-001 reports one installation",
        }
    return one(items[0])


def one(svc):
    cs = logging.collectors(svc)
    if not cs:
        return {
            "status": "problem",
            "value": "none",
            "reason": "the LoggingService has neither a fluentd nor a fluentbit section",
            "evidence": [evidence(LS, svc, "spec.fluentd, spec.fluentbit", "absent")],
        }
    return {
        "status": "ok",
        "value": "; ".join(cs),
        "evidence": [evidence(LS, svc, FIELD_OF[c], VALUE_OF[c]) for c in cs],
    }
