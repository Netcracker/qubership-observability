---
title: Application trace sampling fraction
node: applications.tracing.instrumentation
scope: workload
values:
  - value: fraction recorded
    status: recorded
    when: The configured fraction falls within 0.01 to 1 inclusive.
    meaning: The details give the sampling fraction.
  - value: 0.01 (default)
    status: recorded
    when: The application has no explicit sampler configuration.
    meaning: The application tracing contract supplies the fraction.
  - value: default fraction
    status: recorded
    when: The OpenTelemetry ratio sampler is selected without an explicit argument.
    meaning: The OpenTelemetry ratio sampler defaults to 1.
  - value: sampler recorded
    status: recorded
    when: A rate-limiting, parent-based or remote sampler supplies no fixed fraction.
    meaning: The details identify the sampler.
  - value: invalid fraction
    status: problem
    when: The value is not a number in 0.01 to 1 inclusive.
    meaning: The sampling configuration falls outside the application contract.
  - value: unknown
    status: limitation
    when: A required value or Kubernetes read is unavailable or cannot be interpreted.
    meaning: The details give the reason.
  - value: not applicable
    status: not_applicable
    when: There are no application workloads or no container explicitly enables tracing.
    meaning: There is no tracing configuration to evaluate.
sources:
  - text: Kubernetes container environment fields
    url: https://kubernetes.io/docs/tasks/inject-data-application/define-environment-variable-container/
  - text: OpenTelemetry SDK sampler settings
    url: https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/
---

## What it checks

Read TRACING_SAMPLER_PROBABILISTIC first, then the OpenTelemetry sampler and its argument. Check rate limiting
when neither family sets a sampler. The application contract default is 0.01.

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

A nonnumeric probability or ratio argument gives that workload an invalid fraction.

The OpenTelemetry SDK treats an empty sampler name or argument as unset.

Profiler installation membership includes the current and archived collector layouts described in PRF-QUB-001.

## Limits

The check evaluates configuration in Pod templates. Runtime overrides and data delivery are outside its scope.
