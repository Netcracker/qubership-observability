---
title: Excluded log paths
node: logging.logging.exclusions
scope: workload
values:
  - value: no exclusions
    status: ok
    when: The declared and mounted exclusion lists are empty.
    meaning: No container path exclusions were found.
  - value: exclusions recorded
    status: recorded
    when: A declared or mounted exclusion pattern is present.
    meaning: The row lists the patterns and pods matching the mounted exclusions.
  - value: unknown
    status: limitation
    when: A required read fails, a declared pattern is missing from the mount, or the path layout cannot be resolved.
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

Finds configured container log path exclusions and identifies pods whose paths match the active patterns.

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

The collector compares the declared patterns with the mounted tail inputs and uses pod metadata to reconstruct log
paths.

### 3. Compare the mounted exclusions with pod paths

```bash
fleet-manager collect --context <context> --output <result>
```

Open LOG-003 for the collector workload. The row lists the mounted patterns and matching pods.
A declaration missing from the mount is shown as a configuration mismatch.

An invalid mounted glob makes the exclusion list unknown for that collector.

If multiple LoggingServices declare the same workload, use the owner identified by its mounted configuration.
Without a unique owner, the configuration is unknown.

## Limits

The check covers path exclusions. Log filters, retained rotations and delivery can affect which records reach a
destination.
