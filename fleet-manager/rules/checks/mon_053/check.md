---
title: Kafka monitoring
node: applications.infrastructure.kafka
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
    url: https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/cr.yaml
---

## What it checks

This check shows which Kafka metrics the installation requests and whether VMAgent is configured to scrape them.
Each row identifies the installation and the ServiceMonitor expected for one monitoring part.

Research references INF-MON-KAF-001, INF-MON-KAF-002, and INF-MON-KAF-003 in
`research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

## How to check it

### 1. Find the installation and read its monitoring settings

```bash
kubectl --context <context> get kafkaservices -A
kubectl --context <context> -n <namespace> get kafkaservices <installation> \
  -o go-template='{{with .spec.monitoring}}{{println .dockerImage .monitoringType}}{{if .bootstrapServers}}{{println "External bootstrap configured"}}{{end}}{{with .lagExporter}}{{println .dockerImage}}{{end}}{{end}}'
```

The monitoring agent uses a nonempty image. An InfluxDB mode disables the agent and JMX scrape checks. A configured
external bootstrap address disables the local JMX check. The lag exporter uses its own nonempty image.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get deployments,pods
```

The agent and lag exporter share a Deployment. JMX uses the broker Deployments labeled for the Kafka installation.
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

Helm controls monitor creation separately through `monitoring.serviceMonitorEnabled`. The check can see the
monitoring request in the custom resource and whether the ServiceMonitors exist in Kubernetes.
A generated scrape job establishes configured collection. Target health and ingestion are outside this check.
