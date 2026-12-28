---
title: PodMonitor wiring
node: applications.metrics.scrape-wiring
scope: service
values:
  - value: selected and structurally wired
    status: ok
    when: >-
      Step 2 finds a job for the PodMonitor. The converted scrape in step 3 selects at least one Pod in step 6, and
      every endpoint's port matches a container port on at least one selected Pod.
    meaning: The scrape has a declared container port for each endpoint.
  - value: monitor unselected
    status: problem
    when: Step 2 reads the generated configurations and finds no job for the PodMonitor.
    meaning: The active backend does not build targets from this monitor.
  - value: no selected pod
    status: problem
    when: The selected scrape's valid namespace and label selectors in step 3 match no Pod in step 6.
    meaning: The monitor has no Pod from which to build scrape targets.
  - value: named port missing
    status: problem
    when: At least one endpoint's named port is absent from every selected Pod.
    meaning: The scrape and its Pods disagree on a container port name.
  - value: numbered port missing
    status: problem
    when: All named ports match and at least one endpoint's port number is absent from every selected Pod.
    meaning: The scrape and its Pods disagree on a container port number.
  - value: conversion owner mismatch
    status: problem
    when: The selected VMPodScrape lacks a controller reference to the current PodMonitor.
    meaning: The scrape configuration points to an object whose ownership does not match the source monitor.
  - value: unknown
    status: limitation
    when: >-
      The PodMonitor list is unavailable, the generated job list cannot establish selection, or the selected monitor's
      converted scrape or Pods are unavailable. This value also applies to an invalid scrape selector, or when Pods
      match but the scrape has no endpoints or an endpoint omits a port and no explicit port mismatch is found.
    meaning: The check cannot establish the scrape wiring.
  - value: not applicable
    status: not_applicable
    when: Step 1 succeeds and lists no PodMonitors.
    meaning: There is no PodMonitor to check.
sources:
  - text: VictoriaMetrics Operator v0.68.4, VMPodScrape job names and port filters
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/factory/vmagent/podscrape.go#L22-L106
  - text: VictoriaMetrics Operator v0.68.4, conversion from PodMonitor to VMPodScrape
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/converter/apis.go
---

## What it checks

Whether VMAgent generates a job for a PodMonitor's converted VMPodScrape and whether the scrape can match a
declared container port for each endpoint. Each endpoint can match a different Pod.

## How to check it

### 1. List the PodMonitors

```bash
kubectl --context <context> get podmonitors.monitoring.coreos.com -A
```

The list gives each monitor's namespace and name.

### 2. Check the generated scrape configuration Secret

```bash
kubectl --context <context> -n <namespace> get secrets <name> --no-headers
```

Use the Secret identity from the check evidence. The command shows the Secret identity. Run Fleet Manager to repeat
the lookup for `podScrape/<monitor-namespace>/<monitor-name>/<endpoint-index>` without printing Secret contents.

### 3. Read the converted VMPodScrape

```bash
kubectl --context <context> -n <namespace> get vmpodscrapes.operator.victoriametrics.com \
  --field-selector metadata.name=<name> \
  -o jsonpath='{range .items[*]}{.spec.selector}{"\n"}{.spec.namespaceSelector}{"\n"}{range .spec.podMetricsEndpoints[*]}{.port}{"\t"}{.portNumber}{"\t"}{.targetPort}{"\n"}{end}{end}'
```

Use the PodMonitor's namespace and name. The first two lines show the label and namespace selectors. Each remaining
line shows an endpoint's `port`, `portNumber`, and `targetPort` in order of precedence. The namespace selector uses
all namespaces if `any` is true, the listed namespaces if `matchNames` is nonempty, and its own namespace otherwise.

### 4. Read the PodMonitor UID

```bash
kubectl --context <context> -n <namespace> get podmonitors.monitoring.coreos.com <name> \
  -o jsonpath='{.metadata.uid}{"\n"}'
```

The UID identifies the current PodMonitor, even if a previous object used the same name.

### 5. Read the converted scrape controller reference

```bash
kubectl --context <context> -n <namespace> get vmpodscrapes.operator.victoriametrics.com <name> \
  -o jsonpath='{.metadata.ownerReferences}{"\n"}'
```

The controller reference lists the source object's API version, kind, name, and UID. The API group for the
source is `monitoring.coreos.com`.

### 6. Read Pod labels and declared container ports

```bash
kubectl --context <context> get pods -A -o custom-columns='NS:.metadata.namespace,NAME:.metadata.name,LABELS:.metadata.labels,PORT:.spec.containers[*].ports[*].name,NUMBER:.spec.containers[*].ports[*].containerPort,INIT_PORT:.spec.initContainers[*].ports[*].name,INIT_NUMBER:.spec.initContainers[*].ports[*].containerPort'
```

Each line shows the Pod identity, labels, and port names and numbers for regular and init containers.

## Limits

The report shows one row per PodMonitor and takes the worst row as the cluster result. Problems rank ahead of
limitations and limitations ahead of healthy entries. Standalone VMPodScrapes are outside this check's scope.
The check uses the scrape object's selectors and compares declared container port names and numbers.
Workload health, generated relabeling, live targets, and metrics delivery require separate checks.
