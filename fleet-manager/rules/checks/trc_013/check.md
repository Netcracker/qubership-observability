---
title: Jaeger collector installation
node: tracing.tracing.jaeger
scope: cluster
presence: true
values:
  - value: installed
    status: ok
    when: Every Deployment in Step 1 has a versioned collector image and its Service selects the collector Pod template.
    meaning: Jaeger collector Deployments have structurally wired Services. The evidence gives their image versions.
  - value: service misconfigured
    status: problem
    when: A collector Service in Step 2 is missing, or its selector cannot select the corresponding Pod template.
    meaning: The reason names the affected installation and the Service fault.
  - value: not installed
    status: not_applicable
    when: Step 1 finds no Deployment with the Jaeger collector labels.
    meaning: The Qubership Jaeger collector is absent.
  - value: unknown
    status: limitation
    when: >-
      A required list is unreadable, or Step 1 cannot establish a collector image version and no Service fault is found.
    meaning: The check lacks the information required to confirm the installation and version.
sources:
  - text: Jaeger collector Deployment and Service templates
    url: https://github.com/Netcracker/qubership-jaeger/tree/0ecd4656c7859ac58fdf03d804d045308b1b0f9e/charts/qubership-jaeger/templates/collector
---

## What it checks

The Qubership Jaeger collector receives traces for storage. The check reports its image version and verifies that the
chart's collector Service is configured to select its Pods.

## How to check it

### 1. Find Jaeger collector Deployments and their images

```bash
kubectl --context <context> get deployments.apps -A \
  -l app.kubernetes.io/part-of=jaeger,app.kubernetes.io/component=collector -o json
```

Read the `collector` container image and the Pod template labels. If the container was renamed, look for a single
`jaeger` or `jaeger-collector` image. The digest identifies the version when present. Otherwise, read the tag.
The `latest` tag does not identify a version.

### 2. Compare the Service selector with the Pod template

```bash
kubectl --context <context> get services -A -o json
```

The chart creates a Service with the same name and namespace as each collector Deployment. Its nonempty selector
must match the Pod template labels. An ExternalName Service does not select Pods.

## Limits

Pod readiness belongs to the Tracing Health area. Storage writes and the presence of stored traces require separate
verification.
