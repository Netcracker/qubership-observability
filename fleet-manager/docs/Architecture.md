# Fleet Manager architecture

Status: draft for discussion, November 30, 2026.

This page describes the architecture of Fleet Manager: its context, building blocks, runtime behavior, and deployment.
Decisions that were argued over are recorded in [docs/adr](adr/). The command line, file formats, rule format, and
tests are in the [low-level design](Design.md). Work items, such as testing Rego on real API responses, are in
[tasks](tasks/).

The original report prototype became the [report template](../web/report.html), and its JSON schema evolved
into the [Fleet Manager schema](../schema/fleet-report.schema.json). The [PRD](PRD.md) and the technology assessments by
[Astra](../research/technologies-mvp/astra-high.md) and [Claude Opus](../research/technologies-mvp/claude-opus.md)
informed the architecture, along with the
[check catalog](../research/telemetry-checks/2026-11-13/catalog.md) and
[autodiscovery research](../research/telemetry-checks/2026-11-13/autodiscovery.md).

## 1. Goals and scope

Fleet Manager collects the configuration of Qubership observability installations (Monitoring, Logging, Tracing, and
Profiling) across a fleet of Kubernetes clusters and presents it in one static HTML report. The report shows, for each
cluster and service, the state of each check, the evidence behind it, and what could not be established.

The first MVP:

- checks one cluster per run, from outside the cluster, through the Kubernetes API, read-only;
- ships as one CLI binary that works with no configuration;
- implements three Monitoring checks and two Logging checks;
- renders the report as a standalone HTML file.

The architecture also has to carry the later PRD scenarios without a rewrite: a fleet of several hundred clusters,
interrupted and resumed runs, links to observability tools, data from sources other than the Kubernetes API, and
collection from inside a cluster.

Out of scope, as in the PRD: changing cluster configuration, alerting, anomaly detection, a hosted UI or database, and
proof that telemetry reaches its destination.

## 2. Constraints

Decisions of the project owner:

| Constraint | Value |
| --- | --- |
| Language | Go |
| CLI framework | [Cobra](https://github.com/spf13/cobra) |
| Rule engine | OPA, embedded as a library; rules in Rego. Agents write the rules; nobody is expected to write them by hand |
| Rule storage | Rules and the check catalog are built into the binary. Loading extra or overriding rules from a directory comes later |
| Unit of work | One run checks one cluster. The CLI does not handle several clusters in one process |
| Cluster access | Kubernetes API, read-only, from outside the cluster in the MVP |
| Run environments | A person on a laptop and a CI job now; a Kubernetes Job later |
| User-facing language | English, as the PRD requires |

## 3. System context

```mermaid
flowchart LR
  person["Person or CI job"] --> fm["Fleet Manager"]
  orch["Orchestrator"] --> fm
  fm -->|"read-only"| api["Kubernetes API"]
  fm -.->|"later"| app["Application endpoints"]
  fm -.->|"later"| tools["Observability tool APIs"]
  fm --> report["report.html"]
  report --> reader["Report reader"]
```

| Neighbor | Relationship |
| --- | --- |
| Person or CI job | Runs Fleet Manager for one cluster and opens the report |
| Orchestrator | Runs Fleet Manager for many clusters and builds the fleet report. Not needed in the MVP |
| Kubernetes API | The only data source in the MVP. Fleet Manager reads the objects that configure and run the observability components; it never talks to the components themselves |
| Application endpoints | A later data source: what an application exposes, such as its metrics or health endpoints |
| Observability tool APIs | A later data source (PRD Phase 2): VictoriaMetrics, VictoriaLogs, Jaeger, and similar, to show data presence and counts |
| Report reader | Opens the HTML file locally, with no backend; follows links to observability tools |

## 4. Key principles

### 4.1 One process, one cluster

Fleet Manager checks one cluster per run and writes one result file. Everything that spans clusters belongs to an
orchestrator above it (ADR-0003). This isolates failures and memory per cluster, and resume comes down to which result
files exist.

### 4.2 Separate stages with files between them

`collect` first reads the objects the rules need from the cluster and keeps them in memory, together with a note of
every read that failed; this is the snapshot. Then it checks the snapshot with the rules and writes the cluster result.
`render` turns results into HTML:

```mermaid
flowchart LR
  cluster["Cluster"] --> read
  subgraph collect["fleet-manager collect"]
    read["Read objects<br/>through the Kubernetes API"] --> snap["Data snapshot"]
    snap --> eval["Check with<br/>Rego rules"]
  end
  eval --> result["cluster.json"]
  result --> draw
  subgraph render["fleet-manager render"]
    draw["Build the report"]
  end
  draw --> html["report.html"]
```

Each stage can run on its own: rules can be evaluated over a snapshot saved to a file, and a report can be rendered on
a machine with no cluster access. The files between the stages carry a schema version, so `collect` and `render` of
different releases can be combined, and `render` refuses a version it does not support.

### 4.3 Rules are data, the engine is fixed

Checks are Rego rules plus catalog entries, evaluated by OPA (ADR-0002) and built into the binary. Adding a check on
data that is already collected changes no Go code.

### 4.4 Data sources

Today Fleet Manager reads one source: the Kubernetes API of the checked cluster. Later checks will need data that only
an application or an observability tool has. For example, an application's `/metrics` endpoint shows that the
application really exposes metrics, and VictoriaMetrics shows that a target is really scraped (PRD Phase 2).

So that such a source can be added without rewriting existing checks, `collect` keeps reading and checking apart:

```mermaid
flowchart LR
  k8s["Kubernetes API"] --> rk["Kubernetes adapter"]
  app["Application endpoints"] -.->|"later"| ra["Application adapter"]
  tools["Tool APIs"] -.->|"later"| rt["Tool adapter"]
  rk --> snap["Data snapshot"]
  ra -.-> snap
  rt -.-> snap
  snap --> rules["Rules"]
```

1. An adapter is the code that reads one source. The MVP has one adapter, for the Kubernetes API.
2. Everything an adapter reads goes into the snapshot, and each entry is labeled with its source, such as `kubernetes`
   or `victoriametrics`.
3. Rules read only the snapshot. A rule never calls a cluster, an application, or a tool itself.

Adding a source is then a new adapter plus the rules that use its data. The Kubernetes adapter and the Kubernetes rules
stay as they are.

A new source also brings its own access. Kubernetes credentials do not open VictoriaMetrics, and an application inside a
cluster may be unreachable from a laptop. Each source designs its credentials and its network path, such as the API
server proxy or running `collect` inside the cluster (section 7.3), when it is added. The MVP needs none of this.

### 4.5 "Absent" and "could not see" never mix

A report that shows a denied read as "missing" sends an engineer to fix something that may be fine. So every read
records whether it succeeded, and a check may report something as missing only after a complete, permitted read.
Anything else becomes a limitation with its reason, and the evaluator enforces this outside the rules, so a mistake in
one rule cannot turn missing access into a false state. How it is enforced and tested is in the
[low-level design](Design.md#4-rules).

### 4.6 Security and credentials

- Fleet Manager reads through `get` and `list` only and never writes to a cluster. The rules declare the permissions
  their reads require, including named configuration Secret GETs.
- Connection input is whatever `kubectl` accepts: a kubeconfig, a context, a token, a client certificate, an exec
  plugin, or the Pod's service account. The [low-level design](Design.md#2-cluster-access) lists them and the
  recommended input per environment.
- Connection credentials stay in the Target block. Snapshots, results, reports, and logs contain cluster and context
  names and the API server address, never tokens, certificates, keys, or kubeconfig contents.
- Secret lists retain metadata only. A declared extractor can read a named configuration Secret and keep the
  derived facts its checks require. Raw values stay in the extractor's memory and are excluded from diagnostics,
  snapshots, dumps, and reports. See [ADR-0010](adr/0010-extract-facts-from-named-secrets.md).
- Workloads, ConfigMaps, and custom resources can hold credentials. Rules can declare a projection so the collector
  and scenario recorder retain only the requested fields, environment variable names, and ConfigMap data keys.
  Environment references can identify a Secret or ConfigMap without resolving its values. A resource needed in full
  by any rule is retained in full, and selected fields can themselves be sensitive. Handle snapshot dumps as
  sensitive. Evidence carries field paths and derived values instead of raw configuration text.
  See [collector design](Design.md#3-collector).
- Collected text reaches the HTML only as JSON data, never as markup. The report opens with no network access.

## 5. Building blocks

```text
                      ┌─────────────────────────── fleet-manager ───────────────────────────┐
 kubeconfig, context, │                                                                     │
 token, in-cluster ──►│ Target ─► Source adapters ─► Snapshot ─► Evaluator ─► Result ───────┼─► cluster.json
                      │           Kubernetes API        ▲            ▲                      │
                      │           (later: apps,         │            │                      │
                      │           tool APIs)      snapshot file   Rule pack:                │
                      │                                           catalog, Rego, helpers    │
                      │                                                                     │
 cluster.json ... ───►│ Renderer ─► report.html                                             │
                      └─────────────────────────────────────────────────────────────────────┘
```

| Block | Responsibility |
| --- | --- |
| CLI | Parses commands and flags and calls the blocks below. Holds no logic of its own |
| Target | Turns connection input into a Kubernetes client configuration and a cluster name. Credentials never leave it |
| Source adapters | Read what the rules declare, one source each. The MVP has one adapter, for the Kubernetes API. Each read records its outcome |
| Snapshot | Everything read from one cluster, with read outcomes, in memory; can be saved to and loaded from a file |
| Rule pack | The check catalog, the Rego rules, and the helper library, built into the binary |
| Evaluator | Runs every rule over the snapshot; enforces that each answer matches the catalog and that missing data becomes a limitation |
| Result | The cluster result document: validated against the schema, written atomically |
| Renderer | Combines results and the catalog into the report document and the HTML page |
| Fleet runner | A later local orchestrator: runs one Fleet Manager process per cluster from a targets file |

## 6. Runtime view

### One cluster

1. The user runs `collect` with a context, a kubeconfig, or a token.
2. Target builds the client configuration. Discovery lists the API groups the cluster serves.
3. The Kubernetes adapter lists the installation anchors (`PlatformMonitoring`, `LoggingService`) across the cluster,
   then the resources the rules declare, scoped to the namespaces where anchors were found.
4. The evaluator runs each rule over the snapshot and builds a result per check.
5. The result is validated and written, and the process exits.
6. The user runs `render` over the result and opens the HTML.

A failed read does not stop the run: it becomes a limitation in the checks that needed it. Only a cluster that cannot
be reached or refuses authentication ends the run with no result.

### A fleet

1. The orchestrator reads the list of selected clusters and records it in a run manifest.
2. It starts one `collect` process per cluster, a limited number at a time, and records which ones started.
3. Each process writes its result or fails on its own. A process that is killed leaves no file, and the orchestrator
   records it as interrupted.
4. To resume, the orchestrator starts the clusters that have no result.
5. `render` reads the results and the manifest. Every selected cluster appears in the report: with its result, as
   interrupted, or as not started.

## 7. Deployment view

### 7.1 A person checks one cluster

This is the MVP. The diagram shows what Fleet Manager reads inside the cluster; the next two show clusters as boxes.

```mermaid
flowchart LR
  person["Person"] --> collect["fleet-manager collect"]
  collect -->|"get, list"| api
  subgraph cluster["Kubernetes cluster"]
    api["Kubernetes API"]
    mon["Monitoring<br/>checks MON-010, MON-050, SCR-001"]
    log["Logging<br/>checks LOG-001, LOG-002"]
    api --- mon
    api --- log
  end
  collect --> json["cluster.json"]
  json --> render["fleet-manager render"]
  render --> html["report.html"]
```

### 7.2 An external orchestrator checks many clusters

The orchestrator is `fleet run` on a laptop, a CI pipeline, or an Indexed Job in a management cluster. Nothing is
installed in the checked clusters.

```mermaid
flowchart LR
  orch["Orchestrator"] --> c1["collect"]
  orch --> c2["collect"]
  orch --> cn["collect"]
  c1 -->|"get, list"| k1["Cluster 1"]
  c2 -->|"get, list"| k2["Cluster 2"]
  cn -->|"get, list"| kn["Cluster N"]
  c1 --> r1["cluster-1.json"]
  c2 --> r2["cluster-2.json"]
  cn --> rn["cluster-N.json"]
  r1 --> render["render"]
  r2 --> render
  rn --> render
  render --> html["report.html"]
```

### 7.3 `collect` runs as a Job in each cluster

The orchestrator starts a Job in each cluster. The Job's Pod checks its own cluster with the Pod's service account and
sends the result to shared storage.

```mermaid
flowchart LR
  orch["Orchestrator"] --> j1
  orch --> j2
  orch --> jn
  subgraph k1["Cluster 1"]
    j1["Job: collect"]
  end
  subgraph k2["Cluster 2"]
    j2["Job: collect"]
  end
  subgraph kn["Cluster N"]
    jn["Job: collect"]
  end
  j1 --> store["Result storage"]
  j2 --> store
  jn --> store
  store --> render["render"]
  render --> html["report.html"]
```

No credentials leave a cluster, but Fleet Manager is installed in every cluster, and the orchestrator needs the right
to create Jobs there. This variant also has network access to application endpoints, which a run from outside the
cluster may lack.

Where [env-checker](https://github.com/Netcracker/qubership-env-checker) is installed, its Job or CronJob is this Job:
a notebook downloads the `fleet-manager` executable, runs `collect`, and env-checker uploads the result to its S3
bucket ([ADR-0006](adr/0006-standalone-binary-not-env-checker.md)). Fleet Manager then installs nothing of its own in
the cluster; env-checker's service account needs the ClusterRole that `fleet-manager rbac` prints, and every cluster
holds write credentials to the shared bucket.

### Variants and responsibilities

| Variant | Where `collect` runs | Credentials | Phase |
| --- | --- | --- | --- |
| 7.1 Person, one cluster | A laptop or a CI job | The user's kubeconfig or context, or a service account token | MVP |
| 7.2 External orchestrator | Processes or Pods outside the fleet, one per cluster | A kubeconfig per cluster | After MVP |
| 7.3 Job in each cluster | A Pod in the checked cluster, or env-checker's Job where env-checker is installed | The Pod's service account | After MVP |

| Responsibility | `collect` | Orchestrator | `render` |
| --- | --- | --- | --- |
| Reach one cluster and read its objects | yes | | |
| Evaluate the rules, write one result | yes | | |
| Know the list of selected clusters | | yes | from the targets file |
| Run clusters in parallel, limit the number | | yes | |
| Retry a failed cluster, resume a run | | yes | |
| Record started and interrupted clusters | | yes, in the run manifest | |
| Show every selected cluster, including ones with no result | | | yes |
| Group a run and its resume under one cluster | | | yes |

## 8. Risks and open questions

| Risk | Consequence | Handling |
| --- | --- | --- |
| Complex checks do not fit the rule model | The collector or the result format has to change later | Checked by [T001](tasks/T001-rego-feasibility.md) on the hardest checks: they fit, with changes to read scoping and evidence |
| A rule misses a limitation case | A missing read shows as a definite state | Enforced in the evaluator and by the all-denied test |
| Large clusters produce large snapshots | Memory and time per cluster grow | Reads limited to what rules declare and scoped to anchor namespaces; projection of large kinds if a pilot cluster shows the need |
| Credentials for central runs | Long-lived tokens in many places | Decided before the fleet step |

Open questions:

1. Credentials for central runs: long-lived service account tokens, or short-lived tokens with rotation.
2. The pilot installation and the person who verifies the first results.
