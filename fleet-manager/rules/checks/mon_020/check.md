---
title: Requested and materialized backend
node: monitoring.operators.metrics-backend
scope: cluster
values:
  - value: VictoriaMetrics
    status: ok
    when: >-
      Step 2 requests VMAgent and VMSingle with Prometheus disabled or unset. Step 3 shows both VictoriaMetrics
      objects with the PlatformMonitoring as their controller.
    meaning: The operator created the agent that scrapes metrics and the storage that keeps them.
  - value: Prometheus
    status: ok
    when: >-
      Step 2 requests Prometheus alone, and step 4 shows a `Prometheus` whose controller is the PlatformMonitoring.
    meaning: The operator created Prometheus.
  - value: VMAgent missing
    status: problem
    when: >-
      Step 2 requests VMAgent without Prometheus, and step 3 finds no `VMAgent` controlled by the PlatformMonitoring.
    meaning: The operator created no agent for the installation, so nothing is set up to scrape metrics.
  - value: VMSingle missing
    status: problem
    when: >-
      Step 2 requests VMSingle without Prometheus. Step 3 finds no `VMSingle` controlled by the PlatformMonitoring,
      and it finds the VMAgent if step 2 also requests it.
    meaning: The operator created no storage for the installation, so nothing is set up to keep the metrics.
  - value: Prometheus missing
    status: problem
    when: >-
      Step 2 requests Prometheus alone, and step 4 finds no `Prometheus` controlled by the PlatformMonitoring.
    meaning: The operator created no Prometheus for the installation, so nothing is set up to scrape metrics.
  - value: VictoriaMetrics observed
    status: recorded
    when: >-
      Step 2 requests only VMAgent or only VMSingle, and step 3 finds that object. If step 2 requests neither
      backend, only step 3 finds objects controlled by the PlatformMonitoring.
    meaning: The installation owns a VictoriaMetrics object.
  - value: Prometheus observed
    status: recorded
    when: Step 2 asks for neither, and only step 4 finds an object controlled by the PlatformMonitoring.
    meaning: The installation owns a Prometheus object.
  - value: both backends observed
    status: recorded
    when: Step 2 asks for neither, and steps 3 and 4 each find objects controlled by the PlatformMonitoring.
    meaning: The installation owns objects of both backends.
  - value: no backend observed
    status: recorded
    when: Step 2 asks for neither, and steps 3 and 4 find no objects controlled by the PlatformMonitoring.
    meaning: The installation owns no backend objects of the kinds this check reads.
  - value: both backends requested
    status: recorded
    when: Step 2 shows Prometheus and at least one of VMAgent and VMSingle set to `true`.
    meaning: The installation explicitly requests both backends. The check gives both requests equal weight.
  - value: unknown
    status: limitation
    when: >-
      Step 1 shows several rows or a required list fails. An unsupported backend API gives this value only
      when the check needs it to verify an explicit request.
    meaning: The check cannot tell whether the backend objects exist. The reason names the cause.
  - value: not applicable
    status: not_applicable
    when: Step 1 shows no rows.
    meaning: There is no PlatformMonitoring object to check.
sources:
  - text: >-
      qubership-monitoring-operator, CreateResource, which sets the PlatformMonitoring as the controller of the objects
      it creates
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/v0.88.1/controllers/utils/common.go
---

## What it checks

Which metrics backend the monitoring installation asks for, VictoriaMetrics or Prometheus, and whether the operator
created its objects for this installation. Missing requested objects can leave metrics without a scraper or storage.

## How to check it

### 1. Find the PlatformMonitoring

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{" "}{.metadata.uid}{"\n"}{end}'
```

One row per installation with its namespace, name, and UID. Use its namespace and name in the following commands.

### 2. See which backend it asks for

```bash
kubectl --context <context> -n <namespace> get platformmonitorings.monitoring.netcracker.com <name> \
  -o jsonpath='{"VMAgent="}{.spec.victoriametrics.vmAgent.install}{"\nVMSingle="}{.spec.victoriametrics.vmSingle.install}{"\nPrometheus="}{.spec.prometheus.install}{"\n"}'
```

Each line shows one component's install flag. `true` requests the component, `false` disables it, and an empty
value means the flag is unset. When all three flags are false or unset, the check reports the backend objects it
finds and treats an unsupported backend API as having no objects of that kind.

### 3. VictoriaMetrics: find the agent and the storage

```bash
kubectl --context <context> -n <namespace> get vmagents.operator.victoriametrics.com,vmsingles.operator.victoriametrics.com \
  -o jsonpath='{range .items[*]}{.kind}{" "}{.metadata.name}{" "}{.metadata.ownerReferences[?(@.controller==true)].kind}{"/"}{.metadata.ownerReferences[?(@.controller==true)].name}{" "}{.metadata.ownerReferences[?(@.controller==true)].uid}{"\n"}{end}'
```

Each line shows the backend's kind and name, followed by its controller's kind, name, and UID. A matching controller
has kind `PlatformMonitoring` and the name and UID from step 1.

### 4. Prometheus: find the Prometheus object

```bash
kubectl --context <context> -n <namespace> get prometheuses.monitoring.coreos.com \
  -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.metadata.ownerReferences[?(@.controller==true)].kind}{"/"}{.metadata.ownerReferences[?(@.controller==true)].name}{" "}{.metadata.ownerReferences[?(@.controller==true)].uid}{"\n"}{end}'
```

Each line shows a Prometheus name followed by its controller's kind, name, and UID. Match the controller as in step 3.

## Limits

The check reads configuration only: it shows that the backend objects exist, not that their pods are ready or that
metrics arrive. When the installation requests one backend, the verdict depends on the requested objects.
