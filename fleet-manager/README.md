# Fleet Manager

Fleet Manager checks how Qubership observability (Monitoring, Logging, Tracing, and Profiling) is configured across
Kubernetes clusters and shows the result in one static HTML report. For each cluster and service, the report shows the
state of each check, the Kubernetes objects and fields behind it, and what could not be checked, such as a read the
credentials did not allow.

Fleet Manager reads the cluster through the Kubernetes API, with `get` and `list` only, and changes nothing in it.

## Status

The MVP covers Monitoring and Logging. The Go CLI's `collect` command uses read-only Kubernetes API access to run
[three Monitoring checks and two Logging checks](docs/Design.md#7-first-checks) on one cluster and write a JSON result
in schema `0.3.0`. The `render` command combines one or more result files into a self-contained HTML report.

Tracing and Profiling checks, fleet-wide collection, and resuming interrupted runs belong to the Fleet milestone of the
[product requirements](docs/PRD.md). The [command-line design](docs/Design.md#1-command-line) describes the commands
planned for them.

## Build and run

Use Go 1.27 or later. To collect from a cluster, use a kubeconfig context with read access to the resources the checks
need. Run the commands from `fleet-manager/`.

1. Build the CLI.

   ```bash
   go build -o fleet-manager ./cmd/fleet-manager
   ```

   `./fleet-manager version` prints the build's version, commit, and schema. Every result and report records the
   version of the build that made it. `make build VERSION=v0.1.0` builds `bin/fleet-manager` with a release version.

   Print the ClusterRole an administrator can use to grant the collector access.

   ```bash
   ./fleet-manager rbac > fleet-manager-reader.yaml
   ```

   To generate a service account, binding, and token Secret as well, see the [RBAC flags](docs/Design.md#rbac).

2. Collect from a cluster. Replace `demo-context` with your kubeconfig context name.

   ```bash
   ./fleet-manager collect --context demo-context -o cluster.json
   ```

3. Render the result and open `report.html` in your browser.

   ```bash
   ./fleet-manager render cluster.json -o report.html
   ```

To try the report without cluster access, render the saved result at `testdata/scenarios/vm-backend/result.json`.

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
