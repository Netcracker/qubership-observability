# Test checks on cases derived from recordings, not hand-made snapshots

## Status

Accepted

### Date

2026-12-08

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves how checks are tested.

### Related ADRs

- [ADR-0002: Evaluate checks with OPA embedded as a library, rules in Rego](0002-opa-rule-engine.md)
- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)
- [ADR-0005: Decide from the cluster's contents, and split a check by component version only as an approved
  exception](0005-rule-variants-by-component-version.md)

## Context

Each of the five checks is tested by a `rule_test.rego` in its folder over snapshots written by hand: 66
`testdata/<case>/data.json` files, 19204 lines of JSON in all. Nothing records where a snapshot came from or which
real situation it stands for. The Go rule pack test evaluates the same snapshots through the evaluator: it checks that
every value a rule returns is described, that unavailable reads give a limitation, and that denying one read gives a
limitation or keeps the verdict ([T003, step 4](../tasks/T003-catalog-pipeline.md#step-4-catalog-build),
`rules/rule_pack_test.go`).

The rego-feasibility study found that snapshots written by hand lack what a cluster holds: `status`, metadata the
server sets, and the objects an operator creates at runtime, such as a VMAgent or a DaemonSet. The rules then ran
unchanged on the responses recorded from a real cluster
([rego-feasibility findings, items 10 and 11](../../research/rego-feasibility/analyses/MVP-checks.md#findings)).

The scenarios of ADR-0004 hold such recordings. `vm-backend` and `prometheus-backend` were captured from the kind
cluster of [T002](../tasks/T002-test-cluster.md); `denied` and `no-crd` replay them with three reads denied and with
two CRDs left out. Each scenario folder holds about 370 KB. The recorder already changes a recording by hand: it
applies a JSON patch to an object addressed by resource, namespace, and name, denies reads to an impersonated
identity, and leaves CRDs out (`internal/scenario/record.go`, `internal/scenario/manifest.go`).

A Rego test can give a rule any input with `with input as {...}`. `opa test` evaluates the rule without the evaluator,
so it does not filter the input by the rule's `needs`, check the result against the catalog, or enforce `reads`
([low-level design, section 4](../Design.md#4-rules)). Agents write the rules ([ADR-0002](0002-opa-rule-engine.md)),
and an agent adds a test wherever the format makes that easiest.

ADR-0004 chose envtest partly because it checks the test data: a hand edit of a recorded object must load under the
scenario's CRDs, while a mock API server lets a broken edit pass silently
([ADR-0004, justification](0004-envtest-and-unit-tests.md#justification)).

## Decision

We will test each check's rule on the recordings and on cases derived from them, with one Go test that builds each
case in memory and runs the evaluator the binary uses. We will remove the Rego tests and the hand-made snapshots from
the check folders. [T005](../tasks/T005-rule-cases-from-recordings.md) carries out this decision; until it is done, the
check folders keep their Rego tests and snapshots.

### Terms

- **Recording**: a scenario of ADR-0004, `testdata/scenarios/<recording>/`, captured from a kind cluster with the
  Qubership operators or replayed from one with a denial or with CRDs left out.
- **Case**: a file `testdata/scenarios/<recording>/cases/<check>-<situation>.yaml` that describes one situation as a
  change to its recording, says where the situation happens in real life, and states the result of every check the
  change affects.
- **Corner case**: a case whose `why` names no place where the situation happens outside the test.

### Rules

#### Where the tests of a check live

- **R1** (`rules`, `tests`). A check folder holds `check.md` and `rule.rego`, and `since_<release>/rule.rego` for each
  variant of ADR-0005. A test fails on any other file in it.
- **R2** (`tests`). Rego tests exist only for the helper library, as `rules/lib/*_test.rego`, with their inputs
  written inline.

#### Cases

- **R3** (`tests`). A case changes its recording in one or more of these ways: it patches an object addressed by
  resource, namespace, and name with a JSON patch, adds a whole object, deletes an object, denies reads, or leaves CRDs
  out. It states the change in one sentence (`change`), where the situation happens in real life (`why`), and the
  result of every check the change alters (`expect`). The case test fails on a case without `why`.
- **R4** (`tests`). A case changes only objects of resources that its recording serves. A different API version,
  Kubernetes version, or component version is a new recording, not a case.
- **R5** (`tests`). A corner case is added only with the project owner's approval.

#### The case test

- **R6** (`tests`). The case test builds each case's snapshot in memory and commits nothing it generates. It starts
  from the recording as the scenario test replays it, with the recording's own denials and omitted CRDs, and applies
  the case's change on top. It runs the evaluator the binary uses and fails on any evaluator defect.
- **R7** (`tests`). A check is changed by a case when its whole result differs from the recording's `expected/`, as
  the scenario test compares them. Every changed check is listed in `expect`, every listed check is changed, and the
  result of each listed check matches its entry.
- **R8** (`tests`). Every object a case patches or adds is validated: a custom resource against the recording's CRD
  schema in the case test, and a built-in resource by a server-side dry run against envtest in the scenario test.
- **R9** (`tests`). The rule pack's property tests (every read unavailable, one read denied) and the test that every
  value a check's description lists occurs in some result run over the recordings and the cases.
- **R10** (`tests`). A coverage test fails when a line of a check's rule is evaluated by no recording and no case. It
  takes the coverage from OPA's own coverage report and leaves out only the `default result` line of each rule.
- **R11** (`tests`). `denied` and `no-crd` remain envtest scenarios, so that a 403 and an absent CRD reach the collector
  through a real API server.

### Implementation notes

Adds no requirement. The case format, how `expect` is compared, and the test commands are in the
[low-level design, section 9](../Design.md#9-testing). T005 builds the case test and moves the 66 snapshots into cases.

### Justification

A recording holds what a cluster with the Qubership operators contains, so a case inherits the `status`, the server
metadata, and the objects the operators created, which the hand-made snapshots lacked (R3, R4). A case states only its
difference from the recording, and its `why` says where that difference occurs, so a reviewer can judge a case from
its file (R3, R5). Validating each changed object keeps the guarantee of ADR-0004 that test data is valid: the CRD
schema needs no API server, and a built-in object's validation is the API server's own, run where envtest already
runs (R8).

Building the snapshots in memory leaves no generated file to go stale and no copy of a recording in the repository
(R6). Starting from the recording as replayed keeps a case of `denied` or `no-crd` on the same reads as the scenario
(R6). Running the evaluator gives the rule only the reads it declared, rejects a `reads` key outside its needs and a
value or status absent from the catalog, and turns a verdict that depends on an unavailable read into a limitation;
`opa test` does none of this (R6). Comparing every check with `expected/` shows a change that reaches further than the
case states (R7). Line coverage replaces reading a `rule_test.rego` to judge whether every branch of a rule is
tested (R10). One place for the tests of
a check leaves an agent no second place to put a test (R1, R2).

### Alternatives considered

- **A1. Keep `rule_test.rego` as the one place for a check's tests, and generate its JSON inputs from the recordings
  before `opa test` runs.** Rejected by R1 and R6: a Rego test is code, so an agent can bypass the recordings with an
  invented `with input as {...}`; `why` would be a comment nothing checks; the generation step can go stale; `opa test`
  skips the evaluator, so a test can give a rule a resource it never declared; each test would choose a variant of
  ADR-0005 by hand; and comparing every other check with `expected/` is awkward in Rego.
- **A2. Make every case a full derived scenario, as `denied` and `no-crd` are.** Rejected by R6: each case would copy
  its recording's objects, about 370 KB.
- **A3. Commit the generated snapshot of each case, with a test that it is fresh.** Rejected by R6: it adds a file per
  case, and the freshness test guards against a problem that building in memory does not have.
- **A4. Keep the Rego rule tests beside the Go case tests.** Rejected by R1 and R2: two places for the tests of one
  check duplicate each other, and the Rego tests skip the evaluator that the Go test runs.

## Consequences

Positive:

- Every test of a check runs on data a cluster produced, and each change to that data carries the reason it occurs
  in real life.
- A rule change shows in the diff which cases and which other checks change.

Negative:

- A check that reads a resource no recording holds needs the recording cut again from the raw captures. If the
  captures lack the resource, it needs a new run of the T002 kind cluster: a Docker VM with 20 GiB of memory and about
  an hour to install.
- A snapshot that no change to a recording can produce, such as a successful read with no `items`, is tested by the
  evaluator's own Go tests, not as a case of a check.
- Testing a check needs the Go toolchain; `opa test` alone tests only the helper library.

Neutral:

- The tests run at five levels: Go unit tests, the case test, envtest scenario replays, Rego tests of `rules/lib`, and
  the Playwright tests of the report template ([ADR-0008](0008-playwright-for-report-tests.md)).
