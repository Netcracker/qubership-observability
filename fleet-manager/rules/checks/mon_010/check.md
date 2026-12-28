---
title: Monitoring operator self-monitor
node: monitoring.operators.monitoring-operator
scope: cluster
values:
  - value: present
    status: ok
    when: >-
      Step 3 selects the namespace of step 2. Every label on line 2 of step 3 matches a pod label in step 2.
      Step 3 lists at least one endpoint. Each endpoint that names or numbers a port matches a port in step 2.
    meaning: A PodMonitor named after the operator selects the operator's pods on a port they expose.
  - value: missing
    status: problem
    when: Step 3 says `NotFound`.
    meaning: No PodMonitor is configured for the operator, so a failing or stuck operator is not visible in the metrics.
  - value: selector mismatch
    status: problem
    when: >-
      Step 3 does not select the namespace of step 2, lists no endpoints, specifies a label that is absent or has a
      different value in step 2, or specifies an endpoint port that does not match a port in step 2.
    meaning: The PodMonitor exists but selects no port of the operator's pods.
  - value: unknown
    status: limitation
    when: Step 2 shows zero or several Deployments, step 1 lists several PlatformMonitoring objects, a required read
      fails, or the selector uses `matchExpressions`.
    meaning: The check cannot tell whether a PodMonitor selects the operator. The reason names the cause.
  - value: not applicable
    status: not_applicable
    when: Step 1 succeeds and lists no PlatformMonitoring objects.
    meaning: There is no PlatformMonitoring object to check.
sources:
  - text: qubership-monitoring-operator, chart values monitoringOperator.podMonitor
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/main/charts/qubership-monitoring-operator/values.yaml
  - text: operator PodMonitor template
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/main/charts/qubership-monitoring-operator/templates/operator/podmonitor.yaml
---

## What it checks

Whether a PodMonitor is configured to scrape the monitoring operator's own metrics: a PodMonitor named after the
operator must select the operator's namespace and pods, on a port they expose. Without it, a failing or stuck operator
is not visible in the metrics it manages for everyone else.

## How to check it

### 1. Identify the PlatformMonitoring installation

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\n"}{end}'
```

One line per PlatformMonitoring object with its namespace and name.

### 2. Find the operator Deployment

```bash
kubectl --context <context> -n <namespace> get deployments.apps \
  -l app.kubernetes.io/component=qubership-monitoring-operator \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{.spec.template.metadata.labels}{"\n"}{.spec.template.spec.containers[*].ports}{"\n"}{end}'
```

If the report leaves `<namespace>` in the command, use the namespace from “Identify the PlatformMonitoring
installation.” The operator is found by its label, because its name can differ.
Line 1 is its name, line 2 its pod labels, and line 3 its container ports, each with a `name` and a `containerPort`
number.

### 3. Read the operator's PodMonitor

```bash
kubectl --context <context> -n <namespace> get podmonitors.monitoring.coreos.com <name> \
  -o jsonpath='{.spec.namespaceSelector.any}{" "}{.spec.namespaceSelector.matchNames}{"\n"}{.spec.selector}{"\n"}{range .spec.podMetricsEndpoints[*]}{.port}{" "}{.portNumber}{" "}{.targetPort}{"\n"}{end}'
```

`<name>` is the PodMonitor's name, which the chart sets to the operator's name from step 2.

Line 1 is `.spec.namespaceSelector.any`, then `.spec.namespaceSelector.matchNames`. When it starts with `true`, the
PodMonitor scrapes every namespace; otherwise it scrapes the namespaces listed, or its own namespace when none are. Line
2 is the selector. Each further line is one endpoint, and the port it scrapes is the first that is set: `port` (a name),
`portNumber`, or `targetPort` (a name or a number). An endpoint with none of them scrapes every port.

## Limits

The objects this check reads do not carry `monitoringOperator.podMonitor.install`. The check reports a PodMonitor
turned off on purpose as `missing`. To confirm that choice on a Helm-managed installation, inspect the release values.
The check cannot establish backend selection, pod readiness, or scrape success.
