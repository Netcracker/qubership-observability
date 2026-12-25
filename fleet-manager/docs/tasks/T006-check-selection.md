# T006: Choose the checks to implement

| Field | Value |
| --- | --- |
| Status | Done: every approved check is implemented (December 24, 2026); open questions 14, 15, 17, and 18 remain |

## Task

Combine the checks proposed at the December 8, 2026 meeting with the candidates from the
[telemetry checks research](../../research/telemetry-checks/2026-11-13/catalog.md), and choose the set to implement
next. Approve or reject each check in the [summary](#summary), then hand the approved set to implementation.

## Done when

- Every check in the summary has a decision: approved, rejected, or postponed.
- Every [open question](#open-questions) has an answer or is moved to the check it blocks.
- The approved set is split into implementation tasks.

## How to read this list

Each check has a category, a name, the problem it helps with, its logic in plain words, and its outcomes. Outcomes
use the report statuses:

| Status | Meaning in the report |
| --- | --- |
| `ok` | The check found what it looks for |
| `problem` | The check found a fault someone has to fix |
| `disabled` | The cluster's settings turn the feature off on purpose |
| `recorded` | An informational value, such as a number or a list, with no good or bad judgment |
| `limitation` | The check cannot decide, for example because access is denied; the value is `unknown` |
| `not_applicable` | The component the check looks at is not installed |

The `Priority` column says why a check is in the list:

| Priority | Meaning |
| --- | --- |
| Done | Implemented and in the report |
| Agreed | Agreed at the December 8 meeting |
| Discussed | Raised at the December 8 meeting without agreement |
| Per component | The minimum of one check for a component, such as an exporter or Kafka monitoring |
| Extra | Proposed from the research; not discussed at the meeting |

The `ID` column keeps the research ID where the check comes from the research. New checks get `HLT-` and `SCR-` IDs.

The `Decision` column holds the decision of December 15, 2026:

| Decision | Meaning |
| --- | --- |
| Approved | Implement in the first set |
| Approved, required | Implement in the first set; other approved checks depend on it |
| Approved, later | Implement after the first set; second or third priority |
| Merged into N | Implement as part of check N, not as a check of its own |
| Rejected | Do not implement; remove the check from the report if it is already there |
| Done | Already in the report; kept, with nothing new to implement unless another decision changes it |

## Constraints

These come from the meeting and from the ADRs, and every check below follows them.

- Checks read the Kubernetes API with read-only access. They do not call service APIs, such as VictoriaMetrics or
  Jaeger, and do not run commands in containers.
- A check proves that the configuration is consistent, not that a metric, log, or trace reached its storage.
- A check decides from what the cluster contains: explicit settings, the objects that exist, and their status. It does
  not reproduce operator defaulting
  ([ADR-0005](../adr/0005-rule-variants-by-component-version.md)).
- A value such as the sampling fraction is shown as `recorded`, without a color.

## Summary

| # | Category | Check | ID | Priority | Source | Decision |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | Health | Health, one check each for Monitoring, Logging, Tracing, and Profiling | HLT-001 to HLT-004 | Agreed | Meeting | Approved |
| 2 | Component UI | UI routes match the installation settings, one check per UI | HLT-005 | Discussed | Meeting | Approved |
| 3 | Monitoring / Operators | Monitoring operator self-monitor | MON-010 | Done | Research | Done; low priority |
| 4 | Monitoring / Operators | Requested and materialized backend | MON-020 | Done | Research | Rejected: the fleet uses only VictoriaMetrics |
| 5 | Monitoring / Operators | Logging operator self-monitor | MON-001, MON-002 | Per component | Research | Approved, later |
| 6 | Monitoring / Operators | Log collector self-monitor | MON-003, MON-004 | Per component | Research | Approved |
| 7 | Monitoring / Operators | Prometheus and VictoriaMetrics operator self-monitor | MON-011, MON-012 | Extra | Research | Approved |
| 8 | Monitoring / Operators | Graylog metrics | MON-005 | Extra | Research | Rejected: not relevant, and lost logs are acceptable |
| 9 | Monitoring / Exporters | Exporter installed and scraped, one check per exporter | MON-030, MON-032, MON-040 to MON-047 | Agreed | Meeting and research | Approved |
| 10 | Monitoring / Kubernetes | Kubernetes component monitors | MON-033 to MON-037 | Extra | Research | Approved |
| 11 | Monitoring / Applications | ServiceMonitor wiring | MON-050 | Done | Research | Done; kept; checks the application, not the monitoring stack |
| 12 | Monitoring / Applications | PodMonitor wiring | MON-051 | Extra | Research | Approved; checks the application, not the monitoring stack |
| 13 | Monitoring / Infrastructure | Component monitoring enabled and scraped, one check per component | INF-MON-* | Agreed | Meeting and research | Approved; checks the application, not the monitoring stack |
| 14 | Logging | Installed collectors | LOG-001 | Done | Research | Done; kept |
| 15 | Logging | Standard container log input | LOG-002 | Done | Research | Done; kept |
| 16 | Logging | Excluded log paths | LOG-003 | Agreed | Meeting and research | Approved |
| 17 | Logging | System and audit log sources | LOG-005 | Agreed | Meeting and research | Approved |
| 18 | Logging | Log destinations | LOG-007 | Agreed | Meeting and research | Approved |
| 19 | Logging | Custom pipeline rules | LOG-006 | Extra | Research | Approved, later |
| 20 | Tracing | Tracing enabled in the application | TRC-001 | Agreed | Meeting and research | Approved |
| 21 | Tracing | Sampling fraction | TRC-005 | Agreed | Meeting and research | Approved |
| 22 | Tracing | Traces go through the tracing proxy | TRC-004 | Agreed | Meeting and research | Approved |
| 23 | Tracing | Tracing proxy installed | TRC-008 | Agreed | Meeting and research | Approved |
| 24 | Tracing | Tracing proxy sends to Jaeger | TRC-011 | Extra | Research | Merged into 22 |
| 25 | Tracing | Sampling in the tracing proxy | TRC-012 | Extra | Research | Approved |
| 26 | Tracing | Jaeger collector available | TRC-013 | Agreed | Meeting and research | Approved |
| 27 | Profiling | Profiler server installed | PRF-QUB-001 | Agreed | Meeting and research | Approved |
| 28 | Profiling | Profiling enabled in the application | PRF-QUB-002, PRF-QUB-003 | Agreed | Meeting and research | Approved |
| 29 | Profiling | Profiler destination | PRF-QUB-004, PRF-QUB-010 | Agreed | Meeting and research | Approved, later: the address is usually the same everywhere |
| 30 | Profiling | eBPF tools inventory | PRF-EBPF-001 | Agreed | Meeting and research | Approved |
| 31 | Monitoring / Shared logic | Monitor selection from the generated scrape configuration; replaces the selector logic of MON-050 | SCR-001 | Extra | Meeting and review | Approved, required |

## Observability component health

The health checks look only at the workloads of observability components, never at the rest of the cluster. A row in the
result names the component, the workload, and the pod.

A check finds the workloads in two steps:

1. Find each installation by its custom resource, as the
   [autodiscovery research](../../research/telemetry-checks/2026-11-13/autodiscovery.md) describes:
   `PlatformMonitoring` for Monitoring, `LoggingService` for Logging, and the chart labels for tracing, profiling, and
   the exporters. For an infrastructure component, the custom resource that enables its monitoring, such as
   `PatroniServices`, names the monitoring workload.
2. Take the Deployments, StatefulSets, and DaemonSets that the installation owns, through owner references or its chart
   labels, and their pods.

The health logic needs no expected values per component. Each workload stores its desired state and its actual state
in Kubernetes: a Deployment has its desired replicas in `spec` and its ready replicas in `status`, and a DaemonSet has
the number of nodes it should run on. A pod records why a container waits or why the pod is pending. The only part that
depends on the component is step 1, which the per-component checks need anyway.

### 1. Health (one check each for Monitoring, Logging, Tracing, and Profiling)

- **Problem it helps with:** a component that keeps restarting, cannot start, or runs fewer pods than it should sends
  nothing, or only part of its data. These failures appear after a successful installation, and a deployment check does
  not see them. The meeting agreed on three signs: crash loops, stuck pods, and a replica count that differs from the
  desired one in either direction.
- **Logic:** there is one check for each signal: Monitoring, Logging, Tracing, and Profiling. The four checks share one
  rule and differ only in the installations whose workloads they take. For each workload, the check looks for three
  signs:
  1. A failing container: it waits with `CrashLoopBackOff`, `ImagePullBackOff`, `ErrImagePull`, or
     `CreateContainerConfigError`. The row shows the restart count and the last termination reason, such as
     `OOMKilled`.
  2. A stuck pod: it is `Pending`. The reason comes from the scheduling condition, such as too little CPU, a node
     selector, or a taint, or from a PersistentVolumeClaim that is not bound or names a StorageClass that does not
     exist. A pod pending for less than a threshold is still starting.
  3. A wrong replica count: a Deployment or StatefulSet has fewer ready replicas than desired, or a DaemonSet has fewer
     ready pods than the nodes it should run on, or pods run on nodes where they should not. Pods that have been
     terminating for longer than a threshold count as extra. A workload in the middle of a rollout is reported as such,
     because a run can catch a temporary state.

  The check shows one row per workload, and its value in the cluster cell is the worst row. Workloads that have a check
  of their own, such as exporters and the monitoring agents of infrastructure components, are left to that check, so
  one failure turns one cell red.
- **Outcomes,** for each workload row and for the check as a whole:
  - healthy (`ok`);
  - failing, stuck, fewer ready, more pods than expected (`problem`): the row names the pods, the containers, the
    reasons, and the numbers;
  - starting, rollout in progress (`recorded`);
  - scaled to zero (`disabled`);
  - unknown (`limitation`);
  - not applicable (`not_applicable`): the signal is not installed.

| Check | ID | Workloads it covers | Decision |
| --- | --- | --- | --- |
| Monitoring health | HLT-001 | The monitoring operator, the backend operator, the backend agent and storage, and the other workloads of the monitoring installation | Approved |
| Logging health | HLT-002 | The logging operator, FluentD, Fluent Bit, and the other workloads of the logging installation | Approved |
| Tracing health | HLT-003 | The tracing proxy and the Jaeger workloads | Approved |
| Profiling health | HLT-004 | The profiler backend, Alloy, and Beyla | Approved |

In the report, each health check is a leaf at the top of its signal, and its cell turns the signal red:

```text
Monitoring                    ✗
├─ Health                     ✗  2 of 14 workloads: vmagent CrashLoopBackOff, …
├─ Operators and exporters    ✓
│  └─ …
Logging                       ✓
├─ Health                     ✓
├─ Installed collectors       ✓
Tracing                       ✓
├─ Health                     ✓
…
```

The expanded check lists the workloads:

| Workload | Result | Details |
| --- | --- | --- |
| vmagent | failing | `CrashLoopBackOff`, 37 restarts |
| node-exporter | fewer ready | 4 of 5 ready; one pod cannot be scheduled |
| vmsingle | healthy | |

The fleet table gets four health columns, one per signal.

### 2. UI routes match the installation settings (HLT-005)

- **Problem it helps with:** a UI such as Grafana or Jaeger is installed, but nobody can open it because its Ingress or
  HTTPRoute is missing.
- **Logic:** this check cannot be generic. Each UI has its own setting that asks for a route, so it becomes one check
  per UI: Grafana, the VictoriaMetrics UI, Jaeger, Graylog, and the others. Each reads the explicit setting in its own
  custom resource or chart, and checks that the route exists and points to an existing Service with ready endpoints. A
  route that the settings do not ask for is not a fault: it can be turned off on purpose.
- **Outcomes:**
  - route present (`ok`);
  - route missing, or its Service missing (`problem`);
  - route not requested (`recorded`);
  - unknown (`limitation`); not applicable (`not_applicable`).
- **Open:** the research did not trace the route settings of each UI. See [open questions](#open-questions).

## Monitoring: operators and backend

### 3. Monitoring operator self-monitor (MON-010): done

- **Problem it helps with:** if the monitoring operator fails, its own metrics must show it.
- **Logic:** a PodMonitor for the operator exists and selects the operator's pods on a port they expose.
- **Outcomes:** present (`ok`); missing, selector mismatch (`problem`); unknown (`limitation`); not applicable
  (`not_applicable`).

### 4. Requested and materialized backend (MON-020): done

- **Problem it helps with:** shows which metrics backend is installed, VictoriaMetrics or Prometheus, and whether the
  operator created its agent and storage.
- **Logic:** read the explicit backend request in `PlatformMonitoring` and the backend objects the installation owns.
  [T005](T005-rule-cases-from-recordings.md) changes the check to read only an explicit `install: true`.
- **Outcomes:** VictoriaMetrics, Prometheus (`ok`); VMAgent missing, VMSingle missing, Prometheus missing (`problem`);
  the observed backend when nothing is requested explicitly (`recorded`); unknown (`limitation`); not applicable
  (`not_applicable`).

### 5. Logging operator self-monitor (MON-001, MON-002)

- **Problem it helps with:** a failing logging operator stays invisible without its own metrics. In the inspected
  version, the research found that the operator generates the PodMonitor for port `http-metrics`, while its pods
  declare port `metrics`.
- **Logic:** if the operator Deployment sets `SKIP_METRICS_SERVICE=true`, the monitor is skipped on purpose. Otherwise
  the PodMonitor `logging-operator-metrics` must exist, and its port must match a port of the operator's pods.
- **Outcomes:** present (`ok`); skipped (`disabled`); missing, port mismatch (`problem`); unknown (`limitation`);
  not applicable (`not_applicable`).

### 6. Log collector self-monitor (MON-003, MON-004)

- **Problem it helps with:** if FluentD or Fluent Bit stops sending logs, its own metrics are the first place that
  shows it.
- **Logic:** for each installed collector, the PodMonitor exists, selects the collector pods, and every endpoint port
  matches a pod port.
- **Outcomes:** present (`ok`); missing, partly wired (`problem`); unknown (`limitation`); not applicable
  (`not_applicable`).

### 7. Prometheus and VictoriaMetrics operator self-monitor (MON-011, MON-012)

- **Problem it helps with:** the backend operator converts monitors into scrape configuration. If it fails, new
  monitors stop working.
- **Logic:** for the active backend's operator, the PodMonitor or ServiceMonitor exists and selects its pods.
- **Outcomes:** present (`ok`); paused (`disabled`); missing (`problem`); unknown (`limitation`); not applicable
  (`not_applicable`).

### 8. Graylog metrics (MON-005)

- **Problem it helps with:** Graylog overload causes lost logs, and its metrics show it.
- **Logic:** the ServiceMonitor `graylog-service-monitor` exists, selects the Graylog Service, and its ports exist on
  that Service.
- **Outcomes:** present (`ok`); missing, wiring mismatch (`problem`); unknown (`limitation`); not applicable
  (`not_applicable`).

## Monitoring: exporters

### 9. Exporter installed and scraped (one check per exporter)

- **Problem it helps with:** an exporter is enabled in the settings, but its metrics are missing because the workload
  did not start, crashes, or is not a scrape target. The meeting agreed on this check as the end-to-end check inside
  Kubernetes.
- **Logic:** an exporter is requested when `PlatformMonitoring` enables it explicitly, or installed when its workload
  exists. For each such exporter:
  1. the workload exists, and its pods are healthy, by the same logic as the health checks;
  2. its ServiceMonitor exists, unless the settings turn the monitor off;
  3. the monitor selects the exporter's Service on a port that the Service has, with ready endpoints;
  4. the monitor's job is in the generated scrape configuration (31).
- **Outcomes:**
  - scraped (`ok`);
  - workload missing, pods not ready, monitor missing, monitor not wired (`problem`): the row names the broken step;
  - monitor turned off by a setting (`disabled`);
  - not requested (`recorded`);
  - unknown (`limitation`); not applicable (`not_applicable`).
- **Not covered:** that the backend has the exporter's metrics. That needs the VictoriaMetrics API.

| Exporter | What it measures | ID | Priority | Decision |
| --- | --- | --- | --- | --- |
| kube-state-metrics | State of Kubernetes objects | MON-030 | Per component | Approved |
| node-exporter | Node CPU, memory, disks | MON-032 | Per component | Approved |
| Blackbox exporter | Endpoint availability probes | MON-040 | Per component | Approved |
| JSON exporter | Metrics from JSON endpoints | MON-041 | Per component | Approved |
| Network latency exporter | Network latency between nodes | MON-042 | Per component | Approved |
| Version exporter | Versions of installed components | MON-043 | Per component | Approved |
| Cloud events exporter | Kubernetes events as metrics | MON-044 | Per component | Approved |
| Goldpinger | Connectivity between nodes | MON-045 | Per component | Approved |
| SSL exporter | TLS certificate expiry on endpoints | MON-046 | Per component | Approved |
| Certificate exporter | Expiry of certificates in Secrets and files | MON-047 | Per component | Approved |

### 10. Kubernetes component monitors (MON-033 to MON-037)

- **Problem it helps with:** without them there are no metrics from the Kubernetes API server, the kubelet and
  containers, CoreDNS, the NGINX Ingress controller, or etcd.
- **Logic:** for each monitor that `PlatformMonitoring` requests, the monitor exists and selects an existing Service or
  pods with ready endpoints. Public clouds exclude some monitors on purpose.
- **Outcomes:** wired (`ok`); missing, not wired (`problem`); excluded by the platform (`recorded`); unknown
  (`limitation`); not applicable (`not_applicable`).

## Monitoring: applications

### 11. ServiceMonitor wiring (MON-050): done

- **Problem it helps with:** an application publishes a ServiceMonitor, but its metrics do not reach the backend.
- **Logic:** the backend selects the monitor, the monitor selects Services, the port names match, and the endpoints are
  ready. Check 31 replaces the way it decides that the backend selects the monitor.
- **Outcomes:** selected and structurally wired (`ok`); monitor unselected, no selected service, named port missing,
  no ready endpoint (`problem`); unknown (`limitation`); not applicable (`not_applicable`).

### 12. PodMonitor wiring (MON-051)

- **Problem it helps with:** the same as MON-050, for applications that publish a PodMonitor instead.
- **Logic:** the monitor's job is in the generated scrape configuration (31), the monitor selects pods, and every
  endpoint port matches a container port.
- **Outcomes:** selected and structurally wired (`ok`); monitor unselected, no selected pod, named port missing
  (`problem`); unknown (`limitation`); not applicable (`not_applicable`).

## Monitoring: infrastructure components

### 13. Component monitoring enabled and scraped (one check per component)

- **Problem it helps with:** teams cannot say which monitoring is enabled for their databases and brokers. The meeting
  called this check a must.
- **Logic:** read the component's custom resource, such as `PatroniServices` for PostgreSQL or `KafkaService` for Kafka.
  If monitoring is not enabled there explicitly, report that as information. If it is enabled, check the same chain as
  for exporters: the monitoring workload exists and is healthy, its ServiceMonitor selects its Service on an existing
  port, and the monitor's job is in the generated scrape configuration (31).
- **Outcomes:**
  - scraped (`ok`);
  - enabled, but the workload is missing or not ready, or the monitor is missing or not wired (`problem`);
  - monitoring not enabled (`recorded`);
  - unknown (`limitation`);
  - component not installed (`not_applicable`).

| Component | What the check looks at | ID | Priority | Decision |
| --- | --- | --- | --- | --- |
| PostgreSQL | Metric collector and its scrape | INF-MON-PG-001, PG-002 | Per component | Approved |
| PostgreSQL | Query exporter | INF-MON-PG-004 | Extra | Approved |
| PostgreSQL | pgBackRest backup exporter | INF-MON-PG-005 | Extra | Approved |
| Kafka | Monitoring agent | INF-MON-KAF-001 | Per component | Approved |
| Kafka | Broker JMX metrics | INF-MON-KAF-002 | Extra | Approved |
| Kafka | Consumer lag exporter | INF-MON-KAF-003 | Extra | Approved |
| ZooKeeper | Monitoring agent | INF-MON-ZOO-001 | Per component | Approved |
| ZooKeeper | JMX metrics | INF-MON-ZOO-002 | Extra | Approved |
| Redis | Monitoring agent | INF-MON-RED-001 | Per component | Approved |
| RabbitMQ | Prometheus plugin and its scrape | INF-MON-RAB-001 | Per component | Approved |
| Cassandra | Cassandra exporter | INF-MON-CAS-001 | Per component | Approved |
| MongoDB | Prometheus exporter | INF-MON-MGO-001 | Per component | Approved |
| Consul | Agent metrics | INF-MON-CON-001 | Per component | Approved |
| ClickHouse | Metrics exporter | INF-MON-CH-001 | Per component | Approved |
| OpenSearch | Monitoring agent | INF-MON-OS-001 | Per component | Approved |

## Logging

### 14. Installed collectors (LOG-001): done

- **Problem it helps with:** shows which collectors run: FluentD, Fluent Bit, or Fluent Bit in the HA layout.
- **Logic:** read the collector sections of the `LoggingService`.
- **Outcomes:** the list of collectors (`ok`); none (`problem`); unknown (`limitation`).

### 15. Standard container log input (LOG-002): done

- **Problem it helps with:** shows whether the collectors read container logs from the nodes.
- **Logic:** read the `containerLogging` setting of each installed collector.
- **Outcomes:** Configured (`ok`); Not configured (`disabled`); Partly configured (`recorded`); unknown (`limitation`);
  not applicable (`not_applicable`).
- **Not covered:** applications that do not write to stdout.

### 16. Excluded log paths (LOG-003)

- **Problem it helps with:** "why are there no logs from my service?" Teams excluded noisy services by path, namespace,
  or pod name, and later forgot about it. The meeting rated this check as the most useful for logging.
- **Logic:** read the exclusions from the `LoggingService` and from the collector configuration that the pods mount.
  Match each pattern against the log paths of the pods in the cluster, and list the namespaces and pods whose logs are
  dropped.
- **Outcomes:** no exclusions (`ok`); exclusions present (`recorded`): the row lists the patterns and the matching pods;
  unknown (`limitation`): the configuration cannot be read; not applicable (`not_applicable`).

### 17. System and audit log sources (LOG-005)

- **Problem it helps with:** shows whether node system logs and audit logs are collected. This is often asked during
  security reviews.
- **Logic:** for each collector, read the settings for system logs, system audit, Kubernetes audit, and API server
  audit, and check that the mounted configuration includes the matching input.
- **Outcomes:** for each source, collected (`ok`) or not collected (`recorded`); unknown (`limitation`); not applicable
  (`not_applicable`).

### 18. Log destinations (LOG-007)

- **Problem it helps with:** "where do the logs go?" The answer is needed before looking for lost logs.
- **Logic:** read the enabled outputs, such as Graylog, Loki, HTTP, and OpenTelemetry, from the `LoggingService` and
  from the output section of the mounted configuration. A simple text parse of the configuration is enough. Show the
  destination host and port without credentials. If the host is a Service in the cluster, check that it exists.
- **Outcomes:** the list of destinations (`recorded`); no destination (`problem`); destination Service missing
  (`problem`); unknown (`limitation`); not applicable (`not_applicable`).
- **Not covered:** that the destination accepts the logs.

### 19. Custom pipeline rules (LOG-006)

- **Problem it helps with:** custom input, filter, or output settings explain why a collector behaves differently from
  the defaults.
- **Logic:** read whether the custom input, filter, output, and Lua script settings are set, and whether the mounted
  configuration contains them.
- **Outcomes:** the list of custom parts present (`recorded`); none (`ok`); unknown (`limitation`); not applicable
  (`not_applicable`).

## Tracing

### 20. Tracing enabled in the application (TRC-001)

- **Problem it helps with:** shows which applications send traces at all.
- **Logic:** for each application container, read `TRACING_ENABLED` from its environment or from the ConfigMap it
  references.
- **Outcomes:** enabled (`ok`); disabled explicitly (`disabled`); not set (`recorded`); unknown (`limitation`).

### 21. Sampling fraction (TRC-005)

- **Problem it helps with:** "tracing is on, so why are there no traces?" A fraction such as `0.01` keeps one request
  in a hundred.
- **Logic:** for applications with tracing on, read `TRACING_SAMPLER_PROBABILISTIC`, or `OTEL_TRACES_SAMPLER` and
  `OTEL_TRACES_SAMPLER_ARG`. When none is set, show the contract default, `0.01`, marked as the default.
- **Outcomes:** the fraction as a number (`recorded`); unknown (`limitation`); not applicable (`not_applicable`):
  tracing is off.

### 22. Traces go through the tracing proxy (TRC-004)

- **Problem it helps with:** the agreed path is application, then the tracing proxy (now the OpenTelemetry Collector),
  then Jaeger. An application that sends straight to Jaeger or elsewhere breaks that path.
- **Logic:** for applications with tracing on, read `TRACING_HOST`, or the OTLP endpoint variables. An unset
  `TRACING_HOST` means the default `nc-diagnostic-agent`. Find the Service that this host resolves to, and check that
  it is the tracing proxy and has ready endpoints.
- **Outcomes:** through the proxy (`ok`), with a mark when the default is used; bypasses the proxy (`problem`);
  destination not found (`problem`); unknown (`limitation`); not applicable (`not_applicable`).

### 23. Tracing proxy installed (TRC-008)

- **Problem it helps with:** if the proxy does not run, no application trace reaches Jaeger.
- **Logic:** find the OpenTelemetry Collector Deployment by its labels and image, and read its ready replicas.
- **Outcomes:** present (`ok`); not ready (`problem`); not found (`not_applicable`); unknown (`limitation`).

### 24. Tracing proxy sends to Jaeger (TRC-011)

- **Problem it helps with:** the proxy runs, but sends traces to a wrong or missing address.
- **Logic:** read the exporter address from the proxy configuration ConfigMap, and check that it names the Jaeger
  collector Service in the cluster.
- **Outcomes:** sends to Jaeger (`ok`); address not found in the cluster (`problem`); external address (`recorded`);
  unknown (`limitation`); not applicable (`not_applicable`).

### 25. Sampling in the tracing proxy (TRC-012)

- **Problem it helps with:** the proxy can drop traces on top of the application sampling: its default policies
  include a 10% probability policy. Together the two explain missing traces.
- **Logic:** read the tail sampling policies and filters from the proxy configuration.
- **Outcomes:** the list of policies with their percentages (`recorded`); none (`recorded`); unknown (`limitation`);
  not applicable (`not_applicable`).

### 26. Jaeger collector available (TRC-013)

- **Problem it helps with:** the place where traces are stored must run.
- **Logic:** the Jaeger collector Deployment exists and has ready replicas, and its Service has ready endpoints.
- **Outcomes:** available (`ok`); not ready (`problem`); not installed (`not_applicable`); unknown (`limitation`).
- **Not covered:** that the storage is writable and that traces exist.

## Profiling

### 27. Profiler server installed (PRF-QUB-001)

- **Problem it helps with:** without the server, the profiler agents in applications send data nowhere.
- **Logic:** the profiler collector StatefulSet exists and has ready replicas. Show its image version.
- **Outcomes:** present (`ok`); not ready (`problem`); not installed (`not_applicable`); unknown (`limitation`).

### 28. Profiling enabled in the application (PRF-QUB-002, PRF-QUB-003)

- **Problem it helps with:** shows which applications are profiled.
- **Logic:** read `NC_DIAGNOSTIC_MODE` from the container environment: `prod` or `dev` is on, and `off` is off.
  `NC_DIAGNOSTIC_ESC_ENABLED=false` turns attachment off. Not every service is in Java, so an unset value cannot be read
  the same way everywhere. Where the application has the contract label for its technology, use it: a Java service with
  no setting is reported separately. Test this rule on real clusters for false positives.
- **Outcomes:** enabled (`ok`); disabled (`disabled`); not set in a Java service (`recorded`); not set, technology
  unknown (`recorded`); not applicable for a non-Java service (`not_applicable`); unknown (`limitation`).

### 29. Profiler destination (PRF-QUB-004, PRF-QUB-010)

- **Problem it helps with:** the agent is on, but sends data to a host that does not exist.
- **Logic:** for applications with profiling on, read `NC_DIAGNOSTIC_AGENT_SERVICE`. An unset value means the default
  `nc-diagnostic-agent`. Check that the host is a Service in the cluster that leads to the profiler collector, with
  ready endpoints.
- **Outcomes:** reaches the profiler (`ok`), with a mark when the default is used; destination not found (`problem`);
  unknown (`limitation`); not applicable (`not_applicable`).

### 30. eBPF tools inventory (PRF-EBPF-001)

- **Problem it helps with:** Alloy and Beyla are optional and run only in some installations, and nobody has the full
  list of where.
- **Logic:** find Alloy and Beyla workloads by image and labels. For each, show the namespace, the number of nodes, and
  the signals its configuration turns on: profiles, traces, or metrics.
- **Outcomes:** installed (`recorded`), with the signal list; not installed (`not_applicable`); unknown
  (`limitation`).

## Monitoring: shared logic

### 31. Monitor selection from the generated scrape configuration (SCR-001)

- **Problem it helps with:** MON-050 and the checks that build on it repeat how the operator selects monitors: label
  and namespace selectors, `selectAllByDefault`, and the conversion of a ServiceMonitor into a VMServiceScrape. This is
  the most complex part of the rules, and it breaks when the operator changes.
- **Logic:** the operator writes the finished scrape configuration into a Secret. For VictoriaMetrics it is
  `vmagent-<name>` with the key `vmagent.yaml.gz`, which the VMAgent Deployment mounts; for Prometheus it is
  `prometheus-<name>` with the key `prometheus.yaml.gz`. The collector reads this Secret, unpacks it in memory, and
  keeps only the job names, such as `serviceScrape/<namespace>/<name>/<index>`. The Secret can hold passwords and
  tokens, so its content never reaches the snapshot or the report. A monitor is selected when its job is in the list.
- **One logic, no fallback:** this step replaces the selector logic. When the Secret cannot be read, the step is
  `unknown`; the check does not fall back to reproducing the operator's selection.
- **Outcomes** of the selection step in each check that uses it:
  - selected (`ok`): the job is in the configuration;
  - not selected (`problem`): the job is absent;
  - unknown (`limitation`): the Secret cannot be read, for example without the `get` permission on Secrets in the
    monitoring namespace.
- **Checks that change:** MON-050 drops its selector logic and reads the job list. PodMonitor wiring (12), the exporter
  checks (9), and the infrastructure checks (13) use the same step.
- **Not covered:** a job in the configuration does not prove that it has targets. VMAgent finds the targets at run
  time, so the port and endpoint checks stay. Only the target list from the VMAgent or Prometheus API shows what is
  actually scraped; see [Not proposed](#not-proposed).
- **Requires:** a collector change. The collector reads one Secret and extracts the job names in Go, because Rego
  cannot unpack gzip.

## Not proposed

| Check or idea | Why not now |
| --- | --- |
| CPU and memory usage thresholds | Postponed at the meeting: high memory usage is normal for some services, and no common threshold exists |
| Full comparison of the generated scrape configuration with all custom resources | Rejected at the meeting as too complex: it repeats the operator's configuration generation. Check 31 only looks up the job of each monitor |
| Actual scrape targets and their state from the VMAgent or Prometheus API | Postponed: needs the service API. Only this list shows that a target is scraped |
| HTTP probes of services through `exec` in a container | Rejected at the meeting: `exec` is not read-only |
| Tracing-enabled applications compared with the services that Jaeger has | Postponed: needs the Jaeger API |
| Metrics, logs, and traces actually delivered | Postponed: needs the service APIs |
| Collector own logs (LOG-004) | Rejected at the meeting as not useful |
| Profiler capture types and schedule (PRF-QUB-008) | Rejected at the meeting: these settings do not match the profiler as it is used |
| PostgreSQL exporter preparation flag (INF-MON-PG-003) | The flag prepares a database user; it does not install an exporter |
| Prometheus Probe and SSL exporter probes (MON-023, MON-048, MON-052) | Few installations use them; add when needed |
| Backend selection details: application selectors, VMAgent conversion, operator watch scope (MON-021, MON-022, MON-024, MON-025) | Already part of MON-050 and MON-051 |
| Kubernetes metrics coverage and unsupported control-plane settings (MON-031, MON-038) | Low value for the first set |
| Additional scrape configuration (MON-060) | Shows only Secret references; cannot show the jobs |
| Other tracing details (TRC-002, TRC-003, TRC-006, TRC-007, TRC-009, TRC-010, TRC-014, TRC-015) | Depend on the application framework or on Secret contents |
| Other profiler and eBPF details (PRF-QUB-005 to PRF-QUB-007, PRF-QUB-009, PRF-EBPF-002 to PRF-EBPF-012) | Low value until the base checks run on real clusters; eBPF node coverage is part of the profiling health check |
| Logging configuration evidence (LOG-008) | Not a check of its own: LOG-003, LOG-005, and LOG-007 read the mounted configuration |

## Report changes

- Informational values: the `recorded` status already shows a value without a color. The sampling fraction and the
  inventories above use it.
- Choosing checks by ID on the command line: postponed until a concrete need appears.

## Open questions

Questions 1 to 8 come from the proposal; 9 to 13 come from the decision of December 15, 2026 and the analysis; 14 to
18 come from the implementation.

1. **Temporary states.** Answered; see [Result](#result). Which thresholds separate a pod that is still starting or
   terminating from a stuck one (the health checks)? Proposed: 10 minutes.
2. **UI routes.** Which UIs need a route check (HLT-005), and which setting requests the route for each? The research
   did not trace them. The check is approved, so the analysis traced them. **Found** in the [UI routes
   research](../../research/telemetry-checks/2026-12-15/ui-routes.md): every Monitoring operator UI has an explicit
   `PlatformMonitoring` setting, `spec.<component>.ingress.install` or `httpRoute.install`, and the operator sets an
   owner reference on the route. For Graylog, Jaeger query, Goldpinger, VictoriaLogs, and the profiler UI the setting is
   only in Helm values, and Graylog and Jaeger create a route by default. **Proposed:** cover Grafana, VMAuth, VMSingle,
   VMAlert, and VMAlertmanager first; for Jaeger query and Graylog, check a route that exists and show a missing one as
   `recorded`; leave the rest out for now.
3. **Unset `TRACING_HOST` and `NC_DIAGNOSTIC_AGENT_SERVICE`.** Is `nc-diagnostic-agent` the default for every
   application, and is it a Service in each application namespace? **Found** in the [tracing and profiling defaults
   research](../../research/telemetry-checks/2026-12-15/tracing-profiling-defaults.md): it is the documented default,
   but no single library sets it. The profiler start script sets it for profiling. For tracing, each application sets
   its own default, and the core service charts set `TRACING_HOST` explicitly. The name is meant to be a Service in each
   application namespace, created by the `qubership-diag-proxy` chart, whose default Service name is `diag-proxy`. That
   proxy forwards profiles to the profiler collector and traces to `jaeger-collector.jaeger.svc`, not to the
   OpenTelemetry Collector. This contradicts the path that check 22 assumes; see question 13.
4. **Unset `NC_DIAGNOSTIC_MODE`.** The meeting proposed that a Java service with no setting has profiling off. The
   research found that the profiler start script treats an unset value as `prod`, which is on. Which one is right for
   the images in use? **Found:** both, depending on the image. The start script still turns an unset value into `prod`,
   but since base images v2.2.3 (February 20, 2026) the four Java profiler images set `ENV NC_DIAGNOSTIC_MODE=off`. An
   unset value in the pod spec is therefore off on current images and on in older ones, and the Kubernetes API does not
   show the image default. `NC_DIAGNOSTIC_ESC_ENABLED` turns the agent off only for the exact value `false`.
   **Proposed:** report an unset value as `recorded`, "not set, depends on the image", rather than as on or off.
5. **Which label names the technology** of a service, and how many services have it? **Found:**
   `app.kubernetes.io/technology`, with values such as `go`, `java-springboot`, `java-quarkus`, `java-others`, `python`,
   and `node-js`. The core service charts and several operators set it; no published document defines it. How many
   services carry it needs a cluster capture. A `java-*` value does not mean that the image has the profiler.
6. **Zero sampling.** Answered; see [Result](#result). Should tracing on with a sampling fraction of `0` be a `problem`,
   or stay `recorded`? **Found:** `TRACING_SAMPLER_PROBABILISTIC` defaults to `0.01`, and the contract allows 0.01 to
   1.0, so `0` is outside the contract. With `0` a ratio sampler never starts a trace, but the parent-based sampler, the
   Spring Boot default, still records spans of requests that the caller sampled. The decision stays with the owner.
7. **Aggregator and forwarder logging layout.** Its deprecation needs a separate decision. Until then, the logging
   checks support it.
8. **Reading the scrape configuration Secret.** Answered: the read-only access profile includes `get` on the backend's
   scrape configuration Secret (31), and the collector is extended to extract the job names. Without that permission,
   every selection step is `unknown`.
9. **Only VictoriaMetrics.** The fleet uses only VictoriaMetrics, so MON-020 is rejected. Do checks 7 and 31 then cover
   only the VictoriaMetrics operator and the `vmagent-<name>` Secret, and do the Prometheus branches in the existing
   rules go? MON-020 also reports a missing VMAgent or VMSingle; proposed: the monitoring health check (1) covers that.
10. **Application checks in the report.** Answered; see [Result](#result). Checks 11, 12, and 13 check how applications
    and infrastructure components expose their metrics, not the monitoring stack. Where do they go in the report tree
    and in the fleet table? Proposed: an "Applications" group next to the four signals.
11. **Check 24 inside check 22.** Check 22 then follows the whole path from the application through the tracing proxy to
    the Jaeger collector. Which outcome does the row show when the proxy sends to an external address, which check 24
    reported as `recorded`?
12. **Removing MON-020.** The check is in the report already. Removing it changes the rule set, the scenarios that
    expect it, and the report fixtures. Remove it in the first implementation task, or on its own?
13. **The tracing path.** Answered; see [Result](#result). Check 22 assumes that traces go from the application through
    the OpenTelemetry Collector to Jaeger. The research on question 3 found that the default destination,
    `nc-diagnostic-agent`, is the diag proxy, which sends traces straight to the Jaeger collector. Which path is the
    agreed one for the fleet, and does check 22 accept the diag proxy as a valid first hop?
14. **Upstream chart defects.** Open since December 24, 2026. The lab shows three findings that look like defects of
    the charts, not of Fleet Manager: the logging operator PodMonitor asks for port `http-metrics` while the operator
    pods declare `metrics` (MON-001, MON-051); the ClickHouse chart creates its backup monitor while the backup daemon
    is off; the Cassandra operator monitor selects `cassandra-services` while the operator Service is labelled
    `cassandra-operator` (MON-050). Report them to the chart owners?
15. **Passwords in the frontend RUM demo.** Open since December 24, 2026. The adversarial review found ten literal
    password fields in eight files of the two demo setups under `researches/frontend-rum/` (Docker Compose files and
    `.env` files), which predate the Fleet Manager work and publish database and Grafana ports. Outside this task:
    replace them with passwords generated outside Git, as a separate change?
16. **CLI usability.** Answered on December 24, 2026. Should `collect` and `render` keep replacing an existing output
    file, should `render -o -` write to standard output, should `rbac --service-account` print a token Secret that
    does not expire, is `checks list` built now, and should `help` with an unknown topic fail? **Owner's answer:**
    keep replacing by default, with no new flag; `render -o -` writes the report to standard output; the token Secret
    needs `--token-secret`; `checks list` is built; `help` with an unknown topic exits with 1.
17. **Branches no real cluster is known to reach.** Open since December 24, 2026, for the check set approver. The simplification
    reviewers kept several rule branches that no recording or case reaches and left the decision to drop them or add
    a case. One of them changes results: PRF-QUB-001 reports "command unavailable" when the collector's arguments
    are not `["collect"]`, which the chart hard-codes; dropping the branch, and the arguments from the check's reads,
    makes such a collector `present`. Drop it, or keep it for edited or future charts? The others change nothing
    visible and wait for a real example: the excluded input slot of the LOG-006 HA aggregator, and the other uncaught
    rule branches the simplification reviews listed.
18. **Inputs outside two checks' stated scope.** Open since December 24, 2026, for the check set approver. Each would
    widen what a check promises, so the rule fixes left them alone. PRF-QUB-004 reads the collector host and port from
    `ESC_COLLECTOR_HOST` only; should it also read `ESC_COLLECTOR_PORT` and `ESC_SSL_ENABLED`, whose proxy script
    defaults are 1717 for TLS and 1715 for plaintext? TRC-012 reports `unknown` for a `probabilistic_sampler` with no
    settings; should it treat that as the collector's defaults instead (not yet checked against the collector)?

## Analysis

This analysis prepares the split of the approved set into implementation tasks. It reads the branch
`feat/fleet-manager-check-selection` at commit `71a604d`. Paths are relative to `fleet-manager/`, and line numbers are
those of that commit. A statement marked **guess** is not settled by the code or the research and needs a check on a
cluster or in the upstream source. The research findings on questions 2 to 6 are in [Open questions](#open-questions).

### 1. Open questions 9 to 12

#### Question 9: only VictoriaMetrics

**What the code does today.** The collector and the capture tool have no Prometheus branch: `internal/collect` lists
whatever the rules declare, and `tools/capture/capture.sh` records every CRD kind the cluster serves. The Prometheus
branches are in the rules, their tests, the scenarios, and the documents.

| Where | Lines | What it is |
| --- | --- | --- |
| `rules/checks/mon_020/rule.rego` | 9, 23, 50-63, 65, 78-85, 101, 188-197 | The whole check: Prometheus request, Prometheus result, both backends |
| `rules/checks/mon_020/check.md` | 12-16, 28-32, 39-54 | Values `Prometheus`, `Prometheus missing`, `Prometheus observed`, `both backends ...` |
| `rules/lib/monitoring.rego` | 41, 47 | `prometheuses` key and `prometheus_requested` |
| `rules/lib/scrape.rego` | 7-10, 25, 35, 43, 85, 87, 91-93, 105, 107, 111-114, 247 | Backend choice between Prometheus and VMAgent; Prometheus selection; null selector for Prometheus |
| `rules/lib/scrape_test.rego` | 27-29 | Test of the Prometheus null selector |
| `rules/checks/mon_050/rule.rego` | 16 | Need on `monitoring.coreos.com/v1/prometheuses` |
| `rules/checks/mon_050/check.md` | 18, 62-65, 77, 92-111 | Step "Read Prometheus selection" and the Prometheus sources |
| `rules/checks/mon_010/check.md` | 29 | Cites MON-020 step 1 |
| `internal/evaluate/mon050_test.go` | 29, 77, 94, 106, 113, 179 | Generated snapshots with a Prometheus backend |
| `internal/evaluate/mon050_bench_test.go` | 73, 150-151 | Benchmark builds a Prometheus installation |
| `internal/evaluate/testdata/mon050-scan-results/prometheus-missing-and-multiple-slices.json` | whole file | Baseline for the Prometheus snapshot |
| `internal/scenario/case_dependencies_test.go` | 20, 50-51, 55 | Read dependencies of the Prometheus cases |
| `internal/scenario/replay_test.go` | 227-231, 371-385 | `verifyBackendAccess` denies `prometheuses` and `vmagents`, runs on `prometheus-backend` |
| `internal/catalog/catalog_test.go` | 353-410 | `TestBackendVerificationPrintsOnlyInstallFlags` parses the MON-020 install command |
| `testdata/scenarios/prometheus-backend/` | whole scenario | Recording after the switch to Prometheus, 5 cases |
| `testdata/scenarios/denied/versions.yaml` | 2, 23-24 | `denied` is derived from the `prometheus-backend` capture |
| `testdata/scenarios/vm-backend/cases/mon_020-both-requested.yaml` | whole case | Adds `spec.prometheus` to the PlatformMonitoring |
| `docs/Design.md` | 516, 744, 908, 914-934, 939-945 | MON-020 row and notes, MON-050 backend note, the MVP `ClusterRole` list |
| `docs/Architecture.md` | 232 | Context diagram names MON-020 |
| `docs/adr/0005-rule-variants-by-component-version.md` | 53, 198, 225 | History of MON-020; an accepted ADR, left as it is |

The CRD file `testdata/scenarios/crds/t002-kind/prometheuses.monitoring.coreos.com.json` can stay: the monitoring
operator installs the `monitoring.coreos.com` CRDs in a VictoriaMetrics installation too, and ServiceMonitor and
PodMonitor come from that group.

The lab cluster of [T002](T002-test-cluster.md) has the Prometheus backend active since the last capture ("the release
now has the Prometheus backend"), with VMAgent and VMSingle left over. It has to be switched back to VictoriaMetrics
before any new recording.

**Options.**

- **A. Remove every Prometheus branch.** MON-020 goes (question 12). `lib/scrape.rego` keeps only the VMAgent path, and
  check 31 later replaces even that. The `prometheus-backend` scenario goes, and `denied` is derived again from the
  `vm-backend` capture. ADR-0004 R4 allows deleting a scenario whose version set is no longer supported.
- **B. Remove MON-020 only, keep the Prometheus selection in `lib/scrape.rego`** until check 31 rewrites it. Fewer
  changes now, but `prometheus-backend` and its MON-050 case stay alive for a configuration the fleet does not run, and
  every new monitoring check has to decide what it does with a Prometheus backend.
- **C. Keep the branches dormant.** No work now, and every new check carries a second backend that no recording on a
  supported configuration covers.

**What HLT-001 can and cannot take over from MON-020.** The health logic of T006 needs no expected values: it reads
the workloads that exist. A VMAgent that the PlatformMonitoring requests but that the operator never created has no
workload, so a generic health row cannot see it. HLT-001 covers MON-020's `VMAgent missing` and `VMSingle missing` only
if it adds one expected-component step: for `spec.victoriametrics.vmAgent.install == true` and
`spec.victoriametrics.vmSingle.install == true`, the owned `VMAgent` or `VMSingle` and its workload must exist. This
reads explicit settings only, as MON-020 does today, so it stays within ADR-0005 R1.

**Recommendation.** Option A. Checks 7 and 31 cover only the VictoriaMetrics operator and the `vmagent-<name>` Secret.
HLT-001 gets the expected-component rows for VMAgent and VMSingle. Check 7 becomes "VictoriaMetrics operator
self-monitor" (MON-012 only).

#### Question 10: application checks in the report

**What the code does today.** The tree is fixed in four places:

- `schema/fleet-report.schema.json:104-138` allows exactly four level-1 nodes (the signals) and six level-2 areas.
- `internal/catalog/catalog.go:173-174` requires a check's node to be a leaf at depth 3 or deeper.
- `web/report.html:1344-1351` maps the six areas to short keys, and the fleet table groups its columns by signal and
  gives every area a summary column (`web/report.html:2901-2944`).
- `rules/nodes.yaml:116-118` puts MON-050 under `monitoring.operators.application-scrape`, and
  `rules/nodes.yaml:119-158` puts the ten infrastructure components under `monitoring.infrastructure`. No check uses
  those ten nodes yet.

Checks 11, 12, and 13 are not the only application checks. Checks 20, 21, and 22 read the environment of application
containers, and checks 28 and 29 do the same for the profiler. The tree already has `tracing.tracing.application`
(`rules/nodes.yaml:188`) and `profiling.qubership.application-agent` (`rules/nodes.yaml:171`) for them.

**Options.**

- **A. A fifth root, "Applications",** with areas by signal: `applications.metrics` (11, 12),
  `applications.infrastructure` (13, with the ten component nodes moved), `applications.tracing` (20, 21, 22), and
  `applications.profiling` (28, later 29). A signal's cell then shows the state of the observability stack alone, and
  a broken application monitor no longer turns Monitoring red. Costs: the level-1 and level-2 enums in the schema, the
  area keys and the signal grouping in `web/report.html`, model and browser tests, and a schema version bump. Moving a
  node is safe for saved results, because results are keyed by check ID and the report takes nodes from the embedded
  catalog.
- **B. An "Applications" area inside each signal**, such as `monitoring.applications`. Fewer schema changes (level-2
  enum only), but the signal's cell still mixes stack faults with application faults, which is what the decision wanted
  to separate.
- **C. Leave the tree as it is.** No work, and the decision is not carried out.

**Consequences for the fleet table.** With option A the table gets four more area summary columns. The catalog will
pass 10 checks with the first set, so the default `cols` rule (Design section 6, "When the URL has no `cols` parameter")
shows only area columns by default. That keeps the table readable even with ten area columns.

**Recommendation.** Option A, with 20 to 22 and 28 under Applications as well. That last part goes beyond the
decision, which names 11, 12, and 13 only, so it is a question for the owner (section 7).

#### Question 11: check 24 inside check 22

**What changes.** Check 22 has one row per application. Check 24 is a property of the tracing proxy, one per proxy
instance. Merged, each application row follows two segments: the application to the proxy Service, and the proxy's
exporter address to the Jaeger collector Service.

**Options for an external exporter address** (a host that is not a Service of the cluster):

- **`ok`, with its own value**, such as "through the proxy, destination outside the cluster". Check 22 looks for "traces
  go through the proxy", and they do. An external receiver, such as a central Jaeger, can be intended. The fleet summary
  counts the value apart, so the case stays visible.
- **`recorded`.** Every application row of such a cluster turns grey, and the cell can no longer show that the
  application side is correct.
- **`problem`.** Wrong for a fleet that uses a central Jaeger on purpose.

**Other outcomes of the merged path.** A destination that names an in-cluster Service which does not exist is a
`problem` ("proxy destination not found"). An unreadable proxy configuration makes the row a `limitation`, because the
check follows the whole path. Readiness stays with checks 23 (proxy) and 26 (Jaeger collector): if check 22 also
required ready endpoints, one proxy outage would turn checks 22, 23, and HLT-003 red at once. The T006 text of check 22
asks for ready endpoints; dropping that is a change to the approved description and needs the owner's agreement.

**Recommendation.** `ok` with a distinct value for an external destination. Evaluate the proxy segment once per proxy
and attach it to the rows of the applications that use that proxy. Check 22 checks addresses, and checks 23 and 26
check readiness.

#### Question 12: removing MON-020

**What the removal touches.**

- `rules/checks/mon_020/` (2 files), `rules/rules.go:13` (`CatalogDate`), and the node
  `monitoring.operators.metrics-backend` (`rules/nodes.yaml:50-52`), which can host check 7 instead.
- 29 cases named `mon_020-*`. 12 expect only MON-020 and go. 3 more are in `prometheus-backend` and go with it. The
  other 14, all in `vm-backend`, also expect MON-050 or MON-010; they must be renamed and kept without their MON-020
  entry, or MON-050 loses rule coverage (ADR-0009 R7 and R10).
- `expected/MON-020.json` and `result.json` in every scenario, regenerated with `-update` under envtest.
- Tests bound to the embedded rule pack: `rules/rule_pack_test.go:70`, `internal/catalog/catalog_test.go:353-410`,
  `internal/scenario/case_dependencies_test.go:47-52, 55`, and `internal/scenario/replay_test.go:227-231`.
- Documents: `docs/Design.md` (section 7 and the notes after it, line 744 on the `exists` value, the `ClusterRole` list
  at 939-945), `docs/Architecture.md:232`, and `rules/checks/mon_010/check.md:29`.

The report fixtures do not depend on the rule pack. `web/testdata/*.json` are complete report documents with their own
catalog, and the Go tests in `internal/result` and `internal/render` use `MON-020` as an arbitrary ID. They can stay.

**Options.** Remove it in its own pull request first; inside the first check task; or together with HLT-001, so that no
release lacks a report of a missing VMAgent.

**Recommendation.** Its own pull request, first, together with the Prometheus branches of question 9 (task T007 in
section 6). Removing MON-020 inside a check task would add about 40 unrelated files to that review. If a release is cut
between T007 and HLT-001, that release has no check for a missing VMAgent; hold the release or land both in it.

### 2. Open question 1: temporary states

**How the snapshot records time.** It does not. `internal/snapshot/snapshot.go:138-142` holds the snapshot version,
the cluster name, and the reads. The rule input is `cluster` and `kubernetes` only
(`internal/evaluate/evaluate.go:233-236`), and the evaluator removes every nondeterministic built-in, `time.now_ns`
included (`internal/evaluate/evaluate.go:62-65`, ADR-0002 R5). The run's `Started` and `Observed` times exist only in
the result (`internal/cli/collect.go:103, 117`),
and with `--from-snapshot` `Observed` is the replay time, not the collection time. Today no rule can tell how old a
state is.

**What Kubernetes records without a clock.**

| State | Where Kubernetes records it | Needs a clock in the rule |
| --- | --- | --- |
| Deployment rollout in progress | `status.conditions[type=Progressing]`, `status=True`, reason `ReplicaSetUpdated`, `NewReplicaSetCreated`, or `FoundNewReplicaSet` | No |
| Deployment rollout stuck | `Progressing`, `status=False`, reason `ProgressDeadlineExceeded`, set after `spec.progressDeadlineSeconds` (default 600) | No |
| Deployment rollout finished | `Progressing`, reason `NewReplicaSetAvailable`; `Available` and `MinimumReplicasUnavailable` for fewer available | No |
| Controller has not seen the change yet | `status.observedGeneration < metadata.generation` | No |
| StatefulSet rollout in progress | `status.updateRevision != status.currentRevision`, `status.updatedReplicas < spec.replicas` | No, but Kubernetes has no deadline for it |
| DaemonSet rollout in progress | `status.updatedNumberScheduled < status.desiredNumberScheduled` | No, and no deadline either |
| DaemonSet pods on wrong nodes | `status.numberMisscheduled > 0` | No |
| Failing container | `containerStatuses[].state.waiting.reason`: `CrashLoopBackOff`, `ImagePullBackOff`, `ErrImagePull`, `CreateContainerConfigError`; `lastState.terminated.reason` such as `OOMKilled`; `restartCount` | No: the kubelet sets these only after a failure |
| Pod cannot be scheduled | `conditions[type=PodScheduled]`, `status=False`, reason `Unschedulable`, with the scheduler's message: resources, node selector, taints, or "unbound immediate PersistentVolumeClaims" | No |
| Pod scheduled, containers not started | waiting reason `ContainerCreating` or `PodInitializing`; the cause, such as a failed mount, is only in Events | Yes |
| Pod running, never ready | `conditions[type=Ready]`, `status=False` | Yes, outside a Deployment rollout |
| Pod terminating | `metadata.deletionTimestamp`, which already includes the grace period, and `deletionGracePeriodSeconds` | Yes: overdue means `deletionTimestamp` is in the past |

Deployment `status.replicas` counts non-terminating pods, so a terminating pod does not inflate it. Kubernetes 1.33
added `status.terminatingReplicas` to Deployments and ReplicaSets as an alpha field (**guess** on its current stage;
do not rely on it).

The scheduler's message already names an unbound PersistentVolumeClaim, so the first version can skip reading PVCs and
StorageClasses. Naming a missing StorageClass, as T006 asks, needs both reads; that detail can come later.

**Options.**

- **A. No clock.** Use only the states Kubernetes records. A pod in `ContainerCreating` or running but not ready is
  reported as "fewer ready" (`problem`) at whatever age, except during a Deployment rollout that has not passed its
  deadline. Terminating pods are listed as a detail, never counted as extra. Deterministic, no snapshot change; the
  cost is a false alarm when a run catches a pod restarting right now.
- **B. A clock only for the states that have no verdict.** The snapshot records its collection time, and the rule gets
  it as input. The threshold is the owning Deployment's `progressDeadlineSeconds`, and 600 seconds for StatefulSet and
  DaemonSet pods, which equals the Deployment default and the proposed 10 minutes. It measures from status timestamps:
  the `lastTransitionTime` of the pod's `Ready` or `PodScheduled` condition, or `status.startTime`. An overdue
  `deletionTimestamp` marks a stuck terminating pod.
- **C. A fixed 10 minutes for every state,** as proposed. It duplicates what the Deployment controller already decides,
  and it can disagree with a Deployment that sets its own deadline.

**Consequences for tests.** Replay keeps the recorded `status`, timestamps included
(`internal/scenario/replay_cluster_test.go:385-407`). It removes `creationTimestamp` and `deletionTimestamp`
(`internal/scenario/replay_cluster_test.go:444-446`, `internal/scenario/record.go:269`), and envtest sets
`creationTimestamp` to the replay time. With option B, the scenario test must pin the collection time to the capture
time, for example from a field in `versions.yaml`, or every age in a replay grows with the calendar. Rules must not read
`creationTimestamp`. A terminating pod cannot be replayed through envtest with its recorded timestamp, so that branch
belongs in a library rule with Rego tests on inline inputs (ADR-0009 R2). Whether an in-memory case can patch
`metadata.deletionTimestamp` past the dry run of ADR-0009 R8 is a **guess**.

**Recommendation.** No fixed threshold. Take every verdict Kubernetes records (option A), and add option B's clock only
for the residual states: containers not started, never ready outside a rollout, and overdue termination. The clock is
one optional snapshot field, `observedAt`, which also fixes the replay time of `--from-snapshot`. If the owner prefers
no snapshot change in the first set, option A alone is a sound start.

### 3. Shared building blocks

| Block | What it does | Where | Checks that use it |
| --- | --- | --- | --- |
| B1. Installation discovery | Finds each installation: `PlatformMonitoring`, `LoggingService`, chart labels for the tracing proxy, Jaeger, the profiler, Alloy, Beyla, and the exporters; the custom resources of infrastructure components | Rego library | HLT-001 to HLT-004, 5, 6, 7, 9, 10, 13, 16 to 19, 23, 25 to 27, 30, HLT-005 |
| B2. Workload ownership | Workloads of an installation through controller references, followed through custom resources (`PlatformMonitoring` to `VMAgent` to Deployment), or through chart labels; pods of a workload by its `spec.selector` in its namespace | Rego library, reuses `lib/selectors.rego` | HLT-001 to HLT-004, 9, 13, 23, 26, 27, 30 |
| B3. Workload health | One row per workload: failing containers, unschedulable pods, ready against desired, rollout state, scaled to zero; the expected-component rows of question 9 | Rego library | HLT-001 to HLT-004, step 1 of 9 and 13; readiness in 23, 26, 27 unless the owner moves it to health (section 7) |
| B4. Monitor chain | Monitor exists, its job is in the scrape configuration (B5), it selects Services or pods, its ports match, endpoints are ready | Rego library, extracted from MON-050 | 6, 7, 9, 10, 11, 12, 13; MON-010 if the owner wants it consistent |
| B5. Scrape job list | Reads the `vmagent-<name>` Secret, unpacks `vmagent.yaml.gz`, keeps only the job names | Go collector, plus a small Rego lookup | 31, and through B4 all its users |
| B6. Collection time | `observedAt` in the snapshot and in the rule input | Go snapshot and evaluator | HLT-001 to HLT-004 through B3 (question 1, option B) |
| B7. Projection | Keeps only the fields and environment variables the rules declare, before an object enters the snapshot | Go collector | Pods (B3, 12, 16), workloads cluster-wide (20 to 22, 28), ConfigMaps (20 to 22, 28) |
| B8. Effective environment | A container's value of a variable from `env`, `env[].valueFrom.configMapKeyRef`, and `envFrom[].configMapRef` with `prefix`, in Kubernetes precedence; `secretKeyRef` gives unknown | Rego library | 20, 21, 22, 28, later 29 |
| B9. Host to Service | Resolves `name`, `name.ns`, `name.ns.svc`, and `name.ns.svc.cluster.local`, with an optional port, to a Service, then to ready EndpointSlices | Rego library | 18, 22 with 24, later 29, HLT-005 |
| B10. Collector configuration readers | Fluent Bit and FluentD text by `regex` and `glob.match`; OTeC `otel.yaml` by `yaml.unmarshal`; Alloy and Beyla configuration | Rego library | 16, 17, 18, later 19; 22 with 24, 25; 30 |
| B11. Workload rows in results | A result scope whose entries are keyed by namespace, kind, and name, as `services` entries are keyed by Service and monitor | Schema, evaluator, renderer, report | HLT-001 to HLT-004, 9, 12, 13, 16, 20 to 22, 28, 30 |
| B12. Report tree | Health areas, the Applications root, single-check area cells | Schema, catalog, `nodes.yaml`, report | Every new check |

Notes on the blocks:

- **B2.** ReplicaSets are not needed. A pod's controller is a ReplicaSet, but matching the Deployment's `spec.selector`
  against pod labels in the same namespace finds the same pods, and Deployment `status` already holds the rollout
  state. This drops one resource kind and its RBAC. The workloads that have a check of their own, such as exporters
  and the monitoring agents of infrastructure components, must be excluded from HLT rows by B1's identification, so B1
  and B2 land together.
- **B4.** MON-050 holds this logic inline (`rules/checks/mon_050/rule.rego:67-250`). With B5, the backend selection in
  `rules/lib/scrape.rego:63-169` goes, and so do the needs on `vmservicescrapes`, `vmagents`, `deployments`, and
  `namespaces` that only selection used. Check 10 is listed in T006 without check 31, but its logic ("the monitor
  exists and selects an existing Service") is the same chain, so it should use B5 as well.
- **B5.** VictoriaMetrics names a job `serviceScrape/<namespace>/<name>/<endpoint index>` and, for pod scrapes,
  `podScrape/...`. A ServiceMonitor converted to a VMServiceScrape keeps its namespace and name, so the rule looks up a
  ServiceMonitor's job without reading the converted object. Both the format and the Secret key are **guesses** to
  confirm on the lab for the operator version in use; a format change between versions would be a variant under
  ADR-0005.
- **B8.** Rego can resolve all of this from the snapshot. It needs the referenced ConfigMaps, which is the privacy
  question of section 4.
- **B10.** The standalone FluentD and Fluent Bit configurations and the HA aggregator's are Secrets; only the HA
  forwarder's is a ConfigMap
  ([logging research, LOG-008](../../research/telemetry-checks/2026-11-13/logging.md#log-008)). Checks 16, 17, and
  18 therefore read the mounted configuration only for the HA forwarder unless B5's Secret mechanism is extended to
  them. Rego has no gzip, but these Secrets are plain text, so the blocker is the Secret policy, not
  the format.

**Which checks depend on which blocks.**

| Check | B1 | B2 | B3 | B4 | B5 | B6 | B7 | B8 | B9 | B10 | B11 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| HLT-001 to HLT-004 | x | x | x | | | x | x | | | | x |
| HLT-005 UI routes | x | | | | | | | | x | | |
| 6 Log collector self-monitor | x | | | x | x | | x | | | | |
| 7 VictoriaMetrics operator self-monitor | x | | | x | x | | | | | | |
| 9 Exporters | x | x | x | x | x | x | x | | | | x |
| 10 Kubernetes component monitors | x | | | x | x | | | | | | |
| 11 ServiceMonitor wiring (MON-050) | | | | x | x | | | | | | |
| 12 PodMonitor wiring | | | | x | x | | x | | | | x |
| 13 Infrastructure components | x | x | x | x | x | x | x | | | | x |
| 16 Excluded log paths | x | | | | | | x | | | x | x |
| 17 System and audit sources | x | | | | | | | | | x | |
| 18 Log destinations | x | | | | | | | | x | x | |
| 20, 21 Tracing enabled, sampling | | | | | | | x | x | | | x |
| 22 with 24 Path through the proxy | x | | | | | | x | x | x | x | x |
| 23, 26, 27 Proxy, Jaeger collector, profiler server | x | x | x | | | | | | | | |
| 25 Proxy sampling | x | | | | | | | | | x | |
| 28 Profiling enabled | | | | | | | x | x | | | x |
| 30 eBPF inventory | x | x | | | | | | | | x | x |

### 4. Collector and access changes

**New reads.** "In the archive" says whether the T002 raw capture (27 MB, kept outside the repository) already holds
the list, so that existing recordings can be extended with `go run ./tools/scenario -capture ... -all` without the lab.

| Resource | Checks | Scope | RBAC | In the archive | Size and privacy |
| --- | --- | --- | --- | --- | --- |
| `v1/pods` | B3, 12, 16 | Cluster-wide: 12 and 16 look at application pods | `list` | Yes | Largest list in a cluster. Pods repeat their workload's `env`. Project (B7) |
| `apps/v1/deployments` | B2, 20 to 22, 28 | Cluster-wide; today anchored to the PlatformMonitoring namespace | `list` | Yes | Carries `env` of every application. Project |
| `apps/v1/statefulsets`, `apps/v1/daemonsets` | B2, 20 to 22, 28, 30 | Cluster-wide | `list` | Yes | As Deployments |
| `v1/configmaps` | 16 to 18, 22 with 24, 25, 30 (component namespaces); 20 to 22, 28 (referenced by `envFrom`) | Anchored for components; cluster-wide for applications | `list` | Only the namespaces listed in `capture.sh:222-227` | Free text, can hold credentials. Keep only declared keys |
| `v1/secrets`, one by name | 31 | `get` on `vmagent-<name>` in the PlatformMonitoring namespace | `get` with `resourceNames` | Metadata only | Content never enters the snapshot (below) |
| `networking.k8s.io/v1/ingresses`, `gateway.networking.k8s.io/v1/httproutes`, `route.openshift.io/v1/routes` | HLT-005 | Cluster-wide | `list` | Ingresses yes; HTTPRoutes through the CRD loop; Routes no | Hosts and paths only |
| `monitoring.coreos.com/v1/podmonitors` | 6, 7, 12 | Cluster-wide; today anchored | `list` | Yes | Small |
| `operator.victoriametrics.com/v1beta1/vmsingles` | HLT-001 | Anchored | `list` | Yes | Small |
| Infrastructure custom resources (`patroniservices`, `kafkaservices`, `zookeeperservices`, and others) | 13 | Cluster-wide | `list` | Only for components installed in the lab | Specs can reference credentials |
| `v1/persistentvolumeclaims`, `storage.k8s.io/v1/storageclasses` | B3, optional | Anchored; cluster-scoped | `list` | No | Small; can wait (section 2) |
| `apps/v1/replicasets` | Not needed (B2) | | | No | |

**Projection (B7).** Today the collector keeps whole objects and drops only `managedFields` and `last-applied`
annotations (`internal/collect/list.go:113-131`). Design section 3 already warns that a dump is sensitive because of
workload environment variables. Reading every application's workloads and ConfigMaps makes that the main privacy risk.
Proposal:

- A need may declare what to keep, and the collector drops the rest before the object enters the snapshot: a field
  list for pods (`metadata.name`, `namespace`, `labels`, `ownerReferences`, `deletionTimestamp`; `spec.nodeName`;
  container names, images, and ports; `status`), an `env` allowlist of variable names for workloads (such as
  `TRACING_ENABLED`, `TRACING_HOST`, `TRACING_SAMPLER_PROBABILISTIC`, `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG`,
  `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `NC_DIAGNOSTIC_MODE`,
  `NC_DIAGNOSTIC_ESC_ENABLED`, `NC_DIAGNOSTIC_AGENT_SERVICE`), and a `keys` allowlist for ConfigMap `data`.
- Names are exact, never prefixes: `OTEL_EXPORTER_OTLP_HEADERS` carries tokens and must never match.
- `env[].valueFrom` and `envFrom` keep their references (ConfigMap or Secret name and key), not values, so B8 can say
  "set from a Secret" without reading it.
- An allowlisted URL value can still carry `user:password@`; the collector strips the user information, as
  `target.RedactClusterName` already does for cluster names.
- Needs merge by resource (`internal/snapshot/view.go:20-35`), so projections merge too: the union of the declared
  fields. A rule that declares no projection gets the whole object, which keeps the five existing checks working.
- This changes a security principle, so `docs/Architecture.md` section 4.6 changes with it.

**Scrape job list (B5).** `docs/Architecture.md:160` says "Secret contents are never read", and the collector reads
Secrets as metadata only (`internal/collect/collect.go:129`, `internal/collect/list.go:68-69`). Check 31 reverses that
for one Secret. Proposal, worth an ADR because the rule was argued over at the meeting:

- After the anchored reads, for each VMAgent the PlatformMonitoring owns, the collector sends one `GET` for
  `vmagent-<name>` in its namespace. A `404` from a `GET` means the Secret is absent, which is a finding, unlike the
  `404` of a list, which `internal/collect/list.go:58-59` maps to `unsupported`.
- It decodes the key, decompresses with a size limit, parses the YAML, and keeps only `scrape_configs[].job_name`.
  No byte of the Secret reaches the snapshot, a log event, an error message, or `--dump-snapshot`.
- The snapshot gets a section for such derived facts, with the same `outcome`, `items`, and `error` shape as a read, so
  the limitation handling of `lib/kubernetes.rego` and the evaluator's read enforcement apply unchanged. The resource
  key format of `internal/snapshot/needs.go:280-291` does not fit a derived fact, so a separate section is cleaner than
  a synthetic key.
- RBAC: `get` on `secrets` with `resourceNames: [vmagent-k8s]`; the operator names the VMAgent `k8s`, and older
  versions `vmagent`
  ([autodiscovery research, "Monitoring"](../../research/telemetry-checks/2026-11-13/autodiscovery.md#monitoring)). A
  `ClusterRole` cannot limit the namespace, only the name.

**Snapshot format.** `observedAt` (B6) and the derived-fact section can be optional fields of snapshot version 1, which
an older dump without them still satisfies; or they bump `snapshotVersion` to 2
(`internal/snapshot/snapshot.go:10, 155`), which rejects older dumps. Optional fields are enough; the implementer
decides.

**Size and evaluation time.** The evaluator converts each read into a Rego value (`internal/evaluate/evaluate.go:218`)
and runs all checks within one shared 25-second budget, 10 seconds per check (`internal/evaluate/evaluate.go:24-25`).
That budget was set for five checks. A production cluster with a few thousand pods, unprojected, could put tens of
megabytes into the snapshot (**guess**: about 10 KB per pod). Projection is the first defense; a benchmark on a
generated cluster of that size, like `internal/evaluate/mon050_bench_test.go`, should decide whether the budget changes.

**RBAC command.** `rbac` is an MVP command in Design section 1, but `internal/cli` has no implementation, and
`docs/Design.md:939-945` lists the `ClusterRole` by hand. The list grows with every task below, and `resourceNames` for
one Secret cannot be derived from today's `needs`. Implementing `rbac` before the reads multiply keeps the documented
access in step with the rules.

**Capture tool and scenarios.**

- `capture.sh` already records pods, Deployments, DaemonSets, StatefulSets, Ingresses, every custom resource kind, and
  Secret metadata (`tools/capture/capture.sh:244-262`). It records ConfigMaps only in the namespaces of
  `capture.sh:222-227`; application namespaces must be added, or the list made cluster-wide.
- It must record the one VMAgent Secret in a sanitized form: decoded, reduced to the job names, and written back as a
  minimal `vmagent.yaml.gz` that holds no credential. Until a new capture exists, a synthetic Secret built from the
  `vm-backend` recording's VMServiceScrapes can be added as a listed hand edit (ADR-0004 R5).
- The recorder must apply the same projection as the collector, or the committed fixtures keep what the snapshot drops.
- New components need new recordings (ADR-0009 R4): the lab of T002 has no profiler server, Alloy, Beyla, Grafana,
  Graylog, and of the infrastructure components only Kafka (in KRaft mode) and Cassandra. Exporters other than the
  certificate exporter are not enabled.
- For option B of question 1, the scenario test needs a pinned collection time.

### 5. Report changes

**Health leaves.** A check cannot sit on a signal or an area (`internal/catalog/catalog.go:173-174`, the schema's
`check.node` description at `schema/fleet-report.schema.json:159`). Two ways to put health at the top of each signal:

- **A. A health area per signal** (`monitoring.health`, `logging.health`, `tracing.health`, `profiling.health`) with one
  leaf each (`monitoring.health.workloads`). The level-2 enum gets four entries, and `web/report.html:1344-1351` four
  keys. Because every area has a summary column in the fleet table, the four health columns appear without a new rule
  for default columns. The tree shows "Monitoring / Health / Workloads", one level more than the sketch in T006, unless
  the report collapses an area with a single leaf.
- **B. Allow a check on a level-2 leaf.** Changes the catalog rule, the schema, and the report's assumption that an
  area holds nodes; and the health checks still need pinned default columns.

Option A is recommended. In either case an area cell that holds one check should show that check's value, "2 of 14
workloads: vmagent CrashLoopBackOff", rather than the area's counts of problems and limitations. List the health area
first among each signal's children in `nodes.yaml`, which orders siblings.

**Applications.** Per question 10, option A: a fifth root and its four areas. The fleet table's first header row
groups columns by `a.signal` (`web/report.html:2938-2941`); the code names the root "signal" throughout, which needs a
rename or a comment once a root is not a signal.

**Workload rows (B11).** The result schema knows two scopes, `cluster` and `service`
(`schema/fleet-report.schema.json:163`), and a service entry requires a `monitor`
(`schema/fleet-report.schema.json:533-555`).
Health rows, PodMonitor rows, exporter and component rows, and application rows are workloads. The schema needs a
`workload` scope with entries keyed by namespace, kind, and name, and the report's summaries need to count distinct
workloads as they count distinct Services (Design section 6). The run-level `workloads` array
(`schema/fleet-report.schema.json:500-513`) is unused and could be removed in the same schema change.

An application check on a large cluster can produce hundreds of rows per cluster, and a fleet of clusters multiplies
them in one HTML file. The report may need to list only the rows that are not `ok` and count the rest; this is a
**guess** at the scale, to be measured on the first real cluster.

**Merged 22.** One row per application. Its value names the segment that decided it, and its evidence carries both the
application's address and the proxy's exporter address (question 11). Check 24's node and ID are not created.

**Moved and renamed nodes.** `monitoring.operators.metrics-backend` loses MON-020 and can host check 7.
`monitoring.operators.application-scrape` and the ten `monitoring.infrastructure.*` nodes move under Applications. The
research files the log collector self-monitor (6) under Logging, while `rules/nodes.yaml:44-46` has a
`monitoring.operators.logging-operator` node; the owner can settle where check 6 goes when the nodes are written.

### 6. Proposed split into implementation tasks

| Task | Scope | Depends on | Blocked by | Size |
| --- | --- | --- | --- | --- |
| T007 | Remove MON-020 and every Prometheus branch | None | None | M |
| T008 | Report tree: health areas, Applications root, single-check area cells, nodes for the first set | None | Q10 | M |
| T009 | Workload rows in results (schema, evaluator, renderer, report) | T008 | None | L |
| T010 | Collector: projection, derived-fact section, `observedAt`, benchmark | None | Q1; privacy decision | L |
| T011 | `rbac` command | T010 | None | S |
| T012 | Lab extension and new recording | None | Q2 to Q5 for what to install and configure | L |
| T013 | Scrape job list (31), monitor chain library, MON-050 on the job list | T007, T010 | ADR on the Secret | L |
| T014 | Installation discovery, workload health, HLT-001 and HLT-002 | T008, T009, T010 | Q1; health against 23, 26, 27 | L |
| T015 | Stack monitors: 6, 7, 10, 12 | T009, T013 | None | M |
| T016 | Exporters (9) | T013, T014, T012 | None | L |
| T017 | Logging configuration: 16, 17, 18 | T009, T010, T014 | Logging Secrets; Q7 | M |
| T018 | Tracing stack: 23, 25, 26, HLT-003 | T014 | Health against 23, 26 | M |
| T019 | Tracing in applications: 20, 21, 22 with 24 | T009, T010, T018 | Q3, Q6, Q11; definition of an application | L |
| T020 | Profiling: 27, 30, HLT-004, 28 | T014, T012 | Q4, Q5 | L |
| T021 | UI routes (HLT-005) | T012 | Q2 | M |
| T022 | Infrastructure components (13), split by component | T013, T014, recordings per component | Which components the lab installs | L, several PRs |

Order: T007, T008, and T010 can start at once; T012 runs in parallel. T009 and T011 follow, then
T013 and T014, then the check tasks.

**T007: remove MON-020 and the Prometheus branches.** Section 1, questions 9 and 12. Done when `rules/checks/mon_020`
is gone; `lib/monitoring.rego` and `lib/scrape.rego` have no Prometheus path; `prometheus-backend` is deleted and
`denied` is derived from the `vm-backend` capture; the 14 cases with other expectations are kept under new names; rule
coverage, case, scenario, and rule pack tests pass; Design, Architecture, and `mon_010/check.md` no longer cite
MON-020; `CatalogDate` is bumped. Needs the raw archive (`FLEET_MANAGER_CAPTURES`) and envtest.

**T008: report tree.** Section 5. Done when the schema accepts the health areas and the Applications root, the catalog
builds with the new nodes (as drafts until their checks exist), the report shows the four health columns and the
Applications group, MON-050 sits under Applications, and the model and browser tests cover a single-check area cell.

**T009: workload rows.** B11. Done when a rule can return workload entries that the evaluator validates as it validates
service entries (`internal/evaluate/result.go:81-150`), the result and report schemas carry them, the report counts
distinct workloads in summaries and cards, and the model tests cover the counts. A schema version bump with the reader
of older results.

**T010: collector projection, derived facts, collection time.** B6, B7, and the snapshot part of B5. Done when a need
can declare kept fields, environment variables, and ConfigMap keys; the collector drops the rest before storing; the
recorder applies the same projection; the snapshot can carry `observedAt` and a derived-fact section with read
outcomes; the scenario test pins the collection time; a benchmark on a generated cluster of a few thousand pods
measures evaluation time. Architecture section 4.6 and Design section 3 describe the projection.

**T011: `rbac` command.** Done when `fleet-manager rbac` prints the `ClusterRole` from the embedded needs, including
`resourceNames` for a named Secret, and Design stops listing the role by hand.

**T012: lab extension and recording.** Done when the lab runs VictoriaMetrics again, has the exporters of check 9
enabled, the profiler server, Alloy, Beyla, Grafana with a route, a sample application with tracing and profiler
variables (set both in `env` and through a ConfigMap), and at least one failing workload for the health checks; and a
new capture with the sanitized VMAgent Secret and application ConfigMaps is recorded.

**T013: scrape job list and the monitor chain.** B4 and B5, check 31. Done when the collector extracts job names with
the safeguards of section 4 and tests show that no Secret byte reaches the snapshot, a log, or an error; MON-050 decides
selection from the job list and drops its selector logic; the monitor chain is a library that MON-050 uses; the ADR is
accepted. It can start on a synthetic Secret before T012's capture.

**T014: discovery and health.** B1, B2, B3, HLT-001 with the expected VMAgent and VMSingle rows, HLT-002. Done when
both checks give every value of their `check.md` on recordings and cases, and the library rules have Rego tests for the
states a replay cannot produce (question 1).

**T015 to T022** are check tasks on the blocks above. Each is done when its checks follow the check authoring skill:
`check.md` with every value, recordings and cases for every value, coverage passing. T016 and T022 are large enough to
split by component: PlatformMonitoring-bundled exporters first, then the separate exporter charts; Kafka and PostgreSQL
first, then the components the lab installs later.

**Later (second or third priority):** 5 on B4, 19 on B10, 29 on B8 and B9.

### 7. Risks and questions for the owner

**Risks.**

1. **Secrets.** Check 31 reverses "Secret contents are never read" (`docs/Architecture.md:160`). The logging
   configurations of checks 16 to 18 are Secrets too, so the same decision decides how much those checks can see.
2. **Privacy and size of cluster-wide reads.** Pods, workloads, and ConfigMaps of every application enter the snapshot
   and the `--dump-snapshot` file. Without projection, the dump carries every environment variable of the cluster.
3. **Evaluation budget.** One 25-second budget for all checks, set for five checks, may not hold for forty checks on a
   large cluster; a check that runs out reports a limitation.
4. **Test data.** Most first-set checks need components the lab does not run, and ADR-0009 R4 requires a recording for
   each. Recording is the bottleneck, and the infrastructure components alone are ten installations.
5. **Time in rules.** Rules cannot read time today, and a replay loses `creationTimestamp` and `deletionTimestamp`.
6. **Double counting.** HLT rows overlap the readiness in 23, 26, and 27, and check 22's readiness step overlaps 23. One
   outage can turn several cells red, which T006 wants to avoid.
7. **VictoriaMetrics internals.** The job name format and the Secret name and key are **guesses** until checked on the
   operator versions in the fleet.
8. **Report size.** Application checks produce rows per workload per cluster in one HTML file.
9. **Release gap.** If a release falls between T007 and T014, no check reports a missing VMAgent.

**Questions the code cannot settle.**

1. Do the application tracing and profiling checks (20, 21, 22, 28, later 29) move under Applications with 11, 12, and
   13?
2. Is a Health area per signal, shown as "Monitoring / Health / Workloads", acceptable, or must the health check sit
   directly under the signal?
3. Question 1: is a clock in the snapshot acceptable for the states Kubernetes gives no verdict on, or should the first
   set use Kubernetes verdicts only?
4. Do checks 23, 26, and 27 keep their own readiness, with the health checks excluding those workloads, or do they
   check presence and version only and leave readiness to HLT-003 and HLT-004?
5. Check 22: drop the "ready endpoints" step in favor of checks 23 and 26?
6. May the collector read Secret content for the logging configurations of 16 to 18 through the same extractor as check
   31, or do those checks read the `LoggingService` and the HA forwarder ConfigMap only?
7. Which workloads count as applications for 20 to 22 and 28: every workload outside the observability and system
   namespaces, or only those with a Qubership label?
8. Are application ConfigMaps referenced through `envFrom` needed in the first set, given the cluster-wide `list` on
   ConfigMaps that it requires? Literal `env` values alone need no ConfigMap access.
9. Which infrastructure components may the lab install for check 13? For RabbitMQ, Consul, ClickHouse, and OpenSearch
   the monitoring setting lives in Helm values, not in a custom resource, so "monitoring not enabled" cannot be read
   from the cluster.
10. Does the Secret decision of check 31 get an ADR, as the change to Architecture section 4.6 suggests?
11. Question 13: which tracing path is agreed, through the OpenTelemetry Collector or through the diag proxy straight to
    Jaeger?

## Result

Decided on December 15, 2026. The [analysis](#analysis) proposes the split into tasks T007 to T022 and lists the
questions for the owner in its section 7.

- **First set:** the four health checks (1), UI routes (2), the log collector self-monitor (6), the backend operator
  self-monitor (7), every exporter (9), the Kubernetes component monitors (10), PodMonitor wiring (12), every
  infrastructure component (13), excluded log paths (16), system and audit log sources (17), log destinations (18),
  the tracing checks 20 to 23 and 25 to 26, with 24 merged into 22, the profiling checks 27, 28, and 30, and monitor
  selection from the scrape configuration (31). Check 31 is required: checks 9, 11, 12, and 13 build on it.
- **Later, second or third priority:** the logging operator self-monitor (5), custom pipeline rules (19), and the
  profiler destination (29), whose address is usually the same everywhere.
- **Rejected:** the requested and materialized backend (4, MON-020), because the fleet uses only VictoriaMetrics, and
  Graylog metrics (8), because losing logs is acceptable.
- **Kept as they are:** the monitoring operator self-monitor (3), with low priority, ServiceMonitor wiring (11), which
  changes with check 31, the installed collectors (14), and the standard container log input (15).
- **Report structure:** checks 11, 12, and 13 check applications, not the monitoring stack (question 10).

Answers of December 15, 2026 to the questions of the analysis, section 7:

- **Tracing path (question 13, analysis question 11).** Both paths are valid: through the OpenTelemetry Collector, and
  through the diag proxy straight to the Jaeger collector. The diag proxy is the default. Check 22, with 24 merged,
  reports either path as `ok` and names the path in its value.
- **Applications (question 10, analysis question 1).** A fifth top-level group, "Applications", holds checks 11, 12, 13,
  20, 21, 22, and 28, and later 29.
- **Health (analysis question 2).** Each signal gets a "Health" area with the health check as its leaf, which gives the
  four health columns in the fleet table.
- **Zero sampling (question 6).** The contract allows a fraction from 0.01 to 1. A value outside that range, `0`
  included, is a `problem`.
- **Secrets (analysis question 6).** The collector may read the FluentD and Fluent Bit configuration Secrets for checks
  16 to 18 through the same extractor as check 31, keeping only the facts the checks need.
- **Readiness (analysis questions 4 and 5).** Readiness belongs to the health checks only. Checks 23, 26, and 27 check
  that the component is installed and report its version, and check 22 drops the "ready endpoints" step, so one
  outage turns one cell red.
- **Test cluster (analysis question 9).** Every component that a check looks at must be installed in the test cluster,
  the infrastructure components of check 13 included.

Answers of December 17, 2026:

- **Temporary states (question 1, analysis question 3).** The snapshot records its collection time, `observedAt`.
  Every verdict that Kubernetes records, such as `CrashLoopBackOff` or `ProgressDeadlineExceeded`, counts at once. A
  pod whose containers have not started, a pod that has never become ready outside a rollout, and a pod whose
  termination is overdue are a `problem` once that state is older than 10 minutes at collection time.
- **Applications (analysis question 7).** Checks 20 to 22 and 28 look at every workload outside the system
  namespaces, the observability namespaces, and the namespaces and workloads of the infrastructure components of
  check 13. The `app.kubernetes.io/technology` label is not required.

Still open: analysis questions 8 (ConfigMaps referenced through `envFrom`) and 10 (an ADR for reading Secrets);
questions 7 and 12.

## Decisions during implementation

Implementation ran from December 17, 2026, without stopping for each question. Each entry gives the question, the
decision, and the reason. "To confirm" marks a decision that can change without much rework if the owner decides
otherwise.

### Questions on the analysis

1. **ConfigMaps referenced through `envFrom` (analysis question 8).** Decision: read them in the first set, limited by
   the projection's `keys` allowlist to the tracing and profiler variables. Reason: applications commonly set these
   variables through a ConfigMap, and without it checks 20 to 22 and 28 would report "not set" for them. The cost is a
   cluster-wide `list` on ConfigMaps. To confirm.
2. **An ADR for reading Secrets (analysis question 10).** Decision: yes, T013 writes it, covering the VMAgent Secret
   (31) and the logging configuration Secrets (16 to 18). Reason: the rule "Secret contents are never read" was argued
   over at the meeting, and `AGENTS.md` sends argued decisions to an ADR.
3. **Aggregator and forwarder logging layout (question 7).** Decision: the logging checks support both layouts until a
   separate decision on its deprecation.
4. **Removing MON-020 (question 12).** Resolved: T007 removed it on its own branch, first.
5. **Check 22 when the proxy sends to an external address (question 11).** Decision: `recorded`, with the address in
   the value, because the cluster cannot see past it. To confirm.
6. **UI routes (question 2).** Decision: the proposal: Grafana, VMAuth, VMSingle, VMAlert, and VMAlertmanager from the
   `PlatformMonitoring` settings; for Jaeger query, an existing route is checked and a missing one is `recorded`.
   Graylog is left out while the lab has no Graylog (check 8 is rejected). To confirm.
7. **Unset `NC_DIAGNOSTIC_MODE` (question 4).** Decision: the proposal: `recorded`, "not set, depends on the image".
   Reason: the default changed with the base images, and the API does not show the image default. To confirm.
8. **Where the log collector self-monitor (6) goes.** Decision: a leaf under Logging, as the research files it; the
   existing `monitoring.operators.logging-operator` node stays for the logging operator self-monitor (5, later). To
   confirm.
9. **Infrastructure components for check 13 (analysis question 9).** Decision: the lab installs them in stages as
   resources allow, Kafka and PostgreSQL first. For RabbitMQ, Consul, ClickHouse, and OpenSearch, whose monitoring
   setting is only in Helm values, the check reports what the cluster shows (the monitor and its scrape job) and
   "monitoring not enabled" as `recorded`. To confirm.
10. **Release gap (risk 9).** Resolved: the work stays on local branches until the health check lands, so no release
    falls between T007 and T014.

### Questions on tasks

#### T015a: checks 6, 7, and 10

1. **IDs and places.** LOG-003 (log collector self-monitor) under Logging; MON-011 (VictoriaMetrics operator
   self-monitor) under Monitoring / Operators and exporters; MON-033 (Kubernetes component monitors) under Monitoring /
   Operators and exporters / Cluster metrics, with one entry per component, because the service rows need a Service and
   these monitors include pod-only and turned-off ones. To confirm.
2. **On the lab.** LOG-003 `ok` for FluentD and Fluent Bit; MON-011 `ok`; MON-033 `ok` for the API server, kubelet and
   cAdvisor, CoreDNS, and etcd, and `recorded` "excluded by the platform" for NGINX Ingress, whose install setting is
   off. Decision: a monitor turned off by the installation is `recorded`, like a platform exclusion.
   To confirm.
3. **Open.** Whether to read the server version to recognize the OpenShift 3.11 CoreDNS exclusion;
   decision: not now, no cluster of that age is known in the fleet. Whether MON-050 should get the same conversion
   ownership check as MON-011; decision: yes, as a small follow-up in the next MON-050 change.

#### T018a: checks 23, 25, and 26

1. **IDs and places.** TRC-008 (OpenTelemetry Collector installed) and TRC-013 (Jaeger collector installed) on the
   existing collector leaves under Tracing; TRC-012 (sampling and filters) on a new leaf "Sampling and filters".
2. **On the lab.** TRC-008 `ok`, collector v1.4.0; TRC-012 `recorded` "none", no sampling or filter processors in the
   trace pipelines; TRC-013 `ok`, Jaeger 2.13.0, its Service selects the collector pods.
3. **TRC-013 needs the chart's primary Service** with the same name as the collector. To confirm.
4. **Cluster-wide Deployment list.** The merged reads now list Deployments in every namespace; the generated role
   grants it, but a hand-made namespace-scoped role would break MON-010. Decision: accept; the access profile is the
   `rbac` output. To confirm.

#### T022a: check 13 for PostgreSQL and Kafka, MON-052 and MON-053

1. **IDs and places.** MON-052 under Applications / Infrastructure / PostgreSQL; MON-053 under Applications /
   Infrastructure / Kafka. One row per monitoring part.
2. **On the lab.** Both `ok`, scraped: metric collector, query exporter, and pgBackRest exporter; monitoring agent,
   broker JMX, and lag exporter.
3. **New `shared-lab` recording**, pinned to 2026-12-17T18:15:17Z: SCR-001 36 to 42 jobs, MON-050 six more
   rows; five scrape-failure cases and four HLT rollout cases were re-anchored.
4. **To confirm.** The installation custom resource states the intent: an enabled part with a missing ServiceMonitor
   is a `problem`, even where a Helm-only switch could explain it. A readable empty installation list is
   `not_applicable`; an unserved API or a workload still in its readiness grace is `limitation`.

#### T019: tracing in applications, TRC-001, TRC-005, TRC-004 with TRC-011

1. **Places.** TRC-001 and TRC-005 under Applications / Tracing / Instrumentation; TRC-004, with TRC-011 merged in, under
   Applications / Tracing / Trace path. One row per application workload.
2. **On the lab.** `sample-diag`: enabled, sampling 0.1, `ok` through the default diag proxy to Jaeger. `sample-otel`:
   enabled, 0.1, `ok` through the OpenTelemetry Collector to Jaeger. `sample-invalid`: sampling 0, `problem`.
   `fm-health/crashing` and `ingress-system/traefik`: tracing not set, `recorded`.
3. **Sampling rules.** The legacy `TRACING_SAMPLER_PROBABILISTIC` wins over the `OTEL_*` variables,
   with rate limiting as a fallback; plain `always_on` counts as 1 and `always_off` as 0, a `problem`; parent-based,
   rate-limited, and remote samplers are `recorded` without a fraction. To confirm.
4. **Ingress controllers are applications.** Traefik in `ingress-system` gets rows, because the system namespace list
   holds only the Kubernetes namespaces. To confirm; an ingress namespace list is a one-line change.

#### T016: exporters, MON-030, MON-032, MON-040 to MON-047

1. **Places.** All ten checks under Monitoring / Operators and exporters / Exporters, one per exporter, on one shared
   library.
2. **Readiness.** HLT-001 excludes exporter workloads, so the exporter checks keep the readiness step with the health
   library's rule and its 10-minute grace.
3. **On the lab.** Nine `ok` (scraped); MON-046 (SSL exporter) `recorded`, not requested.
4. **Exporters from separate charts.** `PlatformMonitoring` carries no setting for them, so their checks take the
   workload as the sign of installation, and a missing monitor is a `problem` even where a chart setting the cluster
   does not show might have turned it off. To confirm.
5. **Review findings fixed:** a monitor turned off by a setting no longer hides a crashing exporter; zero desired pods
   are no longer "scraped"; a drift between the ServiceMonitor and its converted VMServiceScrape is caught.

#### Check tasks started next

1. **T022a, check 13 for PostgreSQL and Kafka.** One check per component under Applications / Infrastructure, one row
   per monitoring part (metric collector, query exporter, backup exporter; monitoring agent, JMX metrics, lag
   exporter), so a cell shows the worst part. No health check covers these workloads, so this check keeps the "not
   ready" step. RabbitMQ, Consul, ClickHouse, and OpenSearch wait. T022a re-records `shared-lab`, because the recording
   predates PostgreSQL and Kafka. To confirm.
2. **T019, checks 20, 21, and 22 with 24.** Rows per application workload. Open:
   samplers that are not a fraction (rate limiting, `always_on`, remote), and which variable wins when both the
   `TRACING_*` and `OTEL_*` families are set. An application that sends straight to the Jaeger collector is a
   `problem`, "bypasses the proxy".
3. **T016, check 9.** One check per exporter (MON-030, MON-032, MON-040 to MON-047), bundled exporters first.
   **Readiness of exporters.** The owner's rule "one outage, one red cell" generalized: a workload that a health check
   already has as a row is checked for presence only; a workload no health check covers keeps its readiness step in its
   own check. T016 finds out which case the exporters are. To confirm.

#### T015b: PodMonitor wiring, MON-051

1. **PodMonitor wiring (12)** is MON-050's twin for PodMonitors, on the same libraries and job list. It is MON-051
   under Applications / Metrics / Scrape wiring, next to MON-050.
2. **One row per PodMonitor**, not per workload: a PodMonitor can select pods of several controllers or none. Each
   endpoint passes when a port on any selected pod matches. To confirm.
3. **Out of scope.** Standalone VMPodScrapes, as in MON-050; pod readiness stays with the health checks.
4. **On the lab.** `problem` "named port missing": seven of eight PodMonitors `ok`; the pods selected by
   `logging/logging-operator-metrics` do not declare the port `http-metrics`. This is a real finding in the lab
   installation, not a defect of the check.

#### T014: installation discovery and health, HLT-001 to HLT-004

1. **All four health checks in one task.** The analysis put HLT-003 and HLT-004 into the tracing and profiling tasks.
   Decision: T014 builds all four, because they share one rule and differ only in the installations they take; the
   tracing and profiling tasks no longer carry them.
2. **Rows.** One row per workload; the cluster cell takes the worst row. HLT-001 also reports a VMAgent or VMSingle that
   `PlatformMonitoring` requests but that has no workload.
3. **On the lab.** All four `ok`: 9 monitoring, 5 logging, 4 tracing, and 5 profiling workloads. The failing `fm-health`
   workloads belong to no installation, so the live run does not see them; a replay case assigns them to Monitoring
   and shows all three problems (a crash loop, an unschedulable pod, overdue readiness). To confirm: a lab installation
   that owns a failing workload would show it live; for now the replay case covers it.
4. **Rollout grace for StatefulSets and DaemonSets.** Their status has no progress deadline, so while the controller
   reports an update the rule measures the 10 minutes from the pod's recent start. To confirm.
5. **Review findings fixed:** a denied read no longer hides a confirmed problem, rollout grace no longer hides an
   overdue StatefulSet pod, and more ready replicas than desired are no longer shown as healthy.

#### T009: workload rows

1. **Schema version.** The task kept the unreleased version 0.3.0: existing collector output stays readable, while
   an older renderer rejects workload entries. Reason: no release carries 0.3.0 yet. To confirm.
2. **`Pod` kind.** Besides pods without a controller, `Pod` also covers pods owned by a controller the checks do not
   follow, such as a Job. To confirm.
3. **Large row sets.** Problem and limitation rows show at once; `ok` rows collapse behind "Show"; tested with 300 and
   250 rows on two clusters.
4. **The two report fixes from T008** are in: a check alone in its area shows once, in the area column, and problem
   labels include the area.

#### Check tasks started

1. **T015a: checks 6, 7, and 10** on the monitor chain and the job list. PodMonitor wiring (12) waits for T009's
   workload rows and becomes T015b.
2. **T018a: checks 23, 25, and 26.** Decision: check 23 covers the cluster-level OpenTelemetry Collector; a cluster
   without it, whose applications use the diag proxy, is `not_applicable`, because both paths are valid and the diag
   proxy is the default. The per-namespace diag proxies are a segment of check 22. To confirm.
3. **Readiness in 23 and 26.** Per the decision of December 15, they report installation and version only; "not ready"
   moves to tracing health (HLT-003). Check 26 keeps `problem` for a Service that selects no Jaeger collector pods,
   which is a configuration fault, not readiness. To confirm.
4. **Readiness in 10.** Check 10 keeps its "ready endpoints" step: it looks at Kubernetes components (API server,
   kubelet, CoreDNS, NGINX Ingress, etcd) that no health check covers.

#### T021: UI routes, HLT-005

1. **Scope.** The five `PlatformMonitoring` UIs plus Jaeger query, as decided above; one cluster result with one line
   per UI. On the lab: `problem / route broken`, the VMSingle Ingress that VMAuth suppresses; Grafana, VMAuth, VMAlert,
   VMAlertmanager, and Jaeger query have ready backends.
2. **Place in the tree.** Monitoring / Operators and exporters / UI routes, because the check evaluates what the
   installation exposes. To confirm.
3. **Edge values.** A confirmed problem takes precedence, including a suppressed VMSingle Ingress that points
   the user to the VMAuth route. A failed or uncollected Ingress, HTTPRoute or OpenShift Route list gives
   `limitation` / `unknown` even if all visible routes are ready or no UI was found. An unsupported route API
   only gives `unknown` when that kind is requested. With no problem or limitation, a Jaeger query Service
   without a visible route gives `recorded` because the Helm setting is unavailable. To confirm.
4. **Shared library.** A Rego resolver from a hostname (with an optional port) to a Service and its ready
   EndpointSlices, for the trace path (22) and log destination (18) checks.

#### T013: scrape job list, monitor chain, MON-050, ADR-0010

1. **Check 31 is its own row.** SCR-001 sits under Monitoring and reports, per VMAgent, whether the scrape
   configuration could be read and how many jobs it holds; MON-050 reads the job list and no longer reproduces the
   operator's selectors. On the lab: MON-050 `ok` for all 16 Service entries, SCR-001 `ok` with 36 jobs. To confirm.
2. **Older scenarios.** `vm-backend` carries a documented synthetic Secret with 25 jobs, built from its
   VMServiceScrapes (a listed hand edit), to keep its wiring cases; `denied` and `no-crd` keep their MON-050
   limitations. To confirm.
3. **Legacy name.** The need also allows `vmagent` for older operators that name the agent `vmagent`; only
   `vmagent-k8s` was verified on the lab.
4. **ADR-0010** "Extract facts from named Secrets" records the rule: Secret content is read only through an extractor
   that keeps derived facts; no byte reaches the snapshot, a log, an error, or a dump. A planted value is tested
   against all four.
5. **Connecting to `rbac`.** T011 and T013 declared the named read in two ways. Decision: keep one way
   and make `rbac` grant `get` on `secrets` with `resourceNames: [vmagent-k8s, vmagent]`.

#### T011: `rbac` command and the MON-010 step

1. **`rbac` output.** `fleet-manager rbac` prints the `ClusterRole` from the rules' needs; `--service-account` also
   prints the account and its binding. The token Secret, whose token does not expire, needs `--token-secret` (decided
   on December 24, open question 16). Golden tests pin the output.
2. **Named `get`.** A need may list `names` (with a namespace anchor); `rbac` emits `get` with `resourceNames`. The live
   collector rejects such needs until T013 implements named reads. Decision: connect T013's Secret
   read to this field. To confirm only if the two designs differ.
3. **MON-010 verification step.** Now `deployments.apps` with Deployment and PlatformMonitoring evidence, so the
   namespace is filled in. When the report cannot identify a Deployment, the step points to the PlatformMonitoring
   step for the namespace.

#### T010: collector projection and collection time

1. **Snapshot format.** The task kept snapshot version 1 with optional `observedAt` and derived facts, so older
   dumps still replay. Reason: the analysis allowed either; optional fields break nothing.
2. **Pinned time for the old recordings.** Scenario and case evaluation use `2026-11-30T13:05:49Z`, the last response
   time of the original capture rounded up. Report fixture dates stay synthetic.
3. **Evaluation budget.** For 3,000 generated pods the snapshot drops from 32 MB to 1.3 MB with projection, and the
   median evaluation from 134 ms to 17 ms, so the 25-second budget stays.

#### T012: shared lab cluster

1. **Lab cluster.** A new kind cluster runs the VictoriaMetrics stack with VMAuth, seven bundled
   exporters, Grafana, the profiler backend, Alloy, Beyla, Jaeger, the OpenTelemetry Collector, the diag proxy, the
   logging operator with Fluent Bit and FluentD, VictoriaLogs, a sample application with both trace paths, and
   failing workloads in `fm-health`.
2. **New scenario instead of re-recording `vm-backend`.** On the new capture MON-050 turns from `problem` to `ok`, so
   the task added a `shared-lab` scenario and kept `vm-backend`.
3. **VMAgent Secret.** Confirmed on the lab's operator version; the sanitized projection holds 36 job names and nothing
   else. The job name format is recorded in `research/test-cluster/lab-inventory.md`.
4. **Missing-route case for HLT-005.** VMSingle with its Ingress requested while VMAuth is installed: the operator
   does not create that Ingress. Decision: use it as the failing case. To confirm.

#### T008: report tree

1. **Two more nodes moved to Applications.** The task also moved `tracing.tracing.application` and
   `profiling.qubership.application-agent` under Applications, so that the application tracing and profiling checks
   have one home. Decision: accept; it follows the decision of December 15. To confirm.
2. **Health columns appear with the first health check.** The catalog leaves out nodes that no check names, so the
   four Health columns show up only once T014 lands. A fixture, `web/testdata/tree.json`, shows the full tree now.
3. **Duplicate columns.** With ten or fewer checks, a check alone in its area appears twice in the fleet table, as the
   area cell and as its own column. Decision: T009 removes the duplicate.
4. **Problem labels skip the area.** The problems table on a card labels a health check "Monitoring / Workloads",
   without "Health". Decision: T009 adds the area to the label.
5. **Values with counts.** A value such as "2 of 14 workloads: vmagent CrashLoopBackOff" matches no listed value, so
   the check card marks no row of its Result table. Decision: T014 describes such values as patterns in `check.md`
   and the card matches them by pattern.
6. **`<namespace>` placeholder in the MON-010 verification command.** Not a report bug: MON-010 records no
   Deployment evidence, and its step uses `get deployment` instead of `deployments.apps` (MON-050 has the same slip).
   Decision: T011 fixes both steps and adds the evidence, and the browser test expects the namespace again.
7. **PRD table.** The task also updated the section table in `docs/PRD.md`, which still listed Monitoring /
   Infrastructure. Accepted.
