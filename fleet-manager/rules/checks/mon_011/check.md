---
title: VictoriaMetrics operator self-monitor
node: monitoring.operators.metrics-backend
scope: cluster
values:
  - value: present
    status: ok
    when: The operator monitor has a configured job for each endpoint and selects operator pods with matching ports.
    meaning: VMAgent has a scrape job for the operator.
  - value: paused
    status: disabled
    when: The operator or its generated ServiceMonitor is explicitly disabled within an installed operator section.
    meaning: The installation has paused reconciliation or disabled self-monitor creation.
  - value: missing
    status: problem
    when: The monitor is absent, unselected, or cannot reach the operator pods on its configured ports.
    meaning: The expected operator scrape is missing or incomplete.
  - value: unknown
    status: limitation
    when: A required read, scrape configuration, or target selector is unavailable.
    meaning: The check cannot determine the operator monitor wiring.
  - value: not applicable
    status: not_applicable
    when: There is no PlatformMonitoring with the VictoriaMetrics operator installed.
    meaning: There is no VictoriaMetrics operator self-monitor to check.
sources:
  - text: Component monitor templates and installation settings
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/v0.88.0/controllers/victoriametrics/vmoperator/reconciler.go
---

## What it checks

Check whether VMAgent is configured to scrape the VictoriaMetrics operator. Operator metrics help diagnose
failures to turn new monitor resources into scrape configuration.

## How to check it

### 1. Read the operator settings

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A
```

The `spec.victoriametrics.vmOperator` section holds the operator settings. Set `paused: true` to pause all
operator resource reconciliation, or `serviceMonitor.install: false` to disable the generated ServiceMonitor.

### 2. Inspect the operator scrape

```bash
kubectl --context <context> -n <namespace> get servicemonitors.monitoring.coreos.com \
  --field-selector metadata.name=<name> -o yaml
```

The check looks for the generated `<namespace>-victoriametrics-operator` name or `victoriametrics-operator`
in the PodMonitor, ServiceMonitor, VMPodScrape, and VMServiceScrape APIs. The job list establishes selection.

### 3. Inspect the operator pods

```bash
kubectl --context <context> -n <namespace> get pods -l app.kubernetes.io/name=victoriametrics-operator
```

The monitor selector and ports must lead to the operator pods.

## Limits

The check covers pod selection and port wiring. Pod readiness and scrape success are outside its scope.
