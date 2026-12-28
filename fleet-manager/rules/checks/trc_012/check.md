---
title: Collector sampling and filters
node: tracing.tracing.sampling
scope: cluster
values:
  - value: policies and filters recorded
    status: recorded
    when: Step 2 reads every collector configuration and finds a sampling or filter processor in a trace pipeline.
    meaning: The evidence gives the configured processors, including nested sampling policies and their percentages.
  - value: none
    status: recorded
    when: Step 2 reads every collector configuration and finds no sampling or filter processors in trace pipelines.
    meaning: The inspected trace pipelines apply no sampling or filtering through these processors.
  - value: not installed
    status: not_applicable
    when: Step 1 finds no Deployment with the collector chart label.
    meaning: There is no cluster-level OpenTelemetry Collector configuration to inspect.
  - value: unknown
    status: limitation
    when: >-
      A required list is unreadable, or a collector configuration is missing, invalid YAML,
      or lacks the pipeline or processor definitions needed for Step 2.
    meaning: The check cannot inventory sampling and filtering for every collector.
sources:
  - text: OpenTelemetry Collector chart defaults, including the 10 percent probabilistic policy
    url: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/df23c4136bc66eed7da84e2c3ff745c3c1160ac2/charts/open-telemetry-collector/values.yaml#L65-L129
  - text: ConfigMap template for otel.yaml
    url: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/df23c4136bc66eed7da84e2c3ff745c3c1160ac2/charts/open-telemetry-collector/templates/metrics_collector_config.yaml
---

## What it checks

Collector sampling and filters can drop spans after application sampling. The check reports the configuration in use by
the collector's trace pipelines. The chart defaults include a probabilistic policy with a 10 percent sample rate.

## How to check it

### 1. Find the collector ConfigMap reference

```bash
kubectl --context <context> get deployments.apps -A -l app=open-telemetry-collector -o json
```

For each Deployment, find the ConfigMap in the `opentelemetry-collector-vol` volume. The chart names the ConfigMap
`opentelemetry-collector-config`.

### 2. Read the collector configuration

```bash
kubectl --context <context> -n <namespace> get configmaps \
  -o go-template='{{range .items}}{{if index .data "otel.yaml"}}{{.metadata.name}}{{"\n"}}{{index .data "otel.yaml"}}{{"\n"}}{{end}}{{end}}'
```

Find the ConfigMap named in Step 1. In its `service.pipelines`, find `traces` and any `traces/<name>` pipelines. Follow their references to
`tail_sampling`, `probabilistic_sampler`, and `filter` under `processors`. The processor ID can have a suffix,
such as `tail_sampling/main`. Read the configured policies, percentages, and filter expressions there.

The evidence lists active processor IDs, decision wait times, cache sizes, sampling percentages, and numeric limits.
For each policy and sub-policy it includes the name, type, and settings such as attribute keys, matching flags,
status codes, thresholds, policy order, and rate allocations. It omits OTTL conditions.
It includes the chart's Sentry session filter. Other filter expressions, attribute comparison values, and unknown
settings are omitted because they can contain credentials.

## Limits

The evidence describes the ConfigMap at collection time. It does not evaluate Collector substitutions, validate a
running Collector, or measure actual retention.
