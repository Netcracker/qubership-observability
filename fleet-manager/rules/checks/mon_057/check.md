---
title: Cassandra monitoring
node: applications.infrastructure.cassandra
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
    when: Step 2 finds no expected monitoring workload.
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
  - text: Cassandra monitoring source chain
    url: https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/services/service/charts/helm/cassandra-services/templates/service_monitor.yaml
---

## What it checks

This check shows whether Cassandra requests monitoring and whether VMAgent is configured to scrape the metrics.
Each row identifies one installation and its expected ServiceMonitor for the monitoring part.

Research references INF-MON-CAS-001 in
`research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

The supplementary monitor requires monitoring to be enabled and Cassandra to be installed by the chart.
The Cassandra StatefulSets provide metrics on the core operator’s `cassandra-metrics` Service.
The core operator creates that Service independently of whether supplementary monitoring is enabled.
This check follows the supplementary services ServiceMonitor’s `metrics` endpoint. The separate
operator, backup, and DBaaS monitors remain in the generic MON-050 report.

## How to check it

### 1. Find the installation and read its monitoring settings

```bash
kubectl --context <context> get cassandrasupplservices -A
kubectl --context <context> -n <namespace> get cassandrasupplservices <installation> \
  -o jsonpath="{.spec.monitoringAgent.install}{'\n'}{.spec.cassandra.install}"
```

The installation custom resource shows whether the monitoring workload was requested.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get statefulsets,pods
```

Fleet Manager checks StatefulSets in the installation namespace whose pod template has the label
`service: cassandra-cluster`. It uses the same workload health rules as HLT-001 through HLT-004. Kubernetes failure
verdicts count immediately. A pod that has not started, stays unready outside a rollout, or is overdue for termination
can become a problem after 10 minutes.

### 3. Check ServiceMonitor wiring

```bash
kubectl --context <context> -n <namespace> get servicemonitor <monitor> -o yaml
kubectl --context <context> -n <namespace> get service <service> -o yaml
```

Compare the monitor's namespace selector and label selector with the expected Service. Check that the selected
metrics ports exist.

### 4. Check the generated scrape jobs

```bash
kubectl --context <context> -n <monitoring-namespace> get vmagents.operator.victoriametrics.com
```

The check uses the jobs extracted for SCR-001 from the VMAgent owned by PlatformMonitoring.
Matching jobs have names of the form `serviceScrape/<namespace>/<monitor>/<endpoint-index>`.

## Limits

A generated scrape job establishes configured collection. Target health and ingestion are outside this check.
