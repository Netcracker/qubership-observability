---
title: Monitoring workload health
node: monitoring.health.workloads
scope: workload
values:
  - value: healthy
    status: ok
    when: The workload has its desired ready pods or the standalone pod is ready.
    meaning: Kubernetes reports the expected workload readiness.
  - value: unhealthy
    status: problem
    when: >-
      Kubernetes reports a container failure, an unschedulable pod, a rollout deadline failure, misscheduled pods,
      or a replica mismatch. A pod can also exceed its grace period. An expected VMAgent or VMSingle workload
      is missing.
    meaning: The Workloads section gives the affected pods, containers and controller counts.
  - value: starting or rolling out
    status: recorded
    when: A pod is starting, a rollout is within its deadline, or the controller has yet to observe a change.
    meaning: Check the result again after the controller has had time to converge.
  - value: scaled to zero
    status: disabled
    when: The controller reports or requests a desired pod count of zero.
    meaning: The workload has no pods expected on this cluster.
  - value: unknown
    status: limitation
    when: A required read or status field is unavailable.
    meaning: The details give the missing information.
  - value: not applicable
    status: not_applicable
    when: Discovery finds no workloads for this signal.
    meaning: There are no identified workloads to grade.
sources:
  - text: Kubernetes deployment rollout and progress conditions
    url: https://kubernetes.io/docs/concepts/workloads/controllers/deployment/
  - text: Kubernetes pod lifecycle and container states
    url: https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/
---

## What it checks

Unhealthy monitoring workloads can interrupt telemetry. Each identified workload gets one row, and the cluster cell
shows the worst outcome with the matching workload count. For example, `2 of 14 workloads: vmagent unhealthy`
means that two workloads share the `unhealthy` result. The Result table highlights that value.

## How to check it

### 1. Find the workloads and pods

```bash
kubectl --context <context> get deployments,statefulsets,daemonsets,pods -A -o json
```

Check controller owner references and component labels to identify the installation. Use a workload's selector within
its namespace to find its pods.

### 2. Read controller and pod status

```bash
kubectl --context <context> -n <namespace> get <kind> <name> -o json
```

Compare desired and ready replicas, check rollout progress, and inspect pod conditions and container states.
The check uses the snapshot time to measure a 10-minute grace period for startup and overdue termination.
Deployments use their progress deadline. StatefulSet and DaemonSet rollouts have a 10-minute grace period.

Expect a backend workload only when the PlatformMonitoring explicitly sets
`spec.victoriametrics.vmAgent.install` or `spec.victoriametrics.vmSingle.install` to `true` for that backend.
Check all three controller kinds before concluding that a VMAgent is missing. It can run as a DaemonSet.

A dedicated exporter check takes over only when the workload name, controller kind and identifying label match.

## Limits

Workload readiness alone cannot show whether telemetry reaches its destination.
