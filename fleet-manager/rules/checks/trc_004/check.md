---
title: Application trace path to Jaeger
node: applications.tracing.trace-path
scope: workload
values:
  - value: diag proxy to Jaeger
    status: ok
    when: The diag proxy forwards to a Jaeger collector Service.
    meaning: The configured path uses the diag proxy.
  - value: OpenTelemetry Collector to Jaeger
    status: ok
    when: The OpenTelemetry Collector forwards to a Jaeger collector Service.
    meaning: The configured path uses the OpenTelemetry Collector.
  - value: diag proxy to OpenTelemetry Collector to Jaeger
    status: ok
    when: The diag proxy forwards through the OpenTelemetry Collector to Jaeger.
    meaning: The configured path uses both proxies.
  - value: bypasses the proxy
    status: problem
    when: The application targets an address outside the cluster or an unrelated Service.
    meaning: The application does not send its traces through a recognized proxy.
  - value: destination not found
    status: problem
    when: A Service name in the path does not resolve to a Service.
    meaning: The details give the missing address.
  - value: destination port not found
    status: problem
    when: An explicit port in the path does not match a TCP port exposed by the destination Service.
    meaning: The details give the destination address and port.
  - value: destination is not Jaeger
    status: problem
    when: A proxy forwards to an unrelated in-cluster Service.
    meaning: The configured path ends at another Service.
  - value: external destination
    status: recorded
    when: A proxy forwards to an address outside the cluster.
    meaning: The details give the external address.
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
  - text: Diag proxy chart and configuration
    url: https://github.com/Netcracker/qubership-diag-proxy
---

## What it checks

Read TRACING_HOST, OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, then OTEL_EXPORTER_OTLP_ENDPOINT. If all are
unset, resolve nc-diagnostic-agent in the application namespace. Follow the proxy configuration to a Jaeger
collector Service. The row details identify each default and destination.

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

### 3. Follow the addresses

```bash
kubectl --context <context> -n <namespace> get service <name> -o yaml
kubectl --context <context> -n <proxy-namespace> get <proxy-kind> <proxy-name> -o yaml
```

Use the controller kind that provides the proxy Pod template. Read diag proxy upstream environment settings
or the Collector ConfigMap’s active trace pipeline exporters.

A non-string Collector endpoint leaves the affected path unknown.

Service names can use the cluster’s configured DNS suffix after `.svc`.

Profiler installation membership includes the current and archived collector layouts described in PRF-QUB-001.

## Limits

The check evaluates configuration in Pod templates. Runtime overrides and data delivery are outside its scope.
