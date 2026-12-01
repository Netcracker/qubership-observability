# Fleet Manager

Fleet Manager checks how Qubership observability (Monitoring, Logging, Tracing, and Profiling) is configured across
Kubernetes clusters and shows the result in one static HTML report. For each cluster and service, the report shows the
state of each check, the Kubernetes objects and fields behind it, and what could not be checked, such as a read the
credentials did not allow.

Fleet Manager reads the cluster through the Kubernetes API, with `get` and `list` only, and changes nothing in it.

## Status

The project is in design. There is no code to build or run yet. The first MVP is a Go command-line tool that checks one
cluster with two Monitoring and two Logging checks and renders the report from the
[report prototype](prototype/t3-claude/report.html).

The planned use, from the [low-level design](docs/Design.md#1-command-line):

```bash
fleet-manager collect --context <kubeconfig-context> -o cluster.json
fleet-manager render cluster.json -o report.html
```

## Documents

| Document | What it answers |
| --- | --- |
| [Product requirements](docs/PRD.md) | What users need from Fleet Manager and why |
| [Architecture](docs/Architecture.md) | How Fleet Manager is built and deployed, and the principles behind it |
| [Low-level design](docs/Design.md) | Commands and flags, cluster access, rule and result formats, tests |
| [Architecture decisions](docs/adr/) | The decisions that were argued over, with their alternatives |
| [Tasks](docs/tasks/) | Work items and their results |
| [Research](research/) | The check catalog, autodiscovery, and technology assessments |
| [Meetings](docs/meetings/) | What each meeting agreed, and its open questions |
| [Prototype](prototype/) | Mockups of the report and its JSON schema |

## Contributing

[AGENTS.md](AGENTS.md) says which document a change belongs in.
