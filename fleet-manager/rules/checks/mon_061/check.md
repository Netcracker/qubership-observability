---
title: RabbitMQ monitoring
node: applications.infrastructure.rabbitmq
scope: service
presence: true
values:
  - value: not installed
    status: not_applicable
    when: Step 1 finds no local installation.
    meaning: Fleet Manager found no installation to check.
  - value: monitoring not enabled
    status: recorded
    when: Step 1 finds an installation and no ServiceMonitor for the part.
    meaning: Kubernetes has no ServiceMonitor for this metrics endpoint.
  - value: workload missing
    status: problem
    when: Step 2 finds no expected workload or the required container is absent.
    meaning: No matching workload provides the endpoint.
  - value: workload not ready
    status: problem
    when: Step 2 finds a workload health failure or a workload scaled to zero.
    meaning: The monitoring workload is unhealthy.
  - value: monitor not wired
    status: problem
    when: Step 3 finds a broken link between the ServiceMonitor and its metrics endpoint.
    meaning: The row reason identifies the selector, port, or other wiring failure.
  - value: scrape job missing
    status: problem
    when: Step 4 finds an endpoint without a generated scrape job.
    meaning: The generated VMAgent configuration lacks a job for this monitor endpoint.
  - value: scraped
    status: ok
    when: Steps 2 to 4 find a healthy workload, the expected wiring, and the generated jobs.
    meaning: VMAgent is configured to scrape the monitoring part.
  - value: unknown
    status: limitation
    when: A required read is unavailable or Step 2 finds a workload still starting or rolling out.
    meaning: The reason names the missing evidence or intermediate workload state.
sources:
  - text: Chart source at the research revision
    url: https://github.com/Netcracker/qubership-rabbitmq/commit/6d8875ac324aa67ece44744fbc038ef94d0f25e2
---

## What it checks

RabbitMQ exposes standard and per-object metrics through the rabbitmq_prometheus plugin. Each monitor gets its own
row for the local installation. The lab confirmed that the operator creates StatefulSet `rmqlocal` and that the
chart Service `rabbitmq` selects it on `15692-tcp`. External RabbitMQ is outside the check.

Research reference INF-MON-RAB-001 in `research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

## How to check it

### 1. Find the installation and its ServiceMonitor

```bash
kubectl --context <context> get rabbitmqservices -A
kubectl --context <context> get statefulsets.apps -A
kubectl --context <context> get services -A
kubectl --context <context> get servicemonitors.monitoring.coreos.com -A
```

When a RabbitMQ custom resource exists, look for StatefulSet `rmqlocal` in its namespace. If access to StatefulSets
is denied, the check returns `unknown` and names the denied read because it cannot confirm a local installation.
It keeps a row for each expected ServiceMonitor found in that namespace. If only one monitor exists and the
Service list shows no `rabbitmq-monitoring-service-external`, that monitor establishes a local monitoring chain.
The other endpoint keeps its `monitoring not enabled` row. If the Service list is also unavailable and a monitor
exists, both rows report `unknown`. With the external Service or no monitors, the check omits rows for missing monitors.

The monitoring switch lives in Helm values. Kubernetes does not record that setting as installation intent.
An absent expected ServiceMonitor gives `monitoring not enabled` for the part. A present monitor with a broken
chain gives a problem.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get statefulsets,pods
```

The workload health rules are the same as in HLT-001 through HLT-004. Kubernetes failure verdicts count
immediately. A pod that has not started, stays unready outside a rollout, or is overdue for termination can
become a problem after 10 minutes.

### 3. Check ServiceMonitor wiring

```bash
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o jsonpath='{.spec.namespaceSelector}{"\n"}{.spec.selector}{"\n"}{.spec.endpoints[*].port}{"\n"}'
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o 'custom-columns=PORT:.spec.endpoints[*].port,PATH:.spec.endpoints[*].path'
kubectl --context <context> -n <namespace> get service <service> \
  -o jsonpath='{.metadata.labels}{"\n"}{.spec.selector}{"\n"}{.spec.ports}{"\n"}'
```

Both monitors select the chart Service on `15692-tcp`. The standard monitor uses `/metrics`, which is also the
default when the path is omitted. The per-object monitor uses `/metrics/per-object`. The plugin configuration
by itself does not establish a working endpoint.

### 4. Check the generated scrape jobs

```bash
fleet-manager collect --context <context> --output <result-file>
```

Check SCR-001 in the result for access to the generated configuration. The monitoring row's evidence shows
matching jobs as `serviceScrape/<namespace>/<monitor>/<endpoint-index>`. Fleet Manager extracts job names from
the VMAgent owned by PlatformMonitoring.

A failed StatefulSet list leaves the same uncertainty about local installation as a denied list.

## Limits

The snapshot establishes workload readiness and configured collection. Target health and ingestion are outside
this check.
