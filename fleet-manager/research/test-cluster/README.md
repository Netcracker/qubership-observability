# Fleet Manager kind lab

The shared lab is `fleet-manager-lab`, with context `kind-fleet-manager-lab` and kubeconfig
`~/fleet-manager-lab/kubeconfig`. See the [inventory](lab-inventory.md) for availability, versions, UI routes, and
coordination rules.

## Rebuild on an empty Mac lab

T012 uses a fresh, single-node kind cluster. The old T002 cluster was deleted, and the separate three-node
`fleet-manager-e2e` cluster remains stopped. A single arm64 node reduces idle control-plane and DaemonSet overhead.
Docker Desktop provided 10 CPUs and 19.53 GiB of RAM. The build used kind v0.31.0, Helm v4.1.4, kubectl v1.36.1,
and Kubernetes v1.35.0. Use Docker Desktop with amd64 emulation available for the OpenTelemetry Collector image.

1. From the Fleet Manager module, run `./tools/capture/lab/create.sh`. The script creates the node, fetches the
   pinned chart sources, and installs the components and workloads. It counts kind clusters, including stopped clusters, and
   refuses to overwrite an existing shared lab. The coordinator handles repair of a partial install in place.
2. Select the lab and wait for the operator-owned workloads to converge. Run the following commands after Helm
   returns. Expect all workloads outside `fm-health` to become ready.

   ```bash
   export KUBECONFIG="$HOME/fleet-manager-lab/kubeconfig"
   kubectl get pods,ingress -A
   kubectl -n monitoring get platformmonitoring,vmagent,vmsingle,vmalert,vmalertmanager,vmauth
   kubectl -n fm-sample get service,servicemonitor,podmonitor
   kubectl -n fm-health get deployment,pods
   ```

3. Open the routes through the Traefik Service as shown in the [inventory](lab-inventory.md#ui-routes).
   Send requests to both sample Services at `/` and query `jaeger-query.jaeger.svc:16686/api/services` from the
   cluster. At application sampling ratio 0.1, a batch of 100 requests per Service should produce traces under
   `fm-sample-diag` and `fm-sample-otel`. The third workload sets the out-of-range value 0.

The Monitoring Operator uses the small profile and retains VMSingle data for one day. The VM Operator also serves
monitor CRDs from `monitoring.coreos.com` and converts sample ServiceMonitor and PodMonitor objects. The lab runs
the VictoriaMetrics backend. Traefik serves the Ingress routes through a ClusterIP Service. HLT-005 can observe
VMSingle with Ingress enabled in PlatformMonitoring and no corresponding Ingress, because VMAuth owns the entry
point in this configuration.

The lab installs the upstream charts for Alloy and Beyla. Alloy runs one replica and Beyla instruments the
`fm-sample` namespace. The profiler backend is built from the pinned source for arm64, with one collector, one
query replica, and chart-provided SeaweedFS. Jaeger uses its own single Cassandra replica for trace storage.
Install the PostgreSQL and Kafka additions separately using the check 13 procedure below.

The OpenTelemetry Collector chart needs the template context on its image helper. The lab disables the collector's
tail sampling so the smoke test exercises the sample's own 10% sampling. The pinned diag-proxy chart selects Pods
by a label its Deployment does not set. The setup changes the Service selector to `app.kubernetes.io/name`.
The diag-proxy image is imported into kind from Docker Desktop for arm64 because the node's registry pull failed
and kind's all-platform import required an amd64 layer. The logging chart's Ubuntu paths support containerd on
the kind node. Fluent Bit and FluentD both send HTTP output to VictoriaLogs.

### Add PostgreSQL and Kafka for check 13

Run these steps on the existing single-node lab and use its dedicated kubeconfig. Download the release chart archives
from [pgskipper-operator 1.55.6][pgskipper-release] and [qubership-kafka 2.8.8][kafka-release]. The command examples
assume the four archives are in the current directory and `VALUES` points to this directory's `values/` subdirectory.

The kind `standard` provisioner supplies the individual PostgreSQL and Kafka data volumes. pgBackRest uses a separate
static hostPath volume for the single node because its operator requests a ReadWriteMany claim. Use it only on this lab.
The volume is prebound to the backup claim in `postgres`. The two containers in the Patroni pod share
UID 26 for the database files and backup volume. A numeric UID also lets Kubernetes apply `runAsNonRoot`
to the pgBackRest sidecar image, which declares its default user by name.

```bash
export KUBECONFIG="$HOME/fleet-manager-lab/kubeconfig"
kubectl create namespace postgres
docker exec fleet-manager-lab-control-plane install -d -o 26 -g 0 -m 0770 \
  /var/local-path-provisioner/fleet-manager-lab-pgbackrest
kubectl create -f "$VALUES/pgbackrest-volume.yaml"
```

Generate each PostgreSQL password independently and stream the values through Helm's standard input. Run in Bash with
shell tracing off. Let Patroni elect a leader before installing the services chart.

```bash
set -o pipefail
python3 -c 'import json, secrets
keys = ("postgresPassword", "replicatorPassword", "patroniRestApiPassword")
print(json.dumps({key: secrets.token_hex(24) for key in keys}))' |
  helm install patroni-core ./patroni-core-1.55.6.tgz -n postgres -f "$VALUES/patroni-core.yaml" -f -
kubectl -n postgres wait --for=create sts/pg-patroni-node1 --timeout=300s
kubectl -n postgres rollout status sts/pg-patroni-node1 --timeout=300s
```

Unpack the services chart and omit its two optional dashboard templates. The lab GrafanaDashboard CRD rejects their
empty `spec.gzipJson` fields.

```bash
tar -xf patroni-services-1.55.6.tgz
rm patroni-services/templates/query-exporter/query-exporter-grafana-dashboard.yaml \
   patroni-services/templates/monitoring-templates/dashboards/pgbackrest-exporter-grafana-dashboard.yaml
python3 -c 'import json, secrets
fields = (("metricCollector", "userPassword"), ("queryExporter", "pgPassword"))
print(json.dumps({section: {key: secrets.token_hex(24)} for section, key in fields}))' |
  helm install patroni-services ./patroni-services -n postgres -f "$VALUES/patroni-services.yaml" -f -

helm install kafka ./kafka-2.8.8.tgz -n kafka --create-namespace -f "$VALUES/kafka.yaml"
helm install kafka-service ./kafka-service-2.8.8.tgz -n kafka -f "$VALUES/kafka-service.yaml"
```

Wait for the operator-owned workloads in both namespaces. Verify the six ServiceMonitor selectors and named
ports against the Services in the [inventory](lab-inventory.md#postgresql-and-kafka-for-check-13). Use the
VMAgent `/api/v1/targets` response to match each scrape pool to its target instance, then query VMSingle for
`up{namespace=~"postgres|kafka"}` and check those instances. Run Fleet Manager against the lab and use SCR-001
for the count of distinct jobs in the generated configuration.

[pgskipper-release]: https://github.com/Netcracker/pgskipper-operator/releases/tag/1.55.6
[kafka-release]: https://github.com/Netcracker/qubership-kafka/releases/tag/2.8.8

### Capture and replay

Use Bash, kubectl, cURL, jq, Python 3 with PyYAML, and GNU timeout. Capture this lab only with nonsecret application
configuration. The capture records ConfigMaps from every listed namespace. See the [inventory](lab-inventory.md)
for the VMAgent projection, and the [scenario recording instructions][recording] for replay and expected results.
Run `python3 tools/capture/testdata/test_sanitize_vmagent.py` from the module to check the projection and
its error handling.

```bash
export KUBECONFIG="$HOME/fleet-manager-lab/kubeconfig"
export KCTX=kind-fleet-manager-lab
export FLEET_MANAGER_CAPTURES="$HOME/fleet-manager-lab/captures"
umask 077
./tools/capture/capture.sh "$FLEET_MANAGER_CAPTURES/t012-rebuild"
tar -C "$FLEET_MANAGER_CAPTURES" -czf "$FLEET_MANAGER_CAPTURES/t012-rebuild.tgz" t012-rebuild
shasum -a 256 "$FLEET_MANAGER_CAPTURES/t012-rebuild.tgz"
```

Keep the archive and capture outside Git. Set `source.capture` and `source.archiveSHA256` in the scenario's
`versions.yaml` before recording. Set `observedAt` to the time the capture finished. The recorder saves the objects
and CRDs required by the current rules. The raw capture supplies data for future check tasks as they add reads.
The T012 replay uses
[`shared-lab`](../../testdata/scenarios/shared-lab/) because the new sample monitors change MON-050's result from
`problem / named port missing` to `ok / selected and structurally wired`. The older fixtures preserve the original
results and still exercise access denial and missing APIs.

### T012 run on December 17, 2026

| UTC | Event |
| --- | --- |
| 13:36:53 | Single kind node created. The control plane became Ready after 17 seconds. |
| 13:38–13:41 | Monitoring, logging, ingress, eBPF tools, Cassandra, Jaeger, and the sample releases installed. |
| 13:41–13:47 | Native profiler image built and loaded, routes verified, and both trace paths verified. |
| 13:49:07 | Final capture finished with 129 files, including the CrashLoopBackOff example. |

The archive is `t012-shared-lab-health.tgz` (1.7 MiB), SHA-256
`4f637c4786bf5ad4a5264d209de480f1a6247936701bd1bc8f361e2449d5498f`. The control-plane container reported
a 3.61 MB writable layer and a 954 MB virtual image size. Four PVCs requested 26 GiB in total. The
[inventory](lab-inventory.md#components) records measured CPU and memory.

## T002 recording history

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
| [prometheus-backend](https://github.com/Netcracker/qubership-observability/tree/f327465c72f09d391b22d1ea4248b6590e5d63ae/fleet-manager/testdata/scenarios/prometheus-backend) | The same release after switching to Prometheus. `PlatformMonitoring` requested Prometheus and had no `spec.victoriametrics`. `prometheus-k8s-0` ran `prom/prometheus:v3.11.2`, and existing VMAgent, VMSingle, VMAlert, VMAlertmanager, and VMAuth objects remained. |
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
