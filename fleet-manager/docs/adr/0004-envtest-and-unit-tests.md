# Test Fleet Manager with unit tests and envtest scenarios only

## Status

Accepted

### Date

2026-11-30

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves the test strategy.

### Related ADRs

- [ADR-0005: Decide from the cluster's contents, and split a check by component version only as an approved
  exception](0005-rule-variants-by-component-version.md)
- [ADR-0007: Parse the Markdown of check descriptions in Go when the catalog loads, and render it in the report
  without a library](0007-own-markdown-subset-renderer.md)
- [ADR-0008: Test the report template's JavaScript with Playwright](0008-playwright-for-report-tests.md)
- [ADR-0009: Test checks on cases derived from recordings, not hand-made snapshots](0009-rule-cases-from-recordings.md)

## Context

Fleet Manager reads Kubernetes objects and evaluates Rego rules over them. Its tests have to show that the rules give
the expected result on real objects, and that the collector turns every answer of the API into the right read outcome:
complete, forbidden, not served, or failed ([low-level design, section 3](../Design.md#3-collector)).

The Claude Opus assessment recommended snapshot fixtures, the `client-go` fake dynamic client for the collector, and
one kind cluster for a real RBAC denial; it did not establish envtest's default authorization mode ([Claude Opus
assessment, section
6](../../research/technologies-mvp/claude-opus.md#6-fixtures-packaging-and-version-compatibility)).

The project then built a kind cluster with the Qubership components on a Mac and recorded its API
responses ([T002](../tasks/T002-test-cluster.md)). The cluster needed a Docker VM with 20 GiB of memory and about an
hour to install. The Rego rules ran unchanged on those responses
([Rego feasibility findings](../../research/rego-feasibility/analyses/MVP-checks.md#findings)).

The discussion that led to this record compared three ways to run tests against Kubernetes data: a kind cluster with
the real components, a mock API server that serves the recorded responses, and envtest (a real `kube-apiserver` and
`etcd` with no controllers) loaded with the recorded objects.

## Decision

We will test Fleet Manager with two kinds of tests only: unit tests, and scenario tests that load recorded clusters
into envtest. A failure is tested where it is simplest to produce: in a scenario when envtest produces it, and in a
unit test otherwise.

### Terms

- **Unit test**: a test that starts no Kubernetes API server: a Go test, a Rego test, or a Playwright test of the
  report template.
- **Scenario**: a recorded cluster under `testdata/scenarios/<name>/`: CRD definitions, objects with their status, a
  `versions.yaml` with the component versions and any hand edits, and `expected/` with the result of every check.
- **Case**: a situation derived from a scenario by a change to its objects, its reads, or its CRDs, and evaluated in
  memory by a unit test ([ADR-0009](0009-rule-cases-from-recordings.md)).
- **Failure**: an answer of the API that is not a successful response or a statement that the API is not served: HTTP
  403, other 4xx and 5xx responses, a timeout, a dropped connection, and a list cut off before its last page.

### Rules

#### What runs in tests

- **R1** (`tests`). Every test is either a unit test or a scenario test on envtest. No test starts a kind cluster, a
  virtual machine, or a remote cluster, and no test runs a mock server of the Kubernetes API.
- **R2** (`tests`). A failure that envtest cannot produce, such as a 5xx response, a timeout, a dropped connection, or a
  list cut off before its last page, is tested by a unit test that substitutes the collector's HTTP transport. A
  failure envtest produces, such as a 403 from RBAC for an impersonated identity, may be tested in a scenario.

#### Scenarios

- **R3** (`tests`). A scenario test starts envtest, loads the scenario's CRDs, namespaces, objects, and object status,
  runs `collect` against it, and compares the result with the scenario's `expected/`, leaving out the fields the API
  server sets (`uid`, `resourceVersion`, and timestamps).
- **R4** (`tests`). A new set of component versions gets a new scenario. A scenario of an older set of versions is not
  replaced or deleted while that set is supported.
- **R5** (`tests`). Every hand edit of a recorded object is listed in the scenario's `versions.yaml` or in a case of
  the scenario. An object edited in `versions.yaml` loads into envtest under the scenario's CRDs. A custom resource
  that a case patches or adds passes validation against the scenario's CRD schema in the case test. A built-in resource
  that a case patches or adds passes a server-side dry run against envtest in the scenario test.

### Implementation notes

Adds no requirement. Take the envtest binaries from `setup-envtest` for the Kubernetes version under test and cache
them in CI. Start envtest once per test package, not once per scenario. Keep in a scenario only the resources the rules
declare. A `-update` flag that rewrites `expected/` lets a rule change show its effect as a diff in the pull request.

### Justification

| | kind cluster with real components | Mock API server serving recordings | envtest loaded with recordings |
| --- | --- | --- | --- |
| Cost of one test run | 10 GiB of memory, tens of minutes | Milliseconds, a few MB | 3 to 10 seconds to start, 200 to 300 MB, about 100 MB of cached binaries |
| API behavior | Real | Only what was recorded; pagination, metadata-only reads, and discovery are imitated | Real: discovery, pagination, metadata-only reads, the answer for an API group not served |
| Collector changes the shape of its requests | Works | Recordings or the mock need changing | Works |
| Objects as the operators created them | Yes | Yes, recorded | Yes, loaded from the recording; status set through `/status` |
| Checks the test data | No | No: a broken hand edit passes silently | Yes: objects must pass the CRD schema |
| Shows a CRD schema change | Only by failing | No | Yes: old objects do not load into the new CRDs |
| Several Kubernetes versions | One per cluster | No | Yes, one apiserver binary per version |
| Failures | Hard to provoke | Easy to serve | A 403 from real RBAC; a 5xx, a timeout, or a cut-off list cannot be produced, so a unit test covers them |

envtest gives the collector the real API at a cost a CI run can pay on every commit, and it checks the recorded data
against the CRDs (R1, R3, R5). A case is evaluated without envtest, so the case test validates its custom resources
against the CRD schemas in Go, and the scenario test sends its built-in objects to envtest as a dry run, which applies
the API server's own validation for the scenario's Kubernetes version (R5). A denial comes from the API server's own
RBAC, while a 5xx, a timeout, or a cut-off list needs a control over the connection that only a substituted transport
gives (R2). Keeping old scenarios keeps every supported version tested, and the set of scenarios is the set of
versions the checks are known to work on (R4).

### Alternatives considered

- **A1. A kind cluster with the real Qubership components in the test suite.** Rejected by R1: a run needs 10 GiB of
  memory and tens of minutes, which neither CI nor a developer's machine can pay on every commit. The cluster stays a
  way to record scenarios, not a test.
- **A2. A mock Kubernetes API server that serves the recorded responses.** Rejected by R1: the collector would be
  tested against an imitation of discovery, pagination, and metadata-only reads, and every change in the collector's
  requests would need new recordings.
- **A3. The `client-go` fake dynamic client for collector tests,** which the Claude Opus assessment proposed. Rejected
  by R3: it bypasses HTTP, discovery, and pagination, the parts of the collector most likely to break.

## Consequences

Positive:

- Developers and CI run every test without Docker or a cluster.

Negative:

- Every CI machine keeps the envtest binaries, about 100 MB per Kubernetes version, and a scenario run pays 3 to 10
  seconds to start the API server.
- A scenario has to carry CRD definitions as well as objects, so a recording of a cluster includes its CRDs.
