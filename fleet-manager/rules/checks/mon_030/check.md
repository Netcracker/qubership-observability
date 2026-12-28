---
title: Kube-state-metrics installation and scrape wiring
node: monitoring.operators.exporters.kube-state-metrics
scope: cluster
values:
  - value: scraped
    status: ok
    when: The healthy workload has a Service selected by both scrape objects, with matching ports and jobs for all
      endpoints.
    meaning: VMAgent has scrape jobs for the exporter Service ports.
  - value: workload missing
    status: problem
    when: PlatformMonitoring requests the exporter and its workload is absent.
    meaning: The requested exporter has no workload.
  - value: monitor missing
    status: problem
    when: The exporter workload exists and the expected ServiceMonitor is absent.
    meaning: The expected ServiceMonitor is missing.
  - value: monitor not wired
    status: problem
    when: A scrape object has no endpoints, selects no exporter Service, uses different or missing ports, or lacks a
      job.
    meaning: The reason identifies the broken part of the scrape configuration.
  - value: pods not ready
    status: problem
    when: Kubernetes reports a workload failure or the health grace period has expired.
    meaning: The exporter workload is unhealthy.
  - value: monitor disabled
    status: disabled
    when: PlatformMonitoring explicitly turns off the ServiceMonitor.
    meaning: The scrape is disabled by configuration.
  - value: workload scaled to zero
    status: disabled
    when: The exporter workload has no desired pods.
    meaning: The exporter controller currently schedules no pods.
  - value: not requested
    status: recorded
    when: PlatformMonitoring is present and neither an install request nor a workload was observed.
    meaning: There is no observed installation or request for this exporter.
  - value: workload starting or rolling out
    status: recorded
    when: The workload health rules are waiting for startup or a rollout.
    meaning: Workload readiness is still pending.
  - value: unknown
    status: limitation
    when: A required read, converted scrape, job list, or health detail is unavailable, or an endpoint has no named
      port.
    meaning: The reason explains which observation is missing.
  - value: not applicable
    status: not_applicable
    when: There is no PlatformMonitoring installation or exporter workload.
    meaning: There is no installation to check.
sources:
  - text: Exporter installation and monitor settings
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/076f79eea5ae095642c0d98e6b26929bf7c0e6ae/controllers/kubestatemetrics/reconciler.go
---

## What it checks

Check whether Kube-state-metrics is installed and wired into VMAgent scrape configuration.

## How to check it

### 1. Read the exporter settings

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}'\
'{.spec.kubeStateMetrics.install}{"\t"}{.spec.kubeStateMetrics.serviceMonitor.install}{"\n"}{end}'
```

The columns show the installation name, exporter install flag, and monitor install flag. The
`spec.kubeStateMetrics.install` flag requests this exporter. The
`spec.kubeStateMetrics.serviceMonitor.install` flag can turn its ServiceMonitor off.

### 2. Find the exporter workload

```bash
kubectl --context <context> get deployments.apps -A --field-selector metadata.name=kube-state-metrics \
  -o 'custom-columns=NAME:.metadata.name,SELECTOR:.spec.selector,STATUS:.status'
```

The workload shows the pod selector, desired pods, and reported status.

### 3. Check workload readiness

```bash
kubectl --context <context> -n <namespace> get pods \
  -o 'custom-columns=NAME:.metadata.name,READY:.status.conditions[?(@.type=="Ready")].status,'\
'READY-SINCE:.status.conditions[?(@.type=="Ready")].lastTransitionTime,'\
'STARTED:.status.startTime,DELETE-BY:.metadata.deletionTimestamp,'\
'WAITING:.status.containerStatuses[*].state.waiting.reason'
```

HLT-001 excludes exporter workloads. This check uses the same workload health rules. Kubernetes failures
such as CrashLoopBackOff count immediately. Pods that stay unready outside a rollout and pods
overdue for termination have a 10-minute grace period, measured against the snapshot time.

### 4. Inspect the ServiceMonitor

```bash
kubectl --context <context> -n <namespace> get servicemonitors.monitoring.coreos.com <name> -o yaml
```

The monitor shows the target namespaces, Service label selector, and named ports.

### 5. Inspect the exporter Service

```bash
kubectl --context <context> -n <namespace> get services <name> -o yaml
```

The Service shows its labels and named ports.

### 6. Inspect the converted scrape configuration

```bash
kubectl --context <context> -n <namespace> get vmservicescrapes.operator.victoriametrics.com <name> -o yaml
```

The VMServiceScrape shows the effective selectors and ports. SCR-001 extracts the generated VMAgent job names.
Each monitor endpoint must have its indexed job.

## Limits

Job names establish whether the indices appear in the generated configuration. An edit that reuses an existing
index can leave the same job name while reconciliation is pending. Verifying metric delivery requires a query to
the VictoriaMetrics API.
