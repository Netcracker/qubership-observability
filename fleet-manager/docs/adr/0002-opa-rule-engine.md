# Evaluate checks with OPA embedded as a library, rules in Rego

## Status

Accepted

### Date

2026-11-30

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves the rule engine.

### Related ADRs

- [ADR-0001: Ship Fleet Manager as one Go command-line binary built with Cobra](0001-go-cli-binary.md)
- [ADR-0005: Decide from the cluster's contents, and split a check by component version only as an approved
  exception](0005-rule-variants-by-component-version.md)
- [ADR-0006: Build Fleet Manager as its own executable, not on env-checker](0006-standalone-binary-not-env-checker.md)
- [ADR-0009: Test checks on cases derived from recordings, not hand-made snapshots](0009-rule-cases-from-recordings.md)

## Context

The [check catalog](../../research/telemetry-checks/2026-11-13/catalog.md) holds about 100 checks, and many of them
follow chains of Kubernetes objects: MON-050 goes from backend selection through a ServiceMonitor and a Service to Pods
and EndpointSlices, and TRC-009 parses the collector's YAML configuration
([monitoring criteria](../../research/telemetry-checks/2026-11-13/monitoring-core.md#criteria-table),
[tracing criteria](../../research/telemetry-checks/2026-11-13/tracing.md)).

The two technology assessments disagree on the rule format. The Astra assessment recommends an embedded OPA evaluator
with one Rego module per check ([Astra assessment, rules
evaluation](../../research/technologies-mvp/astra-high.md#rules-evaluation)).
The Claude Opus assessment recommends Go functions and calls OPA a credible second choice, which becomes the first
choice
if rule authors are not Go developers or rules must ship separately from the binary
([Claude Opus assessment, sections 3 and 7](../../research/technologies-mvp/claude-opus.md#3-alternatives-compared)).
Both name the same risk: in Rego an undefined result is not false, so a missing key, a denied read, and an empty list
can all leave a rule silently undefined.

Rules will be written by agents, which write Rego well; no person is expected to write rules by hand. Rules ship inside
the binary first, and loading extra or overriding rules from files is planned for later.

## Decision

We will evaluate every check with OPA, linked into Fleet Manager as a Go library, and write each check's logic as a Rego
module.

### Terms

- **Rule pack**: the check catalog, the Rego modules, and the helper library that Fleet Manager evaluates.
- **Nondeterministic built-in**: an OPA built-in function whose result depends on the network, the clock, randomness,
  or the process environment, such as `http.send`, `net.lookup_ip_addr`, `time.now_ns`, `rand.intn`, `uuid.rfc4122`,
  and `opa.runtime`.

### Rules

#### Engine

- **R1** (`evaluate`). Fleet Manager evaluates rules through the Go package `github.com/open-policy-agent/opa/v1/rego`.
  It starts no OPA server and runs no `opa` executable.
- **R2** (`rules`). Rule modules use Rego v1 syntax.

#### Where check logic lives

- **R3** (`rules`, `evaluate`). The `status` and `value` of a check result come from that check's Rego module. Go code
  may compute facts the module reads, as a custom built-in or in the snapshot, but does not choose a check's status or
  value.
- **R4** (`evaluate`). A custom built-in registered by Fleet Manager returns a result determined by its arguments alone:
  it reads no network, file, clock, or environment.

#### Determinism

- **R5** (`evaluate`, `rules`). The evaluator removes every nondeterministic built-in from the capabilities it compiles
  rules with, so that a rule module that calls one fails to compile, and the rule pack's tests fail.

### Implementation notes

Adds no requirement. Prepare each query once with `rego.PrepareForEval` and evaluate it per snapshot. Test each check
through the evaluator, on recordings and on cases derived from them ([ADR-0009](0009-rule-cases-from-recordings.md)).
That test is the target of [T005](../tasks/T005-rule-cases-from-recordings.md); once T005 removes each check's
`rule_test.rego`, `opa test` runs only the tests of the helper library in `rules/lib/`. Helpers that Rego expresses
badly, such as Kubernetes label-selector matching, become custom built-ins under R4;
[T001](../tasks/T001-rego-feasibility.md) decides which.

### Justification

Rego is a language agents write reliably, and rules as data can later be loaded from outside the binary without a
rebuild (R1, R2). Keeping outcomes in Rego gives each check one place to read and review (R3). Pure built-ins and the
removed nondeterministic built-ins make the same snapshot give the same result, which tests on recorded data need
(R4, R5). The undefined-is-not-false risk is handled outside the rules, by the evaluator
([low-level design, section 4](../Design.md#4-rules)).

### Alternatives considered

- **A1. A rule engine of our own: plain Go functions per check, registered in a table.** Rejected by R3: typed and
  testable, but every rule change
  is a Go change and a rebuild, and rules could not be loaded from a directory later. This was the Claude Opus
  assessment's first choice.
- **A2. CEL (`cel-go`) expressions.** Rejected by R1: suited to short predicates, while multi-object chains such as
  MON-050 would need long expressions or surrounding Go code.
- **A3. `opa eval` as an external process over a snapshot file.** Rejected by R1: a second executable to ship and
  version beside the one executable of ADR-0001.

## Consequences

Positive:

- A rule can be evaluated with the standard `opa` tooling, outside Fleet Manager, and the helper library is tested
  with `opa test`.

Negative:

- The project uses two languages, Go and Rego, with two test runners.
- OPA adds a sizeable dependency to the binary.
