# Decide from the cluster's contents, and split a check by component version only as an approved exception

## Status

Accepted

### Date

2026-12-08

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves how checks handle component versions.

### Related ADRs

- [ADR-0002: Evaluate checks with OPA embedded as a library, rules in Rego](0002-opa-rule-engine.md)
- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)
- [ADR-0009: Test checks on cases derived from recordings, not hand-made snapshots](0009-rule-cases-from-recordings.md)

## Context

Fleet Manager's checks read objects of Qubership components that come from different repositories with their own
releases: the monitoring operator, the logging operator, Kafka, Jaeger, the OpenTelemetry collector, the profiler, and
more ([check catalog](../../research/telemetry-checks/2026-11-13/catalog.md)). Nobody knows yet which versions of each
run in the fleet, or how many.

The research written so far asks for strict version gating. The catalog applies a rule only after a compatible
deployed version is identified ([check catalog, runtime
evidence](../../research/telemetry-checks/2026-11-13/catalog.md#runtime-evidence)).
The Claude Opus assessment proposes a compatibility range per rule, with unidentified versions giving `unknown`
([Claude Opus assessment, section 5](../../research/technologies-mvp/claude-opus.md#5-cost-boundary-for-extending)),
and the Astra assessment an `unsupported_version` outcome
([Astra assessment, collection contract](../../research/technologies-mvp/astra-high.md#collection-contract)).

What a rule reads changes at different rates:

- Core Kubernetes objects, such as Deployments, Services, and Nodes, keep their fields across releases; removals go
  through API deprecation ([Kubernetes API versioning](https://kubernetes.io/docs/reference/using-api/#api-versioning)).
- Kubernetes conventions recommend that a CRD that changes incompatibly gets a new API version, and that fields are
  added, not removed, within one version ([CRD
  versioning](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definition-versioning/)).
  Nothing enforces this for a CRD, so this record assumes that Qubership components follow it. The CRDs the first
  checks read, such as `PlatformMonitoring` `v1`, `LoggingService` `v1`, and `monitoring.coreos.com/v1`, have kept
  their versions.
- The conventions of a chart or an operator change without any API version: which section means "installed", the
  defaults, the names of the objects it creates. The test cluster met such changes: the monitoring chart has
  `certExporter` where the catalog names `sslExporter`, and the operators' image tags differ in their `v` prefix
  ([T002](../tasks/T002-test-cluster.md)). The first MON-020 rule copies the monitoring operator's `IsInstall()` and
  its in-memory defaulting of `PlatformMonitoring`, so its result depends on the operator version
  ([rego-feasibility findings, item 6](../../research/rego-feasibility/analyses/MVP-checks.md#findings)).

The cluster does not always show a component's version, and some APIs have no component version at all:

- An operator image tagged `main` or `latest`, or pulled by digest, carries no version.
- A built-in Kubernetes API changes version with Kubernetes, not with a component. EndpointSlice moved from
  `discovery.k8s.io/v1beta1` to `discovery.k8s.io/v1`, and Kubernetes 1.25 stopped serving `v1beta1`
  ([deprecated API migration guide](https://kubernetes.io/docs/reference/using-api/deprecation-guide/)).
- The collector records an API version that discovery does not find as `unsupported`
  ([low-level design, section 3](../Design.md#3-collector)), so a rule sees which versions of a resource the cluster
  serves.

The Qubership monitoring chart writes the chosen backend into the `PlatformMonitoring` explicitly. In the `vm-backend`
recording the VictoriaMetrics components have `install: true` and `spec.prometheus.install` is unset; in
`prometheus-backend`, `spec.prometheus.install` is `true` and no VictoriaMetrics component is set
(`testdata/scenarios/*/objects/monitoring.netcracker.com_v1_platformmonitorings.json`).

## Decision

We will run every rule on every version of its component, and a rule will decide how to read from what the cluster
shows: the API versions it serves, the fields its objects have, and the objects an operator created. We will split a
check into variants bounded by component version only for a change that the cluster's contents do not show, with the
reason in the check's description and the project owner's approval.

### Terms

- **Component**: a separately released Qubership product whose objects a check reads, such as the Qubership logging
  operator.
- **Served version**: an API version of a resource that the cluster's discovery lists. The collector records a declared
  version that is not served as `unsupported`.
- **Variant**: one Rego rule module of a check. A check has one variant, or several that differ in the component
  versions they apply to.
- **Bounds**: the `since` and `until` versions in a variant's `# METADATA`, compared as semantic versions of the
  variant's component.

### Rules

#### What a rule reads

- **R1** (`rules`). A rule decides from the snapshot alone: which API versions of a resource the cluster serves, which
  fields an object has, and which objects an operator created for an installation. A rule does not copy an operator's
  defaulting or other internal logic to predict what the operator does with an object.
- **R2** (`rules`). A rule declares in `needs` every API version it knows of each resource it reads, and reads one of
  them: the newest version the cluster serves, unless the rule states another order of preference and its description
  gives the reason. One function of the helper library makes this choice for every rule. The rule's result lists in
  `reads` only the version it read.

#### Variants and bounds

- **R3** (`rules`). A check is split into variants only for a change that the cluster's contents do not show: the same
  API version and the same fields, with a different meaning. The check's description gives that reason, and the
  project owner approves the split.
- **R4** (`rules`). A variant without `since` and `until` applies to every version of its component.
- **R5** (`rules`). A variant with bounds applies to versions from `since`, inclusive, up to `until`, exclusive. A
  variant may have only one of the two.
- **R6** (`rules`). The variants of one check share the check's ID and its description, apply to no version in common,
  and together apply to every version: one variant has no `since`, and one has no `until`. The rule pack test fails
  otherwise.

#### Choosing a variant

- **R7** (`evaluate`). For a check with several variants, the evaluator runs only the variant whose bounds contain the
  component version found in the cluster.
- **R8** (`evaluate`). When a check has several variants and the component version cannot be found, the check's result
  is a `limitation` with the reason "component version not identified".
- **R9** (`rules`). A component's version is found by a rule of the helper library over objects the snapshot holds,
  such as the operator's Deployment. Such a rule exists only for a component that has a check with several variants.

#### Tests

- **R10** (`tests`). Every variant with bounds has at least one scenario whose component version lies within them.

### Implementation notes

Adds no requirement. The library function that chooses a served version, the variant folders, which variant runs for
which version, and how a component's version is found are in the low-level design, section 4, "API versions" and
"Component versions" ([low-level design, section 4](../Design.md#4-rules)).

An invented example of R2: if the logging operator added `LoggingService` `v2` beside `v1`, LOG-001 would declare both
versions and read the one the cluster serves.

```rego
# METADATA
# custom:
#   needs:
#     - resource: logging.netcracker.com/v2/loggingservices
#     - resource: logging.netcracker.com/v1/loggingservices
package checks.log_001

loggingservices := k8s.served_version([
    "logging.netcracker.com/v2/loggingservices",
    "logging.netcracker.com/v1/loggingservices",
])
```

An invented example of R3, a change the cluster does not show: the Fluent Bit image that release 15.0.0 of the logging
operator ships stops reading container logs on nodes that run CRI-O. The `LoggingService`, the configuration the
operator writes, and every object it creates stay as they were, so only the operator's version tells LOG-002 which
behavior applies, and a variant bounded at 15.0.0 is justified.

### Justification

The fleet's versions are not known, so certifying every release and patch of every component is impossible in
principle; a rule that runs everywhere keeps giving results on versions nobody has tested, and the common case, where
nothing a rule reads has changed, needs no work at all (R4).

A rule that decides from what the cluster serves keeps working when a component's version cannot be found, and on
APIs that have no component version, such as EndpointSlice (R1, R2). Where an incompatible change comes with a new API
version, as Kubernetes conventions recommend, declaring every known version and reading the newest served one follows
the change without parsing any version. Reading one version while two are served keeps an object from being counted
twice during a migration (R2). Listing only the version read in `reads` keeps the unserved one from turning the
verdict into a limitation, which the evaluator does for every unavailable read a verdict depends on
([low-level design, section 4](../Design.md#4-rules)) (R2). Reading the objects an operator created, rather than
repeating its defaulting, keeps a rule right when the operator changes how it defaults (R1).

A variant bounded by component version does not catch a change on a new release: the last variant has no `until` (R6),
so a release nobody has tested runs the old variant's logic anyway, and only a recording on that release shows that a
rule no longer fits. Variants also cost version identification and give a limitation where the version cannot be
found (R8, R9), so they are kept for the one kind of change the cluster does not show, and each one is justified and
approved (R3).

Half-open bounds let the old and the new variant meet at one release with no version left between them, which "up to
and including" leaves at 14.9.3 or 14.10 (R5, R6). Keeping one check ID means the report, the fleet summary, and the
history see one check whatever variant ran (R6, R7). A version is identified only where a choice depends on it, so no
component needs version parsing before its first approved variant (R8, R9). A variant with bounds is code that only
some clusters run, so a scenario keeps it tested (R10, ADR-0004).

### Alternatives considered

- **A1. A compatibility range on every rule, with versions outside it giving `unknown`**, as the catalog and both
  technology assessments describe. Rejected by R4: every new release of a component would turn its checks into
  limitations across the fleet until someone widened the ranges.
- **A2. Running every rule everywhere and telling the reader when a result comes from a version no scenario covers.**
  Rejected by R4: checks run best effort, and a mark on every result from an untested version would cover most of an
  unknown fleet without telling the reader anything they could act on.
- **A3. Bounds "up to and including" a version.** Rejected by R5: two variants bounded at 14.9 and 15.0 leave versions
  between them uncovered.
- **A4. A new check ID for each component version.** Rejected by R6: the report would show the same check as several,
  and comparisons across clusters on different versions would break.
- **A5. Identifying every component's version and choosing a variant by it as the main way to follow a change**, as
  the first form of this record did. Rejected by R1 and R3: an operator image tagged `latest` or pulled by digest gives
  a limitation where the objects show the answer, built-in APIs such as EndpointSlice have no component version, and an
  incompatible change that follows Kubernetes conventions comes with a new API version that the cluster shows.
- **A6. Copying an operator's defaulting into the rules**, as the first MON-020 rule did. Rejected by R1: the rule then
  depends on the operator version and goes wrong without a sign when the operator changes its defaults.

## Consequences

Positive:

- Writing a check needs no knowledge of the versions in the fleet.
- A check gives results on an operator whose image carries no version.

Negative:

- Checks run best effort. On a version nobody tested, a result carries no mark of it, and the reader is not told that
  the check was not tested on their version.
- On a release that changes the meaning of what a rule reads without a new API version or a different field, the rule
  gives a wrong result until a recording or a report reveals it. A variant does not prevent this either, because the
  last variant runs on every later release. This is accepted, because the versions in the fleet are unknown and no set
  of tested versions could cover them.
- A component that changes a CRD incompatibly within one API version breaks the assumption of this record, and the
  rules that read that CRD give wrong results until a recording reveals it.
- Every API version a rule declares needs a recording that serves it, because the scenario coverage test requires a
  list of every declared resource in at least one scenario
  ([low-level design, adding a check](../Design.md#adding-a-check)).
- While a cluster serves two versions of a resource, the collector lists both.

Neutral:

- MON-020 and MON-050 change to read what the `PlatformMonitoring` explicitly requests and which backend objects the
  operator created ([low-level design, section 7](../Design.md#7-first-checks)).
