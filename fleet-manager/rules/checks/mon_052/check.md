---
title: PostgreSQL monitoring
node: applications.infrastructure.postgresql
scope: service
presence: true
values:
  - value: not installed
    status: not_applicable
    when: Step 1 lists the installation API successfully and finds no installation custom resource.
    meaning: Fleet Manager found no installation of the component.
  - value: monitoring not enabled
    status: recorded
    when: Step 1 finds no explicit request for this monitoring part.
    meaning: The installation does not request this metrics endpoint in its custom resource.
  - value: workload missing
    status: problem
    when: Step 2 finds no expected workload or it is missing the required container.
    meaning: The operator has not created the workload that provides these metrics.
  - value: workload not ready
    status: problem
    when: Step 2 finds a workload health failure or a workload scaled to zero.
    meaning: The workload cannot provide its metrics as configured.
  - value: monitor missing
    status: problem
    when: Step 3 finds no expected ServiceMonitor.
    meaning: The enabled metrics have no ServiceMonitor under the expected name.
  - value: monitor not wired
    status: problem
    when: Step 3 finds an incorrect selector or a missing metrics port.
    meaning: The ServiceMonitor does not select the expected Services on the expected port.
  - value: scrape job missing
    status: problem
    when: Step 4 finds at least one endpoint without a generated scrape job.
    meaning: The ServiceMonitor wiring exists but the generated VMAgent configuration lacks a job.
  - value: scraped
    status: ok
    when: Steps 2 to 4 find a healthy workload, the expected ServiceMonitor wiring, and the generated jobs.
    meaning: VMAgent is configured to scrape these metrics.
  - value: unknown
    status: limitation
    when: The installation API is unserved, a read is unavailable, or Step 2 finds a workload still starting or rolling out.
    meaning: The reason names the missing evidence or intermediate workload state.
sources:
  - text: Helm template for the installation custom resource
    url: https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml
---

## What it checks

This check shows which PostgreSQL metrics the installation requests and whether VMAgent is configured to scrape them.
Each row identifies the installation and the ServiceMonitor expected for one monitoring part.

Research references INF-MON-PG-001, INF-MON-PG-002, INF-MON-PG-004, and INF-MON-PG-005 in
`research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

## How to check it

### 1. Find the installation and read its monitoring settings

```bash
kubectl --context <context> get patroniservices -A
kubectl --context <context> -n <namespace> get patroniservices <installation> \
  -o jsonpath="{.spec.metricCollector.image}{'\n'}{.spec.queryExporter.install}{'\n'}{.spec.pgBackRestExporter.install}"
```

The collector uses a nonempty image. The query and pgBackRest exporters use their explicit install flags.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get deployments,pods
```

The collector and exporters use Deployments owned by the PatroniServices resource.
Fleet Manager uses the same workload health rules as HLT-001 through HLT-004. Kubernetes failure verdicts count
immediately. A pod that has not started, stays unready outside a rollout, or is overdue for termination can become
a problem after 10 minutes.

### 3. Check ServiceMonitor wiring

```bash
kubectl --context <context> -n <namespace> get servicemonitor <monitor> -o yaml
kubectl --context <context> -n <namespace> get service <service> -o yaml
```

The monitor's selectors must match the expected Service labels and namespace. The endpoint must name the metrics port
offered by each expected Service.

### 4. Check the generated scrape jobs

```bash
kubectl --context <context> -n <monitoring-namespace> get vmagents.operator.victoriametrics.com
```

The check uses the job list that Fleet Manager extracts for SCR-001 from the VMAgent owned by PlatformMonitoring.
The row evidence shows matching job names as `serviceScrape/<namespace>/<monitor>/<endpoint-index>`.
If a job is missing, the row reason identifies the missing endpoint index.

## Limits

Helm controls collector ServiceMonitor creation separately through `metricCollector.prometheusMonitoring`. The
check can see the collector request in the custom resource and whether the ServiceMonitor exists in Kubernetes.
A generated scrape job establishes configured collection. Target health and ingestion are outside this check.
