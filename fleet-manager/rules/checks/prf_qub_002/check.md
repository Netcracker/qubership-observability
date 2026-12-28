---
title: Profiling enabled in the application
node: applications.profiling.agent
scope: workload
values:
  - value: enabled
    status: ok
    when: Step 2 finds mode prod, dev, or explicitly empty, and the agent switch permits attachment.
    meaning: The environment requests profiling on an image with the Qubership profiler bootstrap.
  - value: disabled
    status: disabled
    when: Step 2 finds a nonempty mode other than prod or dev, or an active mode with the exact switch value false.
    meaning: The environment disables profiling.
  - value: not set
    status: recorded
    when: Step 2 finds no mode for a container in scope.
    meaning: The effective mode can depend on the image default.
  - value: not applicable
    status: not_applicable
    when: Step 1 finds no applications, or step 2 finds a non-Java technology label and no profiler settings.
    meaning: There is no Java profiler configuration to evaluate.
  - value: unknown
    status: limitation
    when: A required Kubernetes read or environment setting cannot be resolved.
    meaning: The row identifies which information is unavailable.
sources:
  - text: November 2026 Fleet Manager profiling research (PRF-QUB-002 and PRF-QUB-003)
    url: https://github.com/Netcracker/qubership-observability/blob/e4608fed927a94ac0d54ecd5951068985e067378/fleet-manager/research/telemetry-checks/2026-11-13/profiling.md#L40-L48
  - text: Profiler agent v4.0.11 bootstrap mode and legacy defaults (PRF-QUB-002)
    url: https://github.com/Netcracker/qubership-profiler-agent/blob/v4.0.11/apps/agent/diagtools/scripts/diag-bootstrap.sh#L109-L157
  - text: Profiler agent main bootstrap handling of an explicitly empty mode
    url: https://github.com/Netcracker/qubership-profiler-agent/blob/main/apps/agent/diagtools/scripts/diag-bootstrap.sh#L109-L123
  - text: Qubership core base images v2.2.3 default profiling to off
    url: https://github.com/Netcracker/qubership-core-base-images/releases/tag/v2.2.3
  - text: Profiler agent attachment switch and properties file (PRF-QUB-003)
    url: https://github.com/Netcracker/qubership-profiler-agent/blob/dd9f2e416c2f5625b4972847c4aac1e3d66d6bc6/apps/agent/diagtools/scripts/diag-lib.sh#L5-L67
---

## What it checks

Shows which application containers request Qubership Java profiling through their effective environment.

## How to check it

### 1. Find application workloads

```bash
kubectl --context <context> get deployments,statefulsets,daemonsets -A -L app.kubernetes.io/technology
```

Exclude system, observability and infrastructure workloads and namespaces. The technology label is optional.

### 2. Inspect the effective environment

```bash
kubectl --context <context> -n <namespace> get <kind> <name> -o jsonpath='{.spec.template.spec.containers}'
```

Inspect `NC_DIAGNOSTIC_MODE` and `NC_DIAGNOSTIC_ESC_ENABLED` in each container. Resolve ConfigMap references from
`env` and `envFrom`. Secret references can leave a setting unknown. The agent switch uses the exact lowercase
`false`. An empty or unset switch can be supplied by a properties file the API cannot see.

Application discovery excludes namespaces with a CassandraSupplService.

Profiler installation membership includes the current and archived collector layouts described in PRF-QUB-001.

## Limits

The Kubernetes API cannot see the image default. The Qubership Java profiler base images default to `off` starting
with v2.2.3. An older image can default to `prod`. For an explicitly empty mode the check uses the released bootstrap
default, `prod`, through profiler agent v4.0.11. The unreleased fix on main treats it as `off`. Legacy bootstrap
overrides and runtime attachment are outside the check. A Java technology label alone does not establish that the
image includes the profiler.
