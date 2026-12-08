# Fleet Manager low-level design

Status: draft for discussion, November 30, 2026.

This page details the design behind the [architecture](Architecture.md): the command line, cluster access, the
collector, the rule format, the result format, the renderer, the first checks, the repository layout, and the tests.
Decisions that were argued over are recorded in [docs/adr](adr/); this page applies them and cites them by
number. Everything else here is design and can change without a record.

## 1. Command line

### Command tree

The binary is called `fleet-manager`. The tree below is the full planned layout. The Phase column says when a command
or flag arrives; everything marked MVP is built first, and nothing later changes what an MVP command or flag means.

| Command | Purpose | Phase |
| --- | --- | --- |
| `collect` | Check one cluster and write its result JSON | MVP |
| `render` | Build one HTML report from result files | MVP |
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
| `--log-format` | `text` | `text` for a person, `json` for a log collector; diagnostics always go to stderr |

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

Checks one cluster and writes one result. A run that reaches the cluster writes a result even when every check ends
in a limitation.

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
| `--cluster-name` | the context name | Name of the cluster in the result and the report; required with a token or in-cluster | MVP |
| `-o`, `--output` | `<cluster-name>.json` | Result file; `-` writes to stdout | MVP |
| `--timeout` | `5m` | Collection deadline. See [the deadline and exit code contract](#what-collect-guarantees-an-orchestrator). | MVP |
| `--qps`, `--burst` | `20`, `40` | Request rate limit towards the API server | MVP |
| `--dump-snapshot` | off | Save the snapshot for fixtures and rule debugging. The file is sensitive because collected objects can contain credentials. See [section 3](#3-collector). | MVP |
| `--from-snapshot` | off | Evaluate the rules over a saved snapshot instead of a cluster; no cluster access | MVP |
| `--run-id` | generated | Identifier of the run this result belongs to; set by `fleet run` | Fleet |
| `--tools` | off | YAML file with tool endpoints for this cluster, used where they cannot be discovered (US-4) | Fleet |
| `--rules-dir` | off | Directory with rules and catalog entries layered over the embedded ones | Rule overrides |
| `--source-credentials` | off | File with credentials for tool data APIs such as Prometheus or VictoriaLogs | Phase 2 |

`--from-snapshot` makes rule work independent of a cluster: an agent writing a rule, a test, and
[T001](tasks/T001-rego-feasibility.md) all run the real evaluator over a file.
Replay uses the snapshot's cluster name unless `--cluster-name` is set. Its result has an empty kubeconfig context
and records the replay time. Replay ignores connection flags. Use `--dump-snapshot` with a live collection. Give the
snapshot and the result separate paths. If both paths resolve to the same file, `collect` exits with code 1 and reports
`result path "<result>" and snapshot path "<snapshot>" refer to the same file`.

`--timeout`, `--qps`, and `--burst` take positive values. The timeout starts after the rules are prepared, just before
discovery. After a discovery response other than HTTP 401, a read stopped by the deadline produces a `partial` result.
This includes a rate-limited read whose next request would start after the deadline.
The default result filename encodes `%`, `/`, and `\` in the cluster name as `%25`, `%2F`, and `%5C`.

Exit codes:

| Code | Meaning |
| --- | --- |
| `0` | A result was written. Problems and limitations inside it are data, not errors |
| `1` | No result: invalid flags, unreadable kubeconfig, output not writable |
| `2` | No result: the cluster was unreachable or refused authentication. `fleet run` records it as `failed` |

### `render`

Builds one self-contained HTML file from result files and directories.

```bash
fleet-manager render prod-eu-west-01.json -o report.html
fleet-manager render runs/2026-12-01/ --targets fleet.yaml -o fleet.html
```

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| positional | required | Result files or directories that contain them | MVP |
| `-o`, `--output` | `report.html` | HTML file | MVP |
| `--targets` | off | Targets file; a target that started and has no result is shown as `interrupted`, a target that never started as `not_started` (US-1 interim report) | Fleet |
| `--json` | off | Also write the combined report document, for other tools | When needed |

Exit code 0 means the HTML was written. Exit code 1 means the command could not write the report, for example
because a result could not be read or validated, or the destination was unwritable.

Several results for one cluster, such as a run and its resume, are grouped under that cluster. The newest run that
collected results is the current one, and the older runs stay available for comparison, as the prototype shows.
When a run qualifies as current, its source file supplies the cluster metadata. See [Renderer](#6-renderer) for the
fallback.

### `rbac`

Prints the objects a cluster administrator applies so that `collect` can read what the rules need: a `ClusterRole`
built from the rules' declared resources, and, with `--service-account`, a `ServiceAccount`, a `ClusterRoleBinding`, and
a token `Secret` for central collection.

| Flag | Default | Meaning | Phase |
| --- | --- | --- | --- |
| `--name` | `fleet-manager-reader` | Name of the `ClusterRole` | MVP |
| `--service-account` | off | Also print a `ServiceAccount` with this name, its binding, and a token `Secret` | MVP |
| `--namespace` | `fleet-manager` | Namespace of the `ServiceAccount` | MVP |

### `fleet run` and `fleet status`

`fleet run` is the local orchestrator of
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

A targets filenames each cluster and how to reach it. The connection fields are the same as the `collect` flags:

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
  result, and "the file exists" means "the cluster is done".
- **No interaction.** It never prompts. Diagnostics go to stderr, the result only to the output.
- **Collection deadline.** `--timeout` limits discovery and reads. If discovery receives no response, `collect` treats
  the cluster as unreachable and exits with code 2 without a result. Discovery with only HTTP 401 responses also
  exits with code 2. Once discovery receives a response other than HTTP 401, reads stopped by the deadline produce
  a result with outcome `partial`. An exec plugin can run past the deadline and delay either outcome.
  See [section 2](#2-cluster-access).
- **After collection.** The evaluator gives the checks a shared deadline of 25 s. Result validation, the snapshot
  dump, and the final write have no shared deadline. The orchestrator allows at least 30 s after the collection
  deadline before killing the process.
- **Run identity.** `--run-id` ties a result to its run, so `render` can group a run and its resume.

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
When no kubeconfig context is selected, set `--cluster-name` explicitly. An invalid target, such as a missing name,
an unreadable kubeconfig, or an unknown context, stops the command before collection with exit code 1.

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

The service account in a target cluster is created once from `fleet-manager rbac --service-account fleet-manager`. The
token comes either from the token `Secret` it prints, which does not expire, or from
`kubectl create token --duration`, which does. Token lifetime and rotation for central runs are part of the PRD's open
question on credential storage.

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

`collect.Run` requires a context with a deadline. The connection layer (`internal/target`) must also bound
credential acquisition and refresh, since client-go can run an exec plugin outside the request deadline.
The collector sets exec plugins to non-interactive mode on its copy of the connection configuration.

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
each namespace's read under its name. For example, a snapshot can hold these entries.

```json
{
  "snapshotVersion": 1,
  "cluster": "example",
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

A rule declares a cluster-wide need by giving only the resource key. A namespaced need adds
`namespaces: anchor:<resource>` with an optional `?labelSelector=<selector>` suffix. The selector uses Kubernetes
label selector syntax. The same rule must declare the anchor as a cluster-wide need, and each resource may appear
only once in a rule's needs. Only namespaced resources can have anchored needs. The collector validates each rule's
original needs against discovery (`APIResource.Namespaced`) before merging. If a rule anchors a served cluster-scoped
resource, the collector returns a rule-pack error naming the rule, resource, and anchor before starting any list.
A cluster-wide need for the same resource takes precedence when merging, so the scope check uses the original
declarations.

The collector merges needs by resource and lists them in two passes. The first pass lists each resource that any
rule needs cluster-wide, including the anchors. The second pass lists the remaining resources once per namespace
in the union of their anchors' namespaces, applying each anchor's label selector. An unreadable anchor contributes
no namespaces to the union, and reads for the other anchors continue. Requests list whole collections. Selectors
on anchors filter the objects in the shared cluster-wide list.

The evaluator builds `input.kubernetes` from each rule's declared needs. Each entry has `outcome` and `items`.

| Read and declared scope | Rule input |
| --- | --- |
| Cluster-wide list and cluster-wide need | The list's outcome and items |
| Cluster-wide list and anchored need | The list's outcome and items in namespaces selected by the anchor |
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
- reads Secrets as metadata only (`PartialObjectMetadataList`). A rule can see that a Secret exists. A check that
  needs its keys or data reports a limitation, as the catalog prescribes for LOG-008 and MON-060;
- accepts non-JSON error bodies, including the plain text `404 page not found`. For bodies over 8,192 bytes it
  keeps a bounded, redacted prefix of the first line and marks the message as truncated.

Collected objects can hold credentials in fields such as a Deployment's environment variables, a ConfigMap's exporter
headers, or a custom log output's password. Rule evidence carries field paths and derived values such as pipeline
names or whether a field is set. `--dump-snapshot` writes the objects as kept in the snapshot, including metadata only
for Secrets. Treat the dump as sensitive. The collector keeps connection credentials out of the dump. A test fixture
made from a dump keeps only the reads the rules declare and drops annotations whose keys contain `last-applied`,
which copy a whole earlier version of an object.

## 4. Rules

Rules follow ADR-0002.

Each check is a folder, `rules/checks/<check_id>/`, named by the check ID in lower case with an underscore:
`log_001` for LOG-001. The folder holds the rule, `rule.rego`; its tests, `rule_test.rego`; the description for people,
`check.md`; and the inputs of the tests, `testdata/<case>/data.json`. The folder's name is the only place the ID is
written; the Rego package repeats it, because it follows the folder.

The Rego package of a check's files is the folder's path under `rules/`, as the Regal linter's
`directory-package-mismatch` rule expects: `rules/checks/log_001/rule.rego` is `package checks.log_001`, and its tests
are `package checks.log_001_test`. A library file `rules/lib/<name>.rego` is `package lib.<name>`:
`rules/lib/kubernetes.rego` is `package lib.kubernetes`. The rule pack test checks both conventions. `opa test rules/`
sees a check's test inputs as `data.checks.log_001.testdata`.

The rule's `# METADATA` block declares the resources the rule needs; the collector and the `rbac` command read these
declarations.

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

Each rule returns a cluster result with `status`, `value`, optional `reason` and `evidence`, and, for a
service-scoped check, a list of service entries. The cluster result and each service entry can declare a `reads`
array containing the resource keys from the rule's `needs` that its conclusion depends on. Omitted cluster
`reads` means all declared needs. A service entry that omits `reads` inherits the cluster result's reads.

- An undefined result, an evaluation error, a timeout, or a malformed result gives `limitation` / `unknown`
  with a reason. The evaluator gives the same outcome if the cluster result or any service entry returns a
  value absent from the catalog, a status that conflicts with that value, or a read key outside the rule's needs.
- The evaluator checks each key in the verdict's `reads` against the rule's view of the snapshot. If the read is
  `forbidden`, `unsupported`, `failed`, or `not_collected`, the evaluator replaces a definite verdict with
  `limitation` / `unknown` and the read's reason. A service entry keeps its identity. When enforcement changes a
  service entry, the cluster summary uses the worst remaining status in the order `problem`, `limitation`, `ok`.
  A summary that changes to `limitation` uses `unknown` and the reason from the first entry with that status.
  A limitation from the cluster's own reads keeps its reason unless a service still reports a problem.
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
defect. The test also denies each initially readable need individually in every fixture. The changed result must
be a limitation or keep the original status and value with the denied key absent from the original result's reads.

The binary builds the check catalog each time it loads the rules. The builder reads the section tree, the check
descriptions, and their rule sources from a single `fs.FS` rooted at `rules/`. It validates the catalog against schema
`0.3.0` before returning it. The caller supplies the rule pack's ID and date (`YYYY-MM-DD`), so loading the same pack
with the same identity produces the same catalog.

The `rules` package exposes the shipped rule pack as an `fs.FS`. Test modules and fixtures are excluded from that
filesystem. `--rules-dir`, a later feature, becomes a second `fs.FS` layered over the shipped one.

Helper functions are Rego in `rules/lib/`: label selectors, YAML inside ConfigMaps, owner references, and component
versions. [T001](tasks/T001-rego-feasibility.md) found no check that needs a custom built-in written in Go; one is
added and registered with the evaluator only when a check cannot be written without it.

### Writing rules

- A fact several checks need, such as the installed log collectors or the active metrics backend, is computed once in
  a library under `rules/lib/` and read by those checks; a check does not read another check's result.
- A library function that answers yes or no returns `false` rather than no value (`else := false`). A function that
  returns no value silently skips every branch that calls it.
- A check that decides in steps writes them as one function with `else` branches in the order of the steps, so the
  first step that fails decides the result.
- A workload is tied to its installation through `ownerReferences` where the operator sets them, not through names an
  installation can change.

### Component versions

Rules follow [ADR-0005](adr/0005-rule-variants-by-component-version.md): a rule runs on every version of its
component until a release breaks it. A rule names its component in `# METADATA`:

```rego
# METADATA
# custom:
#   component: qubership-logging-operator
#   until: 15.0.0
```

A check with one variant has neither `since` nor `until`, and its rule is the folder's `rule.rego`. When a release
breaks the check, the variant that has no `until` gets `until: <release>`, and a new variant gets `since: <release>` in
a subfolder of its own, `since_<release>/rule.rego` with dots turned into underscores:
`rules/checks/log_002/since_15_0_0/rule.rego`, `package checks.log_002.since_15_0_0`. A variant needs its own package
because each variant defines `result`. All variants keep the check's one `check.md`.

How to find a component's version is written once per component, in `rules/lib/components.rego`, as Rego over the
snapshot, usually the image tag of the component's operator Deployment. The collector reads what it needs as for any
other rule, and the evaluator compares the version with the bounds of each variant.

### Check descriptions

Every check has a description for people, `check.md` in the check's folder. A new description starts as a copy of
[templates/check-description.md](templates/check-description.md). Fleet Manager turns the description into the check's
catalog entry, and the report shows it as the check card.

The front matter rejects missing required fields, unknown fields, and duplicate fields or result values. The body
uses the three template headings in order. Each step has a consecutively numbered heading, one fenced Bash command,
and prose about its output. The catalog stores the step title without the heading's ordinal.

The `node` of a description names a leaf of the report's section tree, `rules/nodes.yaml`: signals, their areas,
groups, and components. The ID of a node other than the four signals is its parent's ID, a dot, and one more segment.
The file lists a parent before its children, and the report's section tree shows siblings in the file's order. The
catalog's `nodes` come from this file: the nodes that a check of the catalog names, and their ancestors, in the file's
order. A section with no implemented check is left out, so the report shows no empty sections.

The card answers three questions in order, and says each thing once:

| Layer | Question it answers | Source in the description | Catalog field |
| --- | --- | --- | --- |
| What it checks | What does this check tell me, and why does it matter? | `## What it checks` | `summary` |
| How to check it | Which read-only commands show the facts, and what does their output show? | `## How to check it`, one `###` per step | `steps[]`: `title`, `command`, `shows` |
| Result | Which output gives which value, and what does the value mean? | front matter `values[]` | `values[]`: `value`, `status`, `when`, `meaning` |
| Limits | What does the check not establish? | `## Limits` | `limits` |
| Automation | What exactly does the tool run? | `rule.rego` in the check's folder | `rule.file`, `rule.source` |

Rules for the text:

- **One command per step, and the step says only what its output shows.** Which output gives which value is said once,
  in that value's `when`, which refers to the steps ("Step 2, line 1"). The rule's logic is not described a second
  time.
- **Every value the rule returns has a `when` and a `meaning`**, `unknown` included. The `when` of `unknown` names the
  general causes once for the whole check: a denied step, a resource type the cluster does not have, several
  installations.
- **A value is the conclusion only**, as short as possible: `Prometheus`, `VMAgent missing`. A value that glues facts
  together, such as `Prometheus requested; Prometheus CR materialized`, repeats its evidence.
- **Commands are read-only `kubectl`** with fully qualified resource names (`loggingservices.logging.netcracker.com`).
  `-o jsonpath` prints only the fields the step needs. For repeated objects, print delimited records when fields can
  be absent. The report fills `<context>`, `<namespace>`, and
  `<name>` from the cluster and the result's evidence; other placeholders stay for the reader. Each filled value is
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
| `scope` | `cluster` or `service` | front matter `scope` |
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

The top-level `services` array lists distinct namespace and name pairs from service-scoped checks, sorted by
namespace and name. Each entry requires a non-empty Service name. The `tools` array is empty in the MVP.

The caller supplies the run ID, outcome, start time, and observation time. Both times are written in UTC as RFC 3339.
The run's `collectorVersion` records the [program version](#version) of the `collect` executable. With
`--from-snapshot` it identifies the executable that replayed the snapshot. The schema accepts earlier runs that omit
the field. The run carries the evaluator's results keyed by check ID.
The run's `limitations` array contains a sorted, distinct line for each unavailable snapshot read. Each line names
the resource, the namespace for a namespace-scoped read, the outcome, and any diagnostic retained by the collector.
Rule defects stay in the check result's `reason` and the evaluator log. Services and limitations use empty arrays
when there are no entries. The builder returns the JSON Pointer for a schema violation. Writing validates the
document, writes a temporary file in the destination directory, and renames it over the destination. On Linux and macOS
a reader sees either the previous result or the complete new one; on Windows the rename is not guaranteed to be atomic.

For PRD US-2, a check result and each of its service entries can carry an `evidence` list with the Kubernetes
resource and field behind the finding.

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
- An entry with a `name` and an empty `field` records that the object exists; MON-020 gives it the value `exists`.

The second addition is for a service-scoped check such as MON-050. Each service entry also has `monitor`, the
`<namespace>/<name>` of the monitor the entry comes from. An entry with an empty `name` stands for a monitor that
selects no Service.

The renderer carries every result's `evidence`, and the `monitor` of a service entry, into the report document. It
fills a step's command placeholders from the evidence entry of the object that step reads and shows the list in the
check details. It never uses the prototype's sample names: a placeholder with no evidence entry stays for the reader.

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

The renderer takes HTML template bytes with exactly one
`<script id="report-data" type="application/json">null</script>` marker. It substitutes the report JSON produced by
`json.Marshal` and rejects any literal `<`, `>`, `&`, U+2028, or U+2029 in that JSON before substitution. It writes the
HTML to a temporary file in the destination directory and renames it over the destination. The rename is atomic on
Unix only. `FromDocument` takes a complete report document instead of results, such as a test fixture with its own
catalog. It validates the document against the report schema and encodes it again, so the same escaping applies.

The production template is `web/report.html`, and package `web` embeds it in the binary. The report opens from disk
without network access: the template loads no script, stylesheet, font, or image, and requests nothing. Its script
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

The card shows a service-scoped result by its focused service entry, the first entry with the result's status, and by
no entry when none has that status. The banner carries the reason of the result, or else of the focused entry, and is
labelled by the status of the result, which the focused entry shares, such as "Problem." or "Limitation.".

In a step's command, `<context>` is the cluster's context. Where `<name>` names the object the command reads
(`get <resource> <name>`), or does not occur, `<namespace>` and `<name>` come from the evidence entries with a name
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

A check's fleet summary has one row for each status and value as the result writes them. For a service-scoped check, a
row counts distinct Services, each identified by its cluster, namespace, and name, so a Service that two monitors select
counts once. An entry with an empty name is a monitor that selects no Service; the row counts it apart, as in "0
services · 1 monitor without a Service". "Affected services" counts the distinct Services with a problem. A result
whose `services` array is empty counts as one without the field: its row shows "0 services", and selecting the row
keeps its cluster. The summary says "1 affected cluster" and "1 affected service" in the singular.

The cluster card counts Services the same way. The row of a service-scoped problem says how many distinct Services have
the problem out of all the result's Services and names up to four, as "1 of 13 services: demo-app/demo", and counts a
monitor with the problem that selects no Service apart, as "1 monitor without a Service". The Services section of a
check card counts distinct Services in its heading and lists one row for each monitor and Service it selects.

A component is present on a cluster when one of its presence checks, or of its checks if it has none, is As expected, a
Problem, or Recorded. It is absent when every one of them is Disabled or Not applicable, and its installation is unknown
otherwise, as when a check is a Limitation or was not evaluated. "Present on" and a family's present count take only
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

When the URL has no `cols` parameter, the fleet table shows every check as a column if the catalog has at most 10
checks, drafts included, and none if it has more; the reader then picks columns in the check navigator. The bound lets
the MVP's 5 checks double before the default changes, and keeps a first open of a large catalog from laying out a column
per check. A `cols` in the URL wins, an empty one included, which shows only the area columns. The URL carries `cols`
only while the columns differ from the default, so a saved URL opens a report rendered again with a changed catalog with
that catalog's default columns.

## 7. First checks

The first five checks cover the metrics backend, scrape wiring, and log collector configuration.

| Check | Report row | Reads | Values (status) |
| --- | --- | --- | --- |
| MON-020 | Monitoring / Operators and exporters / Metrics backend: Requested and materialized backend | `PlatformMonitoring` spec; `Prometheus`, `VMAgent`, `VMSingle` CRs in its namespace | VictoriaMetrics, Prometheus (`ok`); VMAgent missing, VMSingle missing, Prometheus missing, no backend requested (`problem`); unknown (`limitation`); not applicable (`not_applicable`) |
| MON-010 | Monitoring / Operators and exporters / Monitoring operator: Self-monitor | The operator `Deployment` and the `monitoring-operator` `PodMonitor` in the `PlatformMonitoring` namespace | present (`ok`); missing, selector mismatch (`problem`); unknown (`limitation`); not applicable (`not_applicable`) |
| MON-050 | Monitoring / Operators and exporters / Application scrape wiring: ServiceMonitor wiring | `PlatformMonitoring`, the active `Prometheus` or `VMAgent` and its converted `VMServiceScrape` objects, `ServiceMonitor`, `Service`, `EndpointSlice`, and `Namespace` | selected and structurally wired (`ok`); monitor unselected, no selected service, named port missing, no ready endpoint (`problem`); unknown (`limitation`); not applicable (`not_applicable`) |
| LOG-001 | Logging / Collectors: Installed collectors | `LoggingService` spec install flags | FluentD, FluentBit, FluentBit HA, FluentD; FluentBit, FluentD; FluentBit HA (`ok`); none (`problem`); unknown (`limitation`) |
| LOG-002 | Logging / Inputs: Standard container log input | `LoggingService` `containerLogging` flags of the installed collectors; container runtime from `Node.status.nodeInfo` | Configured (`ok`); Not configured (`disabled`); Partly configured (`recorded`); unknown (`limitation`); not applicable (`not_applicable`) |

MON-010 compares only `matchLabels` of the PodMonitor selector with the Deployment's Pod template labels, checks that
the PodMonitor's `namespaceSelector` selects the operator's namespace, and finds each endpoint's port by name, number,
or `targetPort` among the container ports. A selector that uses `matchExpressions` gives `unknown`.

LOG-002 in the MVP reads the `LoggingService` flag and the node container runtime. The catalog also asks to confirm the
input in the mounted collector configuration; that needs LOG-008 and is recorded as a limit of the MVP rule.

The MVP `ClusterRole` grants `get` and `list` on the union of the five checks' declared needs. That union contains
`deployments.apps`, `endpointslices.discovery.k8s.io`, `loggingservices.logging.netcracker.com`, `namespaces`,
`nodes`, `platformmonitorings.monitoring.netcracker.com`, `podmonitors.monitoring.coreos.com`,
`prometheuses.monitoring.coreos.com`, `servicemonitors.monitoring.coreos.com`, `services`,
`vmagents.operator.victoriametrics.com`, `vmservicescrapes.operator.victoriametrics.com`, and
`vmsingles.operator.victoriametrics.com`.

## 8. Repository layout

```text
cmd/fleet-manager/        main: builds the Cobra root command
internal/cli/             commands: flags only, then calls the packages below
internal/buildversion/    executable version from the release tag or Go build metadata
internal/target/          connection flags, kubeconfig, token, in-cluster → rest.Config and cluster name
internal/collect/         API group version discovery, need scope validation, paginated reads, and snapshot assembly
internal/snapshot/        snapshot JSON, rule needs, merged read plan, and per-rule input
internal/scenario/        capture reader, scenario recorder, and coverage checks
internal/catalog/         builds and validates the catalog from the rule pack filesystem
internal/evaluate/        compiles Rego from fs.FS, evaluates scoped snapshots, enforces catalog and read outcomes
internal/result/          Go types for the schema, validation, atomic write
internal/render/          report document assembly, filling the HTML template
internal/fleet/           targets file, run directory, child processes (fleet step)
rules/                    embedded rule pack filesystem: nodes.yaml, lib/*.rego, check descriptions and rules
                          source-only: *_test.rego and testdata/
schema/                   embedded: fleet-report.schema.json
web/                      embedded: report.html, the report template
web/test/                 source-only: Playwright tests of the template, with package.json and its lockfile in web/
web/testdata/             source-only: report documents the template tests render
tools/capture/            script to record raw Kubernetes API responses
tools/scenario/           command to regenerate scenarios from raw captures
tools/report-fixture/     command to render report documents into HTML for the template tests
testdata/scenarios/       recorded clusters for envtest: objects, versions, coverage, expected results
testdata/scenarios/crds/  shared CRD sets for the recorded clusters
docs/                     project documents: PRD, architecture, design, ADRs, tasks, meetings
research/                 reference material behind decisions
prototype/                UI mockups of the report
```

## 9. Testing

Fleet Manager has two kinds of tests: unit tests, and scenario tests against envtest
([ADR-0004](adr/0004-envtest-and-unit-tests.md)). The report template's JavaScript is tested with Playwright
([ADR-0008](adr/0008-playwright-for-report-tests.md)), in Node for its model and in a browser for the page. None of
them needs a running cluster.

Run these targets from `fleet-manager/`. Make installs the test tools and Kubernetes binaries under `bin/`.

| Target | Tests |
| --- | --- |
| `make unit-test` | Runs all Go packages in short mode with the race detector. |
| `make rego-test` | Installs OPA v1.23.0 and runs `opa test rules/`. |
| `make setup-envtest` | Installs the pinned tool that downloads Kubernetes binaries for envtest. |
| `make envtest` | Runs the scenario package with `KUBEBUILDER_ASSETS` set to the Kubernetes 1.35.0 binaries. |
| `make report` | Builds `bin/fleet-manager` and renders the saved `vm-backend` result to `bin/vm-backend.html`. |
| `make web-test` | Installs the pinned Playwright with `npm ci` in `web/` and runs the report template tests. Needs Node 22 or newer. |
| `make report-test` | Runs `make report`, then opens `bin/vm-backend.html` in a browser with the CLI report test. |
| `make web-browser` | Downloads the Chromium build of the pinned Playwright, which a local `web-test` run uses. |

The [Fleet Manager test workflow](../../.github/workflows/fleet-manager-tests.yaml) runs `unit-test`, `rego-test`,
`envtest`, and `web-test` in separate jobs. The Report tests job also runs `make report`, uploads `bin/vm-backend.html`
as the `vm-backend-report` artifact for five days, and then runs `make report-test`, so a report that fails in the
browser can still be downloaded. The workflow tests pull requests and pushes
to `main` that change the module or the workflow file. It also tests every push to `feat/fleet-manager-**`, so
stacked branches get checks before a pull request is opened. The Fleet Manager CI Gate reports the results and
passes when a successful change check skips the test jobs.

### Unit tests

| What | Tool | What it proves |
| --- | --- | --- |
| Each rule | `opa test rules/` | Every value of the check, from snapshot inputs, including denied and unsupported reads |
| All reads unavailable | Go test over the rule pack | Every rule returns `limitation` without a rule defect for denied, unsupported, failed, or `not_collected` reads and for `ok` without `items`. The test uses each rule's declared needs. |
| Single denied read | Go test over the rule pack | Denying a read in each fixture yields a limitation or preserves the verdict when the original result did not declare that read. |
| Evaluator enforcement | Go test with synthetic rule packs | Compilation rejects each built-in OPA marks nondeterministic. The evaluator limits undefined, malformed, failing, and timed-out results and checks the declared reads of the cluster result and service entries. |
| Rule pack | Go test with the embedded rules | All five checks are in the catalog. The binary embeds every rule, description, and node tree and leaves out test files. Rego packages follow their paths. Fixture outputs validate against the result schema and cover all described values. |
| Collector failures | Go test with a substituted HTTP transport | A 5xx, a timeout, a dropped connection, and a list cut off in the middle of its pages become the right read outcomes, and the reads that succeeded are kept |
| Empty lists | Go test with a substituted HTTP transport | A list with no items is written to the snapshot as `items: []`, not `null` or a missing field (section 3) |
| Renderer | Go test | A result renders; an incompatible `schemaVersion` fails with a clear error; collected text with `<script>` stays text, in a run ID too; a result without some catalog checks renders them as `not_evaluated` |
| Report template | Go test in `web/` | The template has exactly one `report-data` block and no reference to a remote script, stylesheet, or other resource; every report document in `web/testdata` validates and fills the template; `single-cluster.json` equals the report assembled from the `vm-backend` scenario's `result.json` |
| Credentials | Go test | A planted token, certificate, and `user:pass@` URL appear in no result, snapshot, HTML, or log |

A failure envtest cannot produce (a 5xx, a timeout, a dropped connection, a list cut off before its last page) is tested
here, by substituting the transport. A denied read is simpler to test in a scenario, against envtest's own RBAC.

### Report template tests

`make web-test` runs two kinds of Playwright test from `web/test/`. Before them, it renders every document in
`web/testdata` with `go run ./tools/report-fixture` into `bin/web/reports/`. `make report-test` runs one more browser
test, `cli-report.spec.mjs`, on the report the program renders; it reads the file from `FLEET_REPORT`, which the target
sets. Without `FLEET_REPORT`, as in `make web-test`, that test is skipped and says why. A `FLEET_REPORT` that names a
missing file skips it locally and fails the run when `CI` is set.

| What | Runs in | What it proves |
| --- | --- | --- |
| Model | Node, no browser | Functions of the `report-model` block, run from `web/report.html` in a `node:vm` context, give the expected values for catalog ordering, service entries, component presence as present, absent, or unknown, read from all the checks of a component that has no presence check, and a group bucket that agrees with it, the limitations a family shows apart from unknown installations, the latest attempt and the counted run of runs listed out of time order, started and observed in different orders, unobserved, a tenth of a millisecond or a UTC offset apart, moved by an offset into the year 10000, or around a leap second, the note when they differ, with or without a start time, its short form for each outcome of the latest attempt, the banner of a run the fleet does not count, and the name of a run with no start time, fleet summary rows by status and value with distinct Services, apart by namespace and by cluster, monitors without a Service counted apart, and an empty `services` array counted as an omitted one, the distinct Services of one result's entries with its monitors without a Service apart, the platform text of a result with a platform, a Kubernetes version, both, or neither, whether a cluster's runs differ in collector version, a missing version counting as one of its own, a cluster sort that computes each key once and orders ties as before, the default check columns of a catalog with 10 checks and of one with 11, the elements built from each kind of text node with a fake document, placeholder filling and shell quoting, the focused service entry, the banner label, evidence text, ages, and escaping. An evidence integer above 2^53 keeps its digits from the parsed document to the displayed text. |
| Reports | Chromium, from `file://`, network off | Every fixture report in `web/testdata` opens and logs no page or console error and requests nothing but its own file. The fleet table, the one-row table included, shows every node and check; the cluster card selects each run and opens every check of it, or shows why a run evaluated nothing. In `single-cluster.json`, the card of each check shows its sections in order, and its summary, step titles and output, values, limits, rule source, and source links as the catalog writes them, with the cluster's value marked and its evidence listed; LOG-001's evidence lines and a MON-050 service row read as expected, MON-020's commands name namespace `'monitoring'`, and MON-050's banner reads "Problem.". A service-scoped card with no Service entries says so. The Copy button writes the displayed command, on all its lines, and reports a copy the browser refused. In `fleet.json`, stage-01's row shows its failed latest attempt and the short note, whose tooltip and accessible name are the note naming both runs' times, the counted run's age, and its place in the incomplete filter, the incomplete total, the outcome sort, and the default worst-state order, and its failed run's card names the counted run, and in a 1440 px window its note leaves its Cluster cell as wide as it is without the note, and its row, with a failed or an interrupted latest attempt, is at most twice as tall as prod-eu-01's one-line row; with a run observed in a leap second, the report opens and shows that run's minute, and the Age sort puts it after a run observed in the second before it; an observation at the epoch is shown in the row and the card, where a missing one shows "—"; MON-050's not-applicable row, whose `services` array is empty, shows 0 services and keeps stage-01 when selected; prod-us-02's row shows its completed run with no note; MON-050's summary counts a monitor without a Service apart. In `components.json`, a family cell shows an unknown installation and a limitation apart from the present ones, and a family cell with no present component says "No confirmed installations", and the family summary shows the cluster a problem affects. A run ID with markup stays the attribute value of every cell and button that carries it. `single-cluster.json` opens as its card, whose "← All clusters" link opens a one-row fleet table that a reload keeps and that Back and Forward leave and return to; `fleet.json` opens as the fleet table with no cluster selected. With no `cols` in the URL, the fleet table of `fleet.json` shows its five checks as columns, the one-row table of `single-cluster.json` shows its five after a reload, and a URL saved from `fleet.json` with its default columns opens `components.json` with its four checks, the draft included; an empty `cols` shows none, and `cols=MON-050` shows only MON-050. The About panel of `single-cluster.json` lists the renderer version, which appears nowhere else on the page, the generation time, the catalog, the schema, and the card's run with its collector; that of the `fleet.json` and `empty.json` tables lists only the report's rows, with "—" for the renderer version `empty.json` lacks; Escape closes the panel and returns the focus to its button, and only a click outside it closes it. prod-us-02's run selector, run comparison, and expanded rows name each run's collector, and the About panel the collector of the run on its card, while exporters-mixed in `components.json` and dev-03, whose runs share one version, name none. The vm-backend card names only the time its data was collected, with no age, and prod-eu-01's card adds its context, platform, and Kubernetes version, which its name in the fleet table carries as its title. A completed run's card header is the cluster name alone, and a partial or a failed run adds its outcome; the vm-backend card states its problem count once, as a heading; a problem or a limitation in All checks is its status icon, named for assistive technology, and its value; MON-050's problem row and Services section count 13 distinct Services in vm-backend, and 14 and a monitor without a Service in prod-us-02; a check summary affecting one cluster and one Service uses the singular. A document with no clusters and the bare template show their empty states, the bare template with no About button, and a report renders and switches its theme when storage access throws. The report `make report` renders from the `vm-backend` result opens with no page or console error and no request but its own file, its About panel names the renderer version the document records and the collector of each run, and the card of every check shows its sections in order. |

The fixtures are `single-cluster.json`, generated from the `vm-backend` scenario; `fleet.json`, four clusters whose
runs are completed, partial, failed, interrupted, and not started, listed out of time order; `components.json`, a
catalog with component nodes, presence checks, and a secondary check of a component; and `empty.json`, with no
clusters. The generated fixture uses `v0.0.0-report-fixture` as its renderer version. After a rule or scenario change,
regenerate `single-cluster.json` and format it:

```bash
go test ./web -run TestSingleClusterFixtureMatchesTheVMBackendScenario -update
npx --yes prettier@3.9.8 --write web/testdata/single-cluster.json
```

Local runs use the Chromium build of the pinned Playwright; run `make web-browser` once, and again after a Playwright
update. With `CI` set, the tests use the Google Chrome that GitHub's Ubuntu runners have, so the CI job downloads no
browser.

### Scenario tests on envtest

Each scenario in `testdata/scenarios/<name>/` has five parts.

| File | Contents |
| --- | --- |
| `versions.yaml` | Hand-written Kubernetes and component versions, capture directories and archive SHA-256 under `source`, shared CRD set under `crds`, and any omissions, denials, patches, or coverage waivers |
| `needs.json` | Generated index of present and absent scopes by resource key |
| `objects/<group>_<version>_<resource>.json` | Generated Kubernetes Lists with their objects and status. The group is empty for core resources, as in `_v1_namespaces.json`. |
| `expected/<CHECK-ID>.json` | Generated result of each check |
| `result.json` | Generated cluster result with one completed run, used as input to `render` |

Each index entry has a `scope`. A present entry has `crd` (a path relative to `testdata/scenarios/` or `built-in`),
`captureScope` (`cluster` or `namespaces`), and `objectCount` for that scope. An absent entry has an `absent` reason
and may include `crd` if discovery resolved the resource before scope selection failed.

CRD definitions are shared under `testdata/scenarios/crds/<set>/`, one file per `<plural>.<group>`. The
`internal/scenario` test package starts one envtest in `TestMain` and reads the running API server version once.
Each replay checks that version against its `versions.yaml`. Scenarios run serially against the local
`kube-apiserver` and `etcd`, with no Kubernetes controllers.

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
- **Secrets.** The loader creates Secrets with the recorded metadata and empty data. A focused test loads a
  `PartialObjectMetadata` recording and reads back the Secret. The current checks read no Secrets.
- **Fidelity.** The harness matches objects by resource, namespace, and name. It excludes server metadata,
  stripped finalizers, the contents of the API server's Service and EndpointSlice, and Secret `type`. It keeps
  recorded Node taints and ignores an appended `node.kubernetes.io/not-ready:NoSchedule` taint if admission
  added it. The recorder already removes empty annotation maps. The harness compares JSON with a comparator that
  preserves number precision (`internal/jsondiff`). Fidelity errors show the path and both values, with
  `<absent>` for a missing key and `null` for JSON null. Scoped lists cover deployments, podmonitors, and
  vmsingles. No current check reads ConfigMaps.
- **Access and pagination.** `collect.Run` uses pages of ten and the harness checks continuation requests for
  the large Service and EndpointSlice lists. A restricted scenario grants its impersonated user `get` and
  `list` on current needs except those listed in `identity.deny`. The user name is derived from the scenario
  name so the denial messages are reproducible. An admin list verifies denied objects and objects outside anchored
  reads.
- **Read outcomes.** A read can be `unsupported` for an indexed absence and `forbidden` for a declared denial.
  The harness fails if a read disagrees with the scenario. An uncovered scope must resolve to an unavailable
  read. If envtest still serves a waived resource, the replay needs an explicit denial to prevent an empty
  successful read from standing in for missing data.
- **Versions.** Add a scenario for a new set of component versions and retain scenarios for supported versions.

The harness evaluates the embedded rules and validates each result before comparing it with `expected/`. It also
builds, validates, and compares `result.json` with the scenario name as both the cluster name and run ID, an empty
context, `v0.0.0-scenario` as the collector version, and `2026-12-07T00:00:00Z` as both the start and observation time.
Run this command to regenerate the files after a rule or recording change.

```bash
go test ./internal/scenario -run TestScenarios -update
npx --yes prettier@3.9.8 --write 'testdata/scenarios/*/expected/*.json' 'testdata/scenarios/*/result.json'
```

The update writes both sets of files only after every selected replay loads, passes fidelity checks, and produces
valid results. Review the diff before committing. The coverage test checks that each catalog check has a file in
`expected/`, every file there matches a catalog check and is a valid result, and the results in `result.json` agree
with `expected/`.

`go test ./...` runs the scenarios. Envtest uses binaries in `KUBEBUILDER_ASSETS` when set. The default directory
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
(`timeout` or `gtimeout`).

| Variable | Default | Scope |
| --- | --- | --- |
| `CAPTURE_REQUEST_TIMEOUT` | 10 seconds | Each kubectl or cURL request. Minimum 0.001 seconds. |
| `CAPTURE_PROXY_TIMEOUT` | 4 seconds | The whole proxy readiness wait, including its last request. |

Both deadlines accept fractional seconds. A timed-out kubectl process has up to 1 second to exit before termination.

Keep the raw captures outside Git and archive them together. In `versions.yaml`, set `source.capture` to the input
capture directory within the archive and `source.archiveSHA256` to the archive's SHA-256. If the scenario uses a
separate source for CRDs and discovery, set `source.crds` to that directory. The T002 scenarios share `crds`.
The `denied` scenario replays `prometheus-backend` with `identity.deny`, and `no-crd` replays `vm-backend` with
`omitCRDs`.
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

The recorder drops `resourceVersion`, `generation`, `creationTimestamp`, `selfLink`, and `managedFields` from
the metadata of objects and CRDs. It removes annotation keys containing `last-applied` and drops an empty
annotation map.
It keeps `uid` for owner reference remapping at load time.

Discovery distinguishes a resource the cluster did not serve from a served resource with a missing list.
An unknown capture filename stops regeneration. A response body that is not JSON marks that read as failed,
names the file, and leaves other reads available. A missing or too narrow list for a served resource requires a
new capture. An older version set can carry a reviewed `uncovered` entry with its `resource` and `reason`.

### Adding a check

1. Write the rule with its `needs`, its check description, and its rule fixtures.
2. Run `go test -short ./tools/scenario ./internal/scenario`. Coverage checks run without envtest. They verify the
   recorded lists, object counts for each scope, and referenced CRD files. Missing coverage and stale entries name
   the scenario, resource, scope, applicable checks, and recorder command. An omission, unserved API, or reviewed
   waiver accounts for the scope in that scenario.
   Every declared scope must have a list in at least one scenario. If all scenarios lack coverage, the error lists them.
   The tests also require one expected file per catalog check in each scenario.
3. Run the recorder against the raw captures. Review the diff for the new reads, objects, and CRDs.
4. Run the envtest scenario test with `-update` and review the resulting check outputs.
