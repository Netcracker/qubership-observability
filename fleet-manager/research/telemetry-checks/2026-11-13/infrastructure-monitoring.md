# Infrastructure monitoring checks

Research date: November 13, 2026. This is a source-based first pass for Fleet Manager's Kubernetes API collector.
No cluster was queried and no chart was deployed. The catalog describes observable configuration and resource wiring.
It does not establish that a monitoring backend receives metrics.

## Evidence and coverage

The initial component inventory came from local clones of the Qubership repositories. The `qubership-observability`
GitHub topic names a narrower set; infrastructure components also exist outside that topic.
This pass therefore follows concrete infrastructure repositories in the local inventory, rather than assuming that
the observability topic contains all monitored components.

For every repository below, GitHub's repository metadata identified `main` as the default branch. The GitHub
API supplied its HEAD commit and complete recursive tree, and source files were read at the recorded commit.

| Repository | Verified main commit | Search result and depth |
| --- | --- | --- |
| [Netcracker/pgskipper-operator](https://github.com/Netcracker/pgskipper-operator) | `d311de5cb8a15af0c463afbddc819c3843c58832` | Deep: services chart, CR, controller, collector and exporter builders. |
| [Netcracker/qubership-kafka](https://github.com/Netcracker/qubership-kafka) | `13b4c757cf849b7e49d91c567d00cad1e8ced48a` | Deep: Kafka and KafkaService charts, monitoring and lag builders, broker image entrypoint. |
| [Netcracker/qubership-redis](https://github.com/Netcracker/qubership-redis) | `777440e4f5cfd46555ce86756171749fa9cf2b6d` | Deep: chart, CR, service builder, monitoring Deployment/Service and Telegraf output. |
| [Netcracker/qubership-rabbitmq](https://github.com/Netcracker/qubership-rabbitmq) | `6d8875ac324aa67ece44744fbc038ef94d0f25e2` | Chart-level: plugin configuration and local ServiceMonitors. Operator-generated Service/workload chain remains partial. |
| [Netcracker/qubership-cassandra-operator](https://github.com/Netcracker/qubership-cassandra-operator) | `0a36d27283d93c4737262c0cd5bc768a984fda3a` | Core metrics Service, bundled Cassandra 5 agent configuration, supplementary chart and monitors. |
| [Netcracker/qubership-mongodb-operator](https://github.com/Netcracker/qubership-mongodb-operator) | `e9a29a1e429721fe612aea35df070ee38698b387` | Supplementary chart, exporter Deployment/Service builders, basic-auth scrape configuration. |
| [Netcracker/qubership-consul](https://github.com/Netcracker/qubership-consul) | `4f32fae8fed51ecc3b5949454ccf7d702891fbaf` | Chart metrics defaults, telemetry arguments, server/client monitors, TLS/auth references. |
| [Netcracker/qubership-zookeeper](https://github.com/Netcracker/qubership-zookeeper) | `09d2e624328ea77dd043e8c7ba9cef06fc07a394` | Chart, monitoring and ZooKeeper Service builders, both monitor selectors. |
| [Netcracker/qubership-clickhouse-operator-helm](https://github.com/Netcracker/qubership-clickhouse-operator-helm) | `50152579cb5081dd9b0848efff3f709ebe2d587a` | Metrics-exporter sidecar, metrics Service, monitor helper and defaults. |
| [Netcracker/qubership-opensearch](https://github.com/Netcracker/qubership-opensearch) | `7c171d8eafb4a5981339d4e8db8b4d99523fe7da` | Chart Deployment, Service, ServiceMonitor and Telegraf output. |
| [Netcracker/qubership-minio](https://github.com/Netcracker/qubership-minio) | `7698581f9a8d6af4c99bd996883619833bda30e9` | All 21 tree entries inspected for deployment/monitoring paths: none found. `README.md` is a repository-template placeholder. This repository does not establish MinIO monitoring configuration. |

The last row is a negative search result, not a disabled-component conclusion. The broader inventory also contains
`qubership-cassandra`, `cassandra-exporter`, `qubership-mongodb-prometheus-exporter`, `minio`, and `minio-patches`.
Their runtime deployment contracts were not traced in this pass. Application framework metrics, DBaaS adapter metrics,
backup-service monitors, external RabbitMQ, Mirror Maker, ingress, and service-mesh metrics are not exhaustively covered.
Monitoring Operator's own components and bundled exporters belong to the separate monitoring report.

## Result contract and permissions

The report location proposed below is a research mapping, not an implemented UI. Each row belongs under
`Monitoring / Infrastructure / <component>` in the installation report. Configuration changes remain Helm or
application deployment parameter changes in GitOps; these checks read only the Kubernetes API at runtime.
Helm keys and GitOps settings below describe source-to-resource mappings. They do not introduce a Git repository,
Helm release Secret, application endpoint, or deployment-system API as another runtime input. When an effective
setting does not survive in readable Kubernetes fields, its desired value remains null unless a supported resource
inference establishes it. Chart defaults alone cannot establish the setting in an existing installation.

Use these result values for graph checks: `configured`, `disabled_by_config`, `resource_missing`, `wiring_mismatch`,
`not_applicable`, and `unknown`. `configured` means that the observed desired settings and Kubernetes resource graph
agree. It does not mean that a scrape succeeded. Use `disabled_by_config` only when an explicit, supported effective
setting establishes that result. Missing resources, denied reads, an absent CRD, older component versions, and unknown
GitOps values do not establish disabled state. A resource that remains after a disable operation is an observed
resource; the source does not establish deletion behavior for every component.

Every criterion carries the following display fields in addition to its result:

| Field | Display type | Accepted or example values | Evidence |
| --- | --- | --- | --- |
| `result` | enum | The six values above. For resource-only PG-001: `present_ready`, `present_not_ready`, `missing`, `unknown`. | Criterion-specific predicate below. |
| `desired.enabled` | bool or null | `true`, `false`, `null` when no effective setting is observable. | Selected CR or Kubernetes configuration field; Helm/GitOps parameters are source mappings, not extra runtime reads. |
| `desired.mode` | enum or null | `prometheus`, `influxdb`, `unknown`; retain an unrecognized raw value separately as text. | Actual CR/configuration, with chart mapping below. |
| `observed.resources` | list | Resource kind, namespace, name, UID, and owner reference. | API metadata for resources in the check. |
| `observed.readyReplicas` | number or null | `0`, `1`, `3`; null after a denied or unavailable read. | Workload status; compare observedGeneration and generation where present. |
| `observed.endpoints` | list | `{service: "monitoring-collector", portName: "prometheus-port", port: 9273, scheme: "http"}`. | Service and ServiceMonitor fields, plus EndpointSlices when permitted. |
| `observed.scrapeInterval` | text or null | `20s`, `30s`, `60s`. | ServiceMonitor endpoint; do not use source default in place of observed value. |
| `observed.authReferences` | list | Secret name/key references and TLS serverName; no credential contents. | ServiceMonitor endpoint and workload secret references. |
| `proof` | link | Immutable source link plus a local report link to the recorded Kubernetes observation. | Source references and observation provenance. |

The collector needs namespace-scoped `get`/`list` for relevant Deployments, StatefulSets, DaemonSets, Pods, Services,
ConfigMaps, component CRs, and `monitoring.coreos.com` ServiceMonitors. EndpointSlices in `discovery.k8s.io` help verify
selected backends. Reading the monitoring controller's selection rules can require access to its separate namespace.
API discovery is needed to distinguish unavailable resource types from empty lists. Secret contents, `pods/exec`,
port forwarding, and monitoring backend APIs are outside these checks. Referenced auth credentials can be structurally
checked without reading their values; credential validity and real HTTP/TLS connectivity remain unknown.

## Criteria table

Chart paths below are repository-relative directories. Each source section pins the commit from the inventory and
links the exact value, transformation, and Kubernetes resource evidence. Verification sections contain copyable read
commands for one selected installation.

| ID | Report group / row label | Repository and chart path | Exact Helm keys and source defaults | Display type and values | Kubernetes evidence / predicate | Sources and verification |
| --- | --- | --- | --- | --- | --- | --- |
| INF-MON-PG-001 | PostgreSQL / Monitoring collector | `pgskipper-operator`, `operator/charts/patroni-services` | `metricCollector.install=true`; `MONITORING_ENABLED` with `global.cloudIntegrationEnabled` changes helper resolution. | enum: `present_ready`, `present_not_ready`, `missing`, `unknown`; raw enabled bool/null. | `PatroniServices.spec.metricCollector`, Deployment/Service `monitoring-collector`, Pod label `app=monitoring-collector`; inspect readiness separately. | [PG evidence](#postgresql-source-chain), [PG-001 commands](#inf-mon-pg-001-verification). |
| INF-MON-PG-002 | PostgreSQL / Collector scrape configuration | Same repository/chart. | `metricCollector.install=true`, `metricCollector.prometheusMonitoring=false`, `metricCollector.collectionInterval=60` seconds, `metricCollector.scrapeTimeout=20` seconds. | enum: graph result; endpoint list; interval text. | `postgres-service-monitor` selects Service `app=monitoring-collector`, endpoint `prometheus-port`, HTTP; Service port 9273. False scrape flag does not disable collector. | [PG evidence](#postgresql-source-chain), [PG-002 commands](#inf-mon-pg-002-verification). |
| INF-MON-PG-003 | PostgreSQL / Legacy postgres-exporter preparation | Same repository/chart. | `postgresExporter.install`: no block/default declared in current `values.yaml`; `postgresExporter.customQueries.enabled` is referenced conditionally. | enum: `configured`, `unknown`, `not_applicable`; bool/null for CR preparation flag. | `PatroniServices.spec.postgresExporter.install` requests DB user/extensions preparation. This source does not establish an exporter Deployment, port, or ServiceMonitor. Never present this flag as proof that an exporter runs. | [PG legacy evidence](#postgres-exporter-preparation-is-not-workload-evidence), [PG-003 commands](#inf-mon-pg-003-verification). |
| INF-MON-PG-004 | PostgreSQL / Query exporter | Same repository/chart. | `queryExporter.install=false`; `queryExporter.customQueries.enabled=false`; monitor fallbacks `queryExporter.collectionInterval=60` seconds and `queryExporter.scrapeTimeout=10` seconds. | enum: graph result; endpoint list. | CR `.spec.queryExporter`; Deployment/Service `query-exporter`, `app=query-exporter`; ServiceMonitor `query-exporter-service-monitor`, endpoint `web` 8080 HTTP. | [PG exporter evidence](#postgresql-query-and-backup-exporters), [PG-004 commands](#inf-mon-pg-004-verification). |
| INF-MON-PG-005 | PostgreSQL / pgBackRest exporter | Same repository/chart. | `pgBackRestExporter.install=false`; scrape interval/timeout reuse `metricCollector.collectionInterval` and `metricCollector.scrapeTimeout`. | enum: graph result; endpoint list. | CR `.spec.pgBackRestExporter`; Deployment `pgbackrest-exporter`, Service `backrest-exporter`, `app=pgbackrest-exporter`; ServiceMonitor `backrest-exporter-monitor`, endpoint `brexporter` 9854 HTTP. | [PG exporter evidence](#postgresql-query-and-backup-exporters), [PG-005 commands](#inf-mon-pg-005-verification). |
| INF-MON-KAF-001 | Kafka / Cluster monitoring agent | `qubership-kafka`, `operator/charts/helm/kafka-service` | `monitoring.install=true`, `monitoring.serviceMonitorEnabled=true`, `global.monitoringType=prometheus`; optional `monitoring.monitoringType` wins; cloud integration can override with `MONITORING_ENABLED`. | enum: graph result; mode enum; ready replicas number. | `KafkaService.spec.monitoring`; Deployment/Service `<kafka>-monitoring`; selectors `component=kafka-monitoring,name=<kafka>-monitoring`; monitor `<kafka>-service-monitor`, `prometheus-cli` 8096 HTTP. | [Kafka evidence](#kafka-source-chain), [KAF-001 commands](#inf-mon-kaf-001-verification). |
| INF-MON-KAF-002 | Kafka / Broker JMX scrape | Same repository; broker workload belongs to `operator/charts/helm/kafka`. | Same monitoring/install/type/scrape flags as KAF-001; `global.externalKafka.enabled=false` is required for this monitor. `monitoring.serviceMonitor.jmxScrapeInterval=60s`, `.jmxScrapeTimeout=50s`; `.jxmScrapeTimeout` remains an accepted higher-priority compatibility key. | enum: graph result; external mode bool/null; interval text. | Monitor `<kafka>-service-monitor-jmx-exporter` selects Service `component=kafka,clusterName=<kafka>`, port `prometheus-http` 8080 HTTP. Kafka 4 entrypoint installs the JMX javaagent independently of scrape flags. | [Kafka JMX evidence](#kafka-source-chain), [KAF-002 commands](#inf-mon-kaf-002-verification). |
| INF-MON-KAF-003 | Kafka / Consumer lag exporter | `qubership-kafka`, `operator/charts/helm/kafka-service` | `monitoring.lagExporter.enabled=false`, `.service.port=8000`; requires effective `monitoring.install` and `monitoring.serviceMonitorEnabled` for monitor. | enum: graph result; desired enabled bool/null; endpoint list. | `.spec.monitoring.lagExporter` adds a container to `<kafka>-monitoring` Deployment and `http` port to its Service; `<kafka>-lag-exporter-service-monitor` scrapes `/metrics` on that port. | [Kafka lag evidence](#kafka-source-chain), [KAF-003 commands](#inf-mon-kaf-003-verification). |
| INF-MON-RED-001 | Redis / Monitoring agent | `qubership-redis`, `redis-operator/charts/helm/redis-operator` | `monitoringAgent.install=true`, `.metricCollector=prometheus`, `.monitoringInterval=20s`; helper precedence is explicit install value, then `MONITORING_ENABLED`, then true. | enum: graph result; mode enum; enabled bool/null. | `DbaasRedisAdapter.spec.monitoringAgent`; Deployment/Service `redis-monitoring-agent`, `app=redis-monitoring-agent`; ServiceMonitor `redis-prometheus-exporter-service-monitor`, port `http` 9273; Telegraf Prometheus output listens on 9273. | [Redis evidence](#redis-source-chain), [RED-001 commands](#inf-mon-red-001-verification). |
| INF-MON-RAB-001 | RabbitMQ / Local Prometheus plugin and scrape | `qubership-rabbitmq`, `operator/charts/helm/rabbitmq` | `rabbitmqPrometheusMonitoring` and `rabbitmq.perQueueMetrics` are referenced but have no declarations in current defaults; cloud integration override `MONITORING_ENABLED`; `externalRabbitmq.enabled=false`. | enum: graph result; plugin list; per-object scrape bool/null. | `rabbitmq-config.data.enabled_plugins` includes `rabbitmq_prometheus` under effective monitoring=true; monitors select `app=rmqlocal`, port `15692-tcp`, HTTP `/metrics`, optional `/metrics/per-object`. Workload/Service generation chain remains partial. | [RabbitMQ evidence](#rabbitmq-source-chain), [RAB-001 commands](#inf-mon-rab-001-verification). |
| INF-MON-CAS-001 | Cassandra / Cassandra exporter scrape | `qubership-cassandra-operator`, `services/service/charts/helm/cassandra-services`; metrics Service belongs to core operator. | `monitoringAgent.install=true`, `.metricCollector=prometheus`, `.monitoringInterval=20s`, `cassandra.install=true`. Monitor helper supports `MONITORING_ENABLED` only when explicit install is absent. | enum: graph result; agent image text; interval text. | `cassandra-exporter-service-monitor` selects Service `microservice=cassandra-metrics`, port `metrics` 9500; core operator creates metrics Service independently of supplementary monitor flag; bundled Cassandra 5 config adds Java agent. | [Cassandra evidence](#cassandra-source-chain), [CAS-001 commands](#inf-mon-cas-001-verification). |
| INF-MON-MGO-001 | MongoDB / Prometheus exporter | `qubership-mongodb-operator`, `services/service/charts/helm/mongodb-services` | `prometheusExporter.install` has no default declaration; helper falls back to `MONITORING_ENABLED`, then true. `.collectionInterval=30` seconds, `.collectionScrapeTimeout=30` seconds. | enum: graph result; enabled bool/null; auth references list. | `MongodbSupplService.spec.prometheusExporter`; Deployment/Service `mongodb-prometheus-exporter`; monitor selects `microservice=mongodb-prometheus-exporter`; ports 9216 through 9220 vary by role; basicAuth references exporter Secret keys. | [MongoDB evidence](#mongodb-source-chain), [MGO-001 commands](#inf-mon-mgo-001-verification). |
| INF-MON-CON-001 | Consul / Agent metrics and scrape | `qubership-consul`, `charts/helm/consul-service` | `monitoring.enabled=true`, `global.metrics.enabled=true`, `.enableAgentMetrics=true`, `.agentMetricsRetentionTime=24h`; server/client enable flags and global fallback apply separately. | enum: graph result; retention text; auth references list. | Consul workload telemetry `prometheus_retention_time`, server/client Services and monitors; `/v1/agent/metrics?format=prometheus`, named HTTP/HTTPS port; optional TLS CA and bearerTokenSecret references. | [Consul evidence](#consul-source-chain), [CON-001 commands](#inf-mon-con-001-verification). |
| INF-MON-ZOO-001 | ZooKeeper / Cluster monitoring agent | `qubership-zookeeper`, `operator/charts/helm/zookeeper-service` | `monitoring.install=true`, `.monitoringType=prometheus`; cloud integration can override with `MONITORING_ENABLED`. | enum: graph result; mode enum. | `ZooKeeperService.spec.monitoring`; Deployment/Service `<zookeeper>-monitoring`; ServiceMonitor `<zookeeper>-service-monitor` selects `component=zookeeper-monitoring,name=<zookeeper>-monitoring`, port `prometheus-cli` 8096 HTTP. | [ZooKeeper evidence](#zookeeper-source-chain), [ZOO-001 commands](#inf-mon-zoo-001-verification). |
| INF-MON-ZOO-002 | ZooKeeper / JMX scrape | Same repository/chart. | Effective `monitoring.install`; template does not separately gate this ServiceMonitor on monitoring type. | enum: graph result; endpoint list. | `<zookeeper>-service-monitor-jmx-exporter` selects `component=zookeeper,clusterName=<zookeeper>`, port `prometheus-http` 8080 HTTP. This pass verified the declared endpoint graph, not the running Java agent. | [ZooKeeper evidence](#zookeeper-source-chain), [ZOO-002 commands](#inf-mon-zoo-002-verification). |
| INF-MON-CH-001 | ClickHouse / Metrics exporter and scrape | `qubership-clickhouse-operator-helm`, `helm/clickhouse` | `clickhouseCluster.install=yes`, `.serviceMonitor=false`; `clickhouseOperator.metricsExporterImage=altinity/metrics-exporter:0.27.4`, `.metricsExporterPort=8888`; cloud override `MONITORING_ENABLED`. | enum: graph result; exporter image text; Service port number. | Operator Deployment has `metrics-exporter` container on fixed 8888; metrics Service label `clickhouse.altinity.com/app=chop` and port `metrics`; monitor `clickhouse-service-monitor` is separately gated. | [ClickHouse evidence](#clickhouse-source-chain), [CH-001 commands](#inf-mon-ch-001-verification). |
| INF-MON-OS-001 | OpenSearch / Monitoring agent | `qubership-opensearch`, `operator/charts/helm/opensearch-service` | `monitoring.enabled=false`, `.monitoringType=prometheus`, `.serviceMonitor.clusterStateScrapeInterval=60s`, `.clusterStateScrapeTimeout=30s`; cloud override `MONITORING_ENABLED`. | enum: graph result; mode enum; interval text. | Chart Deployment/Service `<opensearch>-monitoring`; monitor `<opensearch>-service-monitor`; selects `component=opensearch-monitoring,name=<opensearch>-monitoring`; `prometheus-cli` 8096 HTTP, Telegraf output listens on 8096. | [OpenSearch evidence](#opensearch-source-chain), [OS-001 commands](#inf-mon-os-001-verification). |

## PostgreSQL source chain

[Collector values, lines 112-175](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/values.yaml#L112-L175)
set collector installation independently from Prometheus monitor creation.
[The helper, lines 379-385](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/_helpers.tpl#L379-L385)
uses the cloud override only when that value is truthy and cloud integration is enabled; otherwise it uses
`metricCollector.install`. In particular, boolean `MONITORING_ENABLED=false` does not override the default install=true
through this helper. Treat this expression exactly; do not reuse another component's override rule.

[The CR, lines 157-211](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml#L157-L211)
contains `metricCollector` only when installation resolves to true.
[The Deployment builder, lines 32-60](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/deployment/monitoring.go#L32-L60)
names it `monitoring-collector` and assigns its selector.
[Service reconciliation, lines 131-138](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/reconciler/metric_collector.go#L131-L138)
uses the same labels and
[port definitions, lines 275-280](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/deployment/monitoring.go#L275-L280).
[The monitor, lines 1-31](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/monitoring-templates/service-monitor.yaml#L1-L31)
requires both installation and `prometheusMonitoring`. It declares HTTP and no scrape auth block. The workload's
database credential references are separate from monitoring-backend access to its endpoint.

### postgres-exporter preparation is not workload evidence

[The optional legacy CR section, lines 223-233](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml#L223-L233)
and [controller preparation, lines 353-372](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/controllers/postgresservice_controller.go#L353-L372)
lead to [DB setup, lines 38-53](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/postgresexporter/exporter.go#L38-L53).
That setup creates extensions and a user, and skips standby-cluster setup. It does not create an exporter workload.
The template also references `postgres-exporter.dataSourceURI`; its definition was not found in the current helper
file. No chart rendering was performed to certify this optional legacy path. Report it as preparation intent and an
unresolved integration path, with actual exporter presence independently unknown.

### PostgreSQL query and backup exporters

[Query exporter defaults, lines 370-389](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/values.yaml#L370-L389),
[CR mapping, lines 257-297](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml#L257-L297),
[Deployment builder, lines 39-90](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/queryexporter/query_exporter.go#L39-L90),
[Service builder, lines 190-205](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/queryexporter/query_exporter.go#L190-L205),
and [ServiceMonitor, lines 1-31](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/query-exporter/query-exporter-service-monitor.yaml#L1-L31)
establish the query-exporter graph. The chart
[rejects enabling query exporter and legacy postgres-exporter together, lines 16-18](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/query-exporter/query-exporter-user-credentials.yaml#L16-L18).

[pgBackRest defaults, lines 264-266](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/values.yaml#L264-L266),
[CR mapping, lines 375-390](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml#L375-L390),
[Deployment, lines 27-65](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/pgbackrestexporter/pgbackrest-exporter.go#L27-L65),
[Service, lines 102-122](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/pkg/pgbackrestexporter/pgbackrest-exporter.go#L102-L122),
and [monitor, lines 1-31](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/monitoring-templates/backrest-exporter-monitor.yaml#L1-L31)
establish the backup-exporter graph. Both exporter monitors declare HTTP without a scrape auth block.

## Kafka source chain

[Values, lines 198-309](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/values.yaml#L198-L309),
[type helper, lines 198-200](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/_helpers.tpl#L198-L200),
and [install helper, lines 684-690](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/_helpers.tpl#L684-L690)
define the effective settings. Unlike PostgreSQL's helper, Kafka accepts an explicitly false cloud monitoring override.
[The CR, lines 59-101](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/cr.yaml#L59-L101)
maps them to `.spec.monitoring`. An unsupported type is normalized to `prometheus` in the CR; the monitoring templates
test `!= influxdb`, so compare actual rendered fields rather than inferring behavior from an arbitrary raw string.

[Monitoring Service builder, lines 49-112](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/controllers/provider/monitoring_provider.go#L49-L112),
[Deployment and containers, lines 116-213](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/controllers/provider/monitoring_provider.go#L116-L213),
and [cluster ServiceMonitor, lines 1-24](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/service_monitor.yaml#L1-L24)
establish KAF-001. The HTTP endpoint has no scrape auth block. Kafka broker credentials in monitoring configuration
authenticate its upstream data collection; they do not imply authentication on the exported HTTP endpoint.

[Broker Service ports, lines 150-183](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/controllers/provider/kafka_provider.go#L150-L183),
[JMX monitor, lines 1-25](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/service_monitor_jmx_exporter.yaml#L1-L25),
and [Kafka 4 entrypoint, lines 85-93](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/docker-kafka/4/docker-entrypoint.sh#L85-L93)
establish KAF-002. Turning off the monitor does not remove the broker image's javaagent.

[Lag exporter builder, lines 37-105](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/controllers/provider/lag_exporter_provider.go#L37-L105)
adds the container to the monitoring Deployment. The
[lag ServiceMonitor, lines 1-26](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/templates/lag_exporter_service_monitor.yaml#L1-L26)
does not add an `influxdb` exclusion; it checks lag enablement, monitoring installation, and ServiceMonitor enablement.
The source therefore permits a lag scrape object even when the cluster-state collector uses InfluxDB.

## Redis source chain

[Values, lines 161-186](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/values.yaml#L161-L186),
[precedence helper, lines 253-261](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/templates/_helpers.tpl#L253-L261),
and [CR mapping, lines 118-143](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/templates/cr_and_operator.yaml#L118-L143)
show that the explicit default install=true takes precedence over `MONITORING_ENABLED`.
[The service builder, lines 116-118](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/api/v2/impl/service.go#L116-L118)
adds monitoring only when the CR's installation flag is true.
[Deployment and Service builders](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/api/v2/impl/monitoring/templates.go#L148-L305),
[Telegraf output configuration, lines 31-46](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/templates/monitoring_configmap.yaml#L31-L46),
and [ServiceMonitor, lines 1-27](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/templates/service_monitor.yaml#L1-L27)
complete the graph. The monitor drops labels matching `errorstat_.*`. Redis TLS applies to collection from Redis;
the shown Prometheus output and scrape endpoint do not configure TLS or basic authentication.

## RabbitMQ source chain

[The helper, lines 267-273](https://github.com/Netcracker/qubership-rabbitmq/blob/6d8875ac324aa67ece44744fbc038ef94d0f25e2/operator/charts/helm/rabbitmq/templates/_helpers.tpl#L267-L273)
resolves the monitoring flag.
[Plugin assembly, lines 68-79](https://github.com/Netcracker/qubership-rabbitmq/blob/6d8875ac324aa67ece44744fbc038ef94d0f25e2/operator/charts/helm/rabbitmq/templates/_helpers.tpl#L68-L79)
adds `rabbitmq_prometheus`, and
[the ConfigMap, lines 1-10](https://github.com/Netcracker/qubership-rabbitmq/blob/6d8875ac324aa67ece44744fbc038ef94d0f25e2/operator/charts/helm/rabbitmq/templates/rabbitmq-configmap.yaml#L1-L10)
holds `enabled_plugins`.
[Standard monitor, lines 1-22](https://github.com/Netcracker/qubership-rabbitmq/blob/6d8875ac324aa67ece44744fbc038ef94d0f25e2/operator/charts/helm/rabbitmq/templates/rabbitmq_service_monitor.yaml#L1-L22)
and [per-object monitor, lines 1-22](https://github.com/Netcracker/qubership-rabbitmq/blob/6d8875ac324aa67ece44744fbc038ef94d0f25e2/operator/charts/helm/rabbitmq/templates/rabbitmq_per_object_service_monitor.yaml#L1-L22)
share the `app=rmqlocal` Service selector and the fixed named port. They declare no scrape credentials. Explicit user
plugin lists or custom RabbitMQ configuration can change the effective endpoint, so inspect the rendered graph.
This pass did not certify operator-generated workload names or Service port generation. Do not infer a working
endpoint from `enabled_plugins` alone. External RabbitMQ uses a different monitoring Deployment and is outside this row.

## Cassandra source chain

[Supplementary values, lines 272-300](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/services/service/charts/helm/cassandra-services/values.yaml#L272-L300),
[CR mapping, lines 320-329](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/services/service/charts/helm/cassandra-services/templates/cr_and_operator.yaml#L320-L329),
and [monitor conditions/endpoint, lines 1-18](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/services/service/charts/helm/cassandra-services/templates/service_monitor.yaml#L1-L18)
define the scrape intent. The
[monitor selector, lines 280-288](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/services/service/charts/helm/cassandra-services/templates/service_monitor.yaml#L280-L288)
matches the
[core operator's metrics Service, lines 56-77](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/operator/pkg/impl/cassandra/service_step.go#L56-L77).
That Service is not conditional on supplementary monitoringAgent.install. The bundled
[Cassandra image downloads an exporter agent, Dockerfile line 54](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/cassandra/cassandra-image/Dockerfile#L54),
and [Cassandra 5 configuration, lines 205-207](https://github.com/Netcracker/qubership-cassandra-operator/blob/0a36d27283d93c4737262c0cd5bc768a984fda3a/cassandra/cassandra-image/deployments/charts/cassandra_5.0.9/templates/cassandra_env.yaml#L205-L207)
adds its javaagent. A deployed image can differ from that bundled source. The current monitor drops many metrics;
inspect its actual relabeling rules before concluding that a particular metric is expected. No scrape-auth block
is declared for this Cassandra endpoint. Backup/DBaaS/operator monitors in the same file are separate checks not
fully cataloged here.

## MongoDB source chain

[Defaults and credential references, lines 305-350](https://github.com/Netcracker/qubership-mongodb-operator/blob/e9a29a1e429721fe612aea35df070ee38698b387/services/service/charts/helm/mongodb-services/values.yaml#L305-L350)
and [CR mapping, lines 250-270](https://github.com/Netcracker/qubership-mongodb-operator/blob/e9a29a1e429721fe612aea35df070ee38698b387/services/service/charts/helm/mongodb-services/templates/cr_and_operator.yaml#L250-L270)
describe exporter intent. Its explicit install key is absent from defaults; the helper invocation specifies true
as fallback. [Deployment builder, lines 16-63](https://github.com/Netcracker/qubership-mongodb-operator/blob/e9a29a1e429721fe612aea35df070ee38698b387/services/service/pkg/prometheus_exporter/templates.go#L16-L63),
[Service ports and selectors, lines 25-65](https://github.com/Netcracker/qubership-mongodb-operator/blob/e9a29a1e429721fe612aea35df070ee38698b387/services/service/pkg/prometheus_exporter/prom_exporter_service_step.go#L25-L65),
and [ServiceMonitor, lines 1-67](https://github.com/Netcracker/qubership-mongodb-operator/blob/e9a29a1e429721fe612aea35df070ee38698b387/services/service/charts/helm/mongodb-services/templates/service_monitor.yaml#L1-L67)
provide the resource graph. The exporter monitor does not pin `port`; do not invent one expected port for all schemas.
Inspect the actual resolved endpoints and Service ports, including role-specific listeners.
The monitor uses basicAuth Secret keys `username` and `password` from
`prometheusExporter.prometheusExporterSecretName`, distinct from MongoDB monitoring-user credentials. Reference
presence establishes wiring only, not that the credentials work. DR-specific relabeling can drop other-domain metrics.

## Consul source chain

[Agent metrics defaults, lines 320-346](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/values.yaml#L320-L346)
are separate from [monitoring.enabled, lines 2140-2143](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/values.yaml#L2140-L2143).
[Telemetry helper, lines 400-405](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/templates/_helpers.tpl#L400-L405)
sets `prometheus_retention_time` only when both global metrics flags are true; positive retention is required by the
chart's documented contract. [The server StatefulSet, line 309](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/templates/server-statefulset.yaml#L309)
passes that HCL configuration to Consul.
[Monitoring helper, lines 899-905](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/templates/_helpers.tpl#L899-L905),
[server monitor, lines 1-57](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/templates/service-monitor.yaml#L1-L57),
and [client monitor, lines 1-56](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/templates/service-monitor-client.yaml#L1-L56)
establish scrape selection. Server enablement can inherit `global.enabled` through the `"-"` value; client monitor
creation requires client.enabled=true. With TLS, monitor scheme/port become HTTPS and a CA reference is included.
With managed ACLs, token precedence is bootstrap-token reference, replication-token reference, then generated
`<fullname>-bootstrap-acl-token`/`token`. Treat a disabled native metrics flag and an existing monitor as separate facts.
Service-mesh gateway and injected-application metrics are outside this rule.

## ZooKeeper source chain

[Values, lines 174-219](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/charts/helm/zookeeper-service/values.yaml#L174-L219),
[install helper, lines 339-345](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/charts/helm/zookeeper-service/templates/_helpers.tpl#L339-L345),
[monitoring Service builder, lines 48-78](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/controllers/provider/monitoring_provider.go#L48-L78),
and [cluster-state monitor, lines 1-23](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/charts/helm/zookeeper-service/templates/service_monitor.yaml#L1-L23)
establish ZOO-001. The Service adds `prometheus-cli` only for monitoringType=prometheus, but the monitor condition
checks installation alone. InfluxDB mode can therefore leave a declared monitor without its requested Service port;
report the actual mode and graph mismatch instead of assuming the monitor implies a usable endpoint.

[ZooKeeper Service builder, lines 85-100](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/controllers/provider/zookeeper_provider.go#L85-L100)
and [JMX monitor, lines 1-25](https://github.com/Netcracker/qubership-zookeeper/blob/09d2e624328ea77dd043e8c7ba9cef06fc07a394/operator/charts/helm/zookeeper-service/templates/service_monitor_jmx_exporter.yaml#L1-L25)
establish ZOO-002. The shown monitor contains no effective auth configuration; an empty conditional body does not
establish authentication. This pass does not certify the runtime listener inside every ZooKeeper image version.

## ClickHouse source chain

[Exporter settings, lines 113-124](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/values.yaml#L113-L124),
[cluster install, lines 334-338](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/values.yaml#L334-L338),
[ServiceMonitor default, line 559](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/values.yaml#L559),
and [monitor helper, lines 291-298](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/templates/_helpers.tpl#L291-L298)
separate exporter presence from monitor creation. The helper accepts serviceMonitor=true or the string `enable`.
[The operator Deployment, lines 122-143](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/templates/clickhouse-operator/clickhouse_operator.yaml#L122-L143)
includes its exporter on fixed port 8888 independently of that monitor flag.
[The metrics Service, lines 1-15](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/templates/clickhouse-operator/clickhouse_operator_metrics_service.yaml#L1-L15)
uses the configurable metricsExporterPort without an explicit targetPort.
[The monitor, lines 1-24](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/templates/clickhouse-operator/clickhouse-service-monitor.yaml#L1-L24)
selects `clickhouse.altinity.com/app=chop`. A non-default Service port therefore needs careful comparison with the actual
container listener; this pass does not certify that changing the Service port changes the listener. There is no
namespaceSelector or scrape-auth block in this monitor template. The exported data depend on the exporter's access
to ClickHouse; its healthy Pod and Service do not establish successful database collection.

## OpenSearch source chain

[Defaults, lines 891-900](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/values.yaml#L891-L900),
[install helper, lines 1406-1412](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/templates/_helpers.tpl#L1406-L1412),
[Deployment](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/templates/monitoring/deployment.yaml#L1-L38),
[Service](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/templates/monitoring/service.yaml#L1-L31),
[ServiceMonitor](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/templates/monitoring/service-monitor.yaml#L1-L24),
and [Telegraf Prometheus output, lines 136-140](https://github.com/Netcracker/qubership-opensearch/blob/7c171d8eafb4a5981339d4e8db8b4d99523fe7da/operator/charts/helm/opensearch-service/templates/monitoring/configuration.yaml#L136-L140)
establish OS-001. The Service and monitor exclude `influxdb`; the HTTP scrape definition has no scrape-auth block.
The monitoring workload's credentials for OpenSearch are a separate upstream concern. Logging pipeline state does not
establish this monitoring setting, and this exporter state does not establish log ingestion.

## Read-only verification commands

Replace `<context>` and `<namespace>` in each command. Replace named component placeholders with the actual CR or
release-derived names. These commands are templates and were not executed. They intentionally avoid whole-Secret,
whole-CR, and whole-Pod dumps. A `Forbidden` response produces unknown evidence; a `NotFound` response establishes
absence of that resource only. API group changes in later releases require discovery before applying these commands.
The source CR groups below match the inspected charts; Kafka's `operator.apiGroup` can override its default group.

For any selected Service, inspect its EndpointSlices separately when permitted:

```sh
kubectl --context '<context>' --namespace '<namespace>' get endpointslices.discovery.k8s.io -l 'kubernetes.io/service-name=<service>' -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.ports}{"\t"}{range .endpoints[*]}{.addresses}{"="}{.conditions.ready}{" "}{end}{"\n"}{end}'
```

### INF-MON-PG-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get patroniservices.netcracker.com patroni-services -o jsonpath='{.spec.metricCollector.image}{"\t"}{.spec.metricCollector.collectionInterval}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment monitoring-collector -o jsonpath='{.metadata.generation}{"\t"}{.status.observedGeneration}{"\t"}{.status.readyReplicas}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.image}{" "}{end}{"\n"}'
```

### INF-MON-PG-002 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com postgres-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.endpoints}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service monitoring-collector -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
```

### INF-MON-PG-003 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get patroniservices.netcracker.com patroni-services -o jsonpath='{.spec.postgresExporter.install}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployments -l app=postgres-exporter -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.status.readyReplicas}{"\n"}{end}'
```

The Deployment label is a discovery lead from the legacy watcher, not proof that all exporter installations use that
label. An empty result cannot establish disabled or absent exporters throughout the cluster.

### INF-MON-PG-004 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get patroniservices.netcracker.com patroni-services -o jsonpath='{.spec.queryExporter.install}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment query-exporter -o jsonpath='{.status.readyReplicas}{"\t"}{.spec.template.metadata.labels}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.ports}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service query-exporter -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com query-exporter-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-PG-005 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get patroniservices.netcracker.com patroni-services -o jsonpath='{.spec.pgBackRestExporter.install}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment pgbackrest-exporter -o jsonpath='{.status.readyReplicas}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.ports}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service backrest-exporter -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com backrest-exporter-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-KAF-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get kafkaservices.netcracker.com '<kafka>' -o jsonpath='{.spec.monitoring.monitoringType}{"\t"}{.spec.monitoring.dockerImage}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment '<kafka>-monitoring' -o jsonpath='{.status.readyReplicas}{"\t"}{.spec.template.metadata.labels}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.ports}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service '<kafka>-monitoring' -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<kafka>-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-KAF-002 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get services -l 'component=kafka,clusterName=<kafka>' -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<kafka>-service-monitor-jmx-exporter' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get pods -l 'component=kafka,clusterName=<kafka>' -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{range .spec.containers[*]}{.name}{"="}{.image}{" "}{end}{"\n"}{end}'
```

### INF-MON-KAF-003 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get kafkaservices.netcracker.com '<kafka>' -o jsonpath='{.spec.monitoring.lagExporter.metricsPort}{"\t"}{.spec.monitoring.lagExporter.dockerImage}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment '<kafka>-monitoring' -o jsonpath='{range .spec.template.spec.containers[*]}{.name}{"\t"}{.image}{"\t"}{.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get service '<kafka>-monitoring' -o jsonpath='{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<kafka>-lag-exporter-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-RED-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get dbaasredisadapters.netcracker.com '<redis-cr>' -o jsonpath='{.spec.monitoringAgent.install}{"\t"}{.spec.monitoringAgent.metricCollector}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment redis-monitoring-agent -o jsonpath='{.status.readyReplicas}{"\t"}{.spec.template.metadata.labels}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service redis-monitoring-agent -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get configmap redis-monitoring-agent-config -o jsonpath='{.data.telegraf-outputs}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com redis-prometheus-exporter-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-RAB-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get configmap rabbitmq-config -o jsonpath='{.data.enabled_plugins}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get services -l app=rmqlocal -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com rabbitmq-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com rabbitmq-per-object-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-CAS-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get cassandrasupplservices.netcracker.com cassandra-services -o jsonpath='{.spec.monitoringAgent.install}{"\t"}{.spec.monitoringAgent.metricCollector}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get services -l microservice=cassandra-metrics -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com cassandra-exporter-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-MGO-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get mongodbsupplservices.netcracker.com '<mongodb-services-cr>' -o jsonpath='{.spec.prometheusExporter.install}{"\t"}{.spec.prometheusExporter.prometheusExporterSecretName}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment mongodb-prometheus-exporter -o jsonpath='{.status.readyReplicas}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.image}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service mongodb-prometheus-exporter -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com mongodb-prometheus-exporter-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-CON-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get services -l component=server -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<consul-fullname>-server-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<consul-fullname>-client-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

These commands establish the scrape graph. Native metrics flags remain unknown unless readable Kubernetes workload
configuration establishes the relevant telemetry fields. A collector can extract those specific fields without
displaying the container's full shell arguments, which can contain unrelated credentials. GitOps values are not a
runtime input for this check.

### INF-MON-ZOO-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get zookeeperservices.netcracker.com '<zookeeper>' -o jsonpath='{.spec.monitoring.monitoringType}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get deployment '<zookeeper>-monitoring' -o jsonpath='{.status.readyReplicas}{"\t"}{.spec.template.metadata.labels}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service '<zookeeper>-monitoring' -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<zookeeper>-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-ZOO-002 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get services -l 'component=zookeeper,clusterName=<zookeeper>' -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}{end}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<zookeeper>-service-monitor-jmx-exporter' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-CH-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get deployment '<clickhouse-operator-name>' -o jsonpath='{.status.readyReplicas}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.image}{"="}{.ports}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service '<clickhouse-operator-name>-metrics' -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com clickhouse-service-monitor -o jsonpath='{.spec.selector}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.endpoints}{"\n"}'
```

### INF-MON-OS-001 verification

```sh
kubectl --context '<context>' --namespace '<namespace>' get deployment '<opensearch-fullname>-monitoring' -o jsonpath='{.status.readyReplicas}{"\t"}{.spec.template.metadata.labels}{"\t"}{range .spec.template.spec.containers[*]}{.name}{"="}{.ports}{" "}{end}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get service '<opensearch-fullname>-monitoring' -o jsonpath='{.metadata.labels}{"\t"}{.spec.selector}{"\t"}{.spec.ports}{"\n"}'
kubectl --context '<context>' --namespace '<namespace>' get servicemonitor.monitoring.coreos.com '<opensearch-fullname>-service-monitor' -o jsonpath='{.spec.selector}{"\t"}{.spec.endpoints}{"\n"}'
```

## Leads for other telemetry signals

These are discovered parameter names, not verified end-to-end signal switches. Their listing does not establish that
logs or traces reach a backend, or that a profiler is deployed.

| Repository / chart | Exact key and example/default | Source |
| --- | --- | --- |
| `pgskipper-operator`, `operator/charts/patroni-services` | `tracing.enabled=false`, `tracing.host=jaeger-collector.tracing.svc:4317`; CR mapping exists, workload effect not traced here. | [values lines 445-448](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/values.yaml#L445-L448), [CR lines 299-303](https://github.com/Netcracker/pgskipper-operator/blob/d311de5cb8a15af0c463afbddc819c3843c58832/operator/charts/patroni-services/templates/cr.yaml#L299-L303). |
| `qubership-clickhouse-operator-helm`, `helm/clickhouse` | `tracing.enabled=false`, `tracing.host=jaeger-collector.tracing.svc:4317`, `tracing.service=nc-clickhouse-backup-daemon`; `backupDaemon.enablePprof=false`. | [values lines 755-759](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/values.yaml#L755-L759), [lines 787-790](https://github.com/Netcracker/qubership-clickhouse-operator-helm/blob/50152579cb5081dd9b0848efff3f709ebe2d587a/helm/clickhouse/values.yaml#L787-L790). |
| `qubership-kafka`, `operator/charts/helm/kafka-service` | `monitoring.lagExporter.akkaLogLevel=DEBUG`, `.rootLogLevel=INFO`, `.kafkaLagExporterLogLevel=INFO`, `.kafkaLogLevel=INFO`. Logging verbosity does not establish log collection. | [values lines 305-308](https://github.com/Netcracker/qubership-kafka/blob/13b4c757cf849b7e49d91c567d00cad1e8ced48a/operator/charts/helm/kafka-service/values.yaml#L305-L308). |
| `qubership-redis`, `redis-operator/charts/helm/redis-operator` | `redis.conf.loglevel=notice`, `redis.conf.logfile="\"\""`. | [values lines 113-122](https://github.com/Netcracker/qubership-redis/blob/777440e4f5cfd46555ce86756171749fa9cf2b6d/redis-operator/charts/helm/redis-operator/values.yaml#L113-L122). |
| `qubership-consul`, `charts/helm/consul-service` | `global.logLevel=info`; `server.enableAgentDebug=false` mentions pprof; component log levels can override global setting. | [values lines 350-353](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/values.yaml#L350-L353), [lines 465-471](https://github.com/Netcracker/qubership-consul/blob/4f32fae8fed51ecc3b5949454ccf7d702891fbaf/charts/helm/consul-service/values.yaml#L465-L471). |

## Remaining validation

The first pass traced source conditions and Kubernetes object fields; it did not render all chart combinations or
verify the exact chart packages deployed in an installation. GitOps values, chart version, image digest, operator
observed generation, and cluster observations are needed before applying a source rule to a specific installation.
RabbitMQ's workload/Service chain and the legacy postgres-exporter workload remain unresolved. MinIO requires finding
its actual deployment owner, not borrowing a parameter from a different chart. No backend delivery, HTTP response,
credential validity, network policy reachability, or historical metrics freshness was checked.
