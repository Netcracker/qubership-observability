---
title: Kubernetes component monitors
node: monitoring.operators.cluster-metrics
scope: cluster
values:
  - value: wired
    status: ok
    when: All requested monitors have configured jobs for their endpoints and ready targets.
    meaning: The requested cluster component scrapes are structurally wired.
  - value: missing
    status: problem
    when: A requested monitor is absent.
    meaning: The corresponding cluster component lacks its expected monitor.
  - value: not wired
    status: problem
    when: A requested monitor has no configured job, is missing an endpoint, or has no matching ready target.
    meaning: At least one requested cluster component scrape is incomplete.
  - value: excluded by the platform
    status: recorded
    when: All component monitors are switched off or excluded by the platform settings.
    meaning: The reported omissions follow the installation settings.
  - value: unknown
    status: limitation
    when: A required read, scrape configuration, or target selector is unavailable and no problem has been established.
    meaning: The check cannot verify all requested monitors.
  - value: not applicable
    status: not_applicable
    when: There is no PlatformMonitoring installation.
    meaning: There are no PlatformMonitoring component monitor settings to check.
sources:
  - text: Component monitor templates and installation settings
    url: https://github.com/Netcracker/qubership-monitoring-operator/blob/v0.88.0/controllers/kubernetes-monitors/reconciler.go
---

## What it checks

Check the monitors for the API server, kubelet and cAdvisor, CoreDNS, NGINX Ingress, and etcd requested by
PlatformMonitoring. These monitors supply the cluster metrics used to diagnose Kubernetes components.

## How to check it

### 1. Read the monitor settings

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A
```

The `spec.kubernetesMonitors.*.install` flags request the monitors. The `spec.publicCloudName` values
`aws`, `azure`, and `google` exclude CoreDNS and etcd even when their install flag is true. When the OpenShift
Route API is served, the operator excludes NGINX Ingress. An observed Helm-managed `etcd` ServiceMonitor can still
request a scrape when the controller's etcd flag is off and the cloud name is empty.

### 2. Inspect the generated monitor

```bash
kubectl --context <context> -n <namespace> get servicemonitors,podmonitors
```

The operator prefixes the component monitor names with its namespace. The VMAgent job list establishes selection.
The kubelet monitor supplies both `/metrics` and `/metrics/cadvisor`.

### 3. Inspect the selected targets

```bash
kubectl --context <context> get endpointslices,pods -A
```

For a ServiceMonitor, the EndpointSlice supplies ready backends on the selected Service ports. For a PodMonitor,
the Pod Ready condition and container ports establish wiring.

## Limits

The Cluster metrics leaf groups these installation-owned monitors. The check lists each component in the details
because the report's service entries identify Services and cannot represent disabled components or pod-only scrapes.
Target readiness and port wiring do not establish that VMAgent can authenticate to a target or successfully scrape it.
The snapshot does not contain the Kubernetes server minor version needed to identify the OpenShift 3.11
CoreDNS exclusion.
