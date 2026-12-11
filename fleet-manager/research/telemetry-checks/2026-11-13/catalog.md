# Observability check catalog

This catalog maps Helm controls to Kubernetes evidence and named report fields. It covers Monitoring, Logging,
Profiling, and Tracing. The tables define checks for the first MVP; they are not results collected from a cluster.
The collector runs outside the monitored clusters and reads the Kubernetes API.

## Autodiscovery

The [autodiscovery research](autodiscovery.md) defines how the collector finds Monitoring, Logging, and Tracing
installations in the selected cluster. It records the identifying resources, label selectors, and follow-up evidence
for each chart layout, along with the remaining validation gaps on production clusters.

## Criteria tables

| Report section | Coverage | Table and verification details |
| --- | --- | --- |
| Monitoring / Operators and exporters | Logging Operator's own metrics first; FluentD/Fluent Bit/Graylog metrics; Monitoring Operator and backends; cluster metrics; eight optional exporters; application scrape wiring | [36 MON criteria](monitoring-core.md#criteria-table) |
| Monitoring / Infrastructure | PostgreSQL collector and exporters; Kafka/JMX/consumer lag; Redis; RabbitMQ; Cassandra; MongoDB; Consul; ZooKeeper; ClickHouse; OpenSearch | [17 INF-MON criteria](infrastructure-monitoring.md#criteria-table) |
| Logging | Collector mode; standard container input; path exclusions; collector own logs; system/audit sources; custom pipelines; destinations; active configuration references | [8 LOG criteria](logging.md#criteria-table) |
| Profiling / Qubership profiler | Application instrumentation and switches; agents and backend configuration; profile destinations | [10 PRF-QUB criteria](profiling.md#qubership-profiler) |
| Profiling / eBPF | Alloy profiling components and Beyla signal configuration, with external references separated from verified Qubership mappings | [12 PRF-EBPF criteria and limits](profiling.md#ebpf-tools) |
| Tracing | Application switches, SDKs and optional Java injection; OTLP destinations; sampling and propagation; OTeC and Jaeger | [15 TRC criteria](tracing.md#workload-tracing) |

Each table specifies the repository and inspected commit, exact chart path and key, its default or unset behavior,
Kubernetes resource fields, report section/group/row label, value type and values, and the rule for calculating a result.
Each check links to its original implementation and a read-only verification command.

## Reading a result

Open a check's verification details to see the observed resource and field, the rule applied, its source link, and a
`kubectl` command for that cluster. Documentation commands contain placeholders; the report must populate them with the
selected context, namespace, and resource. The commands are verification instructions, not cluster changes.

Values such as `enum`, `boolean`, `text`, `number`, duration, link, and list describe displayed findings. A filter dropdown
may select enum values in the report; it does not enable or disable collection. Where one check has several fields,
the table identifies their individual types. Unknown values retain the reason they could not be established.

Monitoring separates exporter presence, monitor configuration, backend selection, and port/selector wiring. For example,
PostgreSQL can have an installed collector without its ServiceMonitor, and Kafka can retain broker JMX instrumentation
when its scrape configuration is disabled. The report must preserve these differences.

## Runtime evidence

Helm values and templates explain how a component is configured. GitOps owns configuration changes. The collector reads
the resulting Kubernetes objects and does not fetch GitOps repositories or infer original values from chart defaults.
Defaults in the tables describe the inspected source revision, not an observed cluster setting.

Apply a source rule only after identifying a compatible deployed version. A readable, explicit setting may establish
that a feature is disabled. Missing resources, denied access, unidentified versions, or unreadable configuration produce
separate findings or limitations. Pod readiness does not prove that telemetry reaches its destination.

## Coverage limits

- Application settings documented as a contract need a mapping to each application's Helm chart and image. There is no
  verified universal `monitoring.enabled`, tracing, logging, or profiling key for every Qubership application.
- Qubership deployment mappings for Alloy and Beyla were not found in the inspected repositories. Their external
  reference checks do not establish installation support. eBPF instrumentation must be classified by the signal it emits.
- The MinIO wrapper repository did not establish a deployment chart. Its monitoring configuration remains unverified.
- OpenShift-specific rules, the remaining monitoring subcharts, and several backend self-monitoring paths need additional
  source tracing. Detailed gaps are recorded in the relevant tables.
- Source inspection and offline renders do not verify installed cluster versions, permissions, operator convergence,
  or telemetry delivery. No live cluster commands or backend data API calls were run for this catalog.
