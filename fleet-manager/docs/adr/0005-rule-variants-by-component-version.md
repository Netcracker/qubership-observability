# Run every rule on every component version, and split a check into version variants only when a release breaks it

## Status

Accepted

### Date

2026-11-30

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves how checks handle component versions.

### Related ADRs

- [ADR-0002: Evaluate checks with OPA embedded as a library, rules in Rego](0002-opa-rule-engine.md)
- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)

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
- A CRD that changes incompatibly gets a new API version, and fields are added, not removed, within one version
  ([CRD
  versioning](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definition-versioning/)).
  The CRDs the first checks read, such as `PlatformMonitoring` `v1`, `LoggingService` `v1`, and
  `monitoring.coreos.com/v1`, have kept their versions.
- The conventions of a chart or an operator change without any API version: which section means "installed", the
  defaults, the names of the objects it creates. The test cluster met such changes: the monitoring chart has
  `certExporter` where the catalog names `sslExporter`, and the operators' image tags differ in their `v` prefix
  ([T002](../tasks/T002-test-cluster.md)). MON-020 copies the monitoring operator's defaulting logic, so it depends on
  the operator version ([rego-feasibility findings](../../research/rego-feasibility/analyses/MVP-checks.md#findings)).

## Decision

We will run every rule on every version of its component, best effort, write the first rules against the components'
current main releases, and split a check into variants bounded by component version only when a release breaks what
its rule reads.

### Terms

- **Component**: a separately released Qubership product whose objects a check reads, such as the Qubership logging
  operator.
- **Variant**: one Rego rule module of a check. A check has one variant, or several that differ in the component
  versions they apply to.
- **Bounds**: the `since` and `until` versions in a variant's `# METADATA`, compared as semantic versions of the
  variant's component.

### Rules

#### Variants and bounds

- **R1** (`rules`). A variant without `since` and `until` applies to every version of its component.
- **R2** (`rules`). A variant with bounds applies to versions from `since`, inclusive, up to `until`, exclusive. A
  variant may have only one of the two.
- **R3** (`rules`). The variants of one check share the check's ID and its description, apply to no version in common,
  and together apply to every version: one variant has no `since`, and one has no `until`. The rule pack test fails
  otherwise.

#### Choosing a variant

- **R4** (`evaluate`). For a check with several variants, the evaluator runs only the variant whose bounds contain the
  component version found in the cluster.
- **R5** (`evaluate`). When a check has several variants and the component version cannot be found, the check's result
  is a `limitation` with the reason "component version not identified".
- **R6** (`collect`). The collector identifies the version of every component that has a check with several variants.

#### Tests

- **R7** (`tests`). Every variant with bounds has at least one scenario whose component version lies within them.

### Implementation notes

Adds no requirement. When a release breaks a check, give the existing variant `until: <release>`, add a variant with
`since: <release>`, and add a scenario recorded on that release. Explain the difference in the step of the check's
description where it shows ("before 15.0 the field is `x`").

The example below is invented: suppose release 15.0.0 of the logging operator moves `spec.fluentd.containerLogging` to
`spec.fluentd.inputs.container.enabled`, and release 17.0.0 changes it again.

While nothing has broken, LOG-002 is one file with no bounds, and it runs on every version:

```rego
# rules/log_002.rego
# METADATA
# custom:
#   check: LOG-002
#   component: qubership-logging-operator
package fleet.checks.log_002
```

After 15.0.0, the old file gets `until`, and a new file starts at the same release:

```rego
# rules/log_002.rego
# METADATA
# custom:
#   check: LOG-002
#   component: qubership-logging-operator
#   until: 15.0.0
package fleet.checks.log_002
```

```rego
# rules/log_002_since_15_0_0.rego
# METADATA
# custom:
#   check: LOG-002
#   component: qubership-logging-operator
#   since: 15.0.0
package fleet.checks.log_002_since_15_0_0
```

After 17.0.0, the 15.0.0 variant gets `until: 17.0.0`, and `log_002_since_17_0_0.rego` starts with `since: 17.0.0`.
The variants then cover all versions as three adjacent ranges: up to 15.0.0, from 15.0.0 up to 17.0.0, and from 17.0.0.

Which variant runs for the version found in a cluster:

| Version found | One variant (before 15.0.0) | Three variants (after 17.0.0) |
| --- | --- | --- |
| `14.33.0` | `log_002` | `log_002` |
| `15.0.0-rc.1` | `log_002` | `log_002`: a prerelease sorts before its release |
| `15.0.0` | `log_002` | `log_002_since_15_0_0` |
| `16.4.2` | `log_002` | `log_002_since_15_0_0` |
| `17.0.0` | `log_002` | `log_002_since_17_0_0` |
| `v17.3.1` | `log_002` | `log_002_since_17_0_0`: the `v` prefix is ignored |
| none found: tag `main`, `latest`, or a digest | `log_002` | none; the result is a `limitation`: component version not identified |

A component's version is found by one Rego rule per component in `rules/lib/components.rego`, over objects the snapshot
already holds: the `app.kubernetes.io/version` label of the operator Deployment first, then the image tag of the
operator container chosen by name (`operator` in the logging operator's Deployment), not the first container, because a
workload can start with a sidecar: the Fluent Bit DaemonSet's first container is `configmap-reload`.

```rego
# rules/lib/components.rego
version["qubership-logging-operator"] := v if {
    d := operator_deployment("logging-operator")
    v := semver_or_undefined(object.get(d.metadata.labels, "app.kubernetes.io/version", ""))
} else := v if {
    d := operator_deployment("logging-operator")
    some c in d.spec.template.spec.containers
    c.name == "operator"
    v := semver_or_undefined(image_tag(c.image))
}
```

### Justification

The fleet's versions are not known, so certifying every release and patch of every component is impossible in
principle; a rule that runs everywhere keeps giving results on versions nobody has tested, and the common case, where
nothing a rule reads has changed, needs no work at all (R1). Breaking changes in what rules read are rare at the API
level and concentrated in chart and operator conventions, so they are handled where they happen, one check at a time
(R2, R3). Half-open bounds let the old and the new variant meet at one release with no version left between them, which
"up to and including" leaves at 14.9.3 or 14.10 (R2, R3). Keeping one check ID means the report, the fleet summary, and
the history see one check whatever variant ran (R3, R4). A version is identified only where a choice depends on it,
so no component needs version parsing before its first breaking change (R5, R6). A variant with bounds is code that only
some clusters run, so a scenario keeps it tested (R7, ADR-0004).

### Alternatives considered

- **A1. A compatibility range on every rule, with versions outside it giving `unknown`**, as the catalog and both
  technology assessments describe. Rejected by R1: every new release of a component would turn its checks into
  limitations across the fleet until someone widened the ranges.
- **A2. Running every rule everywhere and telling the reader when a result comes from a version no scenario covers.**
  Rejected by R1: checks run best effort, and a mark on every result from an untested version would cover most of an
  unknown fleet without telling the reader anything they could act on.
- **A3. Bounds "up to and including" a version.** Rejected by R2: two variants bounded at 14.9 and 15.0 leave versions
  between them uncovered.
- **A4. A new check ID for each component version.** Rejected by R3: the report would show the same check as several,
  and comparisons across clusters on different versions would break.

## Consequences

Positive:

- Writing a check needs no knowledge of the versions in the fleet.

Negative:

- Checks run best effort. On a version nobody tested, a result carries no mark of it, and the reader is not told that
  the check was not tested on their version.
- On a release that changes what a rule reads, the rule gives a wrong result until a scenario or a report reveals it.
  This is accepted, because the versions in the fleet are unknown and no set of tested versions could cover them.
