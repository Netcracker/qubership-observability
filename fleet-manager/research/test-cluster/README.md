# Fleet Manager kind lab

On November 30, 2026, the [T002 lab](../../docs/tasks/T002-test-cluster.md) recorded Kubernetes API responses
from four variants of a Qubership observability installation. The [scenario fixtures](../../testdata/scenarios/)
come from those responses. The raw archive is 27 MB and is stored outside Git. Its SHA-256 is
`850e4765facc398d79374ba1d6244c20140f16da4d3199f1cdcc58eb6466cc6a`.

## Versions used

| Tool | Version |
| --- | --- |
| macOS | Darwin arm64 |
| Docker Desktop | 4.97.0, engine 29.9.2, 10 CPUs, 19.53 GiB (20965224448 bytes) |
| kind | v0.31.0 |
| kubectl | v1.36.1 |
| Helm | v4.1.4 |
| kind node image | `kindest/node:v1.35.0` |
| Cluster setup scripts | [kind-mac][kind-mac] at `f095d945aeae64929e815ffb45d7d6d13b5a84dd` |

Qubership Git tags, the commit each tag peels to, and the chart that was installed:

| Repository | Tag | Commit | Chart |
| --- | --- | --- | --- |
| qubership-monitoring-operator | [v0.88.1][qubership-monitoring-operator] | `144ab458f747f7ada1c619ab442cfcd22bd44189` | qubership-monitoring-operator 1.5.0 (app 0.88.0) |
| qubership-logging-operator | [v14.33.0][qubership-logging-operator] | `38ae6a81011038c84e5bb5300b12ee74c3d9cde3` | qubership-logging-operator 2.5.1 (Chart.yaml appVersion 14.31.0). Operator image tag `14.33.0` exists; `v14.33.0` does not |
| same repository | v14.33.0 | same | qubership-victorialogs 0.1.0. Running image `docker.io/victoriametrics/victoria-logs:v1.53.0` |
| qubership-jaeger | [v0.29.0][qubership-jaeger] | `0ecd4656c7859ac58fdf03d804d045308b1b0f9e` | qubership-jaeger 0.29.0, image `jaegertracing/jaeger:2.13.0` |
| qubership-open-telemetry-collector | [v1.4.0][qubership-open-telemetry-collector] | `d6351d45c9de876de3796c680ec0bd7331396999` | chart 0.0.2, image `ghcr.io/netcracker/qubership-open-telemetry-collector:v1.4.0` (linux/amd64 only) |
| qubership-kafka | [2.8.8][qubership-kafka] | `36c48cd2cc6bb63becfc0bf1ed6ade3e49b8c497` | kafka 2.8.8 and kafka-service 2.8.8, under `operator/charts/helm/` |
| open-telemetry-operator | chart 0.129.3 | upstream chart, not a Qubership repository | appVersion 0.162.0 |

The cluster setup also installs cert-manager `v1.16.2`, Istio `1.23.3`, Gateway API `v1.2.1`.

[qubership-monitoring-operator]: https://github.com/Netcracker/qubership-monitoring-operator/tree/v0.88.1
[qubership-logging-operator]: https://github.com/Netcracker/qubership-logging-operator/tree/v14.33.0
[qubership-jaeger]: https://github.com/Netcracker/qubership-jaeger/tree/v0.29.0
[qubership-open-telemetry-collector]: https://github.com/Netcracker/qubership-open-telemetry-collector/tree/v1.4.0
[qubership-kafka]: https://github.com/Netcracker/qubership-kafka/tree/2.8.8
[kind-mac]: https://github.com/denifilatoff/kind-mac/tree/f095d945aeae64929e815ffb45d7d6d13b5a84dd

## Cluster and release settings

The lab cluster had one control-plane node, two workers, Istio ingress, and local-path storage. An early copy of
kind-mac at [`2ddc3095`][kind-mac-initial] created the cluster. A run at `f095d945` reused it, changed the storage
root to `/var/local-path-provisioner/fleet-manager`, and left the existing node mounts in place. The lab set
`CLUSTER_NAME=fleet-manager` and `MIRRORS=()`, so Docker Hub resolved the tags. The Docker VM had about 2 GiB in use
before the lab. The stop threshold was 2 GiB of available memory.

[kind-mac-initial]: https://github.com/denifilatoff/kind-mac/tree/2ddc3095159b35f9bdc427c2866ec500a08c43f6

| Release or workload | Lab settings |
| --- | --- |
| Monitoring with VictoriaMetrics | `global.profile: small`, privileged rights on, Grafana and dashboards off, and nginx and OpenShift monitors off. VMAgent and VMSingle on, VMCluster and Prometheus off. VMSingle kept 1 day on a 2 GiB `standard` volume. The chart used `certExporter`, with its GrafanaDashboard off. It had no `sslExporter` key. |
| Monitoring with Prometheus | Same release with `prometheus.install: true`, VictoriaMetrics components off, and requests of 200m CPU and 512 MiB memory, with a 1 GiB memory limit. The `small` profile otherwise requested 4 GiB. Remote write, remote read, secrets, external labels, and external URL were empty. |
| VictoriaLogs | 7 days of retention, 2 GiB of `standard` storage, ServiceMonitor on, chart ingress and dashboard off. A separate Istio Ingress sent traffic for `victorialogs.localhost.localdomain` to the Service. |
| Logging Operator | containerd and the Ubuntu log-path profile on Debian kind nodes. Graylog off, FluentD and Fluent Bit on, both sending HTTP to `victorialogs.logging.svc:9428`. |
| Cassandra | One `cassandra:4.1.8` replica, 512 MiB heap, 2 GiB of `standard` storage, AllowAll authentication, and a headless CQL Service. |
| Jaeger | External Cassandra and a schema Job for the `jaeger` keyspace. HotRod, integration tests, the readiness sidecar that expected credentials, and the status-provisioner Job were off. The collector and query Deployments kept their own probes. |
| Kafka and Kafka service | One KRaft broker with a 256 MiB heap and 1 GiB of `standard` storage. Monitoring on, AKHQ, backup, Cruise Control, MirrorMaker, and integration tests off. |
| OpenTelemetry Operator and collector | The operator reused cert-manager. The Qubership collector ran under amd64 emulation, exported to `jaeger-collector.jaeger.svc:4317`, enabled monitoring, and used text logs. |
| Java instrumentation sample | An `eclipse-temurin:21-jdk-jammy` Pod with Java injection enabled. The Instrumentation used the collector on port 4317, trace context and baggage, and parent-based trace ID sampling with ratio 1. |
| Monitoring demo | One podinfo 6.7.1 replica and an `http` Service port. Three ServiceMonitors covered a label selector, a cross-namespace `matchExpressions` selector, and a port absent from the Service. |

Two chart fixes were needed for the recorded releases:

- The monitoring chart's `platformmonitoring.yaml` rendered an empty `remoteWrite` list as YAML null.
  The lab patched it to render `remoteWrite: []`, which the CRD accepts.
- The collector Deployment template called `{{ template "otec.image" }}` without a context, losing the configured
  repository and tag and requesting a missing `latest` image. The lab passed the root context as
  `{{ template "otec.image" . }}`.

## Capture variants

| Variant | What it records |
| --- | --- |
| [vm-backend](../../testdata/scenarios/vm-backend/) | Both log collectors and a VictoriaMetrics backend. |
| [prometheus-backend](../../testdata/scenarios/prometheus-backend/) | The same release after switching to Prometheus. `PlatformMonitoring` requested Prometheus and had no `spec.victoriametrics`. `prometheus-k8s-0` ran `prom/prometheus:v3.11.2`, and existing VMAgent, VMSingle, VMAlert, VMAlertmanager, and VMAuth objects remained. |
| `denied` | The Prometheus variant as the restricted service account. Three lists returned HTTP 403 `Status` documents with reason `Forbidden`. Other lists, including VMAgent and Secret metadata, succeeded. |
| `no-crd` | A second, single-node kind cluster with no custom APIs. VMAgent and LoggingService lists returned HTTP 404 with `Content-Type: text/plain` and body `404 page not found`. |

The restricted service account `default/fm-restricted` could get and list the captured core resources and installed
CRD plurals except Pods, ServiceMonitors, and LoggingServices. It could also GET `/api`, `/apis`, and `/version`.
All four scenarios use the separate `crds` directory in the archive for CRDs and discovery. The
[denied scenario](../../testdata/scenarios/denied/versions.yaml) replays the `prometheus-backend` capture with those
three lists denied. The [no-crd scenario](../../testdata/scenarios/no-crd/versions.yaml) replays `vm-backend` with the
VMAgent and LoggingService CRDs omitted. The raw `denied` and `no-crd` recordings established the error responses.

The recordings used the following forms of [capture.sh](../../tools/capture/capture.sh), shown from the module root.
`CAPTURES` points to a directory outside the repository. See the [recording instructions][recording] for the current
tool's prerequisites and how to regenerate a scenario.

```bash
./tools/capture/capture.sh "$CAPTURES/vm-backend"
./tools/capture/capture.sh "$CAPTURES/prometheus-backend"
./tools/capture/capture.sh "$CAPTURES/denied" system:serviceaccount:default:fm-restricted
KCTX=kind-fleet-manager-bare ./tools/capture/capture.sh "$CAPTURES/no-crd" --no-crd
```

[recording]: ../../docs/Design.md#recording-a-scenario

## Captured files

`vm-backend`, `prometheus-backend`, and `denied` each recorded 91 files. The bare cluster recorded two 404 bodies.
The 91 files included core resources, workload lists, Ingresses, EndpointSlices, one ConfigMap list per selected
namespace, discovery entry points, and lists for the CRDs' storage versions. The archive's separate `crds` directory
provides CRD definitions and group-version discovery for replay.

The current recorder includes the CRD definitions and group-version discovery in each full capture. It writes one
file per request, replacing slashes in the API path with `__` and dropping the query string from the filename.

The recorder removed `metadata.managedFields` and requested Secrets as `PartialObjectMetadataList` without data.
Kubernetes 1.36's `kubectl get --raw` could neither set the Accept header nor retain the 403 and plain-text 404
bodies, so the recorder used `kubectl proxy` for those requests.

## This run

| Step | UTC | Result |
| --- | --- | --- |
| kind setup from the pre-ENV_FILE script copy | 12:39:52–12:42:05 | cluster created, ingress up |
| ENV_FILE setup, no recreate | 12:46:13 | storage path updated; Istio base upgrade failed |
| monitoring, VM values | 12:50:01–12:50:36 | deployed after the GrafanaDashboard fix |
| VictoriaLogs + logging | from 12:52:07 | pods Ready; Helm wait later marked the release failed |
| Cassandra + Jaeger | from 12:54:43 | collector and query Ready after the probe was disabled |
| Kafka + services | from 12:58:07 | one broker and monitoring Running |
| OpenTelemetry operator, collector, samples | from 12:58:07 | collector Ready under amd64 emulation; Java injection present |
| vm-backend capture | 13:04:38–13:04:46 | 91 files |
| Prometheus values | 13:06:18–13:07:26 | first attempt failed on remoteWrite; second deployed |
| prometheus-backend capture | 13:09:02–13:09:10 | 91 files, Prometheus and leftover VM objects |
| denied capture | 13:09:20–13:09:31 | 91 files, three 403 Status documents |
| no-crd cluster | 13:12 | created, two 404 bodies saved, cluster deleted |

Docker VM at the end: MemTotal 20473852 kB, MemAvailable about 9701344 kB (about 9.3 GiB).
MemFree was about 1.4 GiB; the stop line used MemAvailable, which counts reclaimable cache.

The three `fleet-manager` node containers report about 951–954 MB virtual each
(`docker ps --filter name=fleet-manager`). Writable layer sizes were under 4 MB.

## Rebuild observations

- The pinned setup scripts fetch the ServiceMonitor CRD from the monitoring operator's moving `main` branch.
  Rebuilding at the same kind-mac revision can therefore produce a different CRD. The recorded CRDs remain in
  [the scenario fixtures](../../testdata/scenarios/crds/).
- The second Istio install failed on a server-side apply conflict for the `istiod-default-validator` webhook's
  `failurePolicy`. The base release showed `failed` while the gateway and `istiod` kept running.
- Rerunning cluster setup restarts containerd as it rewrites registry mirror settings. An exported variable takes
  precedence over an entry in the environment file in the pinned setup scripts.
- The VictoriaMetrics CRDs exceeded the size limit for client-side apply annotations. The lab applied them
  server-side before installing the monitoring release.
- Helm wait returned before operator-owned monitoring Pods existed. For Logging Operator it reported failure while
  the Pods were Ready because the LoggingService CR was not Ready.
- The recorded setup bound ingress on all interfaces. [kind-mac commit `86886482`][kind-mac-loopback] binds the ports
  to loopback by default.

[kind-mac-loopback]: https://github.com/denifilatoff/kind-mac/tree/8688648264bef151ef1dbcf505b08939b7b1689f
