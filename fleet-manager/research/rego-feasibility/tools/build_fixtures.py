#!/usr/bin/env python3
"""Build rule inputs (snapshots) for the MVP checks from rendered Qubership charts.

Until the test cluster delivers real API responses (docs/tasks/T002), the custom
resources and operator objects come from `helm template` of the Qubership charts,
and the objects an operator creates at run time (VMAgent, VMSingle, Prometheus,
Node) are written by hand in the shape their CRDs and the Kubernetes API define.

Usage:
  build_fixtures.py <monitoring-chart-dir> <logging-chart-dir> <output-dir>

Writes <output-dir>/<check>/<case>/data.json, each holding {"snapshot": {...}}.
OPA loads them as data.testdata["<check>"]["<case>"].snapshot.
"""

import copy
import json
import pathlib
import subprocess
import sys

import yaml


def render(chart, namespace, *sets):
    args = ["helm", "template", "release", chart, "-n", namespace]
    for s in sets:
        args += ["--set", s]
    out = subprocess.run(args, check=True, capture_output=True, text=True).stdout
    docs = [d for d in yaml.safe_load_all(out) if d]
    for d in docs:
        d.setdefault("metadata", {})["namespace"] = namespace
    return docs


def pick(docs, kind, name=None):
    for d in docs:
        if d["kind"] == kind and (name is None or d["metadata"]["name"] == name):
            return d
    raise KeyError(f"{kind} {name} not rendered")


def as_item(obj):
    """Return a copy of obj shaped as a list item, which the API sends without kind or apiVersion."""
    item = copy.deepcopy(obj)
    item.pop("kind", None)
    item.pop("apiVersion", None)
    item["metadata"].setdefault("uid", f"uid-{item['metadata']['name']}")
    return item


def ok(*objs):
    return {"outcome": "ok", "items": [as_item(o) for o in objs]}


def denied():
    return {"outcome": "forbidden", "items": []}


def unsupported():
    return {"outcome": "unsupported", "items": []}


def node(runtime):
    return {
        "metadata": {"name": "worker-1", "labels": {"kubernetes.io/hostname": "worker-1"}},
        "status": {"nodeInfo": {"containerRuntimeVersion": runtime, "kubeletVersion": "v1.35.0"}},
    }


def cr(name, namespace, owner_kind="PlatformMonitoring"):
    return {
        "metadata": {
            "name": name,
            "namespace": namespace,
            "ownerReferences": [{"kind": owner_kind, "name": "platformmonitoring", "controller": True}],
        },
        "spec": {},
    }


LS = "logging.netcracker.com/v1/loggingservices"
NODES = "v1/nodes"
PM = "monitoring.netcracker.com/v1/platformmonitorings"
VMAGENT = "operator.victoriametrics.com/v1beta1/vmagents"
VMSINGLE = "operator.victoriametrics.com/v1beta1/vmsingles"
PROM = "monitoring.coreos.com/v1/prometheuses"
DEPLOY = "apps/v1/deployments"
PODMON = "monitoring.coreos.com/v1/podmonitors"


def logging_cases(chart):
    def ls(*sets):
        return pick(render(chart, "logging", *sets), "LoggingService")

    fluentd = ls()
    fluentbit = ls("fluentd.install=false", "fluentbit.install=true")
    fluentbit_ha = ls("fluentd.install=false", "fluentbit.install=true", "fluentbit.aggregator.install=true")
    both = ls("fluentbit.install=true")
    fluentd_ha = ls("fluentbit.install=true", "fluentbit.aggregator.install=true")
    no_collector = ls("fluentd.install=false")
    fd_off = ls("fluentd.containerLogging=false")
    fb_off = ls("fluentd.install=false", "fluentbit.install=true", "fluentbit.containerLogging=false")
    mixed = ls("fluentbit.install=true", "fluentbit.containerLogging=false")
    containerd = ok(node("containerd://2.1.4"))
    odd_runtime = ok(node("kata://3.2.0"))

    log001 = {
        "fluentd": {LS: ok(fluentd)},
        "fluentbit": {LS: ok(fluentbit)},
        "fluentbit-ha": {LS: ok(fluentbit_ha)},
        "fluentd-and-fluentbit": {LS: ok(both)},
        "fluentd-and-fluentbit-ha": {LS: ok(fluentd_ha)},
        "no-collector-section": {LS: ok(no_collector)},
        "no-loggingservice": {LS: ok()},
        "two-loggingservices": {
            LS: ok(
                fluentd,
                {
                    **copy.deepcopy(fluentbit),
                    "metadata": {**fluentbit["metadata"], "name": "logging-2", "namespace": "logging-2"},
                },
            )
        },
        "denied": {LS: denied()},
        "no-crd": {LS: unsupported()},
    }
    log002 = {
        "fluentd-on": {LS: ok(fluentd), NODES: containerd},
        "fluentd-off": {LS: ok(fd_off), NODES: containerd},
        "fluentbit-on": {LS: ok(fluentbit), NODES: containerd},
        "fluentbit-off": {LS: ok(fb_off), NODES: containerd},
        "fluentbit-odd-runtime": {LS: ok(fluentbit), NODES: odd_runtime},
        "fluentbit-nodes-denied": {LS: ok(fluentbit), NODES: denied()},
        "mixed": {LS: ok(mixed), NODES: containerd},
        "no-collector": {LS: ok(no_collector), NODES: containerd},
        "denied": {LS: denied(), NODES: containerd},
    }
    return {"log-001": log001, "log-002": log002}


def monitoring_cases(chart):
    ns = "monitoring"
    vm_docs = render(chart, ns)
    pm_vm = pick(vm_docs, "PlatformMonitoring")
    prom_docs = render(
        chart,
        ns,
        "prometheus.install=true",
        "victoriametrics.vmOperator.install=false",
        "victoriametrics.vmAgent.install=false",
        "victoriametrics.vmSingle.install=false",
    )
    pm_prom = pick(prom_docs, "PlatformMonitoring")
    deploy = pick(vm_docs, "Deployment", "monitoring-operator")
    podmon = pick(vm_docs, "PodMonitor", "monitoring-operator")

    bad_selector = copy.deepcopy(podmon)
    bad_selector["spec"]["selector"] = {"matchLabels": {"app.kubernetes.io/name": "renamed-operator"}}
    bad_port = copy.deepcopy(podmon)
    for e in bad_port["spec"]["podMetricsEndpoints"]:
        e["port"] = "metrics"
    expr_selector = copy.deepcopy(podmon)
    expr_selector["spec"]["selector"] = {
        "matchExpressions": [{"key": "app.kubernetes.io/name", "operator": "In", "values": ["monitoring-operator"]}]
    }

    vmagent, vmsingle, prom = cr("k8s", ns), cr("k8s", ns), cr("k8s", ns)

    mon020 = {
        "vm-materialized": {PM: ok(pm_vm), VMAGENT: ok(vmagent), VMSINGLE: ok(vmsingle), PROM: unsupported()},
        "vm-vmagent-missing": {PM: ok(pm_vm), VMAGENT: ok(), VMSINGLE: ok(vmsingle), PROM: unsupported()},
        "vm-vmsingle-missing": {PM: ok(pm_vm), VMAGENT: ok(vmagent), VMSINGLE: ok(), PROM: unsupported()},
        "vm-crd-missing": {PM: ok(pm_vm), VMAGENT: unsupported(), VMSINGLE: unsupported(), PROM: unsupported()},
        "prometheus-materialized": {PM: ok(pm_prom), VMAGENT: unsupported(), VMSINGLE: unsupported(), PROM: ok(prom)},
        "prometheus-missing": {PM: ok(pm_prom), VMAGENT: unsupported(), VMSINGLE: unsupported(), PROM: ok()},
        "no-platformmonitoring": {PM: ok(), VMAGENT: unsupported(), VMSINGLE: unsupported(), PROM: unsupported()},
        "denied": {PM: denied(), VMAGENT: ok(vmagent), VMSINGLE: ok(vmsingle), PROM: unsupported()},
        "vmagent-denied": {PM: ok(pm_vm), VMAGENT: denied(), VMSINGLE: ok(vmsingle), PROM: unsupported()},
    }
    mon010 = {
        "present": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: ok(podmon)},
        "missing": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: ok()},
        "selector-mismatch": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: ok(bad_selector)},
        "port-mismatch": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: ok(bad_port)},
        "match-expressions": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: ok(expr_selector)},
        "podmonitor-denied": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: denied()},
        "no-crd": {PM: ok(pm_vm), DEPLOY: ok(deploy), PODMON: unsupported()},
        "no-operator-deployment": {PM: ok(pm_vm), DEPLOY: ok(), PODMON: ok(podmon)},
        "no-platformmonitoring": {PM: ok(), DEPLOY: ok(deploy), PODMON: ok(podmon)},
    }
    return {"mon-020": mon020, "mon-010": mon010}


def main():
    mon_chart, log_chart, out = sys.argv[1], sys.argv[2], pathlib.Path(sys.argv[3])
    cases = {**logging_cases(log_chart), **monitoring_cases(mon_chart)}
    for check, by_case in cases.items():
        for case, reads in by_case.items():
            path = out / check / case
            path.mkdir(parents=True, exist_ok=True)
            snapshot = {"cluster": f"fixture-{check}-{case}", "kubernetes": reads}
            (path / "data.json").write_text(json.dumps({"snapshot": snapshot}, indent=1, sort_keys=True) + "\n")
    print(f"wrote {sum(len(v) for v in cases.values())} snapshots under {out}")


if __name__ == "__main__":
    main()
