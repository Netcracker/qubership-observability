# Shared Fleet Manager lab inventory

Use context `kind-fleet-manager-lab` and kubeconfig `~/fleet-manager-lab/kubeconfig`. The control-plane node
is the only running kind node. The separate `fleet-manager-e2e` cluster remains stopped.

## Working in parallel

- Put each check's test objects in a namespace named `fm-<check-id>` and add a row to this inventory. Use lowercase
  Kubernetes namespace names, such as `fm-hlt-005`. Clean up only the check's own fixtures.
- Ask the coordinator to change shared releases, CRDs, routes, or the baseline fixtures in `fm-sample` and `fm-health`.
- Keep the shared cluster and its storage. Do not delete or recreate it. Only the coordinator starts or stops it.
- Keep at most two kind clusters, including the stopped `fleet-manager-e2e`.

```bash
export KUBECONFIG="$HOME/fleet-manager-lab/kubeconfig"

# Start the existing lab after a coordinated stop.
docker start fleet-manager-lab-control-plane
kubectl wait --for=condition=Ready node/fleet-manager-lab-control-plane --timeout=120s

# Stop the lab only when the coordinator calls for it.
docker stop --time 120 fleet-manager-lab-control-plane
```

## Components

CPU and memory are workload totals from `kubectl top pods -A` at 13:47:43 UTC on December 17, 2026.
CPU is in millicores and memory is in MiB. Values include sidecars. A dash means no metrics were available.
Use the [rebuild protocol](README.md#rebuild-on-an-empty-mac-lab) for install commands and source revisions.
The brief identifies check 9, check 13, and HLT-005. For the other rows, the mapping uses the check families
from the [check research](../telemetry-checks/2026-11-13/catalog.md).

| Component | Namespace | Chart or manifest, version | Check | CPU | Memory |
| --- | --- | --- | --- | ---: | ---: |
| Monitoring Operator | monitoring | Monitoring 1.5.0, operator 0.88.1 | MON-010 | 1 | 54 |
| VictoriaMetrics Operator | monitoring | Monitoring 1.5.0, VM Operator 0.68.4 | Monitoring | 5 | 52 |
| VMAgent | monitoring | PlatformMonitoring, 1.140.0 | Monitoring, scrape wiring | 37 | 113 |
| VMSingle | monitoring | PlatformMonitoring, 1.140.0 | Monitoring, HLT-005 | 15 | 175 |
| VMAlert | monitoring | PlatformMonitoring, 1.140.0 | Monitoring, HLT-005 | 2 | 24 |
| VMAlertmanager | monitoring | PlatformMonitoring, Alertmanager 0.32.0 | Monitoring, HLT-005 | 2 | 41 |
| VMAuth | monitoring | PlatformMonitoring, 1.140.0 | Monitoring, HLT-005 | 1 | 21 |
| Grafana | monitoring | PlatformMonitoring, Grafana 12.4.3 | HLT-005 | 20 | 283 |
| Grafana Operator | monitoring | Monitoring 1.5.0, Grafana Operator 4.10.1 | HLT-005 | 3 | 45 |
| Kube State Metrics | monitoring | PlatformMonitoring, 2.17.0 | MON-030 | 1 | 29 |
| Node exporter | monitoring | PlatformMonitoring, 1.11.1 | MON-032 | 0 | 23 |
| Blackbox exporter | monitoring | `blackboxExporter.install`, 0.27.0 | 9, MON-040 | 0 | 22 |
| JSON exporter | monitoring | `jsonExporter.install`, 0.7.0 | 9, MON-041 | 1 | 7 |
| Network latency exporter | monitoring | `networkLatencyExporter.install`, 2.10.0 | 9, MON-042 | 1 | 9 |
| Version exporter | monitoring | `versionExporter.install`, 0.6.0 | 9, MON-043 | 1 | 16 |
| Cloud events exporter | monitoring | `cloudEventsExporter.install`, 2.8.0 | 9, MON-044 | 1 | 10 |
| Goldpinger exporter | monitoring | `goldpingerExporter.install`, 3.10.2 | 9, MON-045 | 1 | 20 |
| Certificate exporter | monitoring | `certExporter.install`, 2.14.0 | 9, MON-047 | 1 | 21 |
| Qubership Jaeger collector | jaeger | Jaeger 0.29.0, Jaeger 2.13.0 | TRC | 2 | 19 |
| Qubership Jaeger query | jaeger | Jaeger 0.29.0, Jaeger 2.13.0 | TRC, HLT-005 | 2 | 33 |
| Jaeger storage | jaeger | `jaeger-storage/`, Cassandra 4.1.8 | TRC | 22 | 1125 |
| Qubership OTel Collector | otel | OTeC 0.0.2, image tag 1.4.0 | TRC | 2 | 58 |
| Diag proxy | fm-sample | diag-proxy 0.1.0, image 1.5.0 | TRC, PRF-QUB | 1 | 9 |
| Profiler collector | profiler | profiler-backend 0.1.0, image built at `aaa3b97` | PRF-QUB | 1 | 8 |
| Profiler query | profiler | profiler-backend 0.1.0, image built at `aaa3b97` | PRF-QUB, HLT-005 | 1 | 8 |
| Profiler object store | profiler | SeaweedFS 4.57.0, image 4.57 | PRF-QUB | 4 | 130 |
| Alloy | profiling | alloy 1.16.0, image 1.22.0 | PRF-EBPF | 2 | 151 |
| Beyla | profiling | beyla 1.16.22, image 3.46.0 | PRF-EBPF, TRC | 8 | 271 |
| Logging Operator | logging | Logging Operator 2.5.1, image 14.33.0 | LOG | 1 | 19 |
| Fluent Bit | logging | LoggingService, image 5.1.5 | LOG | 5 | 52 |
| FluentD | logging | LoggingService, image 1.19.3-2 | LOG | 14 | 275 |
| Logging events reader | logging | LoggingService, image 2.10.0 | LOG | 1 | 29 |
| VictoriaLogs | logging | VictoriaLogs 0.1.0, image 1.53.0 | LOG | 8 | 86 |
| Sample apps and monitors | fm-sample | `workloads/`, Python 3.13.5 Alpine | TRC, PRF-QUB, MON-050 | 3 | 47 |
| Crash loop and unschedulable Pod | fm-health | `workloads/`, BusyBox 1.37.0 | HLT | — | — |
| Never-ready Pod | fm-health | `workloads/`, BusyBox 1.37.0 | HLT | 1 | 2 |
| Traefik | ingress-system | traefik 43.3.0, image 3.8.2 | HLT-005 | 1 | 48 |
| Metrics Server | kube-system | upstream manifest 0.8.0 | Lab resource inventory | 4 | 31 |
| Control plane, DNS, and node networking | kube-system | kind node 1.35.0 | Lab infrastructure | 187 | 1334 |
| Local Path Provisioner | local-path-storage | kind, `v20251212-v0.29.0-alpha-105-g20ccfc88` | PVCs | 1 | 14 |

The pinned Monitoring chart has no `sslExporter` dependency. The cert exporter provides the lab's certificate
fixture. The Cassandra row is Jaeger's storage dependency. The lab
runs the Qubership OpenTelemetry Collector under amd64 emulation because its chosen image is amd64 only. The
FluentD release has an arm64 image.

Node usage at the sample was 452 millicores and 5,854 MiB. The Docker VM has 10 CPUs and 19.53 GiB of RAM.
At that instant the node had about 9.55 CPUs of unused capacity before other Docker services, and the VM had
11.33 GiB of `MemAvailable`. On the same run, scheduled requests totaled 4,435 millicores and 7,964 MiB, leaving
5,565 millicores and about 11.75 GiB of allocatable requests. Check current usage and requests with
`kubectl top node` and `kubectl describe node fleet-manager-lab-control-plane` before adding components.
The node metric includes overhead beyond the summed workload containers.

## PostgreSQL and Kafka for check 13

The [check 13 install procedure](README.md#add-postgresql-and-kafka-for-check-13) uses the released charts below.
Each database or broker has one replica and a 1 GiB data claim. PostgreSQL has a second 1 GiB claim for pgBackRest.

- `postgres` runs `patroni-core` and `patroni-services` chart 1.55.6, from [pgskipper-operator 1.55.6][pgskipper]
  at commit `ca8d07f17e02a7bf383d3356bea5d455358a57f1`.
- `kafka` runs `kafka` and `kafka-service` chart 2.8.8, from [qubership-kafka 2.8.8][kafka] at commit
  `36c48cd2cc6bb63becfc0bf1ed6ade3e49b8c497`.

The PostgreSQL images use the `ghcr.io/netcracker/` registry prefix and tag `1.55.6` for `pgskipper-operator`,
`pgskipper-docker-patroni-16`, `pgskipper-docker-pgbackrest-sidecar`, `pgskipper-docker-monitoring-agent`, and
`qubership-docker-query-exporter`. The core chart's credential hook uses
`ghcr.io/netcracker/qubership-credential-manager:v0.0.21` in place of its moving default. The backup exporter uses
`ghcr.io/woblerr/pgbackrest_exporter:v0.25.0-alpine`,
pinned at digest `sha256:aee70583e30ad3091d857537aa1eb4873d78ef9087dd945fcf768b587c2c663c`.

Kafka images use `ghcr.io/netcracker/` and tag `2.8.8` for `qubership-kafka-operator`,
`qubership-kafka-service-operator`, `qubership-docker-kafka-4`, `qubership-kafka-monitoring`, and
`qubership-docker-kafka-lag-exporter`.

### Custom resource signals

- `netcracker.com/v1` `PatroniServices/postgres/patroni-services` has `spec.metricCollector.image`,
  `spec.queryExporter.install: true`, and `spec.pgBackRestExporter.install: true`. The chart's
  `metricCollector.prometheusMonitoring: true` creates the collector ServiceMonitor. The flag is a Helm value.
  `PatroniCore/postgres/patroni-core` configures the backup sidecar and volume under `spec.pgBackRest`.
- `netcracker.com/v7` `KafkaService/kafka/kafka` has `spec.monitoring.dockerImage`,
  `spec.monitoring.monitoringType: prometheus`, and `spec.monitoring.lagExporter.dockerImage`. The Helm value
  `monitoring.serviceMonitorEnabled: true` creates the agent, broker JMX, and lag exporter monitors.
  `Kafka/kafka/kafka` has `spec.kraft.enabled: true`.

The job name is `serviceScrape/<namespace>/<ServiceMonitor>/0` for every row below.

| Namespace | ServiceMonitor | Selected Service | Named port |
| --- | --- | --- | --- |
| `postgres` | `postgres-service-monitor` | `monitoring-collector` | `prometheus-port` |
| `postgres` | `query-exporter-service-monitor` | `query-exporter` | `web` |
| `postgres` | `backrest-exporter-monitor` | `backrest-exporter` | `brexporter` |
| `kafka` | `kafka-service-monitor` | `kafka-monitoring` | `prometheus-cli` |
| `kafka` | `kafka-service-monitor-jmx-exporter` | `kafka-1` | `prometheus-http` |
| `kafka` | `kafka-lag-exporter-service-monitor` | `kafka-monitoring` | `http` |

### Verification on December 17, 2026

All six monitoring targets were healthy in VMAgent and returned `up=1` in VMSingle. Fleet Manager
completed both collections. The status and verdict of each of the 12 existing checks stayed the same.
SCR-001 still reported a readable configuration and its distinct job count rose from 36 to 42.
The three intentional failures in `fm-health` were still present.

The Mac has 64 GiB of RAM. Its `memory_pressure -Q` free percentage was 61% before installation and
64% after. Docker VM `MemAvailable` went from 10.80 GiB to 9.77 GiB. Node allocatable capacity was
10 CPUs and 19.53 GiB. Scheduled requests went from 4,435m CPU and 7,964 MiB RAM to 5,085m and
9,814 MiB. The post-install resource sample was at 17:44 UTC.

All six requested monitoring paths are present. The optional PostgreSQL Grafana dashboards were omitted
because their chart templates fail validation against the lab's GrafanaDashboard CRD. The legacy PostgreSQL
backup daemon and the separate PostgreSQL exporter were disabled. Kafka runs in KRaft mode with no
ZooKeeper. AKHQ, Kafka backup, Cruise Control, MirrorMaker, and chart integration tests were disabled to
keep the lab footprint small. Verification covered the scrape paths. It did not run a backup or restore
or generate consumer lag.

## Remaining check 13 components

T012c stopped in preflight. The existing `fm-health/never-ready` Pod's `wait` container went from 9 to 10
restarts. Kubernetes recorded the termination at 23:42:09 UTC on December 17, 2026, with reason `Completed`.
The restart tripped the original stop rule before any installation. The installation resumed on December 18
after the coordinator clarified the rule.

### Node resources and check verdicts

The Docker VM had 10 CPUs and 19.53 GiB of RAM. Both samples showed the node Ready with MemoryPressure,
DiskPressure, and PIDPressure false. The Kubernetes commands used `KUBECONFIG="$HOME/fleet-manager-lab/kubeconfig"`.
CPU and memory requests come from `kubectl describe node` and usage comes from `kubectl top node`. VM memory
comes from `MemAvailable` and `MemTotal` in
`docker exec fleet-manager-lab-control-plane cat /proc/meminfo`.

| Sample (UTC, December 17) | CPU requested | Memory requested | CPU used | Memory used | Docker VM memory available |
| --- | ---: | ---: | ---: | ---: | ---: |
| Preflight, before the 23:41:54 collection | 5,085m | 9,814 MiB | 350m | 10,109 MiB | 8.59 GiB (44.0%) |
| After the stop, 23:42:32 | 5,085m | 9,814 MiB | 461m | 10,174 MiB | 8.34 GiB (42.7%) |

Fleet Manager was built from `cae9d218445a7eaaa16dfcc330a001b85e9463e1`. Both read-only collections used the lab
kubeconfig. The runs used `fleet-manager collect -o /tmp/fm-t012c/before.json` at 23:41:54 UTC and
`fleet-manager collect -o /tmp/fm-t012c/after.json` at 23:42:32 UTC. The complete result maps for all 33 check
IDs matched, including row-level results. There were no changed verdicts, added rows, or removed rows.

The generated `vmagent.yaml.gz` in `monitoring/vmagent-k8s` contained 42 jobs. No job in that configuration or
active target in VMAgent belonged to the eight proposed namespaces. The six PostgreSQL and Kafka targets in the
previous section were all `up` in VMAgent. The preflight target sample used
`kubectl -n monitoring port-forward svc/vmagent-k8s 18429:8429` and
`curl -fsS http://127.0.0.1:18429/api/v1/targets`. The `shared-lab` scenario was left as recorded.

### Check 13 source references

The [check 13 research][check-13-research] identifies the charts, pins, and expected monitoring paths. The actual
chart releases and local adjustments for the resumed installation are listed separately.

| Namespace | Qubership chart | Research commit | Check |
| --- | --- | --- | --- |
| `zookeeper` | zookeeper-service | `09d2e624328ea77dd043e8c7ba9cef06fc07a394` | INF-MON-ZOO-001, INF-MON-ZOO-002 |
| `redis` | redis-operator | `777440e4f5cfd46555ce86756171749fa9cf2b6d` | INF-MON-RED-001 |
| `consul` | consul | `4f32fae8fed51ecc3b5949454ccf7d702891fbaf` | INF-MON-CON-001 |
| `rabbitmq` | rabbitmq-chart | `6d8875ac324aa67ece44744fbc038ef94d0f25e2` | INF-MON-RAB-001 |
| `mongodb` | mongodb-operator, mongodb-services | `e9a29a1e429721fe612aea35df070ee38698b387` | INF-MON-MGO-001 |
| `clickhouse` | `clickhouse` | `50152579cb5081dd9b0848efff3f709ebe2d587a` | INF-MON-CH-001 |
| `opensearch` | opensearch | `7c171d8eafb4a5981339d4e8db8b4d99523fe7da` | INF-MON-OS-001 |
| `cassandra` | cassandra-operator, cassandra-services | `0a36d27283d93c4737262c0cd5bc768a984fda3a` | INF-MON-CAS-001 |

Expected jobs for these ServiceMonitors use the form `serviceScrape/<namespace>/<monitor>/<endpoint-index>`.
The monitor names below come from the pinned templates. Chart-generated name prefixes and actual endpoint
indices need to be verified against the deployed releases.

- ZooKeeper needs `zooKeeper.replicas=1`, `monitoring.install=true`, and `monitoring.monitoringType=prometheus`.
  Verify the cluster-state `<zookeeper>-service-monitor` on `prometheus-cli` (8096) and
  `<zookeeper>-service-monitor-jmx-exporter` on `prometheus-http` (8080).
- Redis needs `monitoringAgent.install=true` and `monitoringAgent.metricCollector=prometheus`.
  Verify `redis-prometheus-exporter-service-monitor` on `http` (9273).
- Consul needs one server, `monitoring.enabled=true`, both `global.metrics.enabled` and
  `global.metrics.enableAgentMetrics` true, and positive `global.metrics.agentMetricsRetentionTime`.
  Verify `<consul-fullname>-server-service-monitor` against `/v1/agent/metrics?format=prometheus`. Include
  `<consul-fullname>-client-service-monitor` only if the client workload fits the lab resource limits.
- RabbitMQ needs `rabbitmqPrometheusMonitoring=true` and local mode. Verify the `rabbitmq_prometheus` plugin,
  the operator-generated Service port `15692-tcp`, and `rabbitmq-service-monitor` at `/metrics`.
- MongoDB needs the core database and `prometheusExporter.install=true` in the supplementary chart. Verify
  `mongodb-prometheus-exporter-service-monitor` against the role-specific Service ports. The monitor needs
  basic auth from the `username` and `password` keys of the Secret named by
  `prometheusExporter.prometheusExporterSecretName`.
- ClickHouse needs `clickhouseCluster.install=yes` and `clickhouseCluster.serviceMonitor=true`.
  Verify `clickhouse-service-monitor` on the operator metrics Service's `metrics` port (8888).
- OpenSearch needs `monitoring.enabled=true` and `monitoring.monitoringType=prometheus`. Verify
  `<opensearch-fullname>-service-monitor` against the monitoring Deployment and Service on `prometheus-cli`
  (8096).
- Cassandra needs the core operator and supplementary settings `cassandra.install=true`,
  `monitoringAgent.install=true`, and `monitoringAgent.metricCollector=prometheus`. Verify
  `cassandra-exporter-service-monitor` against the core operator's metrics Service on `metrics` (9500).

### Resumed installation on December 18, 2026

The coordinator clarified that intentional `fm-health` restarts are outside the stop rule. The 00:02:01 UTC
baseline monitored the restart counts of 58 Running and Ready Pods. The exclusions in `fm-health` were
`crashing` (already in CrashLoopBackOff), `never-ready`, and `unschedulable`. No additional Pods were
crash-looping. The baseline also excluded three completed `profiler-backend-maintain` Pods.

Each install used the namespace named for the component and the public Qubership chart. The commands below
use the lab kubeconfig. Helm received generated credentials through standard input. Resource requests and limits
are listed as CPU and memory pairs.

For release archives, the install form was
`helm install "$release" "$chart" -n "$namespace" --create-namespace -f "$values" --hide-notes`.
The core and supplementary releases use their chart names for MongoDB and Cassandra. ClickHouse, the retried
MongoDB supplementary release, and Cassandra services use local chart directories with the optional dashboards omitted.
Credential-bearing invocations add `-f -` and pass the credential values on standard input. Cassandra's extra
configuration command was `helm install cassandra-config "$cassandra_config_chart" -n cassandra --hide-notes`.

| Namespace | Installed chart version | Chart source commit |
| --- | --- | --- |
| `zookeeper` | `zookeeper-service` 0.15.0 | `1980898afbcc890ef969b4ebbccfcd697c356987` |
| `redis` | `redis-operator` 4.3.2 | `129a238d62b83badceee357b9d62877675e208fb` |
| `consul` | `consul` 0.15.6 | `53a22c2eb43f096d323efb0f6a38cf14bb7abf02` |
| `rabbitmq` | `rabbitmq-chart` 2.4.2 | `f3a29764e331b13a35e7dac84e21cf7e0a73cbec` |
| `mongodb` | `mongodb-operator` and `mongodb-services` 2.16.16 | `824e9079730bbd2edbfd50e988bf617bc94f1b88` |
| `clickhouse` | `clickhouse` 0.49.5 | `b33d963dd40dfde3a0805435d50416d7f640550f` |
| `opensearch` | `opensearch` 2.7.4 | `9b2504165fe2a9a374d3605c355e39c00b232902` |
| `cassandra` | Core, services, and config charts 0.1.0, images 2.16.17 | `0a36d27283d93c4737262c0cd5bc768a984fda3a` |

ZooKeeper 0.15.0 includes the research commit and sits four commits ahead of it. The previous public release,
0.14.6, diverges from the research commit. The newer 0.16.0 release is eight commits ahead. Redis, MongoDB, and
ClickHouse also used releases that include their research commits. Consul, RabbitMQ, and OpenSearch used nearby
public tags whose histories diverge from their research pins. Cassandra used the exact research source commit for
the charts.

- **ZooKeeper.** Set `zooKeeper.replicas=1`, `zooKeeper.storage.className=[standard]`,
  `zooKeeper.storage.size=1Gi`, `zooKeeper.heapSize=128`, and `zooKeeper.tls.enabled=false`.
  Request 50m/256 MiB for ZooKeeper, with 300m/384 MiB limits. Request 25m/64 MiB each for
  `operator.resources` and `monitoring.resources`. Disable `groupMigration.enabled` and
  `monitoring.installGrafanaDashboard`. Prometheus monitoring and both ServiceMonitors use the chart defaults.
- **Redis.** Set `dbaas.install=false`, `imagePullPolicy=IfNotPresent`, and request 25m/64 MiB for
  `monitoringAgent.resources`. Supply the generated `redis.password` through stdin. The install first rejected
  the default empty artifact version. `helm upgrade` with `ARTIFACT_DESCRIPTOR_VERSION=4.3.2` and the existing
  Secret's credentials completed the release. The chart dashboard reported a Grafana processing error. The
  metrics path was healthy.
- **Consul.** Set `server.replicas=1`, `server.bootstrapExpect=1`, `server.storage=1Gi`, and
  `server.storageClass=standard`. Use 50m/64 MiB requests and 400m/256 MiB limits for `server.resources`.
  Disable `global.acls.manageSystemACLs`, `global.acls.createAuthMethod`, `podScheduler.enabled`,
  `monitoring.installDashboard`, `consulAclConfigurator.enabled`, `consulAclConfigurator.removeTokens.enabled`,
  `statusProvisioner.enabled`, and `resourceMigration.enabled`. Set `global.metrics.agentMetricsRetentionTime=1h`.
  The client stays disabled to keep the footprint smaller.
- **RabbitMQ.** Set `rabbitmqPrometheusMonitoring=true`, `rabbitmq.replicas=1`, `rabbitmq.tls.enabled=false`,
  and `rabbitmq.envoyGateway.enabled=false`. Set `rabbitmq.resources.storageclass=standard`, which fixed a
  null field rejected by the CRD during install. Use 100m/256 MiB requests and 500m/512 MiB limits for
  `rabbitmq.resources`. Disable `operator.restartScheduler.enabled`, `disasterRecovery.siteManagerEnabled`,
  and `statusProvisioner.enabled`. Supply the local user and generated password and cookie through stdin.
- **MongoDB.** Set `schemaSettings.schemaType=single` and `schemaSettings.dataReplicaSize=1`. Set `CLOUD_PUBLIC_HOST`
  to the MongoDB Service DNS name on both charts. The core uses `schemaSettings.sharded=false`,
  a 1 GiB `standard` claim, 100m/256 MiB requests and 500m/768 MiB limits for `mongodb.dataResources`,
  and credential-manager `v0.0.21` for `operator.initImage`. The supplementary chart sets `backup.install=false`,
  `dbaas.install=false`, and `prometheusExporter.install=true`, with 25m/64 MiB exporter requests. Omit the
  two supplementary GrafanaDashboard templates because the release lacks their gzip assets.
  The lab initialized the chart's root and monitoring users in the new database from their Secrets
  and added a ClusterIP Service `mongos` on 27017 with selector `name=mongos`. The core operator accepted the
  database after a reconciliation retriggered by changing its CR's `spec.waitSeconds` to 301.
  The initial supplementary reconciliation failed to resolve the mongos Service and generated an exporter with
  no listener. Direct Deployment adjustments worked until the operator reconciled again. The final configuration
  sets `spec.schemaSettings.sharded=true` on the supplementary CR only, with `schemaType=single`.
  This selects the exporter entrypoint and probes on 9216. The core database remains a single unsharded instance.
  The monitor endpoint explicitly sets `port: mongos` and retains basic auth from the exporter Secret.
  VMAgent reported the target up and VMSingle returned `mongodb_up=1`.
- **ClickHouse.** Use `clickhouseCluster.replicasCount=1`, `clickhouseCluster.serviceMonitor=true`, a 1 GiB
  `standard` claim, and the chart's ZooKeeper address in the `zookeeper` namespace. Use 100m/256 MiB requests
  and 750m/768 MiB limits for the database, and request 25m/64 MiB for the operator and 25m/32 MiB for its
  exporter. Set `clickhouseSecretMonitor.install=false` and pin the credential hook to `v0.0.21`. Omit the
  two GrafanaDashboard templates from the unpacked chart because the release lacks their gzip assets.
  The chart also emits a backup ServiceMonitor when its metrics flag is on. The disabled backup daemon leaves
  that monitor without a matching Service.
- **OpenSearch.** Set `opensearch.master.replicas=1`, keep the data and client roles on the master, and use a
  1 GiB `standard` claim, 384 MiB JVM heap, and 100m/512 MiB requests with 750m/1 GiB limits for the master.
  Request 25m/64 MiB each for the operator and monitoring Deployment. Set `monitoring.enabled=true` and
  `monitoring.installDashboard=false`. Disable `podScheduler.enabled`, `statusProvisioner.enabled`,
  `resourceMigration.enabled`, and `groupMigration.enabled`. Set `ARTIFACT_DESCRIPTOR_VERSION=2.7.4`.
  Disable `opensearch.sysctl.enabled` because the node already had `vm.max_map_count=262144`. The chart's TLS
  init hook provisions the chart's TLS material. Its internal REST endpoint uses HTTPS for the monitoring
  Deployment's database requests. VMAgent scrapes the monitoring Service over HTTP.
- **Cassandra.** Install the charts from the research commit with public image tag `2.16.17`. The core uses
  `qubership-cassandra-operator` and `docker-cassandra_5.0`, and the supplementary chart uses
  `cassandra-supplementary`, all under `ghcr.io/netcracker/`. Pin the credential helper to `v0.0.21` and use
  `ARTIFACT_DESCRIPTOR_VERSION=2.16.17` for both charts. The core `dc1` has one replica, one seed, and a 1 GiB
  claim with `storage.storageClasses=[standard]`. The core operator requires an explicit storage class, volume,
  or selector when a size is provided. Set `cassandra.envs.MAX_HEAP_SIZE=512M` and `HEAP_NEWSIZE=100M`, with
  100m/768 MiB requests and 750m/1,536 MiB limits. The new Cassandra Pod hit its initial 1,280 MiB limit
  during startup. The lab increased the memory limit on the Cassandra CR and StatefulSet. An in-place resize
  increased the container limit while the Pod's parent cgroup stayed at 1,280 MiB. The StatefulSet then replaced
  the new lab Pod at 1,536 MiB and reused the same bound PVC. The supplementary chart uses one replica in
  `dc1`, with
  `dbaas.install=false` and `backupDaemon.install=false`. Omit its optional dashboard template because the
  source archive provides JSON and the template expects a gzip asset. Install the `cassandra_5.0.9`
  configuration chart as release `cassandra-config` in the same namespace. Its ConfigMaps provide the
  configuration, JVM options, and environment that the core operator needs before it starts a replica.

### Resource samples during installation

The stop rule applies if Docker VM available memory drops below 25%, the node reports memory or disk pressure,
or a baseline Pod gains a restart. Separate preflight samples are shown for ZooKeeper and OpenSearch. For the other
six installs, the previous component's post-install sample was also the preflight sample. The Docker VM limits stayed
at 10 CPUs and 19.53 GiB, and all `fleet-manager-e2e` nodes stayed stopped. No observed baseline container added a
restart. MemoryPressure and DiskPressure were false in the samples.

| Sample (UTC, December 18) | CPU requested | RAM requested | CPU used | RAM used | Docker VM memory available |
| --- | ---: | ---: | ---: | ---: | ---: |
| Baseline 00:02:01 | 5,085m | 9,814 MiB | 444m | 10,132 MiB | 8.55 GiB (43.8%) |
| Before ZooKeeper 00:02:33 | 5,085m | 9,814 MiB | 392m | 10,163 MiB | 8.44 GiB (43.2%) |
| ZooKeeper 00:04:04 | 5,185m | 10,198 MiB | 485m | 10,236 MiB | 8.25 GiB (42.3%) |
| Redis 00:05:14 | 5,310m | 10,390 MiB | 686m | 10,431 MiB | 7.94 GiB (40.7%) |
| Consul 00:06:12 | 5,360m | 10,454 MiB | 585m | 10,647 MiB | 7.78 GiB (39.8%) |
| RabbitMQ 00:07:52 | 5,560m | 10,810 MiB | 637m | 10,926 MiB | 7.22 GiB (37.0%) |
| MongoDB 00:13:43 | 5,785m | 11,194 MiB | 884m | 11,304 MiB | 7.31 GiB (37.4%) |
| ClickHouse 00:16:05 | 5,960m | 11,610 MiB | 1,008m | 11,805 MiB | 6.48 GiB (33.2%) |
| Before OpenSearch 00:16:29 | 5,960m | 11,610 MiB | 1,004m | 11,791 MiB | 6.51 GiB (33.3%) |
| OpenSearch 00:19:59 | 6,085m | 12,186 MiB | 1,085m | 12,710 MiB | 6.35 GiB (32.5%) |
| Cassandra, first Ready sample 00:26:53 | 6,285m | 13,082 MiB | 1,240m | 12,721 MiB | 5.05 GiB (25.9%) |
| Cassandra, reconciled 00:30:17 | 6,285m | 13,082 MiB | 1,794m | 12,855 MiB | 5.02 GiB (25.7%) |

The core operator retried after a CR status update conflict and rolled its new Cassandra Pod once more. After
the retry, both Cassandra CRs reported `Successful`, and the final Pod was Ready with zero restarts.

The 00:30:17 UTC sample found all eight component workloads Ready and all requested monitoring paths up.
No component was omitted. The following snapshot sums `kubectl top pods` across each component namespace.
It includes operator and monitoring Pods. No synthetic traffic was sent during the sample.

| Namespace | CPU used | RAM used |
| --- | ---: | ---: |
| `zookeeper` | 23m | 173 MiB |
| `redis` | 28m | 243 MiB |
| `consul` | 8m | 33 MiB |
| `rabbitmq` | 273m | 282 MiB |
| `mongodb` | 60m | 180 MiB |
| `clickhouse` | 407m | 735 MiB |
| `opensearch` | 59m | 867 MiB |
| `cassandra` | 125m | 1,502 MiB |


Grafana's Deployment rolled out a new ReplicaSet during the OpenSearch install. The new Pod was created at
00:16:40 UTC and the old one terminated at 00:17:16 UTC. The Deployment's `LAST_DATASOURCES` value changed
between ReplicaSets. The replacement Pod was Ready with zero restarts. The lab install did not edit the Grafana
Deployment directly. The run counted container restart increases on baseline Pods as the stop signal, and it
recorded this rollout separately.

### Verified monitoring paths

The table gives the ServiceMonitor name used in each generated `serviceScrape/<namespace>/<ServiceMonitor>/0`
job. Read the job names from the generated VMAgent configuration and match them with each `scrapePool` from
`/api/v1/targets`. The two ClickHouse Services produce distinct targets in the same job.

| Namespace | ServiceMonitor | Selected Service | Port |
| --- | --- | --- | --- |
| `zookeeper` | `zookeeper-service-monitor` | `zookeeper-monitoring` | `prometheus-cli` 8096 |
| `zookeeper` | `zookeeper-service-monitor-jmx-exporter` | `zookeeper-1` | `prometheus-http` 8080 |
| `redis` | `redis-prometheus-exporter-service-monitor` | `redis-monitoring-agent` | `http` 9273 |
| `consul` | `consul-server-service-monitor` | `consul-server` | `http` 8500 |
| `rabbitmq` | `rabbitmq-service-monitor` | `rabbitmq` | `15692-tcp` 15692 |
| `mongodb` | `mongodb-prometheus-exporter-service-monitor` | `mongodb-prometheus-exporter` | `mongos` 9216 |
| `clickhouse` | `clickhouse-service-monitor` | `clickhouse-metrics`, `chi-cluster-replicated-0-0` | `metrics` 8888 |
| `opensearch` | `opensearch-service-monitor` | `opensearch-monitoring` | `prometheus-cli` 8096 |
| `cassandra` | `cassandra-exporter-service-monitor` | `cassandra-metrics` | `metrics` 9500 |

Read-only commands used the lab kubeconfig. The configuration command prints only the job names.

```sh
kubectl -n monitoring get secret vmagent-k8s -o jsonpath='{.data.vmagent\.yaml\.gz}' |
  base64 -D | gzip -dc | awk '/job_name:/ {print $3}'
kubectl -n monitoring port-forward svc/vmagent-k8s 18429:8429
```

With the forward running, query `curl -fsS http://127.0.0.1:18429/api/v1/targets` and inspect the active
targets' `scrapePool`, Service label, and `health`. All 10 requested targets were up at 00:30:17 UTC, along with
the six baseline PostgreSQL and Kafka targets. The generated configuration contained 53 jobs. Two extra jobs came
from the ClickHouse backup and Cassandra supplementary operator monitors. Neither had a matching Service.

### Fleet Manager verdict comparison

The read-only collections used `fleet-manager collect -o /tmp/fm-t012c/resume-before.json` before ZooKeeper
and `fleet-manager collect -o /tmp/fm-t012c/resume-after.json` after Cassandra. The 00:02:01 and 00:30:19 UTC
collections completed and evaluated the same 33 check IDs. No existing row changed verdict or disappeared.

- `MON-050` changed its aggregate status from `ok` to `problem` and its value from
  `selected and structurally wired` to `no selected service`. It added 10 wired rows for the services in the
  previous table and two problem rows, one for each unmatched monitor. The ClickHouse chart creates its backup
  ServiceMonitor under the main monitoring flag. The Cassandra operator monitor selects
  `microservice=cassandra-services`, while the observed operator Service carries `microservice=cassandra-operator`.
- `SCR-001` kept its verdict of `configuration readable`. Its evidence increased from 42 to 53 generated jobs.
- `MON-051` kept the Grafana PodMonitor row's verdict and port. Its evidence names the replacement Grafana Pod
  from the rollout above.

The other 30 checks had identical results. The `shared-lab` fixture was left as recorded.

[check-13-research]: ../telemetry-checks/2026-11-13/infrastructure-monitoring.md

## UI routes

In one terminal, forward HTTP to Traefik over loopback.

```bash
kubectl --kubeconfig "$HOME/fleet-manager-lab/kubeconfig" -n ingress-system port-forward svc/traefik 18080:80
```

From another terminal, send the configured Host header.

```bash
curl -H 'Host: jaeger.fleet-manager.test' http://127.0.0.1:18080/
```

| Host suffix `.fleet-manager.test` | Service | Path | Observed HTTP |
| --- | --- | --- | ---: |
| grafana | grafana-service:3000 | `/login` | 200 |
| vmauth | vmauth-k8s:8427 | `/` | 401 |
| vmalert | vmalert-k8s:8080 | `/` | 401 |
| vmalertmanager | vmalertmanager-k8s:9093 | `/` | 200 |
| jaeger | jaeger-query:16686 | `/` | 200 |
| profiler | profiler-backend-query:8080 | `/ui` | 200 |
| victorialogs | victorialogs:9428 | `/select/vmui/` | 200 |

PlatformMonitoring requests the VMSingle Ingress, but the Monitoring Operator omits it with VMAuth on.
This is the HLT-005 missing-route example. The two HTTP 401 responses are authentication challenges.

## VMAgent capture

The lab's VMAgent is `monitoring/k8s`. Its configuration Secret is `monitoring/vmagent-k8s`, with key
`vmagent.yaml.gz`. The VictoriaMetrics Operator is version 0.68.4. The captured scrape jobs include
`serviceScrape/fm-sample/sample-diag/0` and `podScrape/fm-sample/sample-otel/0`. The trailing number is the
zero-based endpoint index. VMAgent reported both sample targets up. The capture writes the job names from the
decoded configuration to a new gzip payload under the same key. The recording contains 36 job names. All other
Secret entries contain metadata.

[pgskipper]: https://github.com/Netcracker/pgskipper-operator/tree/1.55.6
[kafka]: https://github.com/Netcracker/qubership-kafka/tree/2.8.8

### Application profiling samples

T020b added seven zero-replica Deployments in the existing `fm-sample` namespace on 2026-12-18. Each template uses
`registry.k8s.io/pause:3.10`. Fleet Manager reads the templates without starting Pods or running a Java profiler.

| Deployment | Settings |
| --- | --- |
| `t020b-profiler-prod` | `prod`, explicit `profiler-backend-collector-agent.profiler.svc` |
| `t020b-profiler-off` | `off` |
| `t020b-profiler-java-unset` | `java-springboot` technology, no mode |
| `t020b-profiler-go-unset` | `go` technology, no profiler settings |
| `t020b-profiler-agent-off` | `prod`, `NC_DIAGNOSTIC_ESC_ENABLED=false` |
| `t020b-profiler-missing` | `dev`, missing `t020b-missing-collector` Service |
| `t020b-profiler-default` | `prod`, default `nc-diagnostic-agent` Service |

The default path uses the existing diag proxy in `fm-sample` and the existing profiler collector in `profiler`.
Docker VM memory available before creation was 29.1%. The `shared-lab` recording was not refreshed.
