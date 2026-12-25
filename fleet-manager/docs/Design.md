# Fleet Manager low-level design

Status: draft for discussion, November 30, 2026.

This page details the design behind the [architecture](Architecture.md): the command line, cluster access, the
collector, the rule format, the result format, the renderer, the first checks, the repository layout, and the tests.
Decisions that were argued over are recorded in [docs/adr](adr/); this page applies them and cites them by
number. Everything else here is design and can change without a record.

## 1. Command line

### Command tree

Run `fleet-manager --help` for the installed commands or `fleet-manager help collect` for a command's flags.
The commands and flags marked MVP are available. Other phases describe planned work.

| Command | Purpose | Phase |
| --- | --- | --- |
| `collect` | Check one cluster and write its result JSON | MVP |
| `render` | Build one HTML report from result files | MVP |
| `help [command]` | Show help. An unknown topic prints an error with `fleet-manager --help` on stderr and exits 1 | MVP |
| `rbac` | Print the Kubernetes objects that grant the read access the built-in rules need | MVP |
| `checks list` | List the embedded checks: ID, report row, resources read | MVP |
| `version` | Print the binary, schema, and catalog versions | MVP |
| `fleet run` | Run `collect` for every target in a targets file, as child processes, N at a time | Fleet |
| `fleet status` | Summarize a run directory: done, failed, interrupted, not started | Fleet |
| `validate` | Check result files against the schema without rendering | When needed |

Global flags, accepted by every command:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--log-level` | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | `text` | `text` for a person, `json` for a log collector. This format applies to diagnostics on stderr, including invalid log levels. |

### `version`

`fleet-manager version` prints the program version on the first line. If Go embeds VCS settings, the following lines
show the full `Revision`, the `Commit time` in UTC, and `Modified` (`true` for a dirty tree, `false` for a clean tree).
The last two lines give the `Schema` version and the `Catalog` ID and date. The root flag `fleet-manager --version`
prints `fleet-manager version <version>` on one line. Both forms write to stdout and exit with code 0 on success.

The executable uses the release version set at link time, if supplied, then the main module version from Go's build
info if it has one other than `(devel)`. A development build uses `0.0.0-dev`, adds `+<revision>` with the first 12
characters of the embedded Git commit when available, and adds `-dirty` when Go reports that the tree was modified.
A build with no version or VCS metadata reports `0.0.0-dev`.

Build a release with `make build VERSION=v0.1.0` from the module directory, substituting the release tag. The target
writes `bin/fleet-manager`. `VERSION` defaults to empty so a local build uses the embedded build info.
The equivalent Go command is:

```bash
go build -ldflags '-X github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion.release=v0.1.0' \
  -o bin/fleet-manager ./cmd/fleet-manager
```

### `collect`

Checks one cluster. By default, stderr shows when Kubernetes reads and evaluation start. After a successful file
write, it shows the path, outcome, elapsed time, and how to render the result. Use `--log-level warn` to suppress
progress and success messages. HTTP 403 produces a warning pointing to `fleet-manager rbac`. A run can finish with
limitations even when the outcome is `completed`.

```bash
fleet-manager collect                                   # current kubeconfig context
fleet-manager collect --context prod-eu-west-01 -o prod-eu-west-01.json
fleet-manager collect --kubeconfig ./prod.kubeconfig -o prod.json
fleet-manager collect --server https://api.prod:6443 --token-file ./token \
  --certificate-authority ./ca.crt --cluster-name prod-eu-west-01 -o prod.json
```

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| Connection flags | kubeconfig rules | See [section 2](#2-cluster-access) | MVP |
| `--cluster-name` | the context name | Name of the cluster in the result and the report. Required when no kubeconfig context identifies the target. | MVP |
| `-o`, `--output` | `<cluster-name>.json` | Result file; `-` writes to stdout | MVP |
| `--timeout` | `5m` | Collection deadline. See [the deadline and exit code contract](#what-collect-guarantees-an-orchestrator). | MVP |
| `--qps`, `--burst` | `20`, `40` | Request rate limit towards the API server | MVP |
| `--dump-snapshot` | off | Save the snapshot for fixtures and rule debugging. The file is sensitive because collected objects can contain credentials. See [section 3](#3-collector). | MVP |
| `--from-snapshot` | off | Evaluate the rules over a saved snapshot instead of a cluster; no cluster access | MVP |
| `--run-id` | generated | Identifier of the run this result belongs to; set by `fleet run` | Fleet |
| `--tools` | off | YAML file with tool endpoints for this cluster, used where they cannot be discovered (US-4) | Fleet |
| `--rules-dir` | off | Directory with rules and catalog entries layered over the embedded ones | Rule overrides |
| `--source-credentials` | off | File with credentials for tool data APIs such as VictoriaMetrics | Phase 2 |

`--from-snapshot` makes rule work independent of a cluster: an agent writing a rule, a test, and
[T001](tasks/T001-rego-feasibility.md) all run the real evaluator over a file.
Use separate paths for the result, snapshot, kubeconfig, and credential files. On a collision, `collect` exits with
code 1 and reports one of these messages.

- `output "<output>" and input "<input>" refer to the same file (choose a different output path)`
- `output paths "<output>" and "<other-output>" refer to the same file (choose different output paths)`

`render` uses the output/input message for a collision with any result it reads, including a result found in an
input directory.

Replay uses the snapshot's cluster name unless `--cluster-name` is set. Its result has an empty kubeconfig context
and records the replay time. Replay ignores connection flags. Use `--dump-snapshot` with a live collection.

`--timeout`, `--qps`, and `--burst` take positive values. The timeout starts after the rules are prepared, just before
discovery. After a discovery response other than HTTP 401, a read stopped by the deadline produces a `partial` result.
This includes a rate-limited read whose next request would start after the deadline.
Both `collect` and `render` replace existing output files. Choose a new path for each run you want to keep.
The default result filename encodes `%`, `/`, and `\` in the cluster name as `%25`, `%2F`, and `%5C`.

Exit codes:

| Code | Meaning |
| --- | --- |
| `0` | A result was written. Problems and limitations inside it are data, not errors |
| `1` | No result: invalid flags, unreadable kubeconfig, output not writable |
| `2` | No result: the cluster was unreachable or refused authentication. `fleet run` records it as `failed` |

### `render`

Builds one self-contained HTML file from one or more result files or directories. A directory contributes only
regular `.json` files directly inside it. Keep snapshots and unrelated JSON elsewhere. If no files match, `render`
warns and writes an empty report. With `-o -`, stdout contains only the HTML report. Warnings stay on stderr.
When saving to a file, `render` prints the path on stderr. Open it directly in a browser. No web server is required.

```bash
fleet-manager render prod-eu-west-01.json -o report.html
fleet-manager render results/ -o fleet.html
```

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| positional | required | Result files or directories that contain them | MVP |
| `-o`, `--output` | `report.html` | HTML file; `-` writes to stdout | MVP |
| `--targets` | off | Targets file; a target that started and has no result is shown as `interrupted`, a target that never started as `not_started` (US-1 interim report) | Fleet |
| `--json` | off | Also write the combined report document, for other tools | When needed |

Exit code 0 means the HTML was written. Exit code 1 means the command could not write the report, for example
because a result could not be read or validated, or the destination was unwritable.

Several results for one cluster, such as a run and its resume, are grouped under that cluster. The newest run that
collected results is the current one, and the older runs stay available for comparison.
When a run qualifies as current, its source file supplies the cluster metadata. See [Renderer](#6-renderer) for the
fallback.

### `checks list`

`fleet-manager checks list` reads the embedded catalog without loading a kubeconfig or contacting Kubernetes.
It writes one row per check to stdout, sorted by ID. Run `fleet-manager checks` for help.

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| `-o`, `--output` | `table` | Print a plain table or a JSON array (`-o json`) | MVP |

| Column | JSON field | Meaning |
| --- | --- | --- |
| ID | `id` | Check ID, for example `MON-050` |
| REPORT ROW | `row` | Root, area, and check title, for example `Applications / Metrics / ServiceMonitor wiring` |
| READS | `reads` | Array of `group/resource` strings, comma-separated in the table. The core API group appears as `core`. |
| (installation-specific names) | `installationDependentReads` | Subset of `reads` whose object names depend on the installation. |

Reads come from the same rule declarations as `rbac`. Brackets list the names granted by default.
For example, `MON-050` shows `core/secrets[vmagent,vmagent-k8s] (installation-specific names)` because the
collector also reads `vmagent-<name>` for managed VMAgents. For `MON-062`, Consul ServiceMonitors can name
other Secrets in `bearerTokenSecret` and `tlsConfig.ca.secret`. Applications can also reference profiling ConfigMaps by name.
The table leaves logging configuration reads unmarked because only the namespace varies.
JSON uses the same strings in both arrays without the table suffix and returns an empty array when none apply.

`rbac` grants only the default Secret names. For MongoDB credentials (`MON-056`), there are no default names,
so the read appears as `core/secrets (installation-specific names)`. See [RBAC](#rbac) for separate grants.

### `rbac`

Prints the objects a cluster administrator applies so that `collect` can read what the rules need: a `ClusterRole`
built from the rules' declared resources and, with `--service-account`, a `ServiceAccount` and a `ClusterRoleBinding`.

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| `--name` | `fleet-manager-reader` | Name of the `ClusterRole` | MVP |
| `--service-account` | off | Also print a `ServiceAccount` with this name and its binding | MVP |
| `--namespace` | `fleet-manager` | Existing namespace for the account. Requires `--service-account` | MVP |
| `--token-secret` | off | Print a `Secret` for a token that does not expire. Requires `--service-account` | MVP |

Without `--service-account`, an administrator must bind the role to the collector's existing identity separately.
For a dedicated account, review the following bundle before applying it. The namespace must already exist.
Applying the bundle does not switch the identity in your kubeconfig.

```bash
fleet-manager rbac --service-account reader --namespace observability > reader.yaml
```

The binding takes the role name. The command prints manifests to standard output without connecting to a cluster.
After applying the bundle, request a short-lived token with
`kubectl create token <name> --namespace <namespace> --duration <d>`, for example
`kubectl create token reader --namespace observability --duration 1h`.
Only `--token-secret` adds a token `Secret`. It uses the account's name and namespace.

The generated role omits installation-specific Secret names for [MongoDB monitoring](../rules/checks/mon_056/check.md).
In the installation namespace, grant the collector `get` only on the Secrets referenced by the ServiceMonitor's
`basicAuth` fields. Grant named Secret access separately for [custom Consul references](../rules/checks/mon_062/check.md)
and [nonstandard VMAgent configuration names](#named-secret-extractors).

The generated ClusterRoleBinding lets the service account read the contents of Secrets named
`consul-bootstrap-acl-token`, `consul-ca-cert`, and `consul-outer-ca-cert` in any namespace.
The Consul check requests only their metadata.

A report verification command that names an object may require additional `get` access for the identity running it.

### `fleet run` and `fleet status`

The planned `fleet run` command is the local orchestrator of
[architecture section 7.2](Architecture.md#72-an-external-orchestrator-checks-many-clusters). It starts
`fleet-manager collect` as a child process per target, so a crash or a memory spike stays inside one cluster.

```bash
fleet-manager fleet run --targets fleet.yaml --parallel 20 --output-dir runs/2026-12-01
fleet-manager fleet run --resume runs/2026-12-01            # targets with no result or an interrupted one
fleet-manager fleet run --resume runs/2026-12-01 --retry failed
fleet-manager fleet status runs/2026-12-01
fleet-manager render runs/2026-12-01 --targets fleet.yaml -o fleet.html
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--targets` | required for a new run | Targets file, copied into the run directory as the run manifest |
| `--output-dir` | required for a new run | Run directory: manifest, one result per target, one log per target |
| `--parallel` | `10` | Clusters collected at the same time |
| `--resume` | off | Continue the run in this directory: run every target that has no result or a result with outcome `interrupted`, and skip the others |
| `--retry` | off | With `--resume`, also rerun targets whose result has outcome `failed` or `partial` |
| `--cluster-timeout` | `10m` | Passed to each `collect` as `--timeout`. A child still running 60 s after that timeout is killed and marked `interrupted` |

A targets file lists each cluster by name and says how to reach it. The connection fields are the same as the
`collect` flags:

```yaml
targets:
  - name: prod-eu-west-01
    context: prod-eu-west-01
  - name: prod-us-east-02
    kubeconfig: ./kubeconfigs/prod-us-east-02.yaml
    tools: ./tools/prod-us-east-02.yaml
  - name: stage-01
    server: https://api.stage-01:6443
    tokenFile: ./tokens/stage-01
    certificateAuthority: ./ca/stage-01.crt
```

### What `collect` guarantees an orchestrator

One `collect` process checks one cluster (ADR-0003). An orchestrator, `fleet run` or a Kubernetes Job, relies on these
properties, and none of them changes when the orchestrator does:

- **Atomic output.** `collect` writes to a temporary file and renames it, so a killed process leaves no half-written
  result. Use a fresh path or check the exit code to distinguish a new result from an earlier one.
- **No interaction.** It never prompts. Diagnostics go to stderr, the result only to the output.
- **Collection deadline.** `--timeout` limits discovery and reads. If discovery receives no response, `collect` treats
  the cluster as unreachable and exits with code 2 without a result. Discovery with only HTTP 401 responses also
  exits with code 2. Once discovery receives a response other than HTTP 401, reads stopped by the deadline produce
  a result with outcome `partial`. An exec plugin can run past the deadline and delay either outcome.
  See [section 2](#2-cluster-access).
- **After collection.** The evaluator gives the checks a shared deadline of 25 s. Result validation, the snapshot
  dump, and the final write have no shared deadline. The orchestrator allows at least 30 s after the collection
  deadline before killing the process.
- **Run identity (planned).** `--run-id` ties a result to its run, so `render` can group a run and its resume.

### Interrupted runs

The PRD asks that an interrupted run still report every selected cluster and tell "interrupted" from "never started"
(US-1). The schema already has these outcomes (`run.outcome`: `interrupted`, `not_started`). `fleet run` records in the
run manifest when each target started. When a child is killed, `fleet run` writes a stub result with outcome
`interrupted`. If `fleet run` itself stops before it writes the stub, the manifest still shows that the target started.
`render --targets` shows a target that started and has no result as `interrupted`, and a target that never started as
`not_started`. `--resume` reruns both, and every target whose result has outcome `interrupted`.

### PRD scenarios and the commands that serve them

| PRD scenario | Commands | Phase |
| --- | --- | --- |
| US-1: report for one cluster from a context, kubeconfig, or token | `collect`, `render` | MVP |
| US-1: automatic discovery with no namespaces or names from the user | `collect` (anchors, [section 3](#3-collector)) | MVP |
| US-1: missing permissions explained, partial results kept | `collect` read outcomes, `rbac` | MVP |
| US-1: a failed cluster does not hide others | One process per cluster; `fleet run` | Fleet |
| US-1: interim report after an interruption; interrupted and not started told apart | `fleet run` manifest, `render --targets` | Fleet |
| US-1: resume the same run, each cluster listed once | `fleet run --resume`, `render` grouping | Fleet |
| US-2: signal states, evidence, limitations, observation time | `collect` result, `render` | MVP |
| US-3: compare clusters, fleet summary, collection interval | `render` over many results | Fleet |
| US-4: VictoriaLogs and other tool links with context filters | `collect` tool discovery, `collect --tools` | Fleet |
| Phase 2: data presence and counts from tool APIs | `collect --source-credentials`, new source adapters | Phase 2 |
| Later: collector inside a cluster, periodic runs | `collect` in-cluster mode in a Job or CronJob | After MVP |
| Later: VMs | A separate target type and command; not designed yet | TBD |

## 2. Cluster access

`collect` uses kubectl's connection flag names and client-go's kubeconfig loading and merging rules. The collector
reads the scopes declared by the rule pack, so the connection flag set omits `--namespace`.

### Accepted inputs

| Input | How to pass it | Typical use | Phase |
| --- | --- | --- | --- |
| Current kubeconfig context | nothing; `KUBECONFIG` or `~/.kube/config` | A person on a laptop | MVP |
| A named context | `--context <name>` | A person with several clusters in one kubeconfig | MVP |
| A kubeconfig file | `--kubeconfig <file>`; `KUBECONFIG` may list several files | CI job, central run; a file per target | MVP |
| A bearer token | `--server <url> --token-file <file> --certificate-authority <file>` | A service account token issued for Fleet Manager | MVP |
| A bearer token on the command line | `--token <value>` | Accepted for kubectl compatibility; leaks into shell history and process lists, so the docs recommend `--token-file` | MVP |
| A client certificate | `--client-certificate <file> --client-key <file>`, or in a kubeconfig | Clusters with certificate users | MVP |
| An exec credential plugin | in the kubeconfig: `kubelogin` (OIDC, AKS), `aws eks get-token`, `gke-gcloud-auth-plugin` | Managed and SSO clusters, interactive use | MVP, through client-go |
| The Pod's service account | nothing; used when no kubeconfig is found and the process runs in a Pod | A Job that checks the cluster it runs in | MVP, through client-go |
| Impersonation | `--as <user>`, `--as-group <group>` | Checking what a restricted identity can see, RBAC tests | MVP |

Use either `--token` or `--token-file` with an HTTPS server. With an HTTP server, setup fails with
"`invalid Kubernetes target: --token and --token-file require HTTPS to protect bearer tokens in transit`".
Use `--cluster-name` if no kubeconfig context identifies the target. This includes in-cluster access and `--cluster`
or `--server` overrides that redirect the selected context to another cluster. The result then leaves the cluster's
context empty. A redirected run can still record the original context as a connection prerequisite for verification.
An invalid target stops collection with exit code 1.

Not supported: basic authentication with a username and password (removed from Kubernetes), and the legacy `gcp` and
`azure` auth providers (removed from `client-go`; their exec plugins replace them).

An exec plugin runs as a separate program that the kubeconfig names, and it has to be installed where `collect` runs.
`collect` gives plugins no access to standard input (ADR-0003) and requests credentials in non-interactive mode.
If the plugin requires a terminal sign-in, sign in with `kubectl` first so the plugin can use its cached credentials.
Plugins that open a browser work only for a person. For a CI job or a Kubernetes Job, use a service account token or a
non-interactive plugin mode.

The collection deadline applies to rate-limit waits and HTTP discovery and list requests. Client-go v0.37.0 starts exec
plugins without the request context, so credential acquisition and refresh can hold a request past the deadline. If
initial acquisition outlasts the deadline and discovery receives no response, `collect` exits with code 2 without a
result. If a refresh prevents a read after discovery has received a response other than HTTP 401, `collect` writes a
`partial` result when the plugin returns control.

### Credentials per environment

| Environment | Recommended input |
| --- | --- |
| Laptop | The engineer's own kubeconfig and context. The report shows what this identity can read |
| CI job (GitLab, GitHub Actions, Jenkins) | A kubeconfig stored as a protected CI file variable, passed with `--kubeconfig "$FILE"`. Its user is a Fleet Manager service account in the target cluster |
| Kubernetes Job checking its own cluster | The Pod's service account, bound to the `ClusterRole` from `fleet-manager rbac` |
| Kubernetes Job checking another cluster (central run) | A kubeconfig per target, mounted from a `Secret`, with a token of the target cluster's Fleet Manager service account |

Create the account once in each target cluster by applying the output of
`fleet-manager rbac --service-account fleet-manager`. To request a short-lived token for the target's kubeconfig,
run `kubectl create token <name> --namespace <namespace> --duration <d>` in that cluster's context.
Adding `--token-secret` to `rbac` requests a token that does not expire. Token lifetime and rotation for central
runs are part of the PRD's open question on credential storage.

### What `collect` does with credentials

- Connection credentials stay in the connection layer. The snapshot, the result, the HTML, and the logs contain the
  cluster name, the context name, and the API server URL, never a token, a certificate, a key, or kubeconfig contents.
  Credentials that the cluster stores in its own objects are another matter: section 3 says how the snapshot handles
  them.
- Fleet Manager strips URL user information, query parameters, and fragments from the API server address and masks
  their values in read diagnostics. Target setup errors identify the failing input and omit raw loader errors, which
  can contain kubeconfig values.
- Fleet Manager routes client-go's klog records through the same credential redaction as snapshot diagnostics. If
  client-go cannot decode plugin output during refresh, the log records the failure and omits the raw output.
  Client-go forwards the plugin's own stderr directly to the process's stderr, as it does with kubectl.
- A failed authentication or authorization is reported with the identity's name where the API server returns it, so
  the user knows which account lacks access.
- `collect` reads only through `get` and `list` and never writes to the cluster. The `ClusterRole` from `rbac` grants
  nothing else.

## 3. Collector

```text
kubeconfig / context / token / in-cluster
        │
        ▼
 1. Target      rest.Config, cluster name
        │
        ▼
 2. Discovery   which API groups and versions the cluster serves
        │
        ▼
 3. Collector   reads the resources the rules declare; records the outcome of every read
        │       (snapshot, in memory; can be dumped to a file or loaded from one)
        ▼
 4. Evaluator   runs each embedded Rego rule over the snapshot
        │
        ▼
 5. Result      cluster result JSON, schema-validated, written atomically
```

Each step is a Go package with a plain function interface. Cobra command handlers parse flags and call these functions,
so the same code runs from a test, from the CLI, and from a future controller.

Rules declare what they read; the collector reads exactly that and nothing else. A rule never calls the API.

`collect.Run` requires a context with a deadline for Kubernetes API requests. Exec credential acquisition and refresh
follow the client-go behavior in section 2. The collector configures exec plugins for non-interactive use.

If discovery receives only HTTP 401 responses or receives no HTTP response, `collect.Run` returns
`ErrDiscoveryUnavailable` and keeps the read outcomes in the snapshot for diagnostics. If the context has ended,
the error also wraps the context error. A discovery HTTP response other than 401 is enough for the collector to
continue with ordinary read outcomes, including a 403 or 404. The command uses the sentinel to identify failures
that map to exit code 2.

The collector uses the same redacted cluster name in the snapshot and its log events. HTTP and HTTPS URLs used as
cluster names have their user information, query, and fragment removed. A nil logger disables the collector's own
events. Fleet Manager leaves klog at its default verbosity, which keeps client-go's HTTP debug transport off.

The snapshot has one entry per resource key, such as `v1/services` or `apps/v1/deployments`. A cluster-wide list has
scope `cluster` and stores its read directly on the entry. Lists by namespace have scope `namespaces` and store
each namespace's read under its name. A forbidden or failed cluster-wide list can also include namespace reads
under `namespaces`. For example, a snapshot can hold these entries.

```json
{
  "snapshotVersion": 1,
  "cluster": "example",
  "observedAt": "2026-12-07T08:30:04.25Z",
  "derived": {
    "exampleFact": {"outcome": "ok", "items": []}
  },
  "kubernetes": {
    "v1/services": {"scope": "cluster", "outcome": "ok", "items": []},
    "apps/v1/deployments": {
      "scope": "namespaces",
      "namespaces": {
        "monitoring": {"outcome": "ok", "items": []},
        "logging": {"outcome": "forbidden", "items": [], "error": "HTTP 403"}
      }
    }
  }
}
```

Snapshot JSON requires `"snapshotVersion": 1`. The decoder checks the version before decoding resource entries.
The optional RFC 3339 timestamps `startedAt` and `observedAt` mark the start and end of collection.
Replay uses the observation for both bounds if the start is missing or later than the observation.
Without an observation, replay uses its own start and end times. The optional `derived` map
stores named collector-computed facts with the same `outcome`, `items`, and optional `error` fields as a read.
These fields are compatible with existing version 1 dumps, which can still be replayed, so the version stays at 1.
A successful list always has an `items` array, including when it finds no objects. The snapshot decoder rejects a
successful read with missing or null `items`. A read may carry an `error` string with request details. The outcome
determines what the rule may conclude.

| Outcome | Meaning | What a rule may conclude |
| --- | --- | --- |
| `ok` | A complete, successful list of the declared scope | Absence of an object is a finding |
| `forbidden` | HTTP 403 | Limitation due to missing permission |
| `unsupported` | Discovery finds the group, version, or resource absent, or a list returns HTTP 404 | Limitation due to an unavailable API |
| `failed` | Request timeout, 5xx, interrupted pagination, or failed discovery | Limitation due to a failed request |
| `not_collected` | The read could not start before the collection deadline or its anchor could not be read | Limitation due to unavailable data |

A rule declares a cluster-wide need by omitting `namespaces`. A namespaced need adds
`namespaces: anchor:<resource>` with an optional `?labelSelector=<selector>` suffix. The selector uses Kubernetes
label selector syntax. The same rule must declare the anchor as a cluster-wide need, and each resource may appear
only once in a rule's needs. Only namespaced resources can have anchored needs. The collector validates each rule's
original needs against discovery (`APIResource.Namespaced`) before merging. If a rule anchors a served cluster-scoped
resource, the collector returns a rule-pack error naming the rule, resource, and anchor before starting any list.
A cluster-wide need for the same resource takes precedence when merging, so the scope check uses the original
declarations.

The collector merges needs by resource and lists them in two passes. The first pass lists each resource that any
rule needs cluster-wide, including the anchors. The second pass lists each resource with only anchored needs
once per namespace in the union of their anchors' namespaces, applying each anchor's label selector. When a
cluster-wide list is forbidden or fails, the second pass also attempts the namespace lists that anchored rules need.
An unreadable anchor contributes no namespaces to the union, and reads for the other anchors continue.
Requests list whole collections. Selectors on anchors filter the objects in the shared cluster-wide list.

Add a `projection` to a need to limit what the collector keeps from each object. Omit it to keep the whole object,
subject to metadata cleanup, metadata-only Secret reads and the configuration filters below. A projection accepts these
nonempty lists.

- `fields` keeps dotted object paths, including the subtree at the last segment. A path through an array applies to
  each element. For example, `spec.containers.ports` keeps the ports of each container.
- `env` keeps exact environment variable names from regular, init, and ephemeral containers in pods and built-in
  workloads. It also keeps the associated container names and `envFrom` references. A kept `valueFrom` or `envFrom`
  retains the reference without resolving it. The collector strips user information from URL literals in kept
  `env[].value` fields. A parent path such as `spec` still subjects `env` entries to the allowlist.
- `keys` keeps ConfigMap `data` entries. A key that also appears in a workload `env` allowlist selects an
  effective environment name. For Deployment, StatefulSet, and DaemonSet templates, the collector retains
  only the ConfigMap keys that can supply that name, including keys renamed by a reference or prefix.
  Other entries select exact keys. The allowlist also applies when `fields` includes `data`.
- `args` keeps supported container subcommands. `collect` keeps the exact one-argument command.
  `run` keeps the subcommand and an absolute configuration path. The collector discards subsequent arguments.

Projection preserves `apiVersion`, `kind`, `metadata.name`, and `metadata.namespace` when present. It also preserves
`metadata.labels` on resources used as anchors with a label selector. The collector takes the union of projections for
all needs of a resource. Any need without a projection takes precedence and selects the whole object.
Even for whole objects, the collector and capture redactor replace nonempty strings at the spec paths in
[`embedded-config.json`](../internal/snapshot/embedded-config.json) with `present`. These include Alertmanager YAML,
inline VMAgent scrape configuration and ClickHouse configuration files. Empty strings stay empty.
Each rule sees this shared representation. The recorder applies the same projection after recording edits and
namespace selection.
When recording a scenario for envtest, include fields that its API server requires to admit the object, such as a
container's image on a pod.

The evaluator exposes a recorded `observedAt` as `input.observedAt` and a nonempty derived map as `input.derived`.
`--from-snapshot` uses the recorded observation time for evaluation and the result. For old dumps,
`input.observedAt` is undefined and the result uses replay time as before. Rules use the observation time with
recorded state timestamps for age comparisons. They must avoid `metadata.creationTimestamp`, which envtest assigns
when it creates the object. Test branches that depend on a recorded deletion timestamp with inline Rego inputs
because envtest cannot reproduce that timestamp.

The evaluator builds `input.kubernetes` from each rule's declared needs. Each entry has `outcome` and `items`.

| Read and declared scope | Rule input |
| --- | --- |
| Cluster-wide list and cluster-wide need | The list's outcome and items |
| Cluster-wide list and anchored need | The list's outcome and items in namespaces selected by the anchor |
| Forbidden or failed cluster-wide list with namespace reads and anchored need | The outcome and items from the selected namespace reads |
| Lists by namespace and anchored need | Items from the selected namespaces if every selected read is `ok`. Otherwise the worst selected outcome and an empty array |
| Readable anchor that selects no namespaces | `ok` with an empty array |
| Missing or unreadable anchor | `not_collected` with an empty array |

For lists by namespace, the order from worst to best is `failed`, `forbidden`, `unsupported`, `not_collected`, `ok`.
A missing selected read counts as `not_collected`. A read outside the rule's selected namespaces has no effect on
its input. A cluster-wide need backed only by namespace lists gives `not_collected`. A missing resource entry
also gives `not_collected` when the need requires a read.
An in-memory read with outcome `ok` and nil items counts as `failed` and contributes no items.

The collector also:

- requests up to 500 objects per page by default. Callers can supply a positive page size. If a request with a
  continue token returns HTTP 410, the collector discards the pages and starts the list again once. Within one
  attempt, all nonempty list resource versions must match, and every page must contain an `items` array. The list
  returns `failed` with an empty items array if either condition fails or pagination is interrupted;
- drops `metadata.managedFields` and annotations whose keys contain `last-applied`, then removes an empty annotations
  map;
- lists Secrets as metadata only (`PartialObjectMetadataList`). A check can use a registered extractor when it
  needs defined facts from a named Secret;
- accepts non-JSON list error bodies, including the plain text `404 page not found`. For bodies over 8,192 bytes it
  keeps a redacted prefix of the first line and marks the message as truncated.

Collected objects can hold credentials in fields such as a Deployment's environment variables, a ConfigMap's exporter
headers, or a custom log output's password. Rule evidence carries field paths and derived values such as pipeline
names or whether a field is set. `--dump-snapshot` writes the objects and derived facts kept in the snapshot,
including only metadata for listed Secrets. Treat the dump as sensitive. The collector keeps connection credentials out of the dump. The scenario
recorder limits fixtures to the declared reads and projections. It drops annotations whose keys contain
`last-applied`, which copy a whole earlier version of an object.

### Named Secret extractors

A rule declares `- derived: vmagentScrapeJobs` alongside its PlatformMonitoring and VMAgent list needs.
The registered need describes a `get` on `v1/secrets`. The namespace comes from each VMAgent controlled by a
PlatformMonitoring in the same namespace. The name is `vmagent-<VMAgent name>`, with `vmagent` for the legacy
VMAgent named `vmagent`. The registration supplies `vmagent-k8s` and `vmagent` to `fleet-manager rbac` as
the standard Secret names. Add a named grant for any other configuration Secret your installation uses.
A ClusterRole limits the names, and a Role can also limit the namespace. There is no Secret list dependency.

The collector reads each distinct Secret once after anchored lists. It decodes the `vmagent.yaml.gz` key, limits
the HTTP response to 2 MiB and the decompressed configuration to 16 MiB, and keeps only distinct job names.
Other fields and response or parser diagnostics are discarded. The snapshot stores the result in
`derived.vmagentScrapeJobs`. Its outer read describes whether ownership could be resolved, and its items describe
each agent and Secret by identity with their own `outcome`, `items`, and optional safe `error`.
If only some anchored agent lists succeed, the collector retains their results and records each unreadable
namespace as a limitation. A named GET returning 404 gives the agent record an `absent` outcome. Declared derived reads are available to
Rego through the same needs-scoped read view and evaluator enforcement as lists.


## 4. Rules

Rules follow ADR-0002.

Each check is a folder, `rules/checks/<check_id>/`, named by the check ID in lower case with an underscore:
`log_001` for LOG-001. The folder holds the rule, `rule.rego`, and the description for people, `check.md`. A variant
of [ADR-0005](adr/0005-rule-variants-by-component-version.md) adds `since_<release>/rule.rego` (see "Component
versions" below). The tests of a check are the recorded scenarios and their cases, not files in its folder
([ADR-0009](adr/0009-rule-cases-from-recordings.md); section 9, "Case tests"). The folder's name is the only place the
ID is written; the Rego package repeats it, because it follows the folder.

The Rego package of a rule or library file is its path under `rules/`, as the Regal linter's
`directory-package-mismatch` rule expects: `rules/checks/log_001/rule.rego` is `package checks.log_001`. A library file
`rules/lib/<name>.rego` is `package lib.<name>`, and its tests, `rules/lib/<name>_test.rego`, are
`package lib.<name>_test`: `rules/lib/kubernetes.rego` is `package lib.kubernetes`. The rule pack test checks both
conventions.

The rule's `# METADATA` block declares its list reads and derived facts. Each list uses a `resource` entry, and
each registered extractor uses a `derived` entry such as `derived: vmagentScrapeJobs`. The collector uses those
declarations to plan its reads.

```rego
# METADATA
# custom:
#   needs:
#     - resource: logging.netcracker.com/v1/loggingservices
package checks.log_001

import data.lib.kubernetes as k8s
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for("logging.netcracker.com/v1/loggingservices") if {
    not k8s.readable("logging.netcracker.com/v1/loggingservices")
}

# ... findings for the readable case
```

Use `derived: vmagentScrapeJobs` for the VMAgent configuration read. The extractor registration supplies
the backing resource and standard object names. The rule only declares the derived fact and its list dependencies.
Use `derived: profilingConfigs` with a `projection.keys` allowlist for Alloy and Beyla. The declared workload lists
provide namespaces and mounted ConfigMap names. Alloy may use the exact custom key selected by its command and mount.
The extractor reads each named ConfigMap and retains only parsed signal names and read outcomes.

For a direct named need, set `names` to a non-empty list of distinct DNS subdomain object names and set
`namespaces` to an anchor. A `resource` entry without `names` declares a list. The generated ClusterRole grants
`get` with `resourceNames` for direct named needs and registered extractors with fixed names. An extractor that
discovers names at runtime gets a resource-level `get` grant. An independent list need for the same resource gets
its own `list` rule. Kubernetes RBAC applies that union across API versions and does not
encode the anchor's namespace filter in a ClusterRole. The collector rejects direct named needs because it
implements named reads through registered extractors.

Each rule returns a cluster result with `status`, `value`, optional `reason` and `evidence`, and a list of
entries for a check whose scope is not `cluster`: `services` for a service-scoped check, `workloads` for a
workload-scoped one (section 5). The cluster result and each entry can declare a `reads` array containing the
resource keys from the rule's `needs` that its conclusion depends on. Omitted cluster `reads` means all declared
needs. An entry that omits `reads` inherits the cluster result's reads.

- An undefined result, an evaluation error, a timeout, or a malformed result gives `limitation` / `unknown`
  with a reason. The evaluator gives the same outcome if the cluster result or any entry returns a value absent
  from the catalog, a status that conflicts with that value, or a read key outside the rule's needs. A result is
  also malformed when it has a `services` or `workloads` field that its check's scope does not return, even an
  empty one, such as `workloads` from a service-scoped check or `services` from a cluster-scoped one, or when two
  workload entries name the same workload. Service entries are not checked for repeats: a Service that several
  monitors select has an entry for each.
- The evaluator checks each key in the verdict's `reads` against the rule's view of the snapshot. If the read is
  `forbidden`, `unsupported`, `failed`, or `not_collected`, the evaluator replaces a definite verdict with
  `limitation` / `unknown` and the read's reason. An entry keeps its identity. When enforcement changes an entry,
  the cluster summary uses the worst remaining status in the order `problem`, `limitation`, `ok`.
  A summary that changes to `limitation` uses `unknown` and the reason from the first entry with that status.
  A limitation from the cluster's own reads keeps its reason unless an entry still reports a problem.
  The evaluator records one rule defect per affected check and strips `reads` from the report.
- The shared library `data.lib.kubernetes` gives rules each read outcome and a `limitation_for` helper for rules
  to return their own limitation.
- The evaluator compiles the rule pack once. It removes every built-in with OPA's nondeterministic flag and
  enables strict built-in errors. Loading fails if a check's catalog lacks `unknown` with status `limitation`.
- Checks share a 25 s evaluation deadline, with a 10 s limit per check. The evaluator issues a limitation for
  each check it skips after the shared deadline expires. Each resource and declared scope is built and
  converted at most once per run. The evaluator checks the deadline between view construction, input
  conversion, rule evaluation, result encoding, validation, and decoding. A synchronous step can still run
  past the deadline. In a follow-up run with 200,000 small objects and 1 ms limits, the evaluator returned
  both timeout results at 405 ms, after the in-flight conversion finished.

The rule pack test runs each rule through the evaluator with all reads set to `forbidden`, `unsupported`, `failed`,
or `not_collected`, and with all reads set to `ok` without `items`. Each run must return a limitation without a rule
defect. The test also denies each initially readable need individually in every recorded scenario and every case
(section 9, "Case tests"). A cluster-only verdict must become a limitation or keep its original status and value
independently of the denied read. For a service-scoped check, the test applies that rule to each service verdict
and verifies the summary against the worst remaining entry. When a service entry depended on the denied read,
another entry for the same monitor can carry the limitation. A denied list that prevents service enumeration can
give a cluster limitation with no entries. A workload-scoped check gets the same test for each workload verdict.
A workload entry that depended on the denied read can disappear while the result reports a limitation, in the
cluster result or another entry, and a result with no workload entry left must be a limitation.

The binary builds the check catalog each time it loads the rules. The builder reads the section tree, the check
descriptions, and their rule sources from a single `fs.FS` rooted at `rules/`. It validates the catalog against schema
`0.3.0` before returning it, and validates every node of the section tree against the schema's node definition, a
node no check names included. The caller supplies the rule pack's ID and date (`YYYY-MM-DD`), so loading the same pack
with the same identity produces the same catalog.

The `rules` package exposes the shipped rule pack as an `fs.FS`. Rego test modules and scenario data stay outside
that filesystem. `--rules-dir`, a later feature, becomes a second `fs.FS` layered over the shipped one.

Helper functions in `rules/lib/` cover label selectors, YAML inside ConfigMaps, owner references, and the choice of
a served API version (see "API versions"). [T001](tasks/T001-rego-feasibility.md) found no check that needs
a custom built-in written in Go; one is added and registered with the evaluator only when a check cannot be written
without it.

### Writing rules

How to write a rule is in the check authoring skill,
[Writing a rule](../../.apm/skills/fleet-manager-add-check/references/rules.md). A rule reads what an operator did,
not how it decides: what the installation's object explicitly sets, and which objects the operator created for it
([ADR-0005](adr/0005-rule-variants-by-component-version.md), R1). See MON-050 in section 7.

### API versions

No current check reads a resource in more than one API version.

Rules follow [ADR-0005](adr/0005-rule-variants-by-component-version.md): a rule decides how to read from what the
cluster serves, not from a component version. A rule declares in `needs` every API version it knows of each resource it
reads, one entry per resource key. The function `served_version` of `rules/lib/kubernetes.rego` takes the keys of one
resource in the rule's order of preference and returns the first key whose read is not `unsupported`. The order is
newest first unless the rule prefers another, and then `check.md` gives the reason in the step that reads the resource.

The rule reads only the key `served_version` returns. A definite verdict lists only that key in the `reads` of its
cluster result and its service entries; a verdict without `reads` depends on every declared need, so the unserved
version would turn it into a limitation. With LOG-001 declaring `LoggingService` `v2` and `v1`, newest first:

| The cluster | `served_version` returns | LOG-001's result |
| --- | --- | --- |
| Serves `v1` only | the `v1` key | A verdict from `v1`, with `reads` naming the `v1` key |
| Serves `v2` only | the `v2` key | A verdict from `v2`, with `reads` naming the `v2` key |
| Serves both | the `v2` key | A verdict from `v2`; `v1` is not read |
| Serves neither | the `v2` key | `limitation_for` the `v2` key: the cluster does not serve it |
| Serves both, `v2` forbidden | the `v2` key | `limitation_for` the `v2` key: access denied; no fallback to `v1` |

A served version whose read is `forbidden`, `failed`, or `not_collected` stays the chosen one, and the rule reports
that limitation; an older version is read only when the newer one is not served. A result of `limitation_for` carries no
`reads`, and the evaluator keeps a limitation as the rule returned it.

Every declared version needs a recorded scenario that serves it, because the scenario coverage test requires a list of
every declared scope in at least one scenario (see "Recording a scenario"). A cluster that serves two versions at once
is tested by the Rego test of `served_version`, with its inputs written inline; no scenario records that state.

An anchored need names one anchor key (section 3). A rule cannot anchor on a resource it declares in several versions;
the task that adds the first such rule extends the `needs` syntax and the collector.

### Component versions

A check is split into variants bounded by component version only for a change that the cluster's contents do not show:
the same API version, the same fields, and the same objects created, with a different meaning. The reason goes into
`check.md`, in the step the difference affects, and the project owner approves the split
([ADR-0005](adr/0005-rule-variants-by-component-version.md), R3). No check has variants. The catalog builder rejects a
`since_*` folder with `<folder>: rule variants are not supported yet`; the first approved split builds what this
subsection describes.

A variant names its component and bounds in `# METADATA`:

```rego
# METADATA
# custom:
#   component: qubership-logging-operator
#   until: 15.0.0
```

A check with one variant has neither `since` nor `until`, and its rule is the folder's `rule.rego`. When a split is
approved, the variant that has no `until` gets `until: <release>`, and a new variant gets `since: <release>` in a
subfolder of its own, `since_<release>/rule.rego` with dots turned into underscores:
`rules/checks/log_002/since_15_0_0/rule.rego`, `package checks.log_002.since_15_0_0`. A variant needs its own package
because each variant defines `result`. All variants keep the check's one `check.md`, and every variant with bounds has
a scenario recorded on a version within them. A later split at 17.0.0 gives the 15.0.0 variant `until: 17.0.0` and adds
`since_17_0_0/rule.rego`. The evaluator then runs one variant per cluster:

| Version found | Variant that runs |
| --- | --- |
| `14.33.0` | `log_002` |
| `15.0.0-rc.1` | `log_002`: a prerelease sorts before its release |
| `15.0.0`, `16.4.2` | `log_002.since_15_0_0` |
| `17.0.0`, `v17.3.1` | `log_002.since_17_0_0`; the `v` prefix is ignored |
| None: tag `main` or `latest`, or a digest | None; a `limitation`, "component version not identified" |

A component's version is found by a library rule over the snapshot, one per component in `rules/lib/components.rego`,
written for a component when its first split is approved. The collector reads what that rule declares in its needs, as
for any other rule. The rule reads the `app.kubernetes.io/version` label of the operator Deployment first, then the
image tag of the operator container, chosen by name (`operator` in the logging operator's Deployment). It does not take
the first container, because a workload can start with a sidecar: the Fluent Bit DaemonSet's first container is
`configmap-reload`.

### Check descriptions

Every check has a description for people, `check.md` in the check's folder. A new description starts as a copy of
[templates/check-description.md](templates/check-description.md). Fleet Manager turns the description into the check's
catalog entry, and the report shows it as the check card.

The front matter rejects missing required fields, unknown fields, and duplicate fields or result values. The body
uses the three template headings in order. Each step has a consecutively numbered heading, one fenced Bash block,
and prose about its output. The catalog stores the step title without the heading's ordinal.

The `node` of a description names a leaf of the report's section tree, `rules/nodes.yaml`: roots, their areas,
groups, and components. The ID of a node other than a root is its parent's ID, a dot, and one more segment. The file
lists a parent before its children, and the report's section tree shows siblings in the file's order. The
catalog's `nodes` come from this file: the nodes that a check of the catalog names, and their ancestors, in the file's
order. A section with no implemented check is left out, so the report shows no empty sections.

The schema fixes the first two levels. The roots are the four signals, Monitoring, Logging, Profiling, and Tracing,
and Applications, which holds the checks of how applications and infrastructure components expose their telemetry
rather than of the monitoring stack. The areas are:

| Root | Areas, in report order |
| --- | --- |
| Monitoring | Health, Operators and exporters |
| Logging | Health, Logging |
| Profiling | Health, Qubership profiler, eBPF |
| Tracing | Health, Tracing |
| Applications | Metrics, Infrastructure components, Tracing, Profiling |

A check never sits on a root or an area. The health check of a signal sits on the one leaf of its Health area, such as
`monitoring.health.workloads`. Component checks usually leave workload readiness to the health check for their signal.
Dedicated exporter checks such as [MON-040](../rules/checks/mon_040/check.md) and
[MON-047](../rules/checks/mon_047/check.md) assess their own workloads. HLT-001 excludes these exporters.

Health checks attribute controllers to installations through controller references and component labels on controllers
or their pod templates. They use the controller's selector to inspect pods in its namespace. A pod that has no
selected controller can identify its own installation through labels or a controller reference. Completed standalone
pods are excluded from the health table.

Applications holds ServiceMonitor and PodMonitor wiring under Metrics, one component node per infrastructure
component, such as PostgreSQL, the application's tracing instrumentation and trace path under Tracing, and its profiler
agent and destination under Profiling.

`draft: true` marks a node that is not in the reviewed catalog, such as one prepared for a check that does not exist
yet. Like any other node, a draft node enters the catalog only when a check names it or a node below it. When a
reviewed check sits on a draft node, the check's change removes `draft` from the node and its ancestors.

The card answers three questions in order, and says each thing once:

| Layer | Question it answers | Source in the description | Catalog field |
| --- | --- | --- | --- |
| What it checks | What does this check tell me, and why does it matter? | `## What it checks` | `summary` |
| How to check it | Which read-only commands show the facts, and what does their output show? | `## How to check it`, one `###` per step | `steps[]`: `title`, `command`, `shows` |
| Result | Which output gives which value, and what does the value mean? | front matter `values[]` | `values[]`: `value`, `status`, `when`, `meaning` |
| Limits | What does the check not establish? | `## Limits` | `limits` |
| Automation | What exactly does the tool run? | `rule.rego` in the check's folder | `rule.file`, `rule.source` |

Rules for the text:

- **Explain what the output shows.** Describe which output gives each value once,
  in that value's `when`, which refers to the steps ("Step 2, line 1"). The rule's logic is not described a second
  time.
- **Every value the rule returns has a `when` and a `meaning`**, `unknown` included. The `when` of `unknown` names the
  general causes once for the whole check: a denied step, a resource type the cluster does not have, several
  installations.
- **A value is the conclusion only**, as short as possible: `monitor unselected`. Put supporting facts in the evidence.
- **Use read-only commands.** Run `fleet-manager collect` to repeat collection. Start each command on a new line.
  For `kubectl`, use fully qualified resource names (`loggingservices.logging.netcracker.com`).
  `-o jsonpath` prints only the fields the step needs. For repeated objects, print delimited records when fields can
  be absent. The report fills `<context>` from the selected run and `<namespace>` and `<name>` from the result's
  evidence. Other placeholders stay for the reader. Each filled value is
  quoted as one POSIX shell word, in single quotes with a single quote inside written as `'\''`, so a value with
  spaces or shell characters is pasted as one literal argument. These three placeholders therefore stand outside
  single and double quotes; the catalog builder rejects one inside quotes and names the description, the line, and
  the step.
- **Text fields are Markdown**: paragraphs, lists, inline code, bold, and links to `http` or `https` URLs. No raw
  HTML, images, or tables. The text fields are `summary`, `steps[].shows`, `limits`, `values[].when`, and
  `values[].meaning`. A soft line break becomes a space. Links use inline Markdown without titles or an
  angle-bracket URL. The catalog
  builder rejects other constructs and names the description and line. The report builds page elements from the
  parsed tree ([ADR-0007](adr/0007-own-markdown-subset-renderer.md)) and shows each command as written, with its
  placeholders filled.

In the card, the Result table marks the value this cluster got, and that row lists the evidence: the objects and fields
the rule read, as "object: field = value", with no conclusion attached. The evidence entries are the result's
`evidence` (section 5).

### Catalog entries

A check's catalog entry in schema `0.3.0` has these fields. The schema `0.2.0` fields that the description replaces,
`repository`, `chart`, `setting`, `valueType`, `expected`, the `evidence` and `rule` strings, `commands`, and
`document`, are gone.

| Field | Type | Source |
| --- | --- | --- |
| `id` | `LOG-001` | the folder's name |
| `node` | node ID | front matter `node` |
| `title` | string | front matter `title` |
| `scope` | `cluster`, `service`, or `workload` | front matter `scope` |
| `presence`, `draft` | boolean, optional | front matter, as in schema `0.2.0` |
| `summary` | text | `## What it checks` |
| `steps[]` | `title` string, `command` string, `shows` text | `## How to check it`, one `###` per step |
| `values[]` | `value` string, `status`, `when` text, `meaning` text | front matter `values` |
| `limits` | text | `## Limits` |
| `rule` | `file`: path under `rules/`, `source`: the file's content | `rule.rego` |
| `sources[]` | `text` string, `url` string that starts with `https://` | front matter `sources` |

A text field is the parsed Markdown of ADR-0007: a list of blocks.

- A block is a paragraph, `{"type": "paragraph", "content": [inline, ...]}`, or a list, `{"type": "list", "ordered":
  false, "items": [[block, ...], ...]}`. Each item of a list is a list of blocks, so a list can hold a nested list.
- An inline is `{"type": "text", "text": "..."}`, `{"type": "code", "text": "..."}`, `{"type": "bold", "content":
  [...]}`, or `{"type": "link", "href": "https://...", "content": [...]}`. `href` starts with `http://` or `https://`.
  A bold holds no bold, and a link holds no link.
- A text field, `content`, `items`, and each item are not empty, and neither is a `text` of `text` or `code`.

```json
[
  {"type": "paragraph", "content": [
    {"type": "text", "text": "Which log collectors the "},
    {"type": "code", "text": "LoggingService"},
    {"type": "text", "text": " asks the operator to install."}
  ]}
]
```

## 5. Result format

Each saved collection has a schema `0.3.0` `clusterResult` with the catalog identity, cluster identity, and one run.
The embedded catalog ID is `qubership-fleet-manager`. Update its date whenever a check, its description, or
`rules/nodes.yaml` changes. The cluster name defaults to the kubeconfig context. The `context` field is present even
when empty, as with token or in-cluster access. Node and namespace counts appear only for successful cluster-wide
lists of those resources. A successful empty list gives a count of zero.

Use `recorded` for a finding that reports an observed value, such as a configuration parameter or backend identity,
without grading it. This is a regular check outcome.

The top-level `services` array lists distinct Kubernetes Services from service-scoped checks, sorted by namespace
and name. It excludes empty names and infrastructure rows that identify installations. Those rows remain in the
individual check results. The `tools` array is empty in the MVP.

The caller supplies the run ID, outcome, start time, and observation time. Both times are written in UTC as RFC 3339.
The run's `collectorVersion` records the [program version](#version) of the `collect` executable. With
`--from-snapshot` it identifies the executable that replayed the snapshot. The schema accepts earlier runs that omit
the field. The run's `verificationTarget.context` gives the context to use for its verification commands.
`verificationTarget.explicitKubeconfig` records file selection with `--kubeconfig`. For live collections,
`verificationTarget.connection.kubeconfigFromEnv` records selection through `KUBECONFIG` when no file flag takes
precedence. The optional `flags` list names the supplied Kubernetes connection overrides, including impersonation,
without storing their values, file paths, or credentials. The connection also records in-cluster access and any
proxy environment variable names for the API endpoint. It distinguishes collections without a context from runs
whose context name could not be saved. An empty `connection` object records default access. Replay and older results
can omit `connection`. For an older saved result with a single run,
the renderer uses the context from that result's cluster metadata. In a file with several runs, a run without its
own verification target keeps the context placeholder. The run carries the evaluator's results keyed by check ID.
The run's `limitations` array contains sorted, distinct descriptions of unavailable reads. A failed list includes
the resource, its namespace where applicable, the outcome and any retained diagnostic. A failed named read includes
the object or its consuming workload and the extractor's outcome. Confirmed absence does not add a named-read limitation.
Rule defects stay in the check result's `reason` and the evaluator log. Services and limitations use empty arrays
when there are no entries. The builder returns the JSON Pointer for a schema violation. Writing validates the
document, writes a temporary file in the destination directory, and renames it over the destination. On Linux and macOS
a reader sees either the previous result or the complete new one; on Windows the rename is not guaranteed to be atomic.

For PRD US-2, a check result and each of its service and workload entries can carry an `evidence` list with the
Kubernetes resource and field behind the finding.

```json
{
  "status": "ok",
  "value": "FluentBit HA",
  "evidence": [
    {"resource": "logging.netcracker.com/v1/loggingservices", "namespace": "logging", "name": "logging-service",
     "field": "spec.fluentbit.aggregator.install", "value": true}
  ]
}
```

An evidence entry is what the rule read, in the form the rules' library writes it (`lib/kubernetes.rego`):

- `resource` is the snapshot key of the read, `<group>/<version>/<resource>`, or `<version>/<resource>` for the core
  group.
- `namespace` is empty for a cluster-scoped object.
- `field` names the field or fields read, and `value` is any JSON value. The report shows a string as it is and any
  other value as compact JSON.
- An entry with an empty `name` and `field` and the value `none` records that a complete read found no object of
  that resource in the namespace. An entry with an empty `name` takes no other form.
- An entry with a `name` and an empty `field` records that the object exists.

The second addition is for a service-scoped check such as MON-050. Each service entry also has `monitor`, the
`<namespace>/<name>` of the monitor the entry comes from. An empty `name` identifies a monitor-only entry. Only the
value `no selected service` confirms that a valid selector matched no Service; other verdicts of a monitor-only entry
describe the monitor, its conversion, or an unavailable read.

A workload-scoped check, such as the health check of a signal or a check of how application workloads export
their telemetry, returns one entry per workload under `workloads`. An entry names its workload by `namespace`,
`kind`, and `name`, all three required and non-empty, and carries `status`, `value`, and optional `reason` and
`evidence`, as a service entry does. The kind is `Deployment`, `StatefulSet`, or `DaemonSet`, or `Pod` for a pod
that none of them owns: a pod with no controller, or one whose controller is of another kind, such as a Job. A result
holds at most one entry per workload, and has service entries or workload entries, never both. The rule returns the worst entry's status and value as the cluster result, as MON-050 does; the report
builds the count of affected workloads from the entries.

In the `shared-lab` case `hlt_001-attribute-health-fixtures.yaml`, HLT-001 reports three unhealthy workloads.
This excerpt shows the first one. The reason names the container failure.

```json
{
  "status": "problem",
  "value": "unhealthy",
  "workloads": [
    {"namespace": "fm-health", "kind": "Deployment", "name": "crashing", "status": "problem",
     "value": "unhealthy",
     "reason": "0 of 1 desired pods are ready; pod crashing-6b9448c9cf-m74sl container crash: CrashLoopBackOff (233 restarts, last termination: Error); pod crashing-6b9448c9cf-m74sl is not ready (Running)"}
  ]
}
```

A run has no workload list of its own: the readiness of workloads is the result of a workload-scoped check.

The renderer carries every result's `evidence`, the `monitor` of a service entry, and the identity of a workload
entry into the report document. It fills a step's command placeholders from the evidence entry of the object that
step reads and shows the list in the check details. A placeholder with no evidence entry remains visible in the
report.

## 6. Renderer

`internal/render` reads result files and the regular `*.json` files directly inside each input directory. It checks
`schemaVersion` before validating each result against schema `0.3.0`. A version error names the file and both versions.
Evidence numbers retain their precision. The renderer groups results by `cluster.name`. The current run is the
`completed`, `partial`, or `interrupted` run with the latest non-null `observed` time. Its source file provides the
cluster metadata, services, tools, and catalog identity. If no run qualifies, the renderer uses the file with the
latest non-null `started` time across all runs. The first input in order wins ties or supplies the metadata when every
start time is null and no run qualifies. Runs follow input order. A duplicate run ID within a cluster is an error
that names both source files.

The report uses the embedded rules' catalog. A check missing from a run gets status `not_evaluated`, value
`not evaluated`, and a reason that names the catalog ID and date recorded in the source result. The renderer drops
results for checks absent from the embedded catalog and lists their IDs in a run limitation. It sets `generatedAt`
from the caller's clock. `collectionStart` is the earliest run start and `collectionEnd` is the latest run observation.
Each bound falls back to `generatedAt` when no run supplies it. `report.rendererVersion` records the program version
of the `render` executable. The assembled document is validated against the root of
[the report schema](../schema/fleet-report.schema.json).

The report shows the renderer version once, in the About panel that the ⓘ button at the right of the header opens. The
panel also gives the generation time, the check catalog ID and date, and the result schema version. On a cluster card
it names the run the card shows and the Fleet Manager version that collected that run. The panel closes on Escape,
which returns the focus to the button, and on a click outside it. The run selector, the run comparison, and the
expanded rows of the fleet table show several runs of one cluster side by side. There each run shows the version that
collected it only when the cluster's runs differ in collector version; in the fleet table the version goes under the
observation's age. A run that records no version counts as a version of its own. When every run of the cluster shares
one version, those places show none, and the About panel names it for the run on the card. An omitted version appears
as “—”.

Run comparisons use each evaluated check's status. For results with Service entries they match entries by monitor,
Service namespace, and Service name, then compare their status and value. Added or removed entries count as
differences. Entry order and the aggregate value chosen from tied Service entries have no effect. If neither result
has Service entries, the comparison uses the check's value. Results with workload entries are compared the same way,
with entries matched by namespace, kind, and name. The cluster card compares successive evaluated results in
observation order and shows the before and after verdicts of each changed Service or workload in the run where it
changed. Expanded fleet rows compare with the counted run.

The renderer takes HTML template bytes with exactly one
`<script id="report-data" type="application/json">null</script>` marker. It substitutes the report JSON produced by
`json.Marshal` and rejects any literal `<`, `>`, `&`, U+2028, or U+2029 in that JSON before substitution. For file output,
it writes HTML to a temporary file in the destination directory and renames it over the destination. The rename is
atomic on Unix only. `FromDocument` takes a complete report document instead of results, such as a test fixture
with its own catalog. It validates the document against the report schema and encodes it again, so the same escaping applies.

The production template is `web/report.html`, and package `web` embeds it in the binary. The report opens from disk
without network access: the template loads no script, style sheet, font, or image, and requests nothing. Its script
has two blocks. `<script id="report-model">` holds the functions that compute from the report document, such as
catalog indexing, run selection, and the fleet statistics, and uses no page API. `<script id="report-view">` reads the
document from the JSON block, builds the page with the model's functions, and inserts collected strings, including run
IDs, through `textContent`, `setAttribute`, or the template's escaping helper. An evidence number that a JavaScript
number cannot hold, such as an integer above 2^53, is shown with the document's digits in a browser that has
`JSON.rawJSON`, and rounded in one that does not.

The check card shows the parts of section 4 in its order, after what the cluster got. It builds the text fields from
their parsed trees with `createElement` and text nodes ([ADR-0007](adr/0007-own-markdown-subset-renderer.md)), and
makes a link only for an `http` or `https` URL, opened with `rel="noopener noreferrer"`. A service-scoped check always
has its Services section; a result with no Service entries, whose `services` field is then absent, says so there.
A workload-scoped check always has its Workloads section, a table of Workload, Result, and Details, and a result
with no workload entries says so there too. The table lists every entry that is not `ok`, worst first. The entries
that are `ok` are counted in one row, as `212 workloads ok`, so an application check that returns hundreds of entries
on a large cluster lists only those that need attention. That row's Show button lists the `ok` entries below it, and
the cards of the check on other runs and clusters list theirs too, until Hide counts them again.

The card shows a result with entries by its focused entry, the first service or workload entry with the result's
status, and by no entry when none has that status. The banner carries the reason of the result, or else of the
focused entry, and is labelled by the status of the result, which the focused entry shares, such as "Problem." or
"Limitation.".

The cluster card and its verification commands use the selected run's context and connection prerequisites.
A redirected collection retains the context that supplies its credentials when the name can be saved safely.
Verification commands for `fleet-manager collect` pass the recorded cluster name with `--cluster-name` so they
also work when no context points to the selected endpoint.
Replace `<context>` when the name is unavailable or redacted. For in-cluster collections, supply a verification
kubeconfig and context with equivalent cluster access and identity. If collection used no context, the command
omits the context flag. Restore the original
connection settings or prepare a verification kubeconfig with equivalent access. Restore the proxy environment values
when those placeholders appear. Supply the original file for `--kubeconfig` or the original ordered file
list for `KUBECONFIG` when the command includes those placeholders. Restore the named connection overrides, including
impersonation, in the kubeconfig or by replacing `'<connection-flags>'` with the flags each command supports.
If the run's connection settings are unavailable, confirm that your configuration uses the original cluster and
identity and add any required flags before running the command. For `kubectl`, set `tokenFile` on the kubeconfig user
for `--token-file` and `proxy-url` on the cluster for `--proxy-url`.

Where `<name>` names the object the command reads, as a positional argument or in a `metadata.name` field
selector, or does not occur, `<namespace>` and `<name>` come from the evidence entries with a name
whose resource the command reads, the resources being the first argument after `get`: the focused entry's evidence
if it has such entries, else the result's. A placeholder is filled only when all those entries agree on its value, so
a step that reads several objects keeps it for the reader. Where `<name>` stands elsewhere, as in the label selector
`kubernetes.io/service-name=<name>`, the command reads the objects of a Service, and both placeholders take the
namespace and name of the focused entry's Service; without a focused entry that names a Service they stay. The Copy
button copies the filled command and says when the browser copied nothing.

The fleet table chooses two runs of each cluster by their times, not by their order in the document. The latest attempt
is the run with the latest `started` time; a run that never started ranks after every run that did. The counted run is
the one the renderer takes as current: the `completed`, `partial`, or `interrupted` run with the latest non-null
`observed` time, or the latest attempt when no run qualifies. Times compare as the instants they name, to the nanosecond
the result keeps, whatever their UTC offset; of runs with equal times, the first listed wins. As in the renderer, a leap
second such as `23:59:60` follows every fraction of the second before it and precedes the next second, and it is shown
as the second before it. The outcome chip, the incomplete filter and total, and the outcome that the outcome sort and
the worst-state sort rank first come from the latest attempt. The cells, the age, the problem and limitation filters and
totals, the problem and limitation counts of the worst-state sort, the area, group, and check sorts, and the component
totals come from the counted run's observations; the Age sort orders by the same precise observation time as run
selection. Where the two runs differ, a short line under the cluster name gives the latest attempt's outcome: "Latest
attempt failed", "Latest attempt partial", "Latest attempt interrupted", "Latest attempt completed", or "Latest attempt
not started". The full note is that line's tooltip and what assistive technology reads in its place, as in "Latest
attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03 UTC.", or "Latest attempt did not
start; …" for an attempt whose outcome is `not_started`; an attempt with no start time gets no time. The short line does
not wrap, so the row is two lines tall; it widens the Cluster column only where it is longer than the column's other
lines, and the full note does not widen it. The card of a run the fleet does not count names the run it counts, as in
"The fleet counts the run started at 2026-12-07 07:00 UTC and observed at 2026-12-07 07:03 UTC. This run started
later."; it calls the run earlier or later only when both start times are known and differ. A run is named by its start
time, by "not started" when its outcome says it never started, and by "start unknown" when it has no start time
otherwise. A sort computes each cluster's key once and breaks ties by cluster name.

A check's fleet summary and value filter include both the cluster verdict and the entry verdicts. Each cluster counts
once per status and value. A cluster verdict alone adds no workload or Service. For a service-scoped check, a row
counts distinct Services, each identified by its cluster, namespace, and name, so a Service that two monitors select
counts once. A row counts monitor-only entries separately. Only the `no selected service` verdict describes them
as monitors without a Service. "Affected services" counts the distinct Services with a problem. A result
whose `services` array is empty counts as one without the field: its row shows "0 services", and selecting the row
keeps its cluster. The summary says "1 affected cluster" and "1 affected service" in the singular. For a
workload-scoped check, a row counts distinct workloads, each identified by its cluster, namespace, kind, and name,
as "70 workloads", and "Affected workloads" counts the distinct workloads with a problem.

The cluster card counts Services the same way. The row of a service-scoped problem says how many distinct Services have
the problem out of all the result's Services and names up to four, as "1 of 13 services: demo-app/demo", and counts
monitor-only entries with the problem apart: "1 monitor without a Service" when a valid selector matched no Service,
"1 monitor" otherwise. The Services section of a check card counts distinct Services in its heading, or reads "Services
and monitors" without a count when monitor-only entries other than `no selected service` are present, and lists one
row for each monitor and Service it selects. The card
counts workloads the same way: the row of a workload-scoped problem reads as "3 of 12 workloads: fm-health/crashing,
fm-health/never-ready, fm-health/unschedulable", names the first of them by kind, namespace, and name in its Where column, and the
Workloads section counts distinct workloads in its heading.

The fleet table's cell of a workload-scoped check, and its row in the card's All checks, show the worst workload:
the first entry with the result's status. When that status is not `ok`, the cell names the workload and counts the
distinct workloads that share the status, as "3 of 12 workloads: crashing unhealthy"; when it is `ok`, the cell
shows the entry's value. A result with no entry of its status, such as a limitation from a denied read, shows its own
value.

A component uses its presence checks, or all its checks if it has none. An exporter result sets `installed` to true
when it finds a matching workload and false when all relevant workload lists are readable and none matches.
A result without this field infers presence from As expected, Problem or Recorded, and absence from Disabled or
Not applicable. One positive result establishes presence. All results must indicate absence to establish absence.
Otherwise installation is unknown. "Present on" and a family's present count take only
present components; a family shows unknown installations apart, as "? 1 unknown", and its other limitations, such as
one on a secondary check of a present component, as a limitation count. With no present component, its cell's present
count says "No confirmed installations". A component's group cell and summary agree
with its presence: the component is in the "Not installed or not applicable" bucket only when it is absent, and an
unknown installation with no problem or limitation is in the "Not evaluated" bucket.

The cluster card's header is the cluster name. A run that did not complete adds its outcome, as "Collection partial",
"Collection interrupted", "Collection failed", or "Collection not started"; a completed run adds nothing. Below the
header the card names the kubeconfig context and the platform and Kubernetes version, each only when the result records
it, and the observation time of the run it shows, as "Data collected 2026-12-07 00:00 UTC", or "Data collected —" for a
run with no observation time. The card states its number of problems once, as the heading of its problems section, and
its numbers of limitations and unevaluated checks as the heading of the section that lists them. In All checks, each row
shows its status as an icon that names the status to assistive technology, followed by the value; the value of a
problem, a limitation, or a check not evaluated takes the color of its status.

One template serves both layouts. A document with one cluster opens as that cluster's card, and the card's "← All
clusters" link opens the fleet table with that cluster's one row. The URL marks this table with `view=fleet`, so a
reload keeps it, and Back and Forward move between it and the card. A document with more clusters opens as the fleet
table with no cluster selected. A document with no clusters shows "No results.", and the template itself, with `null`
in the JSON block, shows "No report data."

The fleet table's first header row names the roots in the section tree's order, each over the columns of its areas,
and each area has a column in every row. An area named like its root, such as Logging under Logging, is headed "All
checks" while it is the root's only area in the catalog, and by its name otherwise. The check navigator groups the
areas under the same roots. An area that holds more than one check shows the counts of its problems, limitations, and
unevaluated checks. An area that holds exactly one check shows that check's status and value instead, such as
"3 of 12 workloads: crashing unhealthy", or "not evaluated" when the run did not reach the check. The area's
column is that check's column: the header's tooltip names the check, the column sorts as the check does, a click on
the cell opens the check on the cluster card, and the check gets no column of its own. When the catalog has the health
checks of the four signals, the fleet table shows their results in four Health columns.

When the URL has no `cols` parameter, the fleet table shows every check that shares its area with another check as a
column if the catalog has at most 10 checks, drafts included, and none if it has more; the reader then picks columns
in the check navigator. With the current 49 checks, the table opens with area columns only.
An explicit `cols` parameter takes precedence. An empty value shows only the area columns.
The sole check of an area is left out of `cols` too, and the check navigator and the check's fleet
summary offer no column for it. The URL carries `cols` only while the columns differ from the default, so a saved URL
opens a report rendered again with a changed catalog with that catalog's default columns.

## 7. First checks

The [catalog](../rules/checks/) contains 49 checks. Four check workload health across the four signals.
The other 45 cover monitoring operators, exporters and UI routes (16), applications and infrastructure (17),
logging (7), tracing (3), and profiling (2). The table shows selected examples.

| Check | Report row | Reads | Values (status) |
| --- | --- | --- | --- |
| MON-001 | Monitoring / Operators and exporters / Logging Operator self-monitor | See below | See [card][mon-001] |
| MON-010 | Monitoring / Operators and exporters / Monitoring operator self-monitor | The operator `Deployment` and the `monitoring-operator` `PodMonitor` in the `PlatformMonitoring` namespace | present (`ok`); missing, selector mismatch (`problem`); unknown (`limitation`); not applicable (`not_applicable`) |
| MON-050 | Applications / Metrics / ServiceMonitor wiring | See below | See [card][mon-050] |
| MON-051 | Applications / Metrics / PodMonitor wiring | See below | See [card][mon-051] |
| SCR-001 | Monitoring / Operators and exporters / Generated scrape configuration | Generated VMAgent job list | configuration readable (`ok`); configuration missing (`problem`); unknown (`limitation`); not applicable (`not_applicable`) |
| LOG-001 | Logging / Logging / Installed collectors | `LoggingService` spec install flags | FluentD, FluentBit, FluentBit HA, FluentD; FluentBit, FluentD; FluentBit HA (`ok`); none (`problem`); unknown (`limitation`) |
| LOG-002 | Logging / Logging / Standard container log input | `LoggingService` `containerLogging` flags of the installed collectors; container runtime from `Node.status.nodeInfo` | Configured (`ok`); Not configured (`disabled`); Partly configured (`recorded`); unknown (`limitation`); not applicable (`not_applicable`) |

[mon-001]: ../rules/checks/mon_001/check.md
[mon-050]: ../rules/checks/mon_050/check.md
[mon-051]: ../rules/checks/mon_051/check.md

MON-001 checks the Logging Operator Deployment's startup switch, its PodMonitor, the converted VMPodScrape, and the
ports of pods selected by the Deployment and each monitor. It uses the generated VMAgent job list to verify selection.

MON-050 looks up `serviceScrape/<namespace>/<name>/<index>` in the generated VMAgent job list. A matching job
establishes selection. The converted `VMServiceScrape` must reference the current ServiceMonitor by kind, name,
and UID. The rule reports matching Services even when ownership is stale. With a matching controller reference,
it also checks ports against Services and EndpointSlices. If every configuration is readable and the job is absent,
the monitor is unselected. If no job matches and any configuration is unavailable, the selection is unknown.

MON-050 declares the Namespace list for the cluster's namespace count in results. It does not use Namespace
labels in scrape selection.

MON-051 looks up `podScrape/<namespace>/<name>/<index>` in the same list. It verifies the converted `VMPodScrape`
controller reference against the current PodMonitor, then uses that scrape to find Pods and compare its endpoint
ports with their container ports. The service-scoped result uses one monitor-keyed entry per PodMonitor with an empty
Service name. The report displays these MON-051 entries under Monitors. Pod readiness is evaluated by health checks.

SCR-001 appears under Monitoring / Operators and exporters / Metrics backend. It reports the distinct job count
for each VMAgent configuration, a finding for a missing Secret, or a limitation for other unavailable reads.

MON-010 compares only `matchLabels` of the PodMonitor selector with the Deployment's Pod template labels, checks that
the PodMonitor's `namespaceSelector` selects the operator's namespace, and finds each endpoint's port by name, number,
or `targetPort` among the container ports. A selector that uses `matchExpressions` gives `unknown`.

LOG-002 in the MVP reads the `LoggingService` flag and the node container runtime. The catalog also asks to confirm the
input in the mounted collector configuration; that needs LOG-008 and is recorded as a limit of the MVP rule.

Run [`fleet-manager rbac`](#rbac) to print the ClusterRole for the rules built into your CLI.
See [the rule format](#4-rules) for the list and named Secret reads the rules declare.

## 8. Repository layout

```text
cmd/fleet-manager/        main: builds the Cobra root command
internal/cli/             commands: flags only, then calls the packages below
internal/buildversion/    executable version from the release tag or Go build metadata
internal/target/          connection flags, kubeconfig, token, in-cluster → rest.Config and cluster name
internal/collect/         API group version discovery, need scope validation, paginated reads, and snapshot assembly
internal/rbac/            Kubernetes access manifests from rule needs
internal/snapshot/        snapshot JSON, rule needs, merged read plan, and per-rule input
internal/scenario/        capture reader, scenario recorder, coverage checks, and case tests
internal/catalog/         builds and validates the catalog from the rule pack filesystem
internal/evaluate/        compiles Rego from fs.FS, evaluates scoped snapshots, enforces catalog and read outcomes
internal/result/          Go types for the schema, validation, atomic write
internal/render/          report document assembly, filling the HTML template
internal/fleet/           targets file, run directory, child processes (fleet step)
rules/                    embedded rule pack filesystem: nodes.yaml, lib/*.rego, check descriptions and rules
                          source-only: lib/*_test.rego
schema/                   embedded: fleet-report.schema.json
web/                      embedded: report.html, the report template
web/test/                 source-only: Playwright tests of the template, with package.json and its lockfile in web/
web/testdata/             source-only: report documents the template tests render
tools/capture/            script to record raw Kubernetes API responses
tools/scenario/           command to regenerate scenarios from raw captures
tools/report-fixture/     command to render report documents into HTML for the template tests
testdata/scenarios/       recorded clusters: objects, versions, coverage, expected results, and cases
testdata/scenarios/crds/  shared CRD sets for the recorded clusters
docs/                     project documents: PRD, architecture, design, ADRs, tasks, meetings
research/                 reference material behind decisions
```

## 9. Testing

Fleet Manager has two kinds of tests: unit tests, which start no Kubernetes API server, and scenario tests against
envtest ([ADR-0004](adr/0004-envtest-and-unit-tests.md)). None of them needs a running cluster. They run at five
levels:

| Level | Section |
| --- | --- |
| Go unit tests of the program's packages | "Unit tests" |
| Case tests: each check on the recorded scenarios and their cases, in memory | "Case tests" |
| Scenario replays on envtest | "Scenario tests on envtest" |
| Rego tests of the helper library in `rules/lib/` | "Unit tests" |
| Playwright tests of the report template (ADR-0008) | "Report template tests" |

Run these targets from `fleet-manager/`. Make installs the test tools and Kubernetes binaries under `bin/`.

| Target | Tests |
| --- | --- |
| `make unit-test` | Runs short tests (6m per package), plus race checks and a fixed scenario sample (3m per package). |
| `make rego-test` | Installs OPA v1.23.0. Runs OPA tests in `rules/lib/` and `internal/scenario/denials_test.rego` with the HLT-005, LOG-007, and MON-050 rule modules. |
| `make setup-envtest` | Installs the pinned tool that downloads Kubernetes binaries for envtest. |
| `make envtest` | Runs API server tests with Kubernetes 1.35.0 and a 16-minute timeout. |
| `make denial-matrix-full` | Runs all offline denials and checks omitted case denials against the recordings. |
| `make scenario-race-full` | Runs the entire scenario package under the race detector, including envtest (120m). |
| `make report` | Builds `bin/fleet-manager` and renders the saved `vm-backend` result to `bin/vm-backend.html`. |
| `make web-test` | Installs the pinned Playwright with `npm ci` in `web/` and runs the report template tests. Needs Node 22 or newer. |
| `make report-test` | Runs `make report`, then opens `bin/vm-backend.html` in a browser with the CLI report test. |
| `make web-browser` | Downloads the Chromium build of the pinned Playwright, which a local `web-test` run uses. |

The [Fleet Manager test workflow](../../.github/workflows/fleet-manager-tests.yaml) runs `unit-test`, `rego-test`,
`envtest`, and `web-test` in separate jobs. The unit and envtest jobs have overall limits of 15 and 20 minutes
respectively, including setup. The Report tests job runs `make report`, uploads `bin/vm-backend.html` as the
`vm-backend-report` artifact for five days, and then runs `make report-test`, so a report that fails in the browser can
still be downloaded. The workflow tests pull requests and pushes
to `main` that change the module or the workflow file. It also tests every push to `feat/fleet-manager-**`, so
stacked branches get checks before a pull request is opened. The Fleet Manager CI Gate reports the results and
passes when a successful change check skips the test jobs.

### Unit tests

| What | Tool | What it proves |
| --- | --- | --- |
| Rego helpers | `make rego-test` | Selectors, read outcomes, and preferred API versions with inline inputs |
| All reads unavailable | Go test over the rule pack | Every rule returns `limitation` without a rule defect for denied, unsupported, failed, or `not_collected` reads and for `ok` without `items`. The test uses each rule's declared needs. |
| Single denied read | Go test over the rule pack | Selected denials preserve independent verdicts or yield limitations. |
| Evaluator enforcement | Go test with synthetic rule packs | Compilation rejects each built-in OPA marks nondeterministic. The evaluator limits undefined, malformed, failing, and timed-out results, entries the check's scope does not return, and repeated workloads, and checks the declared reads of the cluster result and of service and workload entries. |
| Rule pack | Go test with the embedded rules | All shipped checks are in the catalog. The binary embeds every rule, description, and node tree and leaves out test files. Rego packages follow their paths. Scenario and case outputs cover all described values. Check folders contain only rule modules and descriptions. |
| Collector failures | Go test with a substituted HTTP transport | A 5xx, a timeout, a dropped connection, and a list cut off in the middle of its pages become the right read outcomes, and the reads that succeeded are kept |
| Empty lists | Go test with a substituted HTTP transport | A list with no items is written to the snapshot as `items: []`, not `null` or a missing field (section 3) |
| Renderer | Go test | A result renders; an incompatible `schemaVersion` fails with a clear error; collected text with `<script>` stays text, in a run ID too; a result without some catalog checks renders them as `not_evaluated` |
| Report template | Go test in `web/` | The template has exactly one `report-data` block and no reference to a remote script, style sheet, or other resource; every report document in `web/testdata` validates and fills the template; `single-cluster.json` equals the report assembled from the `vm-backend` scenario's `result.json` |
| Credentials | Go test | A planted token, certificate, and `user:pass@` URL appear in no result, snapshot, HTML, or log |

A failure envtest cannot produce (a 5xx, a timeout, a dropped connection, a list cut off before its last page) is tested
here, by substituting the transport. A denied read is simpler to test in a scenario, against envtest's own RBAC.

### Report template tests

`make web-test` runs two kinds of Playwright test from `web/test/`. Before them, it renders every document in
`web/testdata` with `go run ./tools/report-fixture` into `bin/web/reports/`, together with `workloads-large.json`,
which `web/test/workloads.mjs` generates into `bin/web/generated/`. `make report-test` runs one more browser
test, `cli-report.spec.mjs`, on the report the program renders; it reads the file from `FLEET_REPORT`, which the target
sets. Without `FLEET_REPORT`, as in `make web-test`, that test is skipped and says why. A `FLEET_REPORT` that names a
missing file skips it locally and fails the run when `CI` is set.

The model tests load the `report-model` block from `web/report.html` in a Node `node:vm` context. They check:

- Catalog ordering, service entries, and whether a component is present, absent, or unknown. Without a presence
  check, all its checks determine presence. The group bucket agrees with that result. A family reports limitations
  separately from unknown installations.
- Selection of the latest attempt and counted run when input is out of order or when start and observation order
  differ. Ordering also covers missing observations, differences of a tenth of a millisecond, UTC offsets that
  cross into year 10000, and observations around a leap second.
- The note when the selected runs differ, with or without a start time, and its short form for each latest-attempt
  outcome. A run the fleet does not count shows a banner. A run with no start time has a display name.
- Fleet summaries by status and value count distinct Services by namespace and cluster. They count monitors without
  a Service separately and treat an empty `services` array like an omitted one. The entries of one result also count
  distinct Services and count monitors without a Service separately.
- Fleet summaries of a workload-scoped check count distinct workloads by namespace, kind, name, and cluster, over the
  generated fixture's 300 and 250 entries, and the workloads with a problem. The entries of one result count a
  workload listed twice once, and a name in two namespaces or of two kinds twice. An empty `workloads` array is read
  as none. The value of a workload result names its first entry with the result's status and counts the workloads
  that share it, and run comparisons match workload entries by namespace, kind, and name.
- Platform text with a platform, a Kubernetes version, both, or neither. When comparing collectors, a missing
  version counts as a distinct value.
- Cluster sorting computes each key once and preserves the order of ties. Default columns cover catalogs with 10 and
  11 checks, and leave out the sole check of each area.
- Each area and check names its root, Applications included. An area that holds one check returns that check for its
  cell, and an area that holds two returns none.
- Rendering each type of text node with a fake document, filling placeholders, quoting shell arguments, showing the
  focused service entry, producing banner labels and evidence text, formatting ages, and escaping text. Evidence
  integers above 2^53 keep their digits through display.

The browser tests open fixture reports in Chromium from `file://`. They check that each report opens without page or
console errors and makes no request except for its own file. They cover these interactions:

- The fleet table shows every node and every check that shares its area as a column, including in the one-row table.
  The cluster card can select each run and open each of its checks. For a run that evaluated nothing, the card shows
  the reason.
- In `single-cluster.json`, each check card shows its sections in order. It displays the summary, step titles and
  output, values, limits, rule source, and source links from the catalog, marks the cluster's value, and lists its
  evidence. LOG-001 shows its evidence lines and MON-050 shows its service row and "Problem." banner. A service-scoped
  card with no Service entries says so. MON-010's PodMonitor command uses the recorded namespace and name.
  Copy writes every line of the displayed command and reports clipboard refusal.
- In `fleet.json`, stage-01 shows its failed latest attempt, its counted run's age, its place in the incomplete
  filter and total, and its ordering in the outcome sort and default worst-state sort. Its short note uses the
  full note with both run times for its tooltip and accessible name. The failed run's card names the counted run.
  At 1440 px, the note leaves the Cluster cell width unchanged. With a failed or interrupted latest attempt,
  stage-01's row is at most twice as tall as prod-eu-01's one-line row. The Age sort places a leap-second observation
  after the preceding second, and the report shows its minute. The row and card show an observation at the epoch
  and use "—" for a missing one.
- MON-050's not-applicable row shows 0 services for an empty `services` array and keeps stage-01 selected. The
  completed prod-us-02 run has no note. MON-050's summary counts a monitor without a Service separately. Its problem
  row and Services section show 13 distinct Services in vm-backend and 14 plus one monitor without a Service in
  prod-us-02. A summary affecting one cluster and one Service uses the singular.
- In `components.json`, a family cell reports unknown installations and limitations separately from present
  components. When none are present, it says "No confirmed installations". The family summary names the cluster
  affected by a problem. A run ID with markup remains an attribute value in every cell and button that carries it.
- `single-cluster.json` opens at its card. The "← All clusters" link opens a one-row table whose state survives
  reload and is restored by Back and Forward. `fleet.json` opens at the fleet table with no selection. When the URL
  omits `cols`, the one-row table shows no check columns, including after reload, because its catalog exceeds
  the 10-check limit. Explicitly selected check columns follow catalog order, including both MON-050 and MON-051
  in Applications / Metrics. The fleet table shows four check columns by default. A default URL saved from
  `fleet.json` shows all four
  checks in `components.json`, including the draft. An empty `cols` hides all check columns, and `cols=MON-020` shows
  only MON-020. In `tree.json`, `cols` that names MON-001 shows no column for it, the navigator offers it no checkbox,
  and its fleet summary no column button.
- The About panel of `single-cluster.json` shows the renderer version, generation time, catalog, schema, and card's
  run and collector. The renderer version appears only there. The fleet and empty reports list only the report's
  rows in About, with "—" for the renderer version missing from `empty.json`. Escape closes About and returns focus
  to its button. A click closes About only when it is outside the panel.
- prod-us-02's run selector, comparison, and expanded rows show each run's collector. About names the collector of
  the run on the card. exporters-mixed and dev-03 omit collector names in these views because each cluster's runs
  share one collector version.
- The vm-backend card shows collection time without an age. The prod-eu-01 card adds context, platform, and Kubernetes
  version. The cluster name's title in the fleet table includes this information. A completed run's card header shows
  only the cluster name. A partial or failed run adds its outcome. The vm-backend card states its problem count once
  in a heading. In All checks, problems and limitations show an icon with an accessible status name and the value.
- In `tree.json`, the fleet table names the four signals and then Applications over their area columns, each signal
  with Health first, and every row's area cells stand under the headers of their areas. Logging's second area is
  headed by its name. The check navigator lists the same roots. The cell of an area that holds one check shows that
  check's status and value, with the whole value in its tooltip, while an area with two checks shows its counts. The
  header of a one-check area names the check, its sort orders the clusters as the check's column does, and a click on
  its cell opens that check on the card.
- In `tree.json`, east-01's problems table labels MON-001 "Monitoring / Health / Workloads" and counts its two
  workloads with a problem among 14; in `fleet.json`, dev-03's labels LOG-001 "Logging / Collectors", by the name of
  the area's column. MON-001's All checks row shows the worst workload. Its card lists the two problems with their
  details and counts the 12 workloads that are `ok` in one row, whose Show button lists them and keeps the focus, and
  whose Hide button counts them again. After Show, west-02's MON-001 card, whose five workloads are all `ok`, lists
  them too. A card whose entries all have a problem has no count row. TRC-001's card says it has no workload entries.
  MON-001's fleet summary counts distinct workloads over both clusters. The cluster card ends with All checks.
- In the generated `workloads-large.json`, big-01's APT-001 cell shows "70 of 300 workloads" and the worst workload,
  with the whole value in its tooltip. Its problems table names the first four of the 70 workloads and an ellipsis.
  The card lists its 70 problems, then its 18 limitations, then `212 workloads ok`, and lists all 300 after Show. The
  fleet summary counts each cluster's workloads apart, 462 that are `ok` in two clusters.
- In `fleet.json`, the one-check Applications / Metrics cell of dev-03's interrupted run says "not evaluated". The card
  of the resumed run marks MON-050 as kept from the interrupted run, and LOG-001 not.
- A document with no clusters and the bare template show their respective empty states. The bare template has no
  About button. The report still renders and switches themes when storage access throws.

The test run by `make report-test` opens the report rendered from the `vm-backend` result. It checks for page and
console errors, requests beyond the report file, and the order of sections on every check card. It also checks that
About shows the renderer version from the document and the collector of each run.

The fixtures are `single-cluster.json`, generated from the `vm-backend` scenario; `fleet.json`, four clusters whose
runs are completed, partial, failed, interrupted, and not started, listed out of time order; `components.json`, a
catalog with component nodes, presence checks, and a secondary check of a component; `tree.json`, two clusters on a
catalog with the Health area of each signal and the Applications root, with areas that hold one check and an area that
holds two, whose four health checks are workload-scoped, with MON-001 on east-01 returning entries of all four kinds;
and `empty.json`, with no clusters. `workloads-large.json` is not committed: `web/test/workloads.mjs` builds it on
each run, with a workload-scoped application check that returns 300 entries on one cluster and 250 on another. The
fixtures generated from code use `v0.0.0-report-fixture` as their renderer version. After a rule or scenario change, regenerate
`single-cluster.json`.

```bash
go test ./web -run TestSingleClusterFixtureMatchesTheVMBackendScenario -update
```

Local runs use the Chromium build of the pinned Playwright; run `make web-browser` once, and again after a Playwright
update. With `CI` set, the tests use the Google Chrome that GitHub's Ubuntu runners have, so the CI job downloads no
browser.

### Scenario tests on envtest

Each scenario in `testdata/scenarios/<name>/` records the inputs and results of one replay. Cases are optional.

| File | Contents |
| --- | --- |
| `versions.yaml` | Hand-written `observedAt` and Kubernetes and component versions, capture directories and archive SHA-256 under `source`, shared CRD set under `crds`, and any omissions, denials, patches, or coverage waivers |
| `needs.json` | Generated index of present and absent scopes by resource key |
| `objects/<group>_<version>_<resource>.json` | Generated Kubernetes Lists with their objects and status. The group is empty for core resources, as in `_v1_namespaces.json`. |
| `expected/<CHECK-ID>.json` | Generated result of each check |
| `result.json` | Generated cluster result with one completed run, used as input to `render` |
| `cases/<check_id>-<situation>.yaml` | Hand-written cases derived from the scenario |

Each index entry has a `scope`. A present entry has `crd` (a path relative to `testdata/scenarios/` or `built-in`),
`captureScope` (`cluster` or `namespaces`), and `objectCount` for that scope. An absent entry has an `absent` reason
and may include `crd` if discovery resolved the resource before scope selection failed.

CRD definitions are shared under `testdata/scenarios/crds/<set>/`, one file per `<plural>.<group>`. The
`internal/scenario` test package starts one envtest in `TestMain` and reads the running API server version once.
Each replay checks that version against its `versions.yaml`. Scenarios run serially against the local
`kube-apiserver` and `etcd`, without a separate controller manager.

Before each replay, the harness reconciles the CRDs referenced by present reads, honours `omitCRDs`, and waits for
removed CRDs to disappear and installed CRDs to become `Established`. Discovery must serve every resource marked
present. The harness deletes and waits for the remaining objects of the declared resources, including Nodes, and
removes extra namespaces through `/finalize`. A focused test seeds an extra namespace with a finalizer and
checks that a GET after reset returns HTTP 404.

The loader creates the recorded namespaces and restores labels and annotations on existing ones. It then creates
objects in owner order, mapping recorded owner UIDs to server-assigned UIDs. References to owners outside the
recording keep their recorded UIDs. The loader strips object finalizers and restores recorded status through
`/status` where available. Patches in `versions.yaml` have already been applied by the recorder. Objects still have
to pass API validation under the recorded CRDs.

- **Service IPs.** The loader drops `spec.clusterIP` and `spec.clusterIPs` unless the Service is headless. Envtest
  allocates the other Service IPs from its own range. The fidelity comparison ignores allocated addresses and
  checks both IP fields of recorded headless Services, including their `None` values.
- **API server target.** The replay keeps envtest's `default/kubernetes` Service and its EndpointSlice. MON-050
  can evaluate that target with envtest's address and port.
- **API server ConfigMaps.** Reset and load leave two ConfigMaps in `kube-system` to the API server,
  `extension-apiserver-authentication` and `kube-apiserver-legacy-service-account-token-tracking`.
  The server can recreate the tracking ConfigMap while reset waits for the list to empty. Fidelity checks
  each recorded server ConfigMap by name and ignores its contents.
- **Secrets.** For metadata-only recordings, the loader creates Secrets with empty data. A focused test loads a
  `PartialObjectMetadata` recording and reads back the Secret. For named Secret reads, the loader submits the
  VMAgent fixture as supplied and creates MongoDB Secrets with empty values for the recorded keys. Keep only
  scrape job names in the configuration stored in `scrape-secret.json`.
- **Fidelity.** The harness matches objects by resource, namespace, and name. It excludes server metadata,
  stripped finalizers, the contents of the API server's Service and EndpointSlice, and Secret `type`. It keeps
  recorded Node taints and ignores an appended `node.kubernetes.io/not-ready:NoSchedule` taint if admission
  added it. The recorder already removes empty annotation maps. The harness compares JSON with a comparator that
  preserves number precision (`internal/jsondiff`). Fidelity errors show the path and both values, with
  `<absent>` for a missing key and `null` for JSON null. Scoped lists cover deployments, podmonitors, and
  vmsingles. The harness projects ConfigMaps before comparison.
- **Access and pagination.** `collect.Run` uses pages of ten and the harness checks continuation requests for
  the large Service and EndpointSlice lists. A restricted scenario grants its impersonated user `get` and
  `list` on current needs except those listed in `identity.deny`. The username is derived from the scenario
  name so the denial messages are reproducible. An admin list verifies denied objects and objects outside anchored
  reads.
- **Read outcomes.** A read can be `unsupported` for an indexed absence and `forbidden` for a declared denial.
  The harness fails if a read disagrees with the scenario. An uncovered scope must resolve to an unavailable
  read. If envtest still serves a waived resource, the replay needs an explicit denial to prevent an empty
  successful read from standing in for missing data.
- **Versions.** Add a scenario for a new set of component versions, a new API version of a resource the rules read,
  or a new Kubernetes version, and retain scenarios for supported versions. A case does not stand in for a scenario.

The harness evaluates the embedded rules and validates each result before comparing it with `expected/`. It sends each
case operation to the API server in order (see "Case tests"). It builds, validates,
and compares `result.json` with the scenario name as both the cluster name and run
ID, an empty context, `v0.0.0-scenario` as the collector version, and `2026-12-07T00:00:00Z` as both synthetic
run timestamps for report fixtures. Rule evaluation uses `observedAt` from `versions.yaml` for scenarios and cases.
Run this command to regenerate the files after a rule or recording change.

```bash
go test ./internal/scenario -run TestScenarios -update
```

The update writes both sets of files only after every selected replay loads, passes fidelity checks, and produces
valid results. Review the diff before committing. The coverage test checks that each catalog check has a file in
`expected/`, every file there matches a catalog check and is a valid result, and the results in `result.json` agree
with `expected/`.

`make envtest` runs the recording replays, case admission controls, and replay controls that use the API server.
Add new server-backed top-level tests to the selection in the Makefile and skip them in Go short mode.
`go test ./...` runs the server-backed and offline tests together. Envtest uses binaries in
`KUBEBUILDER_ASSETS` when set. The default directory
is `~/.local/share/kubebuilder-envtest/k8s/1.35.0-<os>-<arch>`. If the binaries are missing, the test fails with
the installation command, `setup-envtest use 1.35.0`. Set `KUBEBUILDER_ASSETS` to the installed path for a custom
location. A version mismatch reports the version in `versions.yaml` and the running server version.
`go test -short ./...` skips envtest and runs the coverage and unit tests.

On the Linux development VM, one run of all four scenarios took 30.4 seconds, including 5.0 seconds of startup.
Reset took 1.2–10.9 seconds per scenario, loading took 1.1–1.6 seconds, and collection and evaluation took 61–105 ms
and 14–34 ms respectively. The sampled peak RSS across the Go test, API server, and etcd was 743 MiB.

### Recording a scenario

Run [`capture.sh`](../tools/capture/capture.sh) from the module root with a new output directory for each variant of
the kind cluster in the [T002 lab report](../research/test-cluster/README.md). Use a new directory for retries too.
A failed run exits nonzero and can leave a partial capture. Set `KCTX` to select the Kubernetes context. The default
is `kind-fleet-manager`. The script requires Bash, kubectl, cURL, jq, Python 3, and GNU timeout
(`timeout` or `gtimeout`). Install PyYAML for capture and the recording guard.

| Variable | Default | Scope |
| --- | --- | --- |
| `CAPTURE_REQUEST_TIMEOUT` | 10 seconds | Each kubectl or cURL request. Minimum 0.001 seconds. |
| `CAPTURE_PROXY_TIMEOUT` | 4 seconds | The whole proxy readiness wait, including its last request. |

Both deadlines accept fractional seconds. A timed-out kubectl process has up to 1 second to exit before termination.

The capture reads ConfigMaps in every listed namespace. Secret lists contain metadata. For an administrator capture of
the lab, the capture reads each VMAgent's corresponding configuration Secret and retains only scrape job names in
`data["vmagent.yaml.gz"]`. The gzip payload contains `scrape_configs` entries with only `job_name`. The raw Secret
body stays in the capture pipeline and is never written to a file.

The capture redactor runs before each response is saved. It retains Secret keys and substitutes
`__REDACTED__` for their values, removes Secret annotations that contain a previous Secret configuration, and redacts
credential fields in ConfigMaps and embedded configuration. It discards settings containing Redis or Sentinel
authentication directives, Redis ACL user rules, or kubeconfig user lists. The validated VMAgent projection, Secret
references, service and port settings, and pipeline configuration remain available to the recorder. Never archive the
capture working files.

Run `python3 tools/capture/redact-recording.py check <capture-directory-or-archive>` before distributing a capture.
For old archives, `redact-recording.py unpack <archive> <new-capture-directory>` rewrites the response files with the
same redactor. Create a new archive from that directory and run the guard on it before replacing its SHA-256 pin.
The guard accepts Kubernetes JSON and the fixed `404 page not found` response emitted for an unavailable API.
It rejects unexpected archive members. The Go unit suite checks JSON, YAML, and capture archives under `testdata/`.

Keep the raw captures outside Git and archive them together. In `versions.yaml`, set `source.capture` to the input
capture directory within the archive and `source.archiveSHA256` to the archive's SHA-256. Set `observedAt` to the
recorded observation time in RFC 3339 format. Replay and case tests require this field. If the scenario uses a
separate source for CRDs and discovery, set `source.crds` to that directory. The T002 scenarios share `crds`.
Both `denied` and `no-crd` replay `vm-backend`. The first applies `identity.deny`, and the second applies `omitCRDs`.
`FLEET_MANAGER_CAPTURES` points to the parent directory of the extracted capture variants.

```bash
go run ./tools/scenario -capture "$FLEET_MANAGER_CAPTURES" -all
```

Use `-scenario <name>` in place of `-all` to regenerate one scenario. If a recorded CRD differs from the shared
definition, single-scenario regeneration stops before writing. Run `-all` to check the sources together. Use `-all`
after removing a need or scenario to prune unused shared CRD files. The recorder reads the current rules' `needs`
and retains those lists and the namespaces. It applies patches before selecting anchor namespaces and combines
lists by namespace only within each declared scope. It retains the CRDs for the selected resources and drops
their schema descriptions.
Generated JSON has sorted keys. Lists sort objects by namespace and name.

A capture that lists several served versions of a CRD records each version's list. Envtest seeds the
object through the recorded storage version when available, then lists it through each declared version.
When a project's recorded projection omits required CRD fields, `projectCRDSchema: true` in
`versions.yaml` drops those requirements from the replay CRD. The schema still validates the
retained fields. The recorder also keeps the StatefulSet claim template fields needed to admit its
projected volume mounts. These replay fields are outside the collector's projection.

The recorder drops `resourceVersion`, `creationTimestamp`, `selfLink`, and `managedFields` from
the metadata of objects and CRDs. It removes annotation keys containing `last-applied` and drops an empty
annotation map.
It keeps `uid` for owner reference remapping at load time and preserves projected controller `generation`
for workload health. If the recorded controller had yet to observe a change, replay leaves its observed
generation unset to retain that state after the API server assigns a new generation.

Discovery distinguishes a resource the cluster did not serve from a served resource with a missing list.
An unknown capture filename stops regeneration. A response body that is not JSON marks that read as failed,
names the file, and leaves other reads available. A missing or too narrow list for a served resource requires a
new capture. An older version set can carry a reviewed `uncovered` entry with its `resource` and `reason`.

`go test -short ./tools/scenario ./internal/scenario` checks scenario coverage without envtest: the recorded lists,
object counts for each scope, and referenced CRD files. Missing coverage and stale entries name the scenario,
resource, scope, applicable checks, and recorder command. An omission, unserved API, or reviewed waiver accounts for
the scope in that scenario. Every declared scope must have a list in at least one scenario; if all scenarios lack
coverage, the error lists them. The tests also require one expected file per catalog check in each scenario.

### Case tests

A case describes one situation as a change to a recorded scenario. It is a YAML file in
`testdata/scenarios/<scenario>/cases/`, named `<check_id>-<situation>.yaml` after the check it was written for, and its
scenario is the folder it is in. This case in `testdata/scenarios/vm-backend/cases/mon_010-no-podmonitor.yaml` removes
the monitoring operator's PodMonitor:

```yaml
change: The operator has no PodMonitor.
why: Installing the monitoring chart with monitoringOperator.podMonitor.install set to false creates no PodMonitor.
edits:
  - object:
      resource: monitoring.coreos.com/v1/podmonitors
      namespace: monitoring
      name: monitoring-operator
    delete: true
expect:
  MON-010:
    status: problem
    value: missing
```

A case has these fields, with at least one of `edits`, `deny`, `omitCRDs`, `scrapeSecret`, and `addScrapeJobs`:

- `change`, required: the change to the scenario, in one sentence.
- `why`, required: where the situation happens in real life, such as a chart value, a line of operator code, an
  incident, or a break reproduced on kind. The test fails when `why` is missing or empty.
- `edits`: changes to objects, applied in order.
- `deny`: resource keys whose reads become `forbidden`, as `identity.deny` makes them in `versions.yaml`.
- `omitCRDs`: CRD names, `<plural>.<group>`, whose resources become `unsupported` with no objects, as `omitCRDs` makes
  them in `versions.yaml`.
- `scrapeSecret`: simulated read outcome for the named VMAgent scrape configuration. Use `absent`, `forbidden`,
  `malformed`, or `empty` to replace the scenario's recorded outcome.
- `addScrapeJobs`: map a VMAgent's `namespace/name` to synthetic job names, such as `serviceScrape/monitoring/ssl-exporter/0`.
  The case harness appends these names to an existing readable VMAgent fact after extraction. Use distinct job names.
- `expect`, required: the result of every check the case changes (see "Comparing results" below).

Each item of `edits` changes one object:

- `object` (`resource`, `namespace`, `name`) with `patch`, a list of JSON patch operations, patches a recorded object.
- `object` with `delete: true` deletes a recorded object.
- `object` with only `resource`, and `add`, a whole object, adds an object; its namespace and name come from its
  `metadata`.

An item fails the test when it patches or deletes an object the scenario does not hold, adds one it already holds, or
names a resource that the scenario's `needs.json` does not list as present. A resource or API version the scenario
lacks needs a new scenario.

#### Building a case

For each case, the test:

1. Builds the scenario's snapshot in memory exactly as the scenario test replays it: each present scope is `ok` with
   its objects, the scenario's own `identity.deny` and `omitCRDs` apply, and each absence in `needs.json` gets the
   outcome the replay gives it (see "Read outcomes" under "Scenario tests on envtest").
2. Applies the case's `edits`, then its `deny` and `omitCRDs`.
3. Selects the anchored reads again from the edited anchors, as the collector would (section 3). An edit that moves
   an anchor into a namespace the scenario did not record fails the test; that situation needs a new scenario.
4. Runs the evaluator on the embedded rules. Any evaluator defect, such as a malformed result or a `reads` key outside
   the rule's needs, fails the test even when the status and value match. The failure names the case file, the check,
   and the defect.
5. Compares the results with `expected/` and `expect`.

Built with no case, every scenario must give its own `expected/`. For `denied` this includes LOG-001's limitation for
the 403 on `loggingservices`. The in-memory test keeps the recorded `default/kubernetes` Service and EndpointSlice,
and envtest uses its own. Both give the same check results, so the comparison uses every Service entry.

For cases with edits, envtest applies the operations to the API server in order. The first case uses the
baseline loaded for the replay unless collection added RBAC objects among the resources replay manages.
Envtest restores the baseline before each subsequent case. It reuses the recording's API discovery unless
the preceding edits or the reset can affect CRDs or APIService objects.
Replay resets retain CRDs already installed from the same recording file at the same API resource version.
Seeding retained namespaces updates their recorded metadata or status when the server values differ.
Creates and updates use strict field validation. A status update follows the corresponding spec update so the server
validates status against the admitted spec. The rule evaluator uses the admitted objects and checks that their results
agree with the offline evaluation. After each case, the next baseline reset removes any added objects.
Run `make envtest` for admission and `make unit-test` for offline regression tests.

#### Comparing results

A check is changed by a case when its result differs from `expected/<CHECK-ID>.json` as the scenario test compares
them: both are decoded with `internal/jsondiff`, which keeps the precision of numbers, and compared as whole JSON
values, `reason` and `evidence` included. The test fails when a changed check is missing from `expect`, when a check
listed in `expect` is not changed, and when a listed check's result does not match its entry.

An entry of `expect` gives the `status` and `value` of the check's cluster result, and optionally `reasonContains`, a
text its `reason` must contain. For a service-scoped check, the entry lists under `services` every service entry the
case adds, changes, or removes. Each is identified by `namespace`, `name`, and `monitor` where the check has one. An
added or changed entry gives its `status` and `value`, and optionally `reasonContains`; a removed entry gives
`removed: true`. Every service entry not listed must equal its entry in `expected/`. For a workload-scoped check, the
entry lists under `workloads` every workload entry the case adds, changes, or removes, each identified by `namespace`,
`kind`, and `name`, with the same fields.

The HLT-001 part of `shared-lab/cases/hlt_001-attribute-health-fixtures.yaml` lists all three changed workloads.

```yaml
expect:
  HLT-001:
    status: problem
    value: unhealthy
    workloads:
      - namespace: fm-health
        kind: Deployment
        name: crashing
        status: problem
        value: unhealthy
        reasonContains: CrashLoopBackOff
      - namespace: fm-health
        kind: Pod
        name: never-ready
        status: problem
        value: unhealthy
        reasonContains: pod never-ready is not ready
      - namespace: fm-health
        kind: Pod
        name: unschedulable
        status: problem
        value: unhealthy
        reasonContains: didn't match Pod's node affinity/selector
```

`expect` is written by hand. `-update` rewrites the scenarios' `expected/`, not a case; after a rule change, review
each failing case and edit its `expect`.

#### Rule coverage

The rule coverage test runs the evaluator over every scenario and case with OPA's coverage tracer, the
`github.com/open-policy-agent/opa/v1/cover` package behind `opa test --coverage`. It adds up the lines evaluated in
each check's `rule.rego` and `since_<release>/rule.rego`. A line no run evaluates fails the test with its file and line.
Each case forwards the first coverage event at each source location to the shared OPA collector.
The same evaluations also verify that the recordings and cases return every described status/value pair.
The test leaves out only the `default result` line of each rule, which a run reaches only on a rule defect. Any other
line it reports needs a case, or is dead code to remove once it is shown to be unreachable.

A case whose `why` names no place where the situation happens outside the test is a corner case. A corner case is
added only with the project owner's approval.

`make unit-test` runs the case test and the coverage test without starting envtest. `go test -short ./internal/scenario`
runs them with the scenario coverage checks.

#### Single-read denials

`TestRulePackOneDeniedRead` denies every readable resource on each recording. In an authored case, it denies
readable resources declared by checks named in `expect` or whose results differ from the recording. It also keeps
a denial when a check can read the resource in the case and cannot read it in the recording. The legacy
`mongodbMonitorAuth` denial stays wherever readable because it reevaluates the full pack. The test also retains
specific case denials when the full matrix reveals a difference that appears only under denial. The selected
denials must cover every declared check-resource pair. Cases run in parallel within each recording, using Go's test
parallelism limit. The evaluator loads the embedded pack once per test process and reuses the prepared queries.

Run `make denial-matrix-full` before every pull request and after changing the collector, shared Rego libraries,
or denial selection. This offline target sets `FLEET_FULL_DENIAL_MATRIX=1`, runs every denial, and compares each
result returned for an omitted case denial with the result for the same check and denial on the recording.
A difference means the selection needs to keep that denial.

For a Kubernetes denial, the evaluator runs only checks that declare the changed read. Each query receives a view
of its own declared resources, and need validation requires each namespace anchor to be declared as a cluster-wide
read. The other queries therefore receive identical inputs, including the cluster, observation time, and derived
facts. The baseline evaluation converts reads to Rego input once per case. Denials reuse these converted inputs
except for the changed read and any namespace reads it anchors. A denial of a registered derived read runs the
checks that declare it because registered reads are excluded from legacy `input.derived`. A change visible through
legacy `input.derived` still runs the full pack. `make unit-test` runs the reduced matrix, the case comparisons,
and offline coverage. It then enables the race detector for the CLI, collector, evaluator,
schema, capture, and a sample of scenario tests. The scenario race pass includes three
`shared-lab` states (the recording, a workload rollout, and mounted profiling configs) and exercises concurrent
coverage tracing and the discovery test's HTTP handler. A race specific to an unsampled state or denial remains
outside that race pass.

Use `make scenario-race-full` to check all scenario tests for data races. It runs
`go test -race -count=1 -timeout 120m ./internal/scenario/...` with the same Kubernetes assets as `make envtest`.
The offline tests include the usual reduced denial matrix. Use `make denial-matrix-full` for exhaustive denials.
Running replay and admission alongside the offline tests exercises concurrent use of the shared evaluator.
The target is separate from `make unit-test`. The owner has yet to choose between running it before every
integration merge and running it nightly and before pull requests.

The server replay uses one isolated API server and applies each recording and its edits in order.
Fixture regeneration runs serially.

### Adding a check

The steps for adding a check, and the approvals they need, are in the
[Fleet Manager check authoring skill](../../.apm/skills/fleet-manager-add-check/SKILL.md). Run `apm install` and
`apm compile` from the repository root to deploy it and render the root agent instructions.
