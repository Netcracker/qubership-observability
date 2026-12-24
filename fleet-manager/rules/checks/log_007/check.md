---
title: Log destinations
node: logging.logging.destinations
scope: workload
values:
  - value: destinations recorded
    status: recorded
    when: The mounted configuration defines a readable destination and any identified Services exist.
    meaning: The row lists the configured destination types and addresses.
  - value: no destination
    status: problem
    when: The readable mounted configuration has no supported remote output.
    meaning: No remote log destination is configured.
  - value: destination Service missing
    status: problem
    when: A destination identifies a Kubernetes Service missing from the Service list.
    meaning: The output references a Service that does not exist.
  - value: unknown
    status: limitation
    when: Configuration or other evidence needed to determine the result is unavailable.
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

Lists remote logging outputs, including the link from a Fluent Bit HA forwarder to its aggregator.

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

The collector follows active output includes and records the output type, host and port.

### 3. Inspect destinations and Service references

```bash
fleet-manager collect --context <context> --output <result>
```

Open LOG-007 for the collector workload. Compare the mounted destinations with the enabled LoggingService
outputs and inspect any missing Service named in the result. A Service name ending in `.svc` or
`.svc.<cluster-domain>` is an explicit Kubernetes reference. A two-label name can refer to a Service in a
namespace present in the cluster.

If multiple LoggingServices declare the same workload, use the owner identified by its mounted configuration.
Without a unique owner, the configuration is unknown.

For an unmatched two-label hostname, an unavailable Namespace list leaves the destination unknown.

## Limits

Service existence is checked through the Kubernetes API. Delivery, authentication and readiness are outside this check.
