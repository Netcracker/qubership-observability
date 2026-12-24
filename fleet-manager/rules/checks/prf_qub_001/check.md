---
title: Profiler server installed
node: profiling.qubership.backend
scope: cluster
values:
  - value: present
    status: ok
    when: Step 1 or 2 finds a collector and every identified collector image has an explicit tag or digest.
    meaning: The profiler collector is installed and the evidence shows its image version and layout.
  - value: not installed
    status: not_applicable
    when: Both workload lists are readable and neither step finds a supported collector.
    meaning: No supported profiler collector was found.
  - value: unknown
    status: limitation
    when: A workload list, collector command, or explicit collector image tag or digest is unavailable.
    meaning: The collector installation or version could not be established.
sources:
  - text: Profiler agent repository, current profiler-backend collector StatefulSet template
    url: https://github.com/Netcracker/qubership-profiler-agent/tree/dd9f2e416c2f5625b4972847c4aac1e3d66d6bc6
  - text: Archived profiler backend repository, collector Deployment template and common labels
    url: https://github.com/Netcracker/qubership-profiler-backend/tree/60abaaadc0176b92cfd2765146c6fcc9aa1f367f/charts
---

## What it checks

The profiler agent needs a collector to receive the data it sends. This check reports installed collector workloads
and the image tag or digest in each Pod template. HLT-004 covers profiling workload health.

## How to check it

### 1. Find the current collector StatefulSet

```bash
kubectl --context <context> get statefulsets.apps -A \
  -o custom-columns=\
'NAMESPACE:.metadata.namespace,'\
'NAME:.metadata.name,'\
'APP:.metadata.labels.app\.kubernetes\.io/name,'\
'ARGS:.spec.template.spec.containers[*].args,'\
'IMAGES:.spec.template.spec.containers[*].image'
```

The current chart names the StatefulSet with a `-collector` suffix and starts its backend container with
`["collect"]`. The app label or image repository identifies the profiler backend.

### 2. Find the archived collector Deployment

```bash
kubectl --context <context> get deployments.apps -A \
  -o custom-columns=\
'NAMESPACE:.metadata.namespace,'\
'NAME:.metadata.name,'\
'PART_OF:.metadata.labels.app\.kubernetes\.io/part-of,'\
'CONTAINERS:.spec.template.spec.containers[*].name,'\
'IMAGES:.spec.template.spec.containers[*].image'
```

The archived `profiler-stack` chart labels its Deployments with `app.kubernetes.io/part-of: cloud-profiler`. By
default, the container of the collector Deployment is named `collector`. Evidence identifies that layout separately.
When the template specifies both a tag and a digest, the digest identifies the image.

A backend candidate without a confirmed collector command leaves inventory unknown, even with a renamed image.

## Limits

The evidence describes the Pod template. Archived layouts that lack the public chart signature are unidentified.
Confirm their chart labels or another public signature before adding detection.
