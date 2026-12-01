# T002: Test cluster with Qubership observability components

| Field | Value |
| --- | --- |
| Status | Done |
| Runs on | An Apple Silicon Mac with Docker Desktop |
| Blocks | [T001](T001-rego-feasibility.md) |

## Task

[T001](T001-rego-feasibility.md) writes Rego rules against real Kubernetes API responses. This task builds the cluster
those responses come from, records every installation step so that anyone can rebuild it, and captures the responses.

### Cluster

A local [kind](https://kind.sigs.k8s.io/) cluster with one control-plane node and one worker node, on whatever container
runtime the machine already has. If none is installed, Colima from Homebrew.

### Components

Each Qubership component is installed by following the installation guide in its own repository, with the smallest
settings the guide allows. Where a guide does not fit a kind cluster, the change and its reason go into the protocol.

| Component | Installation guide | Checks it serves |
| --- | --- | --- |
| Qubership Monitoring Operator, VictoriaMetrics backend | [docs/installation/deploy.md](https://github.com/Netcracker/qubership-monitoring-operator/blob/main/docs/installation/deploy.md) | MON-010, MON-020, MON-024, MON-048 (with `sslExporter.install=true`) |
| The same operator, reinstalled with the Prometheus backend | Same guide | MON-020, MON-021 |
| Qubership Logging Operator with Fluent Bit and FluentD, Graylog off | [docs/installation.md](https://github.com/Netcracker/qubership-logging-operator/blob/main/docs/installation.md) | LOG-001 to LOG-008 |
| Qubership VictoriaLogs chart, exposed through an Ingress | `charts/qubership-victorialogs` in the logging repository | LOG-007, the VictoriaLogs link (US-4) |
| ingress-nginx | Upstream guide for kind | The VictoriaLogs link |
| Qubership Jaeger | [docs/installation.md](https://github.com/Netcracker/qubership-jaeger/blob/main/docs/installation.md) | Tracing destinations |
| Qubership OpenTelemetry Collector | [docs/installation-notes.md](https://github.com/Netcracker/qubership-open-telemetry-collector/blob/main/docs/installation-notes.md) | TRC-009 |
| OpenTelemetry Operator with cert-manager | Upstream guides | TRC-003 |
| Qubership Kafka, one broker | [docs/public/installation.md](https://github.com/Netcracker/qubership-kafka/blob/main/docs/public/installation.md) | INF-MON-KAF-001 |
| A sample application with a Service and a ServiceMonitor | Written for this task | MON-050 |

### Captured responses

For every resource kind the checks read, the raw API response is saved with `kubectl get --raw`, so that it matches
what `client-go` receives. Each kind is captured three ways:

1. Read by a cluster administrator.
2. Read by a service account that is denied that kind, to capture the 403 response.
3. Requested from a cluster where the kind's CRD is not installed, to capture the missing-API response.

Discovery documents (`/api`, `/apis`) are saved too. `metadata.managedFields` is removed. No Secret data is saved: a
Secret is captured only through a metadata-only request.

### Where the results go

- `research/test-cluster/`: the installation protocol (`README.md`), the scripts and values files it uses, and the
  capture script. A person on another machine runs them in order and gets the same cluster.
- `research/rego-feasibility/api/<variant>/`: the captured responses, one file per request, where `<variant>` is
  `vm-backend`, `prometheus-backend`, `denied`, or `no-crd`.

### Done when

- Every component in the table runs, or the protocol records why it does not run on this machine.
- The protocol rebuilds the cluster from nothing, and the captures are in place for every variant.
- The result below lists the component versions, the machine's resources, the disk used, and the time each step took.

## Result

The cluster is `kind-fleet-manager` on an Apple Silicon Mac.

**Machine.** Docker Desktop VM with 10 CPUs and 20 GiB (raised from 8 GiB for this task); about 9.1 GiB available at
the end. The three kind nodes take about 1 GB each; the images share the VM disk.

**Cluster.** `fleet-manager`, kind with 1 control-plane and 2 workers, `kindest/node:v1.35.0`, created with
[kind-mac](https://github.com/denifilatoff/kind-mac) at `f095d94` and its own env file (`ENV_FILE`), with Istio,
cert-manager, and Gateway API from kind-mac.

| Component | State | Version |
| --- | --- | --- |
| Qubership Monitoring Operator | Running; the release now has the Prometheus backend | chart 1.5.0, operator 0.88.1 (`144ab458`) |
| VictoriaMetrics backend | Still running after the switch to Prometheus; the operator did not delete it | vmagent, vmsingle 1.140.0 |
| Prometheus backend | Running | operator 0.90.1, Prometheus 3.11.2 |
| Certificate exporter | Running; the chart has `certExporter`, no `sslExporter` | cert-exporter 2.14.0 |
| Qubership Logging Operator, Fluent Bit, FluentD | Running; the Helm release is `failed` because the LoggingService was not Ready before Helm stopped waiting | operator 14.33.0 (`38ae6a81`), Fluent Bit 5.1.5, FluentD 1.19.3-2 |
| VictoriaLogs behind an Istio Ingress | Running | 1.53.0 |
| Qubership Jaeger with Cassandra | Running | chart 0.29.0 (`0ecd4656`), Jaeger 2.13.0, Cassandra 4.1.8 |
| Qubership Kafka, one broker, monitoring on | Running | 2.8.8 (`36c48cd2`), KRaft |
| Qubership OpenTelemetry Collector | Running under amd64 emulation: every published tag is amd64 only | 1.4.0 (`d6351d45`) |
| OpenTelemetry Operator, Instrumentation, Java Pod | Running; the agent is injected | chart 0.129.3, operator 0.162.0 |
| Sample application | podinfo with a named port and three ServiceMonitors | podinfo 6.7.1 |
| Grafana, Graylog | Not installed | — |

**Deviations from the guides.** Grafana off; OpenShift and nginx monitors off; vmSingle keeps 1 day on a 2 GiB volume;
Prometheus requests 512 MiB instead of 4 GiB; the logging collectors send to VictoriaLogs over HTTP; the VictoriaLogs
Ingress is a plain `Ingress` with class `istio`, because the chart's Ingress needs a VMAuth user secret; Jaeger's
readiness probe and status-provisioner hook are off; two chart templates were patched (the OpenTelemetry image helper
called without context, and an empty `remoteWrite` rendered as null).

**Captures.** `vm-backend`, `prometheus-backend`, and `denied` hold the same 91 requests each: discovery, core and
workload kinds, Secret metadata, ConfigMaps of the component namespaces, and every custom resource kind on the cluster.
In `denied`, pods, servicemonitors, and loggingservices return an HTTP 403 `Status`. `no-crd` holds two requests,
which return the API server's plain-text `404 page not found`, not a JSON `Status`.

**What a rebuild trips over.**

- Running kind-mac's `setup.sh` a second time against an installed Istio fails the `istio-base` upgrade on its
  validating webhook.
- The logging operator image tag is `14.33.0`, not `v14.33.0`.
- `kubectl get --raw` 1.36 cannot set an `Accept` header and drops the body of a 403 or of an unknown API group;
  `capture.sh` uses `kubectl proxy` for those requests.

**In this repository.** The protocol, scripts, values, and logs are in `research/test-cluster/`, and snapshots built
from the captures, trimmed to the reads the rules declare, in `research/rego-feasibility/testdata/captured/`. The raw
captures (27 MB) and the Qubership repository clones are left out; `capture.sh` writes the captures again, and the
protocol clones the repositories at the recorded tags. A second capture added the 67 CRD definitions and the discovery documents of all 47 API group versions to
`research/rego-feasibility/api/crds/`; `capture.sh` now writes them on every run.
