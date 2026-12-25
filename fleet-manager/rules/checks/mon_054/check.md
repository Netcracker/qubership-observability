---
title: ZooKeeper monitoring
node: applications.infrastructure.zookeeper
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
  - text: ZooKeeper monitoring source chain
    url: https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/charts/helm/zookeeper-service/templates/service_monitor.yaml
---

## What it checks

This check shows whether ZooKeeper requests monitoring and whether VMAgent is configured to scrape the metrics.
Each row identifies one installation and its expected ServiceMonitor for the monitoring part.

Research references INF-MON-ZOO-001 and INF-MON-ZOO-002 in
`research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

The operator represents installed monitoring with a configured monitoring image. The cluster-state monitor
uses the monitoring Deployment and its `prometheus-cli` Service port. The JMX monitor uses the ZooKeeper
replica Deployments and their `prometheus-http` Service ports.

The row reports the configured mode. InfluxDB mode can leave the cluster-state monitor present while
the Service omits `prometheus-cli`. The JMX monitor declares no scrape authentication.

## How to check it

### 1. Find the installation and read its monitoring settings

```bash
kubectl --context <context> get zookeeperservices -A
kubectl --context <context> -n <namespace> get zookeeperservices <installation> \
  -o jsonpath="{.spec.monitoring.dockerImage}{'\n'}{.spec.monitoring.monitoringType}"
```

The installation custom resource shows whether the monitoring workload was requested.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get deployments,pods
```

Fleet Manager uses the same workload health rules as HLT-001 through HLT-004. Kubernetes failure verdicts count
immediately. A pod that has not started, stays unready outside a rollout, or is overdue for termination can become
a problem after 10 minutes.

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
