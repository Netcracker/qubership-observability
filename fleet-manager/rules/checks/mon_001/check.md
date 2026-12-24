---
title: Logging Operator self-monitor
node: monitoring.operators.logging-operator
scope: cluster
values:
  - value: present
    status: ok
    when: >-
      Both the PodMonitor and converted scrape select operator pods with matching ports, and VMAgent has the jobs.
      The converted scrape references the current PodMonitor.
    meaning: VMAgent is configured to scrape the Logging Operator.
  - value: skipped
    status: disabled
    when: The operator container sets SKIP_METRICS_SERVICE to true.
    meaning: The operator skips creating its PodMonitor at startup.
  - value: monitor missing
    status: problem
    when: Self-monitor creation is enabled and the expected PodMonitor is absent.
    meaning: The operator has no PodMonitor under its expected name.
  - value: port mismatch
    status: problem
    when: An endpoint port is absent from the selected Logging Operator pods.
    meaning: The monitor or its converted scrape refers to a port the selected operator pods do not declare.
  - value: no operator pod selected
    status: problem
    when: The PodMonitor or its converted scrape selects no pod from the operator Deployment.
    meaning: The scrape has no Logging Operator pod target.
  - value: job missing
    status: problem
    when: A PodMonitor endpoint has no job in readable VMAgent configuration.
    meaning: VMAgent lacks a generated scrape job for the operator endpoint.
  - value: conversion owner mismatch
    status: problem
    when: The selected VMPodScrape lacks a controller reference to the current PodMonitor.
    meaning: The scrape configuration points to an object whose ownership does not match the source monitor.
  - value: unknown
    status: limitation
    when: A required read, setting, conversion, selector, or endpoint cannot be verified.
    meaning: The reason identifies the evidence needed to determine self-monitor wiring.
  - value: not applicable
    status: not_applicable
    when: No logging-operator Deployment exists.
    meaning: There is no Logging Operator self-monitor to check.
sources:
  - text: Logging Operator startup checks SKIP_METRICS_SERVICE
    url: "https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/\
      internal/manager/manager.go#L139"
  - text: Logging Operator builds the PodMonitor endpoint
    url: "https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/\
      internal/utils/service-monitor.go#L53"
  - text: Logging Operator Deployment declares the metrics port
    url: "https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/\
      charts/qubership-logging-operator/templates/operator/deployment.yaml#L98"
---

## What it checks

This check looks for the Logging Operator's own metrics configuration. Those metrics help diagnose problems in the
operator itself. MON-001 checks its startup switch and expected PodMonitor. MON-051 checks the wiring of every
PodMonitor that exists, including this one.

## How to check it

### 1. Find the Deployment and its startup switch

```bash
kubectl --context <context> get deployments.apps -A --field-selector metadata.name=logging-operator \
  -o 'jsonpath={range .items[*]}{.metadata.namespace}{"\t"}'\
'{.spec.template.spec.containers[?(@.name=="operator")].env[?(@.name=="SKIP_METRICS_SERVICE")].value}{"\n"}{end}'
```

Each line gives the installation namespace and the literal switch value. An unset switch defaults to enabled monitor
creation. A switch supplied by reference or environment expansion requires separate verification.

### 2. Read the PodMonitor selector and endpoint ports

```bash
kubectl --context <context> -n <namespace> get podmonitors.monitoring.coreos.com logging-operator-metrics \
  -o jsonpath='{.spec.selector}{"\n"}{.spec.namespaceSelector}{"\n"}{.spec.podMetricsEndpoints}{"\n"}'\
'{.metadata.uid}{"\n"}'
```

The lines show the label selector, namespace selector, endpoint definitions, and PodMonitor UID.

### 3. Read the converted scrape selector and endpoint ports

```bash
kubectl --context <context> -n <namespace> get vmpodscrapes.operator.victoriametrics.com logging-operator-metrics \
  -o jsonpath='{.spec.selector}{"\n"}{.spec.namespaceSelector}{"\n"}{.spec.podMetricsEndpoints}{"\n"}'\
'{.metadata.ownerReferences}{"\n"}'
```

The lines show the converted scrape's selectors, endpoint definitions, and controller reference. The reference
identifies the source by API group, kind, name, and UID.

### 4. Read the operator Deployment selector

```bash
kubectl --context <context> -n <namespace> get deployments.apps logging-operator \
  -o jsonpath='{.spec.selector}{"\n"}'
```

The selector identifies the pods managed by the operator Deployment.

### 5. Read pod labels and ports

```bash
kubectl --context <context> -n <namespace> get pods \
  -o 'jsonpath={range .items[*]}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}'\
'{.spec.containers[*].ports}{"\t"}{.spec.initContainers[*].ports}{"\n"}{end}'
```

Each line gives the pod name, labels, and ports of its regular and init containers.

### 6. Locate the generated scrape configuration Secret

```bash
kubectl --context <context> -n <namespace> get secrets <name> --no-headers
```

Use the Secret identity from the check evidence. The command displays Secret metadata.
MON-001 reports matching jobs with names of the form `podScrape/<namespace>/logging-operator-metrics/<endpoint index>`.
SCR-001 reports whether the generated configuration is readable.

## Limits

This check verifies configuration. HLT-002 reports Logging Operator readiness. A configured job and port do not
establish that a metrics request succeeds.
