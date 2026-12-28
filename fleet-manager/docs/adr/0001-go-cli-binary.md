# Ship Fleet Manager as one Go command-line binary built with Cobra

## Status

Accepted

### Date

2026-11-30

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves the form of the program, the language, and the CLI framework.

## Context

Fleet Manager runs on an engineer's laptop, in a CI job, and later in a Kubernetes Job (PRD, section 4,
[Architecture overview](../PRD.md#architecture-overview)). The meeting that defined the task proposed a program that
a user runs locally against a cluster and that produces HTML; it named Node, Python, and TypeScript only as examples
and chose no language
([meeting notes, section
3.3](../meetings/2026-11-06-fleet-manager-task-definition/Notes.md#33-execution-and-inputs)).

Both technology assessments recommend Go with `client-go`: one executable, the same code in or out of a cluster, and
first-party Kubernetes libraries ([Claude Opus assessment, section
1](../../research/technologies-mvp/claude-opus.md#1-recommendation);
[Astra assessment, API clients](../../research/technologies-mvp/astra-high.md#api-clients-and-runtime-choices)). Both
note that Python and TypeScript need a packaged runtime, and that Python has no Kubernetes label-selector
implementation. An earlier prototype plan, since withdrawn, proposed one external Go CLI
with Cobra.

The program has several commands, `collect`, `render`, `rbac`, and later `fleet run`, each with its own flags and help
([low-level design, section 1](../Design.md#1-command-line)). Cobra is the framework of `kubectl` and most Kubernetes
tools, and `k8s.io/cli-runtime` provides the kubectl connection flags for it.

## Decision

We will ship Fleet Manager as one statically linked Go executable with a command-line interface, and build that
interface with Cobra rather than writing command and flag handling ourselves.

### Rules

#### Form and language

- **R1** (`build`). Fleet Manager is a command-line executable. Its program code is Go; files in other languages are
  data that the program embeds or reads, such as Rego rules and the HTML template.
- **R2** (`build`). The release build compiles with `CGO_ENABLED=0`, and the executable loads no shared library at run
  time.
- **R3** (`build`). A release publishes one executable for each of `linux/amd64`, `linux/arm64`, `darwin/amd64`, and
  `darwin/arm64`.

#### Command-line framework

- **R4** (`cli`). Every command of the `fleet-manager` executable is a `cobra.Command` from `github.com/spf13/cobra`,
  and
  its flags are defined through the command's flag set.
- **R5** (`build`). `go.mod` requires no other command-line parsing library, such as `urfave/cli` or `kingpin`.

### Implementation notes

Adds no requirement. Use `go build` with `-trimpath` and version information set through `-ldflags`. A container image
for the Kubernetes Job can start from a distroless static base, since the executable needs no libc. A command's `RunE`
validates flags and calls a function of another package, so the same code runs from tests and from a future
controller.

### Justification

A command-line executable is what a person, a CI job, and a Kubernetes Job can all run the same way (R1). One executable
with no runtime runs unchanged on a laptop, in CI, and in a Pod (R2, R3). Go gives first-party Kubernetes clients and
embeds OPA directly (R1). The platforms cover engineers on macOS and Linux, and Linux nodes for Jobs (R3). Writing
command and flag handling from scratch would cost code and give a worse result than a framework; Cobra gives help,
subcommands, and completion, and its conventions are the ones `kubectl` users know (R4, R5).

### Alternatives considered

- **A1. Python with the `kubernetes` client and Jinja2.** Rejected by R1: it needs an interpreter or a bundled
  distribution on every machine and a hand-written label-selector implementation.
- **A2. TypeScript on Node.js with `@kubernetes/client-node`.** Rejected by R1: the same packaging cost as A1, with no
  advantage for this workload.
- **A3. Steampipe Kubernetes plugin with Powerpipe benchmarks.** Rejected by R1: its report and JSON follow Powerpipe's
  schema rather than Fleet Manager's result contract, and its commercial distribution terms need legal review
  ([Claude Opus assessment, section 3](../../research/technologies-mvp/claude-opus.md#3-alternatives-compared)).
- **A4. The standard library `flag` package with a hand-written subcommand switch.** Rejected by R4: help, completion,
  and nested commands such as `fleet run` would be our code to write and maintain.

## Consequences

Positive:

- The same executable serves every run environment, including the container image for Jobs.

Negative:

- `client-go` follows Kubernetes minor versions and changes its Go API between them, which costs an upgrade from time to
  time.
