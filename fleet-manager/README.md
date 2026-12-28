# Fleet Manager

Fleet Manager checks how Qubership observability (Monitoring, Logging, Tracing, and Profiling) is configured across
Kubernetes clusters and shows the result in one static HTML report. For each cluster and service, the report shows the
state of each check, the Kubernetes objects and fields behind it, and what could not be checked, such as a read the
credentials did not allow.

Fleet Manager reads the cluster through the Kubernetes API, with `get` and `list` only, and changes nothing in it.

## Build and run

Use Go 1.27 or later. From the repository root, build the CLI and check the current kubeconfig context.
The `kubectl` command lets you confirm the target before collecting.

```bash
cd fleet-manager
go build -o fleet-manager ./cmd/fleet-manager
kubectl config current-context
```

If the context is correct, collect and render the result. To select another context, add `--context NAME` to `collect`.
Use new filenames to keep earlier runs. Both commands replace existing output files.

```bash
./fleet-manager collect -o cluster.json && ./fleet-manager render cluster.json
```

Open `report.html` in your browser (on macOS, run `open report.html`). The report works offline.
To try it without a cluster, run this after building the CLI and open `sample.html`.

```bash
./fleet-manager render testdata/scenarios/vm-backend/result.json -o sample.html
```

Without `-o`, `collect` writes `<cluster-name>.json` in the current directory. The cluster name defaults to the
context name. The [command reference](docs/Design.md#collect) covers filename escaping and connection options.
Check stderr for progress and the saved path. If collection fails, an older file may still exist at that path.

Use `./fleet-manager render cluster.json -o -` to send only the HTML report to stdout. Warnings stay on stderr.
Run `./fleet-manager --help` to list commands. An unknown topic such as `./fleet-manager help xyz` exits with code 1.

The [49 embedded checks](rules/checks/) cover workload health, monitoring operators and exporters,
application and infrastructure scraping, logging, tracing, and profiling.
Each `collect` run checks one cluster and writes schema `0.3.0` JSON. Pass multiple files to `render` to compare runs
or clusters. Run `./fleet-manager version` to see the build, schema, and catalog versions.

To install the CLI, run `go install ./cmd/fleet-manager` from this directory. Add the directory shown by
`go env GOBIN` to your `PATH`. If the command prints nothing, use `$(go env GOPATH)/bin`.
Run the installed CLI as `fleet-manager` instead of `./fleet-manager`.

## Inspect the built-in checks

Run `./fleet-manager checks list` to see each check's ID, report row, and Kubernetes reads before collecting.
The command uses the embedded catalog and needs no kubeconfig or cluster connection. For scripts, run
`./fleet-manager checks list -o json` to get an array of objects with `id`, `row`, `reads`, and
`installationDependentReads`.
The [command reference](docs/Design.md#checks-list) explains how to read the resource names.

## Resolve access problems

If `collect` exits with code 2, check API connectivity, TLS settings, and credentials. If Kubernetes denies reads
(HTTP 403), `collect` can still exit with code 0. Open the report to see which checks lack data.

```bash
./fleet-manager rbac > fleet-manager-reader.yaml
```

Ask an administrator to review and apply the ClusterRole and bind it to the identity used by your kubeconfig.
The role alone grants no access. Rerun `collect` and `render` after the binding takes effect.
[MongoDB monitoring](rules/checks/mon_056/check.md), custom Consul references, and nonstandard VMAgent configuration
names need separate grants for named Secrets. See [RBAC](docs/Design.md#rbac) for the grants, default Consul access,
and dedicated service account options.

For a dedicated account, `./fleet-manager rbac --service-account reader --namespace observability` prints the role,
account, and binding. After an administrator applies them, request a short-lived token with
`kubectl create token reader --namespace observability --duration 1h`. Add `--token-secret` to `rbac` only if you
need a token that does not expire.

## Run the tests

From `fleet-manager/`, run `make unit-test rego-test envtest web-test report-test`.
Run `make denial-matrix-full` before opening a pull request. See the
[test setup and targets](docs/Design.md#9-testing) for prerequisites.

## Documents

| Document | What it answers |
| --- | --- |
| [Product requirements](docs/PRD.md) | What users need from Fleet Manager and why |
| [Architecture](docs/Architecture.md) | How Fleet Manager is built and deployed, and the principles behind it |
| [Low-level design](docs/Design.md) | Commands and flags, cluster access, rule and result formats, tests |
| [Architecture decisions](docs/adr/) | The decisions that were argued over, with their alternatives |
| [Tasks](docs/tasks/) | Work items and their results |
| [Research](research/) | Reference material for the check catalog, autodiscovery, technology and env-checker assessments, Rego study, and test cluster. Nothing there is built, run, tested, linted as code, or included in build artifacts. |
| [Meetings](docs/meetings/) | What each meeting agreed, and its open questions |

## Contributing

[AGENTS.md](AGENTS.md) says which document a change belongs in.
