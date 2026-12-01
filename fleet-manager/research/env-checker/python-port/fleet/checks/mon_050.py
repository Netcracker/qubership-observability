"""MON-050 ServiceMonitor wiring (port of checks/mon_050.rego).

One entry per ServiceMonitor and scrape target Service, or per ServiceMonitor that
selects no Service. The chain: the active backend selects the monitor
(lib/scrape.py); the monitor's namespaceSelector and selector select the Service;
every endpoint port names a Service port; an EndpointSlice of the Service has a
ready endpoint on that port. The cluster result is the worst entry.
"""

from fleet.lib import scrape, selectors
from fleet.lib.fmt import rego_set
from fleet.lib.kubernetes import defined, labels

CHECK = "MON-050"
SERVICEMONITORS = "monitoring.coreos.com/v1/servicemonitors"
SERVICES = "v1/services"
ENDPOINTSLICES = "discovery.k8s.io/v1/endpointslices"
NEEDS = [
    "monitoring.netcracker.com/v1/platformmonitorings",
    SERVICEMONITORS,
    SERVICES,
    ENDPOINTSLICES,
    scrape.NAMESPACES,
    scrape.PROMETHEUSES,
    scrape.VMAGENTS,
    scrape.VMSERVICESCRAPES,
]

OK_VALUE = "selected and structurally wired"
RANK = {"problem": 3, "limitation": 2, "ok": 1}


def result(snap):
    if not snap.readable(SERVICEMONITORS):
        return snap.limitation_for(SERVICEMONITORS)
    if not snap.readable(SERVICES):
        return snap.limitation_for(SERVICES)
    monitors = snap.items(SERVICEMONITORS)
    if not monitors:
        return {"status": "not_applicable", "value": "not applicable", "reason": "no ServiceMonitor in the cluster"}
    entries = [e for sm in monitors for e in monitor_entries(snap, sm)]
    worst = worst_entry(entries)
    return {"status": worst["status"], "value": worst["value"], "services": entries}


# --- Which Services a monitor selects ------------------------------------------------


def monitor_entries(snap, sm):
    """Entries for one monitor.

    A Service without the endpoint ports is not a scrape target: the backend builds
    targets only from selected Services that have the named port. Such a Service is
    left out, and "named port missing" is reported only when no selected Service has
    the ports.
    """
    header = {"namespace": sm["metadata"]["namespace"], "name": "", "monitor": monitor_id(sm)}
    if not selectors.valid(_spec(sm).get("selector")):
        return [{**header, "status": "limitation", "value": "unknown", "reason": "the monitor's selector is invalid"}]
    selected = selected_services(snap, sm)
    if not selected:
        return [
            {
                **header,
                "status": "problem",
                "value": "no selected service",
                "reason": "the monitor's namespaceSelector and selector match no Service",
            }
        ]
    wired = [svc for svc in selected if not missing_ports(sm, svc)]
    return [entry(snap, sm, svc) for svc in (wired or selected)]


def selected_services(snap, sm):
    return [
        svc
        for svc in snap.items(SERVICES)
        if target_namespace(sm, svc["metadata"]["namespace"]) and selectors.matches(_spec(sm)["selector"], labels(svc))
    ]


def target_namespace(sm, ns):
    """namespaceSelector, as prometheus-operator's getNamespacesFromNamespaceSelector
    (pkg/prometheus/promcfg.go) reads it: any selects every namespace, matchNames lists
    them, and an absent, null, or empty matchNames means the monitor's own namespace."""
    nsel = _spec(sm).get("namespaceSelector") or {}
    if nsel.get("any") is True:
        return True
    if ns in (nsel.get("matchNames") or []):
        return True
    return nsel.get("any") is not True and not nsel.get("matchNames") and ns == sm["metadata"]["namespace"]


# --- One monitor and one Service -------------------------------------------------------


def entry(snap, sm, svc):
    return {
        "namespace": svc["metadata"]["namespace"],
        "name": svc["metadata"]["name"],
        "monitor": monitor_id(sm),
        **verdict(snap, sm, svc),
    }


def verdict(snap, sm, svc):
    sel = scrape.selection(snap, sm)
    if sel["state"] == "unknown":
        return {"status": "limitation", "value": "unknown", "reason": sel["reason"]}
    if sel["state"] == "unselected":
        return {"status": "problem", "value": "monitor unselected", "reason": sel["reason"]}
    if any(not defined(ep, "port") for ep in _endpoints(sm)):
        return {
            "status": "limitation",
            "value": "unknown",
            "reason": "an endpoint uses targetPort, which this rule does not evaluate",
        }
    missing = missing_ports(sm, svc)
    if missing:
        return {
            "status": "problem",
            "value": "named port missing",
            "reason": f"ports {rego_set(missing)} are not named ports of the Service",
        }
    if not snap.readable(ENDPOINTSLICES):
        return snap.limitation_for(ENDPOINTSLICES)
    not_ready = endpoint_ports(sm) - ready_ports(snap, svc)
    if not_ready:
        return {
            "status": "problem",
            "value": "no ready endpoint",
            "reason": f"no ready endpoint on ports {rego_set(not_ready)}",
        }
    return {"status": "ok", "value": OK_VALUE}


def _spec(sm):
    return sm.get("spec") or {}


def _endpoints(sm):
    return _spec(sm).get("endpoints") or []


def endpoint_ports(sm):
    return {ep["port"] for ep in _endpoints(sm) if defined(ep, "port")}


def service_port_names(svc):
    return {p["name"] for p in (svc.get("spec") or {}).get("ports") or [] if p.get("name")}


def missing_ports(sm, svc):
    return endpoint_ports(sm) - service_port_names(svc)


def ready_ports(snap, svc):
    """A port is ready when an EndpointSlice of the Service lists it and has a ready endpoint."""
    ports = set()
    for sl in snap.items_in(ENDPOINTSLICES, svc["metadata"]["namespace"]):
        if labels(sl).get("kubernetes.io/service-name") != svc["metadata"]["name"]:
            continue
        if any(_ready(e) for e in sl.get("endpoints") or []):
            ports |= {p["name"] for p in sl.get("ports") or [] if "name" in p}
    return ports


def _ready(endpoint):
    """The EndpointSlice API reference: a nil ready condition is to be read as true."""
    ready = (endpoint.get("conditions") or {}).get("ready")
    return ready is True or ready is None


def monitor_id(sm):
    return f"{sm['metadata']['namespace']}/{sm['metadata']['name']}"


# --- The cluster result ------------------------------------------------------------


def worst_entry(entries):
    top = max(RANK[e["status"]] for e in entries)
    return next(e for e in entries if RANK[e["status"]] == top)
