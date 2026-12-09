---
title: Standard container log input
node: logging.logging.inputs
scope: cluster
values:
  - value: Configured
    status: ok
    when: >-
      Step 1 shows `true` for every installed collector. For Fluent Bit, the runtime in step 1, or every node runtime
      in step 2 when step 1 omits it, is containerd, cri-o, or docker.
    meaning: The LoggingService turns on the standard container input of every installed collector.
  - value: Not configured
    status: disabled
    when: >-
      Each installed collector has a `false` or unset flag in step 1, or is Fluent Bit with an explicit unsupported
      runtime.
    meaning: >-
      No installed collector is configured to read stdout and stderr, so application logs written there are not
      collected.
  - value: Partly configured
    status: recorded
    when: >-
      One collector meets the conditions for Configured, and another meets the conditions for Not configured.
    meaning: >-
      One collector is configured to read the container logs and the other is not; the reason names each collector's
      state.
  - value: unknown
    status: limitation
    when: >-
      Step 1 is unavailable or LOG-001 finds several LoggingServices. Fluent Bit is enabled without an explicit
      runtime, and step 2 is unavailable, shows no nodes, or shows an empty or unsupported runtime.
    meaning: The check cannot tell whether the container input is configured. The reason names the cause.
  - value: not applicable
    status: not_applicable
    when: LOG-001 finds no collector.
    meaning: There is no collector whose input could be checked.
sources:
  - text: qubership-logging-operator, chart values fluentd.containerLogging, fluentbit.containerLogging
    url: https://github.com/Netcracker/qubership-logging-operator/blob/v14.33.0/charts/qubership-logging-operator/values.yaml
  - text: Fluent Bit container inputs per runtime
    url: https://github.com/Netcracker/qubership-logging-operator/blob/v14.33.0/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf#L42-L48
---

## What it checks

Whether the `LoggingService` turns on the standard container input of every installed collector: the input that reads
what every container writes to stdout and stderr. Most applications log only there. With this input off, application
logs are not collected, even though the collector runs.

## How to check it

### 1. Read the container logging flags and explicit runtime

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <name> \
  -o jsonpath='{.spec.fluentd.containerLogging}{"\n"}{.spec.fluentbit.containerLogging}{"\n"}{.spec.containerRuntimeType}{"\n"}'
```

`<namespace>` and `<name>` are those of the LoggingService (LOG-001). Line 1 is FluentD's flag, line 2 Fluent Bit's;
only the collectors LOG-001 found count. An empty flag means the operator uses `false`. Line 3 is the runtime
configured for Fluent Bit, when the LoggingService sets one.

### 2. Read the node runtimes when Fluent Bit has no explicit runtime

```bash
kubectl --context <context> get nodes \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.status.nodeInfo.containerRuntimeVersion}{"\n"}{end}'
```

One line per node; the runtime is the part before `://`, and an empty second column means the node reports none. Fluent
Bit has a standard container input only for containerd, CRI-O, and Docker.

## Limits

The check reads the collector settings and the runtime that governs the standard input. A custom pipeline can still
drop the records. The check cannot tell whether an application writes to stdout or logs reach a destination.
