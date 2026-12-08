# Fleet Manager kind lab

Protocol for rebuilding the `fleet-manager` cluster used to capture real Kubernetes API
responses for Qubership observability installs. Run the steps in order on a Mac.
The cluster this file was written from is still running. Do not point these commands
at any other kind cluster.

Recorded on 2026-11-30.

## Versions used

| Tool | Version |
| --- | --- |
| macOS | Darwin arm64 |
| Docker Desktop | 4.97.0, engine 29.9.2, 10 CPUs, 19.53 GiB (20965224448 bytes) |
| kind | v0.31.0 |
| kubectl | v1.36.1 |
| Helm | v4.1.4 |
| kind node image | `kindest/node:v1.35.0` |
| Cluster setup scripts | [kind-mac](https://github.com/denifilatoff/kind-mac) at `f095d945aeae64929e815ffb45d7d6d13b5a84dd` |

Qubership Git tags, the commit each tag peels to, and the chart that was installed:

| Repository | Tag | Commit | Chart |
| --- | --- | --- | --- |
| qubership-monitoring-operator | v0.88.1 | `144ab458f747f7ada1c619ab442cfcd22bd44189` | qubership-monitoring-operator 1.5.0 (app 0.88.0) |
| qubership-logging-operator | v14.33.0 | `38ae6a81011038c84e5bb5300b12ee74c3d9cde3` | qubership-logging-operator 2.5.1 (Chart.yaml appVersion 14.31.0). Operator image tag `14.33.0` exists; `v14.33.0` does not |
| same repository | v14.33.0 | same | qubership-victorialogs 0.1.0. Running image `docker.io/victoriametrics/victoria-logs:v1.53.0` |
| qubership-jaeger | v0.29.0 | `0ecd4656c7859ac58fdf03d804d045308b1b0f9e` | qubership-jaeger 0.29.0, image `jaegertracing/jaeger:2.13.0` |
| qubership-open-telemetry-collector | v1.4.0 | `d6351d45c9de876de3796c680ec0bd7331396999` | chart 0.0.2, image `ghcr.io/netcracker/qubership-open-telemetry-collector:v1.4.0` (linux/amd64 only) |
| qubership-kafka | 2.8.8 | `36c48cd2cc6bb63becfc0bf1ed6ade3e49b8c497` | kafka 2.8.8 and kafka-service 2.8.8, under `operator/charts/helm/` |
| open-telemetry-operator | chart 0.129.3 | upstream chart, not a Qubership repository | appVersion 0.162.0 |

The cluster setup also installs cert-manager `v1.16.2`, Istio `1.23.3`, Gateway API `v1.2.1`.

## 1. Prerequisites

Install the clients and start Docker Desktop. This run had 10 CPUs and 19.53 GiB assigned
to the Docker VM. Other containers were already using roughly 2 GiB. Stop installing
further components if `MemAvailable` inside the VM drops below 2 GiB:

```bash
docker info --format 'CPUs={{.NCPU}} Memory={{.MemTotal}}'
docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo
```

```bash
brew install kind kubectl helm docker gettext jq coreutils
```

`gettext` provides `envsubst` for `setup.sh`. `coreutils` provides `gtimeout` for `capture.sh`.
`capture.sh` also accepts GNU `timeout` on Linux.

One-time host setup, if it is not already done:

- dnsmasq plus `/etc/resolver/localhost.localdomain`, so `*.localhost.localdomain` resolves to `127.0.0.1`.
  Check with `dscacheutil -q host -a name test.localhost.localdomain`.
- `sudo mkdir -p /var/local-path-provisioner && sudo chmod 777 /var/local-path-provisioner`.

Host ports 80 and 443 must be free when ingress is on. If they are taken, set
`ISTIO_HTTP_PORT` and `ISTIO_HTTPS_PORT` in the env file before creating the cluster.
On this Mac they were free, so the defaults were kept. Do not stop or delete containers
you did not create. A local `kind-registry` container may already be running; `setup.sh`
reuses it and must not delete it.

## 2. kind cluster

`$LAB` below is the lab directory: the setup scripts are cloned into it, next to this module's `research/` folder.

```bash
git clone https://github.com/denifilatoff/kind-mac $LAB/cluster-setup
git -C $LAB/cluster-setup checkout 8688648264bef151ef1dbcf505b08939b7b1689f
```

Commit `86886482` binds the gateway's host ports to `127.0.0.1` (`ISTIO_LISTEN_ADDRESS`), so the services behind the
gateway, VictoriaLogs among them, are not reachable from other machines. The run this page records used the earlier
commit `f095d945`, which published the ports on every interface.

`research/test-cluster/cluster-settings.sh` is the env file for this cluster, made from the clone's `.env.example`.
It differs in three settings. The empty `MIRRORS` list keeps image tags resolved by Docker Hub rather than by a mirror.

```bash
CLUSTER_NAME="fleet-manager"
STORAGE_ROOT="/var/local-path-provisioner/fleet-manager"
MIRRORS=()
```

`STORAGE_ROOT` is its own directory because `./setup.sh --recreate --clean-storage` deletes
everything under it. Another kind cluster on the same machine keeps its own `STORAGE_ROOT`.

```bash
mkdir -p /var/local-path-provisioner/fleet-manager
chmod 777 /var/local-path-provisioner/fleet-manager
cd $LAB/cluster-setup
ENV_FILE=$LAB/research/test-cluster/cluster-settings.sh ./setup.sh
```

What that does: 1 control-plane + 2 workers (`SINGLE_NODE=false`), Istio ingress on host
`127.0.0.1` ports 80/443 (`ingressClassName: istio`, so VictoriaLogs uses it instead of ingress-nginx),
cert-manager `v1.16.2` (reused later by the OpenTelemetry Operator), Gateway API, a
ServiceMonitor CRD, local-path storage, and the existing `kind-registry` on `localhost:5001`.

Verify:

```bash
kubectl --context kind-fleet-manager get nodes
kubectl --context kind-fleet-manager -n istio-system get pods,svc gateway-istio
kubectl --context kind-fleet-manager -n local-path-storage get cm local-path-config -o jsonpath='{.data.config\.json}'; echo
lsof -nP -iTCP:80 -iTCP:443 -sTCP:LISTEN
```

Expect three Ready nodes and `gateway-istio` Ready. The provisioner path must be
`/var/local-path-provisioner/fleet-manager`. `lsof` must show ports 80 and 443 on `127.0.0.1` only, not on `*`.

This particular cluster was created a few minutes earlier from a copy of the setup scripts at
`2ddc3095159b35f9bdc427c2866ec500a08c43f6` (before `ENV_FILE` existed), with the default
storage root. The copy under `research/test-cluster/kind/` was then deleted. A second
`ENV_FILE=... ./setup.sh` (no `--recreate`) reused the cluster, moved the provisioner onto
the subdirectory, and then failed the Istio base upgrade. See "Rebuild trips". The node
extraMounts are still the parent directory, which contains the subdirectory, so PVCs work.
A clean rebuild mounts the subdirectory itself.

## 3. Clone the charts

```bash
SRC=$LAB/research/test-cluster/src
mkdir -p "$SRC"
git clone --depth 1 --branch v0.88.1 https://github.com/Netcracker/qubership-monitoring-operator.git "$SRC/qubership-monitoring-operator"
git clone --depth 1 --branch v14.33.0 https://github.com/Netcracker/qubership-logging-operator.git "$SRC/qubership-logging-operator"
git clone --depth 1 --branch v0.29.0 https://github.com/Netcracker/qubership-jaeger.git "$SRC/qubership-jaeger"
git clone --depth 1 --branch v1.4.0 https://github.com/Netcracker/qubership-open-telemetry-collector.git "$SRC/qubership-open-telemetry-collector"
git clone --depth 1 --branch 2.8.8 https://github.com/Netcracker/qubership-kafka.git "$SRC/qubership-kafka"
```

The tags are annotated. `git rev-parse HEAD` after each clone is the commit in the table above.

Two chart templates are wrong for this lab. Patch them before `helm upgrade`:

1. OpenTelemetry collector image helper is invoked with no root context, so
   `imageRepository` and `imageTag` are ignored and the Deployment asks for
   `qubership-open-telemetry-collector:latest`, which does not exist.
   In `charts/open-telemetry-collector/templates/deployment.yaml` change
   `{{ template "otec.image" }}` to `{{ template "otec.image" . }}`.
   `research/test-cluster/patch-otel-image.py` does that, and `install-otel.sh` runs it.

2. Monitoring's PlatformMonitoring template always emits `remoteWrite:` and, with an empty
   list, that YAML key is null. The CRD requires an array, so a Prometheus install fails.
   In `charts/qubership-monitoring-operator/templates/operator/platformmonitoring.yaml`,
   wrap the `remoteWrite` range so an empty value renders as `remoteWrite: []`.
   `values/monitoring-prometheus.yaml` also sets `remoteWrite: []`, `remoteRead: []`,
   `secrets: []`, `externalLabels: {}`, and `externalUrl: ""`.

## 4. Monitoring operator, VictoriaMetrics first

Guide: `docs/installation/deploy.md` in the monitoring repository. Install from the local chart,
not a Helm repository. `helm dependency build` packs the file:// subcharts.

```bash
cd $LAB/research/test-cluster
./install-monitoring.sh values/monitoring-vm.yaml
```

The script first writes the ConfigMap `kube-system/fleet-manager-lab`, which marks the cluster as this lab's for
`teardown.sh`. Every script passes the context in `KCTX` (default `kind-fleet-manager`) to both `kubectl` and `helm`,
and none of them changes the current context.

`values/monitoring-vm.yaml` is the smallest profile the chart defines (`global.profile: small`).
Deviations from the guide's default install:

- Grafana is off (`grafana.install: false`, and `commonDashboards` / `grafanaDashboards` off).
  The guide allows skipping Grafana when it is heavy. The cert-exporter subchart still renders
  a GrafanaDashboard unless `certExporter.setupGrafanaDashboard: false`.
- There is no `sslExporter` key in v0.88.1. The TLS certificate exporter is `certExporter`,
  and `certExporter.install` is set true. The running image is
  `docker.io/joeelliott/cert-exporter:v2.14.0` (a Deployment and a DaemonSet).
- OpenShift and nginx-ingress ServiceMonitors are off. Those targets are not on kind.
- vmSingle retention is `1d` and the PVC is 2Gi on StorageClass `standard`.
  The small profile still requests 300m CPU / 1000Mi for vmSingle and limits it at 1500Mi.
- CRDs are applied with `kubectl apply --server-side --force-conflicts` before Helm,
  including `charts/victoriametrics-operator/crds/`. Helm's client-side apply hits the
  annotation size limit on these CRDs. The ServiceMonitor CRD from the cluster setup is updated
  in place by that apply.

Verify (`docs/installation/post-deploy-checks.md`):

```bash
kubectl --context kind-fleet-manager -n monitoring get pods
kubectl --context kind-fleet-manager -n monitoring get platformmonitoring,vmagent,vmsingle
```

Expect the operator, vmOperator, vmAgent, vmSingle, vmAlert, vmAlertmanager, vmAuth,
kube-state-metrics, node-exporter, and cert-exporter Running. Grafana is absent on purpose.
This run reached that state in about 35 seconds after the images were cached; the first
attempt failed in a few seconds on the GrafanaDashboard CRD and was rerun with the flag above.

## 5. VictoriaLogs, then the logging operator

The logging guide says `cd logging-operator/charts/logging-operator`. That directory does
not exist. The chart is `charts/qubership-logging-operator`.

```bash
./install-logging.sh
```

Order inside the script: LoggingService CRD, the GrafanaDashboard CRD (Fluent Bit and FluentD
templates render that object with no switch, and Grafana itself stays off), VictoriaLogs,
then the logging operator.

`values/victorialogs.yaml`: retention 7d, 2Gi PVC, chart Ingress off. The chart's Ingress
is backed by VMAuth and requires a user secret. That secret would be a credential in the
values file, so it is not created. `values/victorialogs-ingress.yaml` is a classic Ingress,
`ingressClassName: istio`, host `victorialogs.localhost.localdomain`, backend Service
`victorialogs` port `http`.

`values/logging.yaml`:

- `containerRuntimeType: containerd` (kind nodes run containerd 2.2).
- `osKind: ubuntu`. The chart's enum is `centos`, `rhel`, `oracle`, `ubuntu`. kind nodes are Debian;
  Ubuntu is the closest profile.
- `operatorImage: ghcr.io/netcracker/qubership-logging-operator:14.33.0`.
- Graylog `install: false` (the chart default).
- Fluent Bit and FluentD both `install: true` (Fluent Bit defaults to false).
- `graylogOutput: false` on both, HTTP output enabled to `victorialogs.logging.svc:9428`.

Verify:

```bash
kubectl --context kind-fleet-manager -n logging get pods,ingress
curl -s -o /dev/null -w '%{http_code}\n' http://victorialogs.localhost.localdomain/health
```

Expect the operator, one Fluent Bit and one FluentD per node, `events-reader`, `victorialogs-0`
Ready, and HTTP 200 from the health URL. This run got 200.

Helm's wait on the logging release later reported failure: `LoggingService/logging/logging`
was not Ready before the deadline. The pods were already Running and stayed Running.
`helm status logging-service -n logging` shows `failed` for that reason.

## 6. Jaeger

The chart's storage types are `cassandra`, `elasticsearch`, and `remotegRPC`. Cassandra is
the default and the smaller of the two databases. The chart does not deploy Cassandra.

```bash
# kind nodes on this Mac had vm.max_map_count=262144. Cassandra wants >= 1048575.
for n in fleet-manager-control-plane fleet-manager-worker fleet-manager-worker2; do
  docker exec "$n" sysctl -w vm.max_map_count=1048575
done
./install-jaeger.sh
```

`values/cassandra.yaml` is one Cassandra 4.1.8 StatefulSet, heap 512M, authenticator
`AllowAllAuthenticator`, so the file has no password. The guide asks for baseline pod
security on the namespace. Cassandra 4.1 runs as root and writes its data directory, which
baseline rejects, so namespace `jaeger` is left unlabeled.

`values/jaeger.yaml` points `cassandraSchemaJob.host` at `cassandra.jaeger.svc`, datacenter
`datacenter1`, keyspace `jaeger`, `createKeyspace: true`. Hotrod and integration tests are off.

Deviations:

- `readinessProbe.install: false`. The chart's extra probe container reads
  `jaeger-cassandra` username and crash-loops when that username is empty. The collector
  and query keep their own probes and were Ready.
- `statusProvisioner.install: false`. It is a post-upgrade Helm hook Job and holds
  `helm --wait` until it exits. Add that key before a rebuild; this run set it after the
  first successful upgrade.

The chart ships no Jaeger CRD. Collector and query are Deployments. There is nothing to
capture under a Jaeger CR kind. A GrafanaDashboard `jaeger-overview` is created; the CRD
from step 5 is already present.

Verify: `kubectl --context kind-fleet-manager -n jaeger get pods`. Expect `cassandra-0`,
`jaeger-collector`, and `jaeger-query` Ready.

## 7. Kafka, one broker, monitoring on

The install guide's "Pure helm" section is the `README.md`. Charts live at
`operator/charts/helm/kafka` and `operator/charts/helm/kafka-service`, not `./charts`.
Install order: Kafka CRD, kafka release, KafkaService CRD, kafka-service release.
`install-kafka.sh` applies both CRDs server-side, installs kafka, waits for the broker,
then installs kafka-service.

`values/kafka.yaml`: `replicas: 1` (the chart default is 3), `zookeeperConnect: ""`.
The Kafka 4 image forces KRaft in the chart helper even when `kraft.enabled` is false,
so ZooKeeper is not installed. Storage class `standard`, 1Gi, heap 256.

`values/kafka-service.yaml`: `monitoring.install: true` (the default). AKHQ, backup,
cruise control, mirror maker, and integration tests are off. AKHQ is a UI and was not
required for the monitoring objects. The monitoring templates render GrafanaDashboard
and ServiceMonitor objects; those CRDs already exist.

Verify:

```bash
kubectl --context kind-fleet-manager -n kafka get pods
kubectl --context kind-fleet-manager -n kafka get kafka,kafkaservice
```

Expect `kafka-operator`, `kafka-1` (1/1), `kafka-service-operator`, and `kafka-monitoring` Running.

## 8. OpenTelemetry

```bash
./install-otel.sh
```

1. Upstream operator, chart `0.129.3`, namespace `opentelemetry-operator-system`,
   `admissionWebhooks.certManager.enabled=true`. cert-manager from step 2 is reused.
   The script does not install a second cert-manager.
2. Qubership collector in namespace `otel`, after `patch-otel-image.py`.
   `values/otel-collector.yaml` pins `imageTag: v1.4.0` and sets
   `JAEGER_COLLECTOR_HOST=jaeger-collector.jaeger.svc`, OTLP port `4317`,
   `MONITORING_ENABLED=true`, `OTEC_LOG_FORMAT=text`.
   Every published tag of this image (`v1.4.0`, `v1.3.0`, `main`, `latest`) is
   linux/amd64 only. On this arm64 kind node the container still started: `uname -m`
   inside it is `x86_64`, so Docker Desktop's emulator ran it. Treat that as fragile.
3. `values/demo-app.yaml`, `values/instrumentation.yaml`, `values/java-sample.yaml`.

The script exits nonzero if a required installation or readiness check fails. For Helm, rollout, and Pod
readiness failures, it prints the relevant Pod descriptions, including any events, to stderr before exiting.

The Java Pod is `eclipse-temurin:21-jdk-jammy`. It compiles a tiny `Sleep` class and
execs `java`, so the operator's `JAVA_TOOL_OPTIONS` injection has a Java process.
The Pod is annotated `instrumentation.opentelemetry.io/inject-java: "true"`.
After injection it has init container `opentelemetry-auto-instrumentation-java`.

The sample HTTP app is `ghcr.io/stefanprodan/podinfo:6.7.1` in namespace `demo-app`.
Service `demo` has a named port `http` (9898). Three ServiceMonitors:

- `demo-app/demo` selects `app=demo` and scrapes port `http`.
- `demo-app-other/demo-by-expression` selects with `matchExpressions` (`app In [demo]`).
- `demo-app/demo-missing-port` sets `endpoints[].port` to `does-not-exist`.

No OpenTelemetryCollector custom resource is created. The Qubership collector is a
Deployment. The operator still installs the `opentelemetrycollectors.opentelemetry.io` CRD,
so the captured list is empty.

Verify:

```bash
kubectl --context kind-fleet-manager -n otel get pods
kubectl --context kind-fleet-manager -n demo-app get pods,instrumentation,servicemonitor
kubectl --context kind-fleet-manager -n demo-app-other get servicemonitor
```

## 9. Capture

`capture.sh` requires an output directory that does not exist. It creates any missing parent directories.
Use a new path for each run, including retries. A failed run exits nonzero and may leave a partial capture.

The script writes one file per request. The filename is the path with `/` replaced
by `__` and the query string dropped (`/apis/operator.victoriametrics.com/v1beta1/vmagents?limit=500`
becomes `apis__operator.victoriametrics.com__v1beta1__vmagents.json`).
Resource list calls use `?limit=500`. The script reads the complete CRD definition list with the administrator identity
and uses it to enumerate custom resources. `metadata.managedFields` is removed from every object.
Secrets are requested as PartialObjectMetadata. kubectl 1.36 `get --raw` has no header flag,
so the script uses `kubectl proxy` for that Accept header and to record the expected 403 and 404 response bodies
described in sections 11 and 12. Discovery, CRD enumeration, and other required list failures stop the capture.
Captures include CRD definitions (`customresourcedefinitions.json`) and per-group discovery
(`api__v1.json`, `apis__<group>__<version>.json`).

Set these environment variables to override the deadlines. Both accept positive seconds, including fractions.

| Variable | Default | Applies to |
| --- | --- | --- |
| `CAPTURE_REQUEST_TIMEOUT` | 10 seconds | Each kubectl or curl request. Minimum 0.001 seconds. |
| `CAPTURE_PROXY_TIMEOUT` | 4 seconds | The whole proxy readiness wait, including its last request. |

A smaller request timeout can leave curl without a deadline. If the script reports
`CAPTURE_REQUEST_TIMEOUT must be at least 0.001 seconds`, set the value to `0.001` or higher.
A timed-out kubectl process has up to 1 second to exit before it is killed.

```bash
"$LAB/tools/capture/capture.sh" $LAB/research/rego-feasibility/api/vm-backend
```

Run this while the monitoring release is still on VictoriaMetrics. This run did.

## 10. Prometheus backend, then recapture

```bash
helm --kube-context kind-fleet-manager upgrade monitoring-operator \
  src/qubership-monitoring-operator/charts/qubership-monitoring-operator \
  --namespace monitoring \
  --values values/monitoring-prometheus.yaml \
  --skip-crds \
  --timeout 12m --wait
kubectl --context kind-fleet-manager -n monitoring wait --for=condition=ready pod/prometheus-k8s-0 --timeout=6m
"$LAB/tools/capture/capture.sh" $LAB/research/rego-feasibility/api/prometheus-backend
```

`values/monitoring-prometheus.yaml` sets `prometheus.install: true` and turns the VM
components off. The small profile would request 4Gi for Prometheus; the file requests
512Mi and limits memory at 1Gi so it can schedule. The first upgrade failed on
`spec.prometheus.remoteWrite: null` before the template patch in section 3.

The running PlatformMonitoring CR has `spec.prometheus.install: true` and no
`spec.victoriametrics` section. The operator created `prometheus-k8s-0` (2/2 Ready,
image `prom/prometheus:v3.11.2`) and did not delete the existing VMAgent, VMSingle,
VMAlert, VMAlertmanager, or VMAuth objects. Both sets are in the prometheus-backend
capture. The release was left on this Prometheus values file. Memory available in the
Docker VM after that was about 9.3 GiB, above the 2 GiB stop line.

## 11. Denied account

```bash
./install-restricted.sh
"$LAB/tools/capture/capture.sh" $LAB/research/rego-feasibility/api/denied \
  system:serviceaccount:default:fm-restricted
```

`install-restricted.sh` creates ServiceAccount `default/fm-restricted` and a ClusterRole
with get and list on the captured core resources and on every installed CRD plural,
except `pods`, `servicemonitors.monitoring.coreos.com`, and
`loggingservices.logging.netcracker.com`. It also allows GET on the non-resource URLs
`/api`, `/apis`, and `/version`.

Those three lists come back as a real API `Status` with `code: 403` and `reason: Forbidden`.
Other lists, including VMAgent and Secrets metadata, succeed.

## 12. Cluster with no CRDs

```bash
kind create cluster --name fleet-manager-bare
```

That is a plain single-node kind cluster. Do not run `setup.sh` for it.

```bash
KCTX=kind-fleet-manager-bare "$LAB/tools/capture/capture.sh" "$LAB/research/rego-feasibility/api/no-crd" --no-crd
```

In `--no-crd` mode, the script requests two paths through `kubectl proxy`:

- `/apis/operator.victoriametrics.com/v1beta1/vmagents?limit=500`
- `/apis/logging.netcracker.com/v1/loggingservices?limit=500`

The apiserver answers HTTP 404, `Content-Type: text/plain`, body `404 page not found`.
It is not a JSON `Status`. `kubectl get --raw` prints
`Error from server (NotFound): the server could not find the requested resource` on stderr
and an empty stdout. The files under `research/rego-feasibility/api/no-crd/` are the
proxy response bodies.

```bash
kind delete cluster --name fleet-manager-bare
kubectl config use-context kind-fleet-manager
```

Only `fleet-manager` should remain. `kind get clusters` after this run printed `fleet-manager`.

## 13. Tear down

`teardown.sh` deletes kind cluster `fleet-manager` and nothing else, and only when its context has the ConfigMap
`kube-system/fleet-manager-lab` that `install-monitoring.sh` writes. Without it, the script exits with an error and
deletes nothing. It does not delete `kind-registry`, Docker, or host storage. A cluster set up before the marker
existed has no ConfigMap: check with `kind get clusters` that `fleet-manager` is this lab's cluster, then run
`kind delete cluster --name fleet-manager` yourself.

```bash
./teardown.sh
# optional, deletes PVC bytes for this cluster only
rm -rf /var/local-path-provisioner/fleet-manager
```

Do not `rm -rf /var/local-path-provisioner`. That directory is shared with other clusters.

## Captured files

`vm-backend`, `prometheus-backend`, and `denied` each have the same 91 files.
`no-crd` has the two files named in section 12.

Core and discovery:

- `api.json`, `apis.json`, `version.json`
- `api__v1__namespaces.json`, `api__v1__nodes.json`, `api__v1__pods.json`, `api__v1__services.json`, `api__v1__secrets.json`
- `apis__discovery.k8s.io__v1__endpointslices.json`
- `apis__apps__v1__deployments.json`, `apis__apps__v1__daemonsets.json`, `apis__apps__v1__statefulsets.json`
- `apis__networking.k8s.io__v1__ingresses.json`
- one `api__v1__namespaces__<ns>__configmaps.json` for cert-manager, istio-system,
  local-path-storage, monitoring, logging, jaeger, kafka, otel,
  opentelemetry-operator-system, demo-app, demo-app-other

Every other file is a CRD storage version discovered from `kubectl get crd` on
`fleet-manager` (cert-manager, Istio, Gateway API, monitoring, VictoriaMetrics,
logging, Kafka, OpenTelemetry, GrafanaDashboard). Secrets are
`PartialObjectMetadataList` (`meta.k8s.io/v1`),  with no `data` and no `managedFields`.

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

## Rebuild trips

- `ENV_FILE=... ./setup.sh` on a cluster that already has Istio fails the `istio-base`
  upgrade: server-side apply conflicts with `pilot-discovery` on
  `istiod-default-validator` webhook `failurePolicy`. The first install succeeds.
  `helm status istio-base -n istio-system` stays `failed`. `istiod` and `gateway-istio`
  keep running. Do not roll that release back; the rollback hits the same conflict.
- `setup.sh` sources the env file after its defaults, and a variable exported
  in the environment overrides the file. The old checkout did the opposite. Use the
  checkout from section 2 and put settings in `cluster-settings.sh`, not in the shell, except
  for `ENV_FILE` itself.
- Re-running `setup.sh` restarts containerd on every node while it rewrites registry
  mirrors. Do that before workloads exist.
- Logging operator tag is `14.33.0`, not `v14.33.0`.
- Qubership collector images are amd64. This Mac ran `v1.4.0` only because the Docker VM
  emulated it.
- Helm `--wait` returned before operator-owned pods existed (monitoring) and failed a
  healthy logging release because the LoggingService CR was not Ready. Check pods,
  not only `helm status`.
- Switching the monitoring chart to Prometheus does not delete VictoriaMetrics custom
  resources that are already in the cluster. The operator log for that reconcile does
  not show a VM uninstall.
- `kubectl get --raw` on kubectl 1.36 cannot set an Accept header (`-H` is rejected)
  and does not print the HTTP body for 403 or for an unknown API group. `capture.sh`
  uses `kubectl proxy` for those.
- Do not `kind delete` anything except `fleet-manager` (and `fleet-manager-bare` in
  section 12). Do not delete `kind-registry`.
