"""Whether the active metrics backend selects a ServiceMonitor (port of lib/scrape.rego).

The answer is a dict with "state": "selected", "unselected", or "unknown", and a
"reason".

Prometheus selects ServiceMonitors itself. A null serviceMonitorSelector selects no
monitor and an empty one selects every monitor; a null
serviceMonitorNamespaceSelector limits the search to the Prometheus namespace and an
empty one allows every namespace.

VMAgent selects VMServiceScrape objects, which the VictoriaMetrics operator converts
from ServiceMonitors under the same namespace and name. With both selectors null,
selectAllByDefault decides between all and none; a selector with a null namespace
selector searches the VMAgent namespace only.
"""

from fleet.lib import monitoring as mon
from fleet.lib import selectors
from fleet.lib.kubernetes import labels

NAMESPACES = "v1/namespaces"
PROMETHEUSES = "monitoring.coreos.com/v1/prometheuses"
VMAGENTS = "operator.victoriametrics.com/v1beta1/vmagents"
VMSERVICESCRAPES = "operator.victoriametrics.com/v1beta1/vmservicescrapes"

BACKEND_RESOURCE = {"prometheus": PROMETHEUSES, "vm": VMAGENTS}


def unknown(reason):
    return {"state": "unknown", "reason": reason}


def _state(selected, reason_if_not):
    return {"state": "selected", "reason": ""} if selected else {"state": "unselected", "reason": reason_if_not}


def backend(pm):
    if mon.prometheus_requested(pm):
        return "prometheus"
    if mon.vm_requested(pm):
        return "vm"
    return None


def selection(snap, sm):
    if not snap.readable(mon.PLATFORMMONITORINGS):
        return unknown(snap.reason(mon.PLATFORMMONITORINGS))
    pm = mon.the_installation(snap)
    if pm is None:
        return unknown("no single PlatformMonitoring")
    b = backend(pm)
    if b is None:
        return unknown("PlatformMonitoring requests no backend")
    resource = BACKEND_RESOURCE[b]
    if not snap.readable(resource):
        return unknown(snap.reason(resource))
    crs = mon.owned(snap, pm, resource)
    if len(crs) != 1:
        meta = pm["metadata"]
        return unknown(f"no single {resource} owned by PlatformMonitoring {meta['namespace']}/{meta['name']}")
    cr = crs[0]
    # An absent or null spec is empty, so the operator's defaults decide.
    spec = cr.get("spec")
    if spec is None:
        spec = {}
    if not isinstance(spec, dict):
        return unknown(
            f"{resource} {cr['metadata']['namespace']}/{cr['metadata']['name']} has a spec that is not an object"
        )
    if b == "prometheus":
        return prometheus_selection(snap, cr, spec, sm)
    return vm_selection(snap, cr, spec, sm)


def prometheus_selection(snap, prom, spec, sm):
    ns_state = namespace_state(snap, prom, spec.get("serviceMonitorNamespaceSelector"), sm["metadata"]["namespace"])
    return combine(ns_state, label_state(spec.get("serviceMonitorSelector"), sm, null_means_all=False))


def vm_selection(snap, agent, spec, sm):
    if not snap.readable(VMSERVICESCRAPES):
        return unknown(snap.reason(VMSERVICESCRAPES))
    ns, name = sm["metadata"]["namespace"], sm["metadata"]["name"]
    scrape = next((s for s in snap.items_in(VMSERVICESCRAPES, ns) if s["metadata"]["name"] == name), None)
    if scrape is None:
        return unknown(f"no VMServiceScrape {ns}/{name} converted from the ServiceMonitor")
    sel = spec.get("serviceScrapeSelector")
    nsel = spec.get("serviceScrapeNamespaceSelector")
    if sel is None and nsel is None:
        all_default = spec.get("selectAllByDefault")
        if all_default is None:
            all_default = False
        if not isinstance(all_default, bool):
            meta = agent["metadata"]
            return unknown(f"selectAllByDefault of VMAgent {meta['namespace']}/{meta['name']} is not a boolean")
        if all_default:
            return {"state": "selected", "reason": "selectAllByDefault with no selectors"}
        return {"state": "unselected", "reason": "no selectors and selectAllByDefault is false"}
    ns_state = namespace_state(snap, agent, nsel, scrape["metadata"]["namespace"])
    return combine(ns_state, label_state(sel, scrape, null_means_all=True))


def target_namespace(monitor, ns):
    """Whether a ServiceMonitor or PodMonitor scrapes targets in namespace ns.

    It reads spec.namespaceSelector as prometheus-operator's
    getNamespacesFromNamespaceSelector (pkg/prometheus/promcfg.go) does: any selects every
    namespace, matchNames lists them, and an absent, null, or empty matchNames means the
    monitor's own namespace.
    """
    spec = monitor.get("spec")
    nsel = (spec.get("namespaceSelector") if isinstance(spec, dict) else None) or {}
    if nsel.get("any") is True:
        return True
    if ns in (nsel.get("matchNames") or []):
        return True
    return not nsel.get("matchNames") and ns == monitor["metadata"]["namespace"]


def namespace_state(snap, backend_obj, nsel, ns):
    if nsel is None:
        own = backend_obj["metadata"]["namespace"]
        return _state(ns == own, f"namespace {ns} is not the backend namespace {own}")
    if not selectors.valid(nsel):
        return unknown("namespace selector is invalid")
    if not snap.readable(NAMESPACES):
        return unknown(snap.reason(NAMESPACES))
    namespace_labels = {n["metadata"]["name"]: labels(n) for n in snap.items(NAMESPACES)}
    selected = selectors.matches(nsel, namespace_labels.get(ns, {}))
    return _state(selected, f"namespace {ns} is excluded by the namespace selector")


def label_state(sel, obj, null_means_all):
    """A null object selector selects nothing, unless null means "all" for this backend."""
    if sel is None:
        return _state(null_means_all, "the backend's monitor selector is null")
    if not selectors.valid(sel):
        return unknown("monitor selector is invalid")
    selected = selectors.matches(sel, labels(obj))
    return _state(selected, "the monitor's labels do not match the backend's monitor selector")


def combine(a, b):
    return a if a["state"] != "selected" else b
