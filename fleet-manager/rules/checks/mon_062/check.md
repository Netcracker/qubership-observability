---
title: Consul monitoring
node: applications.infrastructure.consul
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
    url: https://github.com/Netcracker/qubership-consul/commit/4f32fae8fed51ecc3b5949454ccf7d702891fbaf
---

## What it checks

Each row covers one chart release and agent role. The server uses a StatefulSet and the client uses a DaemonSet. The
client row applies when its DaemonSet or ServiceMonitor exists. If Fleet Manager knows the release and cannot list
DaemonSets, it shows the client row as unknown. Both global metrics flags are needed to set native metrics retention.
An agent's ServiceMonitor can exist independently of those flags.

Research reference INF-MON-CON-001 in `research/telemetry-checks/2026-11-13/infrastructure-monitoring.md`.

## How to check it

### 1. Find the installation and its ServiceMonitor

```bash
kubectl --context <context> get statefulsets,daemonsets -A
kubectl --context <context> -n <namespace> get servicemonitors.monitoring.coreos.com
```

The monitoring switch lives in Helm values. Kubernetes does not record that setting as installation intent.
An absent expected ServiceMonitor gives `monitoring not enabled` for the part. A present monitor with a broken
chain gives a problem.

### 2. Check the monitoring workload

```bash
kubectl --context <context> -n <namespace> get statefulsets,daemonsets,pods
```

The workload health rules are the same as in HLT-001 through HLT-004. Kubernetes failure verdicts count
immediately. A pod that has not started, stays unready outside a rollout, or is overdue for termination can
become a problem after 10 minutes.

### 3. Check ServiceMonitor wiring

```bash
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o jsonpath='{.spec.namespaceSelector}{"\n"}{.spec.selector}{"\n"}{.spec.endpoints[*].port}{"\n"}'
kubectl --context <context> -n <namespace> get service <service> \
  -o jsonpath='{.metadata.labels}{"\n"}{.spec.selector}{"\n"}{.spec.ports}{"\n"}'
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o 'custom-columns=SCHEME:.spec.endpoints[*].scheme,PATH:.spec.endpoints[*].path'
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o 'custom-columns=FORMAT:.spec.endpoints[*].params.format,CA:.spec.endpoints[*].tlsConfig.ca.secret.name'
kubectl --context <context> -n <namespace> get servicemonitor <monitor> \
  -o 'custom-columns=ACL:.spec.endpoints[*].bearerTokenSecret.name'
```

The server and client monitors use the corresponding HTTP or HTTPS port. The endpoint must use
`/v1/agent/metrics` with `format=prometheus`. Inspect its scheme, path, format, and reference names.

For each declared CA or ACL token Secret reference, Fleet Manager requests only the named object's metadata.
In the result from Step 4, find the row for the release and agent role under MON-062. A missing Secret gives
`monitor not wired`. An unverifiable lookup gives `unknown`. In either case, the row reason identifies the
Secret lookup as the cause. When the referenced Secrets exist, the check proceeds to scrape job verification.
The Secret's keys, values, and credential validity are outside the check.
The generated ClusterRole grants named GET access for the default Consul Secret names. Configure namespaced GET
access for explicitly configured references or custom release names.

### 4. Check the generated scrape jobs

```bash
fleet-manager collect --context <context> --output <result-file>
```

Check SCR-001 in the result for access to the generated configuration. The monitoring row's evidence shows
matching jobs as `serviceScrape/<namespace>/<monitor>/<endpoint-index>`. Fleet Manager extracts job names from
the VMAgent owned by PlatformMonitoring.

A controller can establish a workload failure even when Fleet Manager cannot list Pods.

HTTPS endpoints can use the default trust store without a CA Secret reference.

## Limits

The snapshot establishes workload readiness and configured collection. Target health and ingestion are outside
this check.
