"""Facts about the Qubership monitoring installation (port of lib/monitoring.rego).

The predicates copy PlatformMonitoring IsInstall() and its in-memory defaulting
from qubership-monitoring-operator api/v1/platformmonitoring_types.go.
"""

PLATFORMMONITORINGS = "monitoring.netcracker.com/v1/platformmonitorings"


def the_installation(snap):
    """The one PlatformMonitoring of the cluster; None when there is none or several."""
    if not snap.readable(PLATFORMMONITORINGS):
        return None
    items = snap.items(PLATFORMMONITORINGS)
    return items[0] if len(items) == 1 else None


def _spec(pm):
    return pm.get("spec") or {}


def prometheus_flag(pm):
    """Prometheus.IsInstall: install must be explicitly true."""
    return (_spec(pm).get("prometheus") or {}).get("install") is True


def vm_component(pm, name):
    """VmOperator/VmAgent/VmSingle.IsInstall: install unset or true, and an image set."""
    c = (_spec(pm).get("victoriametrics") or {}).get(name)
    if not isinstance(c, dict):
        return False
    install = c.get("install")
    image = c.get("image")
    # A null install or image is unset, as the operator's pointer fields read it.
    return (True if install is None else install) is True and (image or "") != ""


def vm_requested(pm):
    return vm_component(pm, "vmOperator")


def prometheus_requested(pm):
    """When both stacks are requested, the operator turns Prometheus off in memory."""
    return prometheus_flag(pm) and not vm_requested(pm)
