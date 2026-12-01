"""TRC-009 Active configuration and pipelines (port of checks/trc_009.rego).

Follows the Qubership OpenTelemetry collector's --config argument to the volume
mount, the ConfigMap, and the key that hold its configuration, parses the YAML,
resolves every pipeline reference, and names the installation mode by the
component that mode generates, once a pipeline uses it (see mode). A configuration with
no pipeline that has a receiver and an exporter is "no pipeline".
"""

import json
import re

import yaml

from fleet.lib.fmt import rego_set
from fleet.lib.kubernetes import RuleConflict, labels
from fleet.lib.kubernetes import evidence as k8s_evidence

CHECK = "TRC-009"
DEPLOYMENTS = "apps/v1/deployments"
CONFIGMAPS = "v1/configmaps"
NEEDS = [DEPLOYMENTS, CONFIGMAPS]

KINDS = ("receivers", "processors", "exporters")
STATUS_OF = {"span metrics": "ok", "Sentry envelopes": "ok", "custom": "recorded"}


def limitation(reason):
    return {"status": "limitation", "value": "unknown", "reason": reason}


def result(snap):
    if not snap.readable(DEPLOYMENTS):
        return snap.limitation_for(DEPLOYMENTS)
    collectors = [
        d for d in snap.items(DEPLOYMENTS) if labels(d).get("app.kubernetes.io/part-of") == "open-telemetry-collector"
    ]
    if not collectors:
        return {
            "status": "not_applicable",
            "value": "not applicable",
            "reason": "no Qubership OpenTelemetry collector Deployment",
        }
    if len(collectors) > 1:
        return limitation(f"{len(collectors)} collector Deployments; TRC-009 reports one")
    return from_collector(snap, collectors[0])


# --- Where the configuration lives ---------------------------------------------------


def _one(values, what):
    """The single distinct value, None for none; Rego raises a conflict for several."""
    distinct = []
    for v in values:
        if v not in distinct:
            distinct.append(v)
    if len(distinct) > 1:
        raise RuleConflict(what)
    return distinct[0] if distinct else None


def config_path(c):
    """The --config value, from command and args together: "--config <path>" or "--config=<path>"."""
    argv = (c.get("command") or []) + (c.get("args") or [])
    spaced = _one((argv[i + 1] for i, a in enumerate(argv[:-1]) if a == "--config"), "--config")
    if spaced is not None:
        return spaced
    return _one((a[len("--config="):] for a in argv if isinstance(a, str) and a.startswith("--config=")), "--config=")


def source(d, c, path):
    """The volume mounted at a directory that contains the path, and the path inside it."""
    volumes = d["spec"]["template"]["spec"].get("volumes") or []
    found = []
    for m in c.get("volumeMounts") or []:
        mount_dir = m["mountPath"].removesuffix("/")
        if path.startswith(mount_dir + "/"):
            found += [(v, path[len(mount_dir) + 1:]) for v in volumes if v["name"] == m["name"]]
    return _one(found, "volume mount")


def configmap_key(volume, rel):
    """The ConfigMap key behind a relative path.

    A volume with items projects only the listed keys, each at its path; an absent,
    null, or empty items list projects every key under its own name. None when items
    list no key at that path.
    """
    items = volume["configMap"].get("items") or []
    for item in items:
        if item["path"] == rel:
            return item["key"]
    return None if items else rel


def from_collector(snap, d):
    """The rule reads the configuration only when exactly one container has a --config argument."""
    with_config = [
        (c, path) for c in d["spec"]["template"]["spec"]["containers"] if (path := config_path(c)) is not None
    ]
    if not with_config:
        return limitation("the collector container has no --config argument")
    if len(with_config) > 1:
        ns, name = d["metadata"]["namespace"], d["metadata"]["name"]
        return limitation(
            f"{len(with_config)} containers of Deployment {ns}/{name} have a --config argument; " "TRC-009 reads one"
        )
    c, path = with_config[0]
    return from_path(snap, d, c, path)


def from_path(snap, d, c, path):
    found = source(d, c, path)
    if found is None:
        return limitation(f"no volume mount contains {path}")
    volume, rel = found
    if "secret" in volume:
        return limitation(f"the configuration is in Secret {volume['secret']['secretName']}, which is not read")
    if "configMap" in volume:
        name = volume["configMap"]["name"]
        key = configmap_key(volume, rel)
        if key is None:
            return {
                "status": "problem",
                "value": "missing",
                "reason": f"volume {volume['name']} projects no key of ConfigMap {name} to {rel}",
            }
        return from_configmap(snap, d, path, name, key)
    # The type of a volume is the key beside its name, such as emptyDir or hostPath.
    types = ", ".join(sorted(k for k in volume if k != "name"))
    return limitation(f"the configuration is in the {types} volume {volume['name']}, which the rule cannot read")


# --- Reading and parsing the configuration ----------------------------------------------


def from_configmap(snap, d, path, name, key):
    if not snap.readable(CONFIGMAPS):
        return snap.limitation_for(CONFIGMAPS)
    ns = d["metadata"]["namespace"]
    text = text_of(snap, ns, name, key)
    if text is None:
        return {
            "status": "problem",
            "value": "missing",
            "reason": f"ConfigMap {ns}/{name} with key {key}, mounted for {path}, does not exist",
        }
    try:
        cfg = parse_yaml(text)
    except yaml.YAMLError:
        return limitation(f"ConfigMap {name} key {key} is not valid YAML")
    return judge(d, path, name, key, cfg if isinstance(cfg, dict) else {})


class _Yaml12Loader(yaml.SafeLoader):
    """PyYAML with YAML 1.2 booleans, as OPA and the collector parse: on, yes, off are strings."""


_Yaml12Loader.yaml_implicit_resolvers = {
    first: [(tag, rx) for tag, rx in resolvers if tag != "tag:yaml.org,2002:bool"]
    for first, resolvers in yaml.SafeLoader.yaml_implicit_resolvers.items()
}
_Yaml12Loader.add_implicit_resolver(
    "tag:yaml.org,2002:bool", re.compile(r"^(?:true|True|TRUE|false|False|FALSE)$"), list("tTfF")
)


def parse_yaml(text):
    """The first YAML document as JSON data: string keys, dates as strings (as OPA's yaml.unmarshal)."""
    first = next(yaml.load_all(text, Loader=_Yaml12Loader), None)
    return json.loads(json.dumps(first, default=str))


def text_of(snap, ns, name, key):
    for cm in snap.items_in(CONFIGMAPS, ns):
        if cm["metadata"]["name"] == name:
            return (cm.get("data") or {}).get(key)
    return None


# --- Judging the configuration ----------------------------------------------------------


def judge(d, path, name, key, cfg):
    dangling_refs = dangling(cfg)
    if dangling_refs:
        return limitation(f"pipelines reference undeclared components: {rego_set(dangling_refs)}")
    # The collector refuses to start without a pipeline that has a receiver and an exporter.
    if not usable_pipelines(cfg):
        return {
            "status": "problem",
            "value": "no pipeline",
            "reason": "service.pipelines has no pipeline with a receiver and an exporter",
            "evidence": evidence(d, path, name, key, cfg),
        }
    m = mode(cfg)
    return {"status": STATUS_OF[m], "value": m, "evidence": evidence(d, path, name, key, cfg)}


def _keys(cfg, section):
    value = cfg.get(section)
    return set(value) if isinstance(value, dict) else set()


def declared(cfg, kind):
    """A pipeline's receivers and exporters may be connectors; its processors may not."""
    if kind == "processors":
        return _keys(cfg, "processors")
    return _keys(cfg, kind) | _keys(cfg, "connectors")


def _pipelines(cfg):
    service = cfg.get("service")
    pipelines = service.get("pipelines") if isinstance(service, dict) else None
    return pipelines if isinstance(pipelines, dict) else {}


def _refs(pipe, kind):
    """A pipeline's references of one kind; a null or absent list is empty."""
    refs = pipe.get(kind) if isinstance(pipe, dict) else None
    return refs if refs is not None else []


def usable_pipelines(cfg):
    """The pipelines with at least one receiver and one exporter."""
    return {
        p: pipe
        for p, pipe in _pipelines(cfg).items()
        if len(_refs(pipe, "receivers")) > 0 and len(_refs(pipe, "exporters")) > 0
    }


def used(cfg, kind):
    """The components that usable pipelines reference as receivers or as exporters."""
    return {ref for pipe in usable_pipelines(cfg).values() for ref in pipe[kind]}


def dangling(cfg):
    out = set()
    for p, pipe in _pipelines(cfg).items():
        if not isinstance(pipe, dict):
            continue
        for kind in KINDS:
            for ref in pipe.get(kind) or []:
                if ref not in declared(cfg, kind):
                    out.add(f"{p}.{kind}: {ref}")
    return out


def mode(cfg):
    """The installation mode, by the marker component that mode generates.

    The markers come from templates/metrics_collector_config.yaml of the collector's
    chart and are checked in this order:

    1. "Sentry envelopes": receivers has the key sentryreceiver, and a usable pipeline
       lists sentryreceiver in its receivers (SENTRY_ENVELOPES_PROCESSING mode).
    2. "span metrics": connectors has the key spanmetrics, a usable pipeline lists it in
       its exporters, and a usable pipeline lists it in its receivers
       (SPAN_METRICS_PROCESSOR mode).
    3. "custom": neither marker is wired; a CONFIG_MAP replaces the whole file.

    The chart never writes both markers, so a configuration with both wired is a custom
    one, and the first step reports it as Sentry envelopes. The keys are matched exactly:
    a named instance such as spanmetrics/extra is not a marker.
    """
    if "sentryreceiver" in _keys(cfg, "receivers") and "sentryreceiver" in used(cfg, "receivers"):
        return "Sentry envelopes"
    if (
        "spanmetrics" in _keys(cfg, "connectors")
        and "spanmetrics" in used(cfg, "exporters")
        and "spanmetrics" in used(cfg, "receivers")
    ):
        return "span metrics"
    return "custom"


def pipeline_text(pipe):
    """A pipeline that is null or not a mapping reads as empty, so it stays in the evidence."""
    pipe = pipe if isinstance(pipe, dict) else {}
    return " -> ".join(",".join(map(str, pipe.get(kind) or [])) for kind in KINDS)


def evidence(d, path, name, key, cfg):
    ns = d["metadata"]["namespace"]
    out = [
        k8s_evidence(DEPLOYMENTS, d, "spec.template.spec.containers[].command, args: --config", path),
        {
            "resource": CONFIGMAPS,
            "namespace": ns,
            "name": name,
            "field": f"data[{json.dumps(key, ensure_ascii=False)}]",
            "value": "parsed",
        },
    ]
    # Rego iterates object keys in sorted order, so the evidence lists pipelines by name.
    pipelines = _pipelines(cfg)
    for p in sorted(pipelines):
        out.append(
            {
                "resource": CONFIGMAPS,
                "namespace": ns,
                "name": name,
                "field": f"service.pipelines.{p}",
                "value": pipeline_text(pipelines[p]),
            }
        )
    return out
