---
title: Log collector self-monitor
node: logging.logging.self-monitor
scope: cluster
values:
  - value: present
    status: ok
    when: The monitor has a configured job for each endpoint and the collector pods expose all scrape endpoint ports.
    meaning: The monitoring stack is configured to scrape the collector.
  - value: missing
    status: problem
    when: An installed collector has no matching monitor.
    meaning: The logging stack has no monitor for this collector.
  - value: partly wired
    status: problem
    when: A monitor has no configured job, selects no collector pod, or has an unmatched endpoint port.
    meaning: The collector monitor cannot supply all its configured metrics.
  - value: unknown
    status: limitation
    when: A required read, scrape configuration, or target selector is unavailable.
    meaning: The check cannot determine the collector monitor wiring.
  - value: not applicable
    status: not_applicable
    when: There is no LoggingService or it declares no FluentD or Fluent Bit collector.
    meaning: There is no collector self-monitor to check.
sources:
  - text: Component monitor templates and installation settings
    url: https://github.com/Netcracker/qubership-logging-operator/tree/v14.31.2/charts/qubership-logging-operator/templates
---

## What it checks

Check whether FluentD and Fluent Bit have a selected monitor with working pod port wiring. The collector metrics
help diagnose interrupted log delivery.

## How to check it

### 1. Find the collectors

```bash
kubectl --context <context> get loggingservices.logging.netcracker.com -A
```

The FluentD and Fluent Bit sections identify the installed collectors, including Fluent Bit HA.

### 2. Inspect the monitor

```bash
kubectl --context <context> -n <namespace> get podmonitors.monitoring.coreos.com \
  --field-selector metadata.name=<name> -o yaml
```

The logging chart names the PodMonitors `fluentd-pod-monitor` and `fluentbit-all-pods`. The check also looks
for a ServiceMonitor by the corresponding collector name.

### 3. Inspect the selected pods

```bash
kubectl --context <context> -n <namespace> get pods -o wide --show-labels
```

The generated VMAgent job names establish selection for each endpoint. The converted scrape object specifies
the Kubernetes target selector and endpoint ports. A ServiceMonitor reaches the pods through the selected
Service and its target ports.

## Limits

The check uses pod labels and declared container ports. Pod readiness and actual metrics delivery are outside its scope.
