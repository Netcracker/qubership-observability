---
title: Standard container log input
node: logging.logging.inputs
scope: cluster
values:
  - value: Configured
    status: ok
    when: >-
      Step 1 shows `true` for every installed collector and, with Fluent Bit installed, step 2 shows containerd, cri-o,
      or docker on every node.
    meaning: The LoggingService turns on the standard container input of every installed collector.
  - value: Not configured
    status: disabled
    when: Step 1 shows `false` or an empty line for every installed collector.
    meaning: >-
      No installed collector is configured to read stdout and stderr, so application logs written there are not
      collected.
  - value: Partly configured
    status: recorded
    when: >-
      Step 1 shows `true` for at least one installed collector and `false` or an empty line for at least one other.
      If Fluent Bit is among the enabled collectors, step 2 lists at least one node, and every node reports
      containerd, cri-o, or docker.
    meaning: >-
      One collector is configured to read the container logs and the other is not; the reason names each collector's
      state.
  - value: unknown
    status: limitation
    when: >-
      With Fluent Bit installed and `true` in step 1, step 2 shows no node, a node with an empty runtime, or a runtime
      other than containerd, cri-o, or docker; step 1 shows a value other than `true` or `false`; LOG-001 finds several
      LoggingServices; or a step is denied.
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

### 1. Read the container logging flags

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <name> \
  -o jsonpath='{.spec.fluentd.containerLogging}{"\n"}{.spec.fluentbit.containerLogging}{"\n"}'
```

`<namespace>` and `<name>` are those of the LoggingService (LOG-001). Line 1 is FluentD's flag, line 2 Fluent Bit's;
only the collectors LOG-001 found count. An empty line means the flag is not set, and the operator reads it as `false`.

### 2. Read the node runtimes, for Fluent Bit

```bash
kubectl --context <context> get nodes \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.status.nodeInfo.containerRuntimeVersion}{"\n"}{end}'
```

One line per node; the runtime is the part before `://`, and an empty second column means the node reports none. Fluent
Bit has a standard container input only for containerd, CRI-O, and Docker.

## Limits

The check reads the setting and the node runtimes, not the collector's running configuration: a custom pipeline can
still drop the records, and the check does not show that logs reach a destination. The operator takes the runtime from
the LoggingService's `containerRuntimeType` when it is set, which the check does not read. Whether an application
writes to stdout is outside the check.
