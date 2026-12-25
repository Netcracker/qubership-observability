---
title: Custom pipeline rules
node: logging.logging.custom-pipeline
scope: workload
values:
  - value: custom parts recorded
    status: recorded
    when: A custom setting is declared or a non-empty custom key is mounted.
    meaning: The workload row shows the custom parts, their mounted state, and any differences from LoggingService.
  - value: no custom parts
    status: ok
    when: There are no custom settings or non-empty custom keys for the collector.
    meaning: No custom pipeline parts were observed.
  - value: unknown
    status: limitation
    when: A required read or the mounted configuration evidence is unavailable.
    meaning: The check could not establish the collector's custom pipeline settings.
  - value: not applicable
    status: not_applicable
    when: A readable LoggingService list declares no FluentD or Fluent Bit collector.
    meaning: There is no collector to check.
sources:
  - text: Logging operator Fluent Bit configuration templates and custom settings
    url: https://github.com/Netcracker/qubership-logging-operator/tree/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers
---

## What it checks

Shows which custom inputs, filters, outputs, and Lua script keys could explain a collector's departure from the defaults.

## How to check it

### 1. Find the collector workload

```bash
kubectl --context <context> get loggingservices -A
kubectl --context <context> -n <namespace> get daemonsets,statefulsets
```

The LoggingService selects FluentD, standalone Fluent Bit, or the Fluent Bit HA pair.

### 2. Compare declared settings with mounted keys

```bash
fleet-manager collect --context <context> --output <result>
```

Open LOG-006. Each workload row identifies the mounted ConfigMap or Secret and reports key names and presence.
FluentD and standalone Fluent Bit use their own input, filter, and output settings. Standalone Fluent Bit also uses its
Lua map. The HA forwarder uses the top-level input, filter, and Lua settings and has a generated forward output.
A top-level custom output setting is listed as unapplied in HA. The aggregator uses its own filter, output, and Lua
settings. The row flags Lua keys that replace generated keys for that layout.

If multiple LoggingServices declare the same workload, use the owner identified by its mounted configuration.
Without a unique owner, the configuration is unknown.

## Limits

The check examines the mounted resource's keys. It neither displays their contents nor verifies that collector
processes loaded the files or invoked the scripts. A non-default Lua key left in the resource after its declaration
is removed can be recognized by its `.lua` suffix.
