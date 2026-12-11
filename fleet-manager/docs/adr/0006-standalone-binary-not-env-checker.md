# Build Fleet Manager as its own executable, not on env-checker

## Status

Accepted

### Date

2026-12-01

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves whether Fleet Manager is built on env-checker.

### Related ADRs

- [ADR-0001: Ship Fleet Manager as one Go command-line binary built with Cobra](0001-go-cli-binary.md)
- [ADR-0002: Evaluate checks with OPA embedded as a library, rules in Rego](0002-opa-rule-engine.md)
- [ADR-0003: Check one cluster per process and leave fleets to an orchestrator](0003-one-cluster-per-process.md)

## Context

[Qubership Environment Checker](https://github.com/Netcracker/qubership-env-checker) (env-checker) already reads
Kubernetes clusters and produces reports. The question raised was whether Fleet Manager should be implemented entirely
on env-checker, as notebooks with checks in Python, instead of as an executable of its own. If it should, the decisions
of ADR-0001 and ADR-0002 would be reversed.

The project owner set two premises: env-checker is installed in the clusters Fleet Manager targets, and some notebooks
that check observability components already exist for it.

The [comparison study](../../research/env-checker/README.md) ran env-checker from a laptop and against a kind cluster,
and ported three Rego rules to Python. Its findings, by axis:

1. **Positioning.** env-checker runs, schedules, and stores the results of checks its users write; its public
   repository ships no checks. Fleet Manager is the observability check catalog, discovery, and the report. The overlap
   is in running checks and storing results; the catalog, discovery, and report are written on either platform
   ([study, section 1](../../research/env-checker/README.md#1-positioning)).
2. **Deployment and user experience.** From a laptop, env-checker needs Docker and a 3.54 GB image, and a kubeconfig
   that signs in through an exec plugin or OIDC does not work inside the container; Fleet Manager is one executable that
   uses the host's kubeconfig as `kubectl` does. In CI the two are equal. As an agent in each cluster, env-checker is
   already installed and has Jobs, schedules, S3 upload, and metrics; Fleet Manager would need its own chart and
   rollout. For many clusters from outside, env-checker runs them one after another in one pod that holds every
   kubeconfig, while Fleet Manager runs one process per cluster
   ([study, section 2](../../research/env-checker/README.md#2-deployment-and-user-experience)).
3. **Authentication and authorization.** Fleet Manager accepts every kind of kubeconfig, a token, and its own Pod's
   service account; env-checker accepts the service account and kubeconfigs without exec plugins. env-checker's `view`
   role does not cover `nodes` or the operators' custom resources, so under its service account the checks need an
   extra ClusterRole in each cluster, in any language. env-checker's UI is one shared Jupyter Server, where every user
   can read the files and run code with the service account's rights
   ([study, section 3](../../research/env-checker/README.md#3-authentication-and-authorization)).
4. **Reports.** For one cluster, a notebook can render any HTML, Fleet Manager's template included; the report's
   content has to be written on either platform. For a fleet, env-checker stores one ZIP per cluster in S3 and a pass
   or fail gauge in Prometheus, and nothing builds one report from them; Fleet Manager's `render` does. Neither knows
   which clusters should have reported ([study, section 4](../../research/env-checker/README.md#4-reports)).
5. **Rule engine.** On env-checker the rules would be Python. The port of LOG-001, MON-050, and TRC-009 took about the
   same code as Rego and gave the same results on every snapshot from the repository. Each language failed on missing
   or `null` data in its own way. Rego enforces pure rules, parses YAML as the collector does, and orders output
   deterministically; Python makes branching logic shorter and debugging easier
   ([study, section 5](../../research/env-checker/README.md#5-rule-engine-rego-or-python)).
6. **Resources.** In a cluster, env-checker's Pod requests 1 Gi of memory, already paid where it is installed; a
   Fleet Manager process holds one snapshot, 2.2 MB on the test cluster. Outside a cluster, the 3.54 GB image is
   compared with one executable ([study, section 6](../../research/env-checker/README.md#6-resources)).
7. **Using both.** A notebook fetched by env-checker can download the Fleet Manager executable, run `collect`, and
   hand the result to env-checker's S3 upload, with no change to env-checker. A static executable ran in env-checker's
   image under a read-only root file system as UID 1000
   ([study, section 7](../../research/env-checker/README.md#7-using-both)).

## Decision

We will build Fleet Manager as its own executable, as ADR-0001 and ADR-0002 decide, and not implement it on
env-checker. Where env-checker is installed, it runs that executable as one more way to run `collect` in a cluster.

### Terms

- **env-checker**: [Qubership Environment Checker](https://github.com/Netcracker/qubership-env-checker), in any
  release.
- **Output directory**: the directory that holds the file `collect` writes with `-o`.

### Rules

#### Running inside env-checker

- **R1** (`collect`). `collect` writes files only in the output directory. It runs with a read-only root file system
  when the output directory is writable.
- **R2** (`collect`). `collect` runs under any non-root UID and needs no writable home directory.
- **R3** (`build`). A release publishes, beside each executable, a SHA-256 checksum file under a URL that contains the
  release version.

### Implementation notes

Adds no requirement. The notebook that runs Fleet Manager under env-checker is about ten lines: download the executable
for `uname -m`, check its sum, run `collect --cluster-name <name> -o cluster.json`, and list `cluster.json` in the
`custom_reports` scrap so that `run.sh -r s3` uploads it. A fleet report is built outside the clusters from the newest
result of each cluster name. The ClusterRole printed by `fleet-manager rbac` is bound to env-checker's service account
in each cluster. The [study, section 7](../../research/env-checker/README.md#7-using-both) lists what each cluster
needs.

### Justification

The study found no axis on which implementing Fleet Manager on env-checker saves the work Fleet Manager exists for. The
catalog, discovery, and the report are written on either platform (axes 1 and 4), and the rule language changes the
amount of work little (axis 5).

What env-checker does better, running in each cluster on a schedule with storage and metrics, Fleet Manager gets by
running inside it (axis 7), without giving up the laptop and CI scenario of the MVP. On env-checker that scenario needs
Docker and fails for kubeconfigs that sign in through an exec plugin (axes 2 and 3). Running inside env-checker
requires that `collect` writes nowhere but its output directory and runs as an arbitrary user (R1, R2), and that a
notebook can pin and verify the executable it downloads (R3).

Rego stays because the port showed no gain in effort from Python, while Rego keeps the guarantees ADR-0002 relies on:
pure rules, YAML parsed as the collector does, and deterministic output (axis 5).

### Alternatives considered

- **A1. Fleet Manager as env-checker notebooks.** Checks in Python notebooks, the report rendered by a notebook with
  Jinja2, a fleet report built from S3. Rejected: a colleague running a check from a laptop needs Docker and a
  kubeconfig without exec plugins; rule purity becomes a convention; and the catalog, the report, and fleet assembly
  are written anyway.
- **A2. Fleet Manager as a Python package**, installed with `pipx` on a laptop and imported in env-checker notebooks.
  Rejected: it reverses ADR-0001 for no saving in rule effort, needs a Python runtime on every laptop, and makes rule
  purity a convention, as A1 does.

## Consequences

Positive:

- In clusters with env-checker, Fleet Manager runs on a schedule, stores results in S3, and reports pass or fail as
  metrics without a chart or a rollout of its own.

Negative:

- The in-cluster path depends on two components and on env-checker's configuration in each cluster: a
  `CLOUD_PUBLIC_HOST` whose first label is unique, because env-checker derives the S3 prefix from it; a shared S3
  bucket; network access to the executable's source; and an extra ClusterRole bound to its service account.
- Every cluster that uploads results holds write credentials to the shared bucket.
- The existing observability notebooks are not reused as code; their checks enter the catalog as Rego rules.
- A fleet report still needs a job that reads S3, runs `render`, and publishes the HTML, and a list of the clusters
  that should have reported.
