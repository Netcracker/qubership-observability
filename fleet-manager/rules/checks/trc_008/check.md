---
title: OpenTelemetry Collector installation
node: tracing.tracing.otec
scope: cluster
presence: true
values:
  - value: installed
    status: ok
    when: Step 1 finds at least one chart Deployment and identifies a version for each collector image.
    meaning: The evidence gives the image and its tag or digest for each collector.
  - value: not installed
    status: not_applicable
    when: Step 1 finds no Deployment with the collector chart label.
    meaning: Applications can send traces through their diagnostic proxies directly to Jaeger.
  - value: unknown
    status: limitation
    when: Step 1 is unreadable, or a chart Deployment lacks a recognized collector image with a version.
    meaning: The check cannot establish which image version is installed.
sources:
  - text: OpenTelemetry Collector Deployment template
    url: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/df23c4136bc66eed7da84e2c3ff745c3c1160ac2/charts/open-telemetry-collector/templates/deployment.yaml
---

## What it checks

This check inventories the cluster-level Qubership OpenTelemetry Collector. Applications that send traces through it
need this component to reach Jaeger.

## How to check it

### 1. Find the collector Deployments and images

```bash
kubectl --context <context> get deployments.apps -A -l app=open-telemetry-collector -o json
```

Use the `opentelemetry-collector` container and the `qubership-open-telemetry-collector` image repository name.
The digest identifies the image when present. Otherwise, a tag other than `latest` identifies the version.

## Limits

Pod readiness belongs to the Tracing Health area. Per-namespace diagnostic proxies belong to the application trace path.
