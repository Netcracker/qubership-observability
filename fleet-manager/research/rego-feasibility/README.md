# Rego on Kubernetes API responses

[T001](../../docs/tasks/T001-rego-feasibility.md) tested whether Fleet Manager could evaluate checks in Rego using
Kubernetes list responses. The rules covered simple installation checks and checks that follow selectors, owner
references, or an active collector configuration. The [T001 result](../../docs/tasks/T001-rego-feasibility.md#result)
records the changes those checks required in the design.

## Inputs

- The study used OPA v1.23.0. The rule fixtures came from `helm template` on the
  [monitoring chart at `45a26a4`][monitoring-chart] and the [logging chart at `5c2646f`][logging-chart].
  Fixtures for runtime objects such as VMAgent, VMSingle, and collector DaemonSets were written by hand.
  The [rule pack](../../rules/checks/) holds those fixtures under each check's `testdata/`.
- The other inputs were trimmed snapshots of the four [T002 lab captures](../test-cluster/README.md).
  The [envtest scenarios](../../testdata/scenarios/) come from the same raw archive, kept outside Git.
  The archive SHA-256 is `850e4765facc398d79374ba1d6244c20140f16da4d3199f1cdcc58eb6466cc6a`.
  Trimming kept only the reads the rules declared, scoped to anchor namespaces where required.

[monitoring-chart]: https://github.com/Netcracker/qubership-monitoring-operator/tree/45a26a4838a43c84ac8e431e9acbc8f737c8fdfb/charts/qubership-monitoring-operator
[logging-chart]: https://github.com/Netcracker/qubership-logging-operator/tree/5c2646f05372d61ef7b9a4a88f2e050dbb500320/charts/qubership-logging-operator

## T001 snapshot format

```json
{
  "cluster": "name",
  "kubernetes": {
    "logging.netcracker.com/v1/loggingservices": {"outcome": "ok", "items": [{"metadata": {}, "spec": {}}]},
    "v1/nodes": {"outcome": "forbidden", "items": []}
  }
}
```

The key is `<group>/<version>/<resource>`, or `<version>/<resource>` for the core group. `outcome` is `ok`,
`forbidden`, `unsupported`, or `failed`. Items have the shape of a list response: no `kind` or `apiVersion` per item.
An `ok` read carries `items` as an array. The Kubernetes rule library treated an `ok` read without that array as
`failed`. See the [Design, section 3](../../docs/Design.md#3-collector) for the current format.

## Rules written

| Check | Rule lines | Tests | Fixtures | Repository path |
| --- | --- | --- | --- | --- |
| LOG-001 Installed collectors | 49 | 13 | 10 | [LOG-001](../../rules/checks/log_001/) |
| LOG-002 Standard container log input | 93 | 14 | 9 | [LOG-002](../../rules/checks/log_002/) |
| MON-020 Requested and materialized backend | 81 | 13 | 9 | [MON-020](https://github.com/Netcracker/qubership-observability/tree/f327465c72f09d391b22d1ea4248b6590e5d63ae/fleet-manager/rules/checks/mon_020) |
| MON-010 Monitoring operator self-monitor | 104 | 16 | 9 | [MON-010](../../rules/checks/mon_010/) |
| Shared libraries | 109 | 5 property tests, 4 on read outcomes | all | [Rule libraries](../../rules/lib/) |
| Label selector helper | 49 | 17 | none | [Rule libraries](../../rules/lib/) |
| MON-050 ServiceMonitor wiring | 114, plus 119 in the scrape library | 25 on snapshots the tests build, 6 on captures | captures only | [MON-050](../../rules/checks/mon_050/) |
| TRC-009 Active configuration and pipelines | 148 | 22 on snapshots the tests build, 3 on captures | captures only, two patched in tests | [TRC-009 analysis](analyses/TRC-009.md) |

The counts reflect the rules after the T001 fixes. The rule totals exclude comments and empty lines.

The [reference TRC-009 rule](checks/trc_009.rego) and [unit tests](checks/trc_009_test.rego) stay with the study.
The analysis preserves the three captured-snapshot tests as excerpts. No build, test target, or CI job executes
them. The rule counted a mode marker only when a pipeline used it. It checked `sentryreceiver` before the
`spanmetrics` connector and reported `problem` with the value `no pipeline` when no usable pipeline remained.

## Where the study's artifacts led

| Research artifact | Current implementation |
| --- | --- |
| Rule files, unit tests, and descriptions | [Rule pack](../../rules/) |
| Property and described-values tests | [Rule pack tests](../../rules/rule_pack_test.go) |
| Captured-snapshot tests | [Scenario harness](../../internal/scenario/) and [recorded scenarios](../../testdata/scenarios/) |
| Snapshot conversion and trimming | [Scenario recorder](../../tools/scenario/) |
| Catalog builder and rule evaluation | [Catalog loader](../../internal/catalog/) and [rule evaluator](../../internal/evaluate/) |

## Check card drafts

Four drafts removed duplicated text from the cards. The card no longer repeated the cluster name in a heading,
explained the value both under the value and in the catalog list, or repeated the manual steps as decision rules.
The reported value summarized the outcome, and the evidence showed the fields behind it.
[Design section 4](../../docs/Design.md#4-rules) and the
[description template](../../docs/templates/check-description.md) record the format.

The mockup passed the output of the CDN build of [marked 12.0.2][marked] to `innerHTML` without sanitizing it.
[ADR-0007](../../docs/adr/0007-own-markdown-subset-renderer.md) records the renderer decision.

[marked]: https://cdn.jsdelivr.net/npm/marked@12.0.2/marked.min.js

## Analyses

The [analyses](analyses/README.md) record the results on the test cluster and what each check showed about the design.
