"""Named input snapshots for the differential run: the repository's fixtures, the
patched TRC-009 snapshots of captured_test.rego, the property snapshots, and
mutants of the captured snapshots that exercise branches no fixture reaches."""

import copy
import glob
import json
import os

REPO = os.environ.get(
    "REGO_DIR",
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "rego-feasibility"),
)
TESTDATA = os.path.join(REPO, "testdata")

CUSTOM_YAML = (
    "receivers: {otlp: {}}\n"
    "exporters: {otlp: {}}\n"
    "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
)
DANGLING_YAML = (
    "receivers: {otlp: {}}\n"
    "exporters: {otlp: {}}\n"
    "service: {pipelines: {traces: {receivers: [otlp], exporters: [jaeger]}}}\n"
)

LS = "logging.netcracker.com/v1/loggingservices"
PM = "monitoring.netcracker.com/v1/platformmonitorings"
SM = "monitoring.coreos.com/v1/servicemonitors"
SVC = "v1/services"
EPS = "discovery.k8s.io/v1/endpointslices"
NS = "v1/namespaces"
PROM = "monitoring.coreos.com/v1/prometheuses"
VMA = "operator.victoriametrics.com/v1beta1/vmagents"
VMSS = "operator.victoriametrics.com/v1beta1/vmservicescrapes"
DEP = "apps/v1/deployments"
CM = "v1/configmaps"


def fixtures():
    out = {}
    for path in sorted(glob.glob(os.path.join(TESTDATA, "*", "*", "data.json"))):
        group, case = path.split(os.sep)[-3:-1]
        with open(path) as f:
            out[f"{group}/{case}"] = json.load(f)["snapshot"]
    return out


def all_resources(fx):
    return sorted({r for snap in fx.values() for r in snap["kubernetes"]})


def snapshot_where(resources, outcome):
    return {"cluster": f"all-{outcome}", "kubernetes": {r: {"outcome": outcome, "items": []} for r in resources}}


def with_otel_yaml(snap, text):
    s = copy.deepcopy(snap)
    for cm in s["kubernetes"][CM]["items"]:
        if cm["metadata"]["name"] == "opentelemetry-collector-config":
            cm["data"]["otel.yaml"] = text
    return s


# --- Mutants -----------------------------------------------------------------------

DELETE = object()


def set_path(obj, path, value):
    *head, last = path
    for k in head:
        if isinstance(obj, dict):
            obj = obj.setdefault(k, {})
        else:
            obj = obj[k]
    if value is DELETE:
        if isinstance(obj, dict):
            obj.pop(last, None)
    else:
        obj[last] = value


def mutate(snap, resource, pick, path, value):
    """A copy of snap with path set to value in every item of resource that pick accepts."""
    s = copy.deepcopy(snap)
    for i, item in enumerate(s["kubernetes"][resource]["items"]):
        if pick(i, item):
            set_path(item, path, value if value is DELETE else copy.deepcopy(value))
    return s


def name_is(name):
    return lambda i, item: item["metadata"]["name"] == name


def every(i, item):
    return True


def first(i, item):
    return i == 0


def otel(i, item):
    return item["metadata"].get("labels", {}).get("app.kubernetes.io/part-of") == "open-telemetry-collector"


BAD_EXPR = {"matchExpressions": [{"key": "x", "operator": "Gt", "values": ["1"]}]}
NO_MATCH = {"matchLabels": {"no-such": "label"}}

FIELD_VALUES = [DELETE, None, {}, [], "", False]


# Controller references to another PlatformMonitoring, by name and by uid.
OTHER_OWNER = [
    {"apiVersion": "monitoring.netcracker.com/v1", "kind": "PlatformMonitoring", "name": "other", "controller": True}
]
OTHER_UID = [
    {
        "apiVersion": "monitoring.netcracker.com/v1",
        "kind": "PlatformMonitoring",
        "name": "platformmonitoring",
        "uid": "another-uid",
        "controller": True,
    }
]


def mutants(fx):
    out = {}
    vm, prom = fx["captured/vm-backend"], fx["captured/prometheus-backend"]
    bases = {"vm": vm, "prom": prom}

    # Read outcomes, one resource at a time.
    for bname, base in bases.items():
        for r in sorted(base["kubernetes"]):
            for outcome in ("forbidden", "unsupported", "failed"):
                s = copy.deepcopy(base)
                s["kubernetes"][r] = {"outcome": outcome, "items": []}
                out[f"{bname}/outcome/{r}={outcome}"] = s
            s = copy.deepcopy(base)
            del s["kubernetes"][r]
            out[f"{bname}/outcome/{r}=absent"] = s
            s = copy.deepcopy(base)
            del s["kubernetes"][r]["items"]
            out[f"{bname}/outcome/{r}=ok-without-items"] = s

    # LoggingService fields.
    for case in ("log-001/fluentbit", "log-001/fluentbit-ha", "log-001/fluentd-and-fluentbit"):
        base = fx[case]
        for path in (
            ["spec"],
            ["spec", "fluentd"],
            ["spec", "fluentbit"],
            ["spec", "fluentbit", "aggregator"],
            ["spec", "fluentbit", "aggregator", "install"],
            ["metadata", "namespace"],
        ):
            for v in FIELD_VALUES + [True, 1, "true"]:
                out[f"{case}/{'.'.join(path)}={json.dumps(v) if v is not DELETE else 'DELETE'}"] = mutate(
                    base, LS, every, path, v
                )

    # Backend selection, PlatformMonitoring, monitors, Services, EndpointSlices.
    field_cases = [
        (PM, every, ["spec", "victoriametrics"], FIELD_VALUES),
        (PM, every, ["spec", "victoriametrics", "vmOperator", "install"], [DELETE, None, False, "true"]),
        (PM, every, ["spec", "victoriametrics", "vmOperator", "image"], [DELETE, None, ""]),
        (PM, every, ["spec", "prometheus", "install"], [True, None]),
        (VMA, every, ["spec"], FIELD_VALUES),
        (VMA, every, ["metadata", "ownerReferences"], [DELETE, None, [], OTHER_OWNER, OTHER_UID]),
        (PROM, every, ["metadata", "ownerReferences"], [DELETE, None, [], OTHER_OWNER, OTHER_UID]),
        (VMA, every, ["spec", "selectAllByDefault"], [True, False, None, "true"]),
        (VMA, every, ["spec", "serviceScrapeSelector"], [DELETE, None, {}, BAD_EXPR, NO_MATCH]),
        (VMA, every, ["spec", "serviceScrapeNamespaceSelector"], [DELETE, None, {}, BAD_EXPR, NO_MATCH]),
        (PROM, every, ["spec"], FIELD_VALUES),
        (PROM, every, ["spec", "serviceMonitorSelector"], [DELETE, None, {}, BAD_EXPR, NO_MATCH]),
        (PROM, every, ["spec", "serviceMonitorNamespaceSelector"], [DELETE, None, {}, BAD_EXPR, NO_MATCH]),
        (VMSS, name_is("demo"), ["metadata", "name"], ["renamed"]),
        (VMSS, name_is("demo"), ["metadata", "labels"], [DELETE, None, {}]),
        (NS, every, ["metadata", "labels"], [DELETE, None]),
        (
            SM,
            name_is("demo"),
            ["spec", "selector"],
            FIELD_VALUES
            + [
                BAD_EXPR,
                NO_MATCH,
                {"matchExpressions": None},
                {"matchLabels": None},
                {"matchExpressions": [{"key": "app", "operator": "Exists", "values": None}]},
                {"matchExpressions": [{"key": "app", "operator": "In"}]},
            ],
        ),
        (
            SM,
            name_is("demo"),
            ["spec", "namespaceSelector"],
            FIELD_VALUES
            + [
                {"any": True},
                {"any": False},
                {"matchNames": []},
                {"matchNames": None},
                {"any": False, "matchNames": ["demo-app"]},
                {"matchNames": ["kafka"]},
            ],
        ),
        (
            SM,
            name_is("demo"),
            ["spec", "endpoints"],
            FIELD_VALUES + [[{"targetPort": 8080}], [{"port": ""}], [{"port": "http"}, {"port": "nope"}]],
        ),
        (SM, name_is("demo"), ["metadata", "labels"], [DELETE, None]),
        (SM, every, ["spec", "endpoints"], [[{"port": "metrics"}]]),
        (SM, name_is("demo"), ["spec"], [DELETE, None, {}]),
        (SVC, name_is("demo"), ["spec", "ports"], FIELD_VALUES + [[{"port": 80}], [{"name": "", "port": 80}]]),
        (SVC, name_is("demo"), ["metadata", "labels"], [DELETE, None, {"app": "demo", "": ""}]),
        (SVC, name_is("demo"), ["spec"], [DELETE, None]),
        (EPS, every, ["endpoints"], [DELETE, None, []]),
        (EPS, every, ["ports"], [DELETE, None, []]),
        (EPS, every, ["metadata", "labels"], [DELETE, None]),
    ]
    for resource, pick, path, values in field_cases:
        for bname, base in bases.items():
            if not base["kubernetes"][resource]["items"]:
                continue
            for v in values:
                key = f"{bname}/{resource}/{'.'.join(path)}={'DELETE' if v is DELETE else json.dumps(v)}"
                out[key] = mutate(base, resource, pick, path, v)

    # VMAgent with neither selector: selectAllByDefault decides.
    for v in (True, False, None, DELETE, "true"):
        s = mutate(vm, VMA, every, ["spec", "serviceScrapeSelector"], DELETE)
        s = mutate(s, VMA, every, ["spec", "serviceScrapeNamespaceSelector"], DELETE)
        out[f"vm/{VMA}/no-selectors/selectAllByDefault={'DELETE' if v is DELETE else json.dumps(v)}"] = mutate(
            s, VMA, every, ["spec", "selectAllByDefault"], v
        )

    # Endpoint readiness on every slice of the demo Service.
    for v in (False, None, DELETE, "true"):
        s = copy.deepcopy(vm)
        for sl in s["kubernetes"][EPS]["items"]:
            for e in sl.get("endpoints") or []:
                set_path(e, ["conditions", "ready"], v)
        out[f"vm/{EPS}/endpoints[].conditions.ready={'DELETE' if v is DELETE else json.dumps(v)}"] = s

    # The OpenTelemetry collector Deployment.
    def container_case(name, fn):
        s = copy.deepcopy(vm)
        for d in s["kubernetes"][DEP]["items"]:
            if otel(0, d):
                fn(d, d["spec"]["template"]["spec"]["containers"][0])
        out[f"vm/{DEP}/{name}"] = s

    container_case("args-null", lambda d, c: c.update(args=None))
    container_case("command-null", lambda d, c: c.update(command=None))
    container_case("config-last", lambda d, c: c.update(command=["/app/qubership-otec", "--config"]))
    container_case(
        "config-equals-in-args",
        lambda d, c: c.update(command=["/app/qubership-otec"], args=["--config=/conf/otel.yaml"]),
    )
    container_case("config-twice-same", lambda d, c: c.update(args=["--config", "/conf/otel.yaml"]))
    container_case("config-twice-different", lambda d, c: c.update(args=["--config", "/conf/other.yaml"]))
    container_case("no-config", lambda d, c: c.update(command=["/app/qubership-otec"]))
    container_case("int-arg", lambda d, c: c.update(args=[1]))
    container_case("volumemounts-null", lambda d, c: c.update(volumeMounts=None))
    container_case(
        "mount-root-too",
        lambda d, c: c["volumeMounts"].append({"mountPath": "/", "name": "opentelemetry-collector-vol"}),
    )
    container_case("mount-double-slash", lambda d, c: c["volumeMounts"][0].update(mountPath="/conf//"))
    container_case("mount-no-slash", lambda d, c: c["volumeMounts"][0].update(mountPath="/conf"))
    container_case(
        "volume-secret",
        lambda d, c: d["spec"]["template"]["spec"].update(
            volumes=[{"name": "opentelemetry-collector-vol", "secret": {"secretName": "otel"}}]
        ),
    )
    container_case(
        "volume-emptydir",
        lambda d, c: d["spec"]["template"]["spec"].update(
            volumes=[{"name": "opentelemetry-collector-vol", "emptyDir": {}}]
        ),
    )
    container_case("volume-missing", lambda d, c: d["spec"]["template"]["spec"].update(volumes=[]))
    container_case("volumes-null", lambda d, c: d["spec"]["template"]["spec"].update(volumes=None))
    container_case(
        "items-mapping",
        lambda d, c: d["spec"]["template"]["spec"]["volumes"][0]["configMap"].update(
            items=[{"key": "otel.yaml", "path": "renamed.yaml"}]
        )
        or c.update(command=["x", "--config", "/conf/renamed.yaml"]),
    )
    container_case(
        "items-unlisted",
        lambda d, c: d["spec"]["template"]["spec"]["volumes"][0]["configMap"].update(
            items=[{"key": "other", "path": "other.yaml"}]
        ),
    )
    container_case(
        "configmap-name-wrong",
        lambda d, c: d["spec"]["template"]["spec"]["volumes"][0]["configMap"].update(name="nope"),
    )
    container_case(
        "second-container-without-config",
        lambda d, c: d["spec"]["template"]["spec"]["containers"].insert(0, {"name": "side"}),
    )
    container_case(
        "second-container-emptydir-config",
        lambda d, c: (
            d["spec"]["template"]["spec"]["containers"].insert(
                0,
                {
                    "name": "side",
                    "args": ["--config", "/tmp/x.yaml"],
                    "volumeMounts": [{"mountPath": "/tmp", "name": "tmp"}],
                },
            ),
            d["spec"]["template"]["spec"]["volumes"].append({"name": "tmp", "emptyDir": {}}),
        ),
    )
    container_case("labels-removed", lambda d, c: d["metadata"].pop("labels"))
    s = copy.deepcopy(vm)
    dep = next(d for d in s["kubernetes"][DEP]["items"] if otel(0, d))
    twin = copy.deepcopy(dep)
    twin["metadata"]["name"] += "-2"
    s["kubernetes"][DEP]["items"].append(twin)
    out[f"vm/{DEP}/two-collectors"] = s
    s = copy.deepcopy(vm)
    for cm in s["kubernetes"][CM]["items"]:
        cm.pop("data", None)
    out[f"vm/{CM}/data-removed"] = s

    # The configuration text.
    texts = {
        "empty": "",
        "null": "null",
        "list": "- a\n- b\n",
        "scalar": "hello\n",
        "invalid": "receivers: [\n",
        "tab-indent": "receivers:\n\totlp: {}\n",
        "duplicate-key": (
            "receivers: {otlp: {}}\n"
            "receivers: {jaeger: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "multi-document": CUSTOM_YAML + "---\nfoo: 1\n",
        "connectors-null": (
            "connectors:\n"
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "spanmetrics-null-body": (
            "connectors:\n"
            "  spanmetrics:\n"
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [spanmetrics]}, "
            "metrics: {receivers: [spanmetrics], exporters: [otlp]}}}\n"
        ),
        "sentry-null-body": (
            "receivers:\n"
            "  sentryreceiver:\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [sentryreceiver], exporters: [otlp]}}}\n"
        ),
        "receivers-null": (
            "receivers:\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "pipelines-null": "receivers: {otlp: {}}\nservice: {pipelines: }\n",
        "pipeline-null": "receivers: {otlp: {}}\nservice: {pipelines: {traces: }}\n",
        "pipeline-receivers-null": (
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: , exporters: [otlp]}}}\n"
        ),
        "int-ref": (
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [1], exporters: [otlp]}}}\n"
        ),
        "int-key": (
            "receivers: {1: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [1], exporters: [otlp]}}}\n"
        ),
        "bool-key-on": (
            "receivers: {on: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [on], exporters: [otlp]}}}\n"
        ),
        "pipelines-unsorted": (
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {zeta: {receivers: [otlp], exporters: [otlp]}, "
            "alpha: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "date-value": (
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
            "started: 2026-01-01\n"
        ),
        "anchors": (
            "x: &r {otlp: {}}\n"
            "receivers: *r\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "non-ascii-dangling": (
            'receivers: {otlp: {}}\n'
            'exporters: {otlp: {}}\n'
            'service: {pipelines: {traces: {receivers: [otlp], exporters: ["jäger", "b\\"q"]}}}\n'
        ),
        "connectors-null-and-dangling": (
            "connectors:\n"
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp, jaeger], exporters: [otlp, zipkin]}}}\n"
        ),
        "receivers-empty-map-and-dangling": (
            "connectors: {}\n"
            "receivers: {}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "no-pipelines": "receivers: {otlp: {}}\nexporters: {otlp: {}}\nservice: {}\n",
        "pipeline-without-exporters": (
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp]}}}\n"
        ),
        "sentry-unwired": (
            "receivers: {otlp: {}, sentryreceiver: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "spanmetrics-unwired": (
            "connectors: {spanmetrics: {}}\n"
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp]}}}\n"
        ),
        "spanmetrics-one-side": (
            "connectors: {spanmetrics: {}}\n"
            "receivers: {otlp: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [otlp], exporters: [otlp, spanmetrics]}}}\n"
        ),
        "both-markers": (
            "connectors: {spanmetrics: {}}\n"
            "receivers: {sentryreceiver: {}}\n"
            "exporters: {otlp: {}}\n"
            "service: {pipelines: {traces: {receivers: [sentryreceiver], exporters: [otlp, spanmetrics]}, "
            "metrics: {receivers: [spanmetrics], exporters: [otlp]}}}\n"
        ),
        "custom": CUSTOM_YAML,
        "dangling": DANGLING_YAML,
    }
    for name, text in texts.items():
        out[f"vm/otel.yaml/{name}"] = with_otel_yaml(vm, text)
    return out


def all_cases():
    fx = fixtures()
    cases = dict(fx)
    vm = fx["captured/vm-backend"]
    cases["captured/vm-backend+custom"] = with_otel_yaml(vm, CUSTOM_YAML)
    cases["captured/vm-backend+dangling"] = with_otel_yaml(vm, DANGLING_YAML)
    resources = all_resources(fx)
    for outcome in ("forbidden", "unsupported", "failed"):
        cases[f"property/all-{outcome}"] = snapshot_where(resources, outcome)
    cases.update({f"mutant/{k}": v for k, v in mutants(fx).items()})
    return cases
