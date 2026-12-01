"""Facts about the Qubership logging installation (port of lib/logging.rego)."""

from fleet.lib.kubernetes import defined as _present

LOGGINGSERVICES = "logging.netcracker.com/v1/loggingservices"

SECTION = {"FluentD": "fluentd", "FluentBit": "fluentbit", "FluentBit HA": "fluentbit"}


def collectors(svc):
    """The collectors whose CR section is rendered, in catalog order."""
    spec = svc.get("spec")
    names = []
    if _present(spec, "fluentd"):
        names.append("FluentD")
    if _present(spec, "fluentbit"):
        aggregator = spec["fluentbit"].get("aggregator") if isinstance(spec["fluentbit"], dict) else None
        install = aggregator.get("install") if isinstance(aggregator, dict) else None
        if install is True:
            names.append("FluentBit HA")
        elif install is None or install is False:
            names.append("FluentBit")
    return names
