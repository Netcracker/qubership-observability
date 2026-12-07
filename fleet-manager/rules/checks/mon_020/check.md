---
title: Requested and materialized backend
node: monitoring.operators.metrics-backend
scope: cluster
values:
  - value: VictoriaMetrics
    status: ok
    when: >-
      Step 2 asks for VictoriaMetrics, and step 3 shows a `VMAgent` and a `VMSingle` whose controller is the
      PlatformMonitoring.
    meaning: The operator created the agent that scrapes metrics and the storage that keeps them.
  - value: Prometheus
    status: ok
    when: Step 2 asks for Prometheus, and step 4 shows a `Prometheus` whose controller is the PlatformMonitoring.
    meaning: The operator created Prometheus.
  - value: VMAgent missing
    status: problem
    when: Step 2 asks for VictoriaMetrics, and step 3 shows no `VMAgent` whose controller is the PlatformMonitoring.
    meaning: The operator created no agent for the installation, so nothing is set up to scrape metrics.
  - value: VMSingle missing
    status: problem
    when: >-
      Step 2 asks for VictoriaMetrics, step 3 shows the `VMAgent`, and no `VMSingle` whose controller is the
      PlatformMonitoring.
    meaning: The operator created no storage for the installation, so nothing is set up to keep the metrics.
  - value: Prometheus missing
    status: problem
    when: Step 2 asks for Prometheus, and step 4 shows no `Prometheus` whose controller is the PlatformMonitoring.
    meaning: The operator created no Prometheus for the installation, so nothing is set up to scrape metrics.
  - value: no backend requested
    status: problem
    when: Step 2 asks for neither.
    meaning: The installation requests no metrics backend.
  - value: unknown
    status: limitation
    when: Step 1 shows several rows, a step is denied, or step 3 says the resource type does not exist.
    meaning: The check cannot tell whether the backend objects exist. The reason names the cause.
  - value: not applicable
    status: not_applicable
    when: Step 1 shows no rows.
    meaning: The Qubership monitoring operator is not installed.
sources:
  - text: qubership-monitoring-operator, IsInstall() of Prometheus and the VictoriaMetrics components
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/main/api/v1/platformmonitoring_types.go
  - text: >-
      qubership-monitoring-operator, CreateResource, which sets the PlatformMonitoring as the controller of the objects
      it creates
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/main/controllers/utils/common.go
---

## What it checks

Which metrics backend the monitoring installation asks for, VictoriaMetrics or Prometheus, and whether the operator
created its objects for this installation. If the backend objects are missing, no metrics are scraped or stored, even
though the operator runs.

## How to check it

### 1. Find the PlatformMonitoring

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A
```

One row per installation; its namespace and name are the `<namespace>` and `<name>` below.

### 2. See which backend it asks for

```bash
kubectl --context <context> -n <namespace> get platformmonitorings.monitoring.netcracker.com <name> \
  -o jsonpath='{.spec.victoriametrics.vmOperator.install}{" "}{.spec.victoriametrics.vmOperator.image}{"\n"}{.spec.prometheus.install}{"\n"}'
```

Line 1 with an image and without `false` asks for VictoriaMetrics. Otherwise line 2 `true` asks for Prometheus. When
both are asked for, the operator keeps VictoriaMetrics and turns Prometheus off.

### 3. VictoriaMetrics: find the agent and the storage

```bash
kubectl --context <context> -n <namespace> get vmagents.operator.victoriametrics.com,vmsingles.operator.victoriametrics.com \
  -o jsonpath='{range .items[*]}{.kind}{" "}{.metadata.name}{" "}{.metadata.ownerReferences[?(@.controller==true)].kind}{"/"}{.metadata.ownerReferences[?(@.controller==true)].name}{"\n"}{end}'
```

One line per `VMAgent` and `VMSingle`: its kind, its name, and the kind and name of its controller. The operator
creates them with the PlatformMonitoring as the controller, `PlatformMonitoring/<name>`; an object with another
controller, or none, belongs to something else.

### 4. Prometheus: find the Prometheus object

```bash
kubectl --context <context> -n <namespace> get prometheuses.monitoring.coreos.com \
  -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.metadata.ownerReferences[?(@.controller==true)].kind}{"/"}{.metadata.ownerReferences[?(@.controller==true)].name}{"\n"}{end}'
```

One line per Prometheus: its name, and the kind and name of its controller, as in step 3.

## Limits

The check reads configuration only: it shows that the backend objects exist, not that their pods are ready or that
metrics arrive. A backend left running after a switch, such as a VMAgent after moving to Prometheus, is not reported.
