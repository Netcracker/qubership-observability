---
title: Installed collectors
node: logging.logging.collectors
scope: cluster
values:
  - value: FluentD
    status: ok
    when: Step 2, line 1 only.
    meaning: The LoggingService installs FluentD, which the operator deploys on every node.
  - value: FluentBit
    status: ok
    when: Step 2, line 2 only, and line 3 is not `true`.
    meaning: >-
      The LoggingService installs Fluent Bit on every node, configured to send the logs straight to the destinations.
  - value: FluentBit HA
    status: ok
    when: Step 2, line 2 only, and line 3 is `true`.
    meaning: >-
      The LoggingService installs Fluent Bit on every node as a forwarder, and a separate Fluent Bit aggregator that
      sends the logs on.
  - value: FluentD; FluentBit
    status: ok
    when: Step 2, lines 1 and 2, and line 3 is not `true`.
    meaning: The LoggingService installs both FluentD and Fluent Bit; each reads the inputs its own settings enable.
  - value: FluentD; FluentBit HA
    status: ok
    when: Step 2, lines 1 and 2, and line 3 is `true`.
    meaning: >-
      The LoggingService installs FluentD and Fluent Bit with the aggregator; each reads the inputs its own settings
      enable.
  - value: none
    status: problem
    when: Step 1 shows no rows, or step 2 shows empty lines 1 and 2.
    meaning: The Qubership logging operator installs no collector, so container logs do not leave the cluster this way.
  - value: unknown
    status: limitation
    when: Step 1 shows several rows, is denied, or says the resource type does not exist.
    meaning: The check cannot tell which collectors run. The reason names the cause.
sources:
  - text: qubership-logging-operator, chart values fluentd.install, fluentbit.install, fluentbit.aggregator.install
    url: https://github.com/Netcracker/qubership-logging-operator/blob/main/charts/qubership-logging-operator/values.yaml
  - text: LoggingService template, collector sections
    url: https://github.com/Netcracker/qubership-logging-operator/blob/main/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml
---

## What it checks

Which log collectors the `LoggingService` asks the Qubership logging operator to install: FluentD, Fluent Bit, or Fluent
Bit in HA mode (a forwarder on every node and a separate aggregator). Without a collector, container logs do not leave
the cluster, whatever the destinations are set to.

## How to check it

### 1. Find the LoggingService

```bash
kubectl --context <context> get loggingservices.logging.netcracker.com -A
```

One row per LoggingService; its namespace and name are the `<namespace>` and `<name>` below.

### 2. See which collector sections it has

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <name> \
  -o jsonpath='{.spec.fluentd.dockerImage}{"\n"}{.spec.fluentbit.dockerImage}{"\n"}{.spec.fluentbit.aggregator.install}{"\n"}'
```

Line 1 is the FluentD image, line 2 the Fluent Bit image, line 3 the HA flag. The chart writes a collector's section
only when the collector is installed, so an empty line means that collector is not installed.

## Limits

The check reads what the `LoggingService` declares. It does not check that the collector DaemonSets are running or
that logs reach a destination.
