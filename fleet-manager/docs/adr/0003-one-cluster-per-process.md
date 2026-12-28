# Check one cluster per process and leave fleets to an orchestrator

## Status

Accepted

### Date

2026-11-30

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves the execution model.

## Context

The PRD targets fleets of several hundred clusters and a report in tens of minutes, and asks that a failed cluster not hide others,
that an interrupted run still report every selected cluster, and that a run can be resumed
([PRD, US-1 and success criteria](../PRD.md#us-1-generate-an-observability-report)). It also says that orchestration
stays separate from collection ([PRD, architecture overview](../PRD.md#architecture-overview)); the meeting said the
same about scheduling and scanning many clusters
([meeting notes, section
3.2](../meetings/2026-11-06-fleet-manager-task-definition/Notes.md#32-collector-json-and-presentation)).

An earlier prototype plan, since withdrawn, proposed one process that collects many clusters:
`collect --targets fleet.yaml --parallel 10`, with a run manifest, locking, and resume inside the CLI.

## Decision

We will have each `collect` process check exactly one cluster and write one result file, and run fleets from an
orchestrator that starts one process per cluster.

### Terms

- **Orchestrator**: any program that starts `collect` for several clusters: `fleet run`, a CI pipeline, a script, or a
  Kubernetes Job or controller.

### Rules

#### One cluster

- **R1** (`collect`). One `collect` process connects to one cluster and writes at most one result document.
- **R2** (`cli`). No command collects from more than one cluster in one process. A command that covers several
  clusters, such as `fleet run`, starts a separate `collect` process for each.

#### What an orchestrator relies on

- **R3** (`result`). `collect` writes its result to a temporary file in the output directory and renames it to the
  output name when the document is complete. An output file that exists holds a complete document.
- **R4** (`cli`). `collect` never prompts and never reads standard input. Diagnostics go to standard error; with
  `-o -`, the result goes to standard output and nothing else does.
- **R5** (`collect`). When `--timeout` expires, `collect` stops reading, evaluates what it has, and writes the result
  with run outcome `partial`.

### Implementation notes

Adds no requirement. The orchestrator grows in steps without a change to `collect`: none in the MVP, then `fleet run`
on a laptop, then an Indexed Job or a controller in a management cluster
([architecture, deployment view](../Architecture.md#7-deployment-view)). Resume is "start the clusters with no result
file".

### Justification

The two options compare as follows:

| | One process, many goroutines | One process per cluster, orchestrator above |
| --- | --- | --- |
| Failure isolation | A panic, an out-of-memory kill, or a stuck client affects every cluster in flight | One cluster's process dies; the others continue |
| Memory | The peak is the sum of all snapshots in one heap | Each process holds one snapshot |
| Resume after interruption | The CLI keeps a manifest, locks it, and reconciles it with partial files | The orchestrator skips clusters whose result file exists |
| Credentials | One process holds every cluster's credentials | Each process sees one cluster's credentials |
| Kubernetes Job | A long single Pod; a restart starts over | An Indexed Job or a Job per cluster; Kubernetes handles retries and parallelism |

Isolation, memory per process, and per-cluster credentials follow from R1 and R2. Resume needs nothing in the CLI
because a result file is either complete or absent (R3). Any orchestrator can drive `collect` because it needs no
interaction and always returns within its timeout (R4, R5).

### Alternatives considered

- **A1. `collect --targets <file> --parallel <n>` in one process.** Rejected by R2. This reverses the prototype plan's
  proposal, for the reasons in the Justification table.

## Consequences

Positive:

- The same `collect` serves a person, CI, `fleet run`, and Kubernetes Jobs.

Negative:

- A fleet run starts hundreds of processes, each loading the rule pack and building its own client; per-process start-up
  time adds to the fleet total.
