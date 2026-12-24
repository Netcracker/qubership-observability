---
title: Tracing enabled in the application
node: applications.tracing.instrumentation
scope: workload
values:
  - value: enabled
    status: ok
    when: At least one container sets TRACING_ENABLED to true and all values are readable.
    meaning: A container explicitly enables tracing.
  - value: disabled
    status: disabled
    when: All containers explicitly set TRACING_ENABLED to false.
    meaning: The workload explicitly disables tracing.
  - value: not set
    status: recorded
    when: A container omits TRACING_ENABLED and none explicitly enables tracing.
    meaning: The application may use its own tracing default.
  - value: unknown
    status: limitation
    when: A required value or Kubernetes read is unavailable or cannot be interpreted.
    meaning: The details give the reason.
  - value: not applicable
    status: not_applicable
    when: There are no application workloads.
    meaning: There is no application tracing setting to evaluate.
sources:
  - text: Kubernetes container environment fields
    url: https://kubernetes.io/docs/tasks/inject-data-application/define-environment-variable-container/
---

## What it checks

Read TRACING_ENABLED from each application container. The workload details retain each container’s outcome.

## How to check it

### 1. Find application workloads

```bash
kubectl --context <context> get deployments,statefulsets,daemonsets -A
```

Exclude observability installations, infrastructure workloads and namespaces, and the system namespaces
`kube-system`, `kube-public`, `kube-node-lease` and `local-path-storage`.

### 2. Inspect the application configuration

```bash
kubectl --context <context> -n <namespace> get <kind> <name> -o jsonpath='{.spec.template.spec.containers}'
```

Inspect the relevant environment entries, then read the referenced ConfigMap keys.
Secret references make the affected values unknown.

If Fleet Manager did not collect an infrastructure inventory, application discovery is incomplete.

Profiler installation membership includes the current and archived collector layouts described in PRF-QUB-001.

## Limits

The check evaluates configuration in Pod templates. Runtime overrides and data delivery are outside its scope.
