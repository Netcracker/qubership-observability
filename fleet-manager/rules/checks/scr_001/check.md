---
title: Generated scrape configuration
node: monitoring.operators.metrics-backend
scope: cluster
values:
  - value: configuration readable
    status: ok
    when: Every VMAgent controlled by a PlatformMonitoring has a readable scrape configuration.
    meaning: The evidence shows the number of distinct job names in each configuration.
  - value: configuration missing
    status: problem
    when: The API returns HTTP 404 for at least one named Secret.
    meaning: A VMAgent's generated configuration is absent.
  - value: unknown
    status: limitation
    when: An ownership read fails or a named Secret is inaccessible or invalid, with no confirmed missing Secret.
    meaning: The collector cannot establish the complete list of configured jobs.
  - value: not applicable
    status: not_applicable
    when: Ownership reads show no VMAgent controlled by a PlatformMonitoring.
    meaning: There is no fleet VMAgent configuration to inspect.
sources:
  - text: VictoriaMetrics Operator scrape configuration Secret
    url: https://docs.victoriametrics.com/operator/resources/vmagent/
---

## What it checks

Whether the collector can read the generated configuration for each fleet VMAgent.

## How to check it

### 1. Check that the generated Secret exists

```bash
kubectl --context <context> -n <namespace> get secrets <name> --no-headers
```

Use the Secret identity shown in the evidence. Run Fleet Manager again to verify the job count after correcting access
or restoring the configuration.

## Limits

The configuration records scrape jobs. A job may have zero ready targets.
