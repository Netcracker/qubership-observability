"""Facts about the Qubership monitoring installation (port of lib/monitoring.rego).

The PlatformMonitoring object, which backend it requests, and the objects the operator
created for it.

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


def owned(snap, pm, resource):
    """The objects of a kind that the operator created for the installation.

    They are in its namespace and carry a controller reference to the PlatformMonitoring,
    as CreateResource in controllers/utils/common.go sets it. A reference that carries a
    uid must carry the installation's.
    """
    namespace = pm["metadata"]["namespace"]
    return [o for o in snap.items_in(resource, namespace) if _owned_by(o, pm)]


def _owned_by(obj, pm):
    uid = pm["metadata"].get("uid") or ""
    for ref in obj["metadata"].get("ownerReferences") or []:
        if (
            ref.get("controller") is True
            and ref.get("kind") == "PlatformMonitoring"
            and ref.get("name") == pm["metadata"]["name"]
            and (uid if ref.get("uid") is None else ref["uid"]) == uid
        ):
            return True
    return False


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
