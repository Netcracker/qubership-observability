---
title: System and audit log sources
node: logging.logging.inputs
scope: workload
values:
  - value: all sources collected
    status: ok
    when: The mounted configuration has all four standard system and audit inputs.
    meaning: The collector has an input for each source.
  - value: sources not collected
    status: recorded
    when: At least one standard system or audit input is absent.
    meaning: The row shows each input and its LoggingService setting.
  - value: unknown
    status: limitation
    when: A required read fails, an explicitly disabled source is mounted, or the system input type differs.
    meaning: The row names the evidence that could not be established.
  - value: not applicable
    status: not_applicable
    when: There is no installed FluentD or Fluent Bit collector.
    meaning: There is no collector to check.
sources:
  - text: Logging operator collector configuration and mounts
    url: https://github.com/Netcracker/qubership-logging-operator/tree/v14.33.0/controllers
---

## What it checks

Shows the node system, system audit, Kubernetes audit, and API server audit inputs configured for each node collector.

## How to check it

### 1. Find the installation and collector workload

```bash
kubectl --context <context> get loggingservices -A
kubectl --context <context> -n <namespace> get daemonsets,statefulsets
```

The LoggingService declares the collectors. The DaemonSets and StatefulSets identify the generated workloads.

### 2. Identify the configuration volume

```bash
kubectl --context <context> -n <namespace> get <kind> <workload> \
  -o jsonpath='{.spec.template.spec.volumes}{"\n"}{.spec.template.spec.containers[*].volumeMounts}{"\n"}'
```

The first line lists volume sources. The second line shows which volumes the containers mount.

The collector compares source flags with the input definitions reachable from the mounted main configuration.

### 3. Inspect the active sources

```bash
fleet-manager collect --context <context> --output <result>
```

Open LOG-005 for the collector workload. Each source shows the mounted input status and the declared setting.

If multiple LoggingServices declare the same workload, use the owner identified by its mounted configuration.
Without a unique owner, the configuration is unknown.

## Limits

An input can be configured even when its host file is empty or the control plane is not producing audit events.
