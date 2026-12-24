---
title: Profiler destination
node: applications.profiling.destination
scope: workload
values:
  - value: reaches profiler
    status: ok
    when: Steps 2 and 3 resolve a Service to the profiler collector directly or through one diag proxy.
    meaning: Kubernetes configuration describes a path to the Qubership collector.
  - value: broken path
    status: problem
    when: A required Service, selector match, or TCP listener is absent or miswired.
    meaning: The row identifies the missing or miswired step.
  - value: external destination
    status: recorded
    when: The application destination or diag proxy upstream is outside the cluster.
    meaning: The row records that address.
  - value: not applicable
    status: not_applicable
    when: Step 1 finds no enabled containers and can determine their enablement verdicts.
    meaning: No profiler route needs checking.
  - value: unknown
    status: limitation
    when: A required Kubernetes read, enablement setting, or destination setting cannot be resolved.
    meaning: The row identifies the unavailable configuration.
sources:
  - text: November 2026 Fleet Manager profiling research (PRF-QUB-004 and PRF-QUB-010)
    url: https://github.com/Netcracker/qubership-observability/blob/e4608fed927a94ac0d54ecd5951068985e067378/fleet-manager/research/telemetry-checks/2026-11-13/profiling.md#L40-L48
  - text: Profiler bootstrap address precedence and default (PRF-QUB-004)
    url: https://github.com/Netcracker/qubership-profiler-agent/blob/dd9f2e416c2f5625b4972847c4aac1e3d66d6bc6/apps/agent/diagtools/scripts/diag-bootstrap.sh#L122-L157
  - text: Profiler backend collector agent Service (PRF-QUB-010)
    url: https://github.com/Netcracker/qubership-profiler-agent/blob/dd9f2e416c2f5625b4972847c4aac1e3d66d6bc6/deploy/charts/profiler-backend/templates/collector-agent-service.yaml#L9-L25
  - text: Diag proxy Service selector and listeners
    url: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/charts/diag-proxy/templates/service.yaml
  - text: Diag proxy collector upstream and defaults
    url: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/src/nginx/100-render-agent-config.sh
---

## What it checks

Shows whether an enabled Qubership profiling agent is configured to send profiles to a Service leading to a collector.

## How to check it

### 1. Find containers with profiling enabled

```bash
kubectl --context <context> get deployments,statefulsets,daemonsets -A
```

Use the Profiler agent check under Applications / Profiling to identify enabled containers on those workloads.

### 2. Find the application destination

```bash
kubectl --context <context> -n <namespace> get <kind> <name> -o jsonpath='{.spec.template.spec.containers}'
```

Resolve `NC_DIAGNOSTIC_AGENT_SERVICE` and `REMOTE_DUMP_HOST` from the configuration. Use the first nonempty setting. If both are empty or unset, use `nc-diagnostic-agent`. The bootstrap removes the
scheme and port and rewrites `esc-static-service` to `esc-collector-service`. An unqualified name is local to the
application's namespace.

### 3. Follow the Service wiring

```bash
kubectl --context <context> -n <destination-namespace> get service <service> -o yaml
kubectl --context <context> -n <destination-namespace> get deployments,statefulsets,daemonsets -o yaml
```

Compare the Service selector to the Pod template labels in `spec.template.metadata.labels`. Inspect the TCP listener
and its target port. The agent uses Service port 1715 by default.
For a diag proxy, inspect `ESC_COLLECTOR_HOST` or the fallback `esc-collector-service.<ESC_COLLECTOR_NS>.svc`.
The chart sets `ESC_COLLECTOR_NS` to `profiler` by default. If both rendered settings are empty or absent, the proxy
has no profiler upstream. Inspect the upstream collector Service the same way.

Service names can use the cluster’s configured DNS suffix after `.svc`.

Application discovery excludes namespaces with a CassandraSupplService.

A selected collector with an unavailable command leaves the path unknown if its Service listener exists.

The proxy expects a host without a port. A named `agent` target follows the collector’s declared TCP port.

## Limits

HLT-004 covers collector readiness. This check reads Service wiring and Pod templates. It cannot verify delivery,
external addresses, runtime configuration files, or alternate transport ports configured outside the inspected host.
