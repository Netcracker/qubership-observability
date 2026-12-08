# T001: Rego on real Kubernetes API responses

| Field | Value |
| --- | --- |
| Status | Done |
| Starts | When [T002](T002-test-cluster.md) has captured the API responses |
| Blocks | The MVP prototype |

## Task

This task finds out how well Rego fits Fleet Manager's checks, before the prototype is built on it. It writes working
Rego rules for the four MVP checks and for the hardest checks of the catalog, and runs them against real Kubernetes API
responses captured by [T002](T002-test-cluster.md). The answers decide whether the collector, the evaluator, and the
result format of the [low-level design](../Design.md) fit, and which helper functions the CLI must provide.

The task needs no Go code: the rules run with `opa eval` and `opa test` over the captured files.

### MVP checks

MON-020, MON-010, LOG-001, and LOG-002, as [design section 7](../Design.md#7-first-checks) describes them. They show the
cost of a simple rule and serve as the baseline for the complex ones.

### Complex checks

Each check is chosen for a kind of difficulty the MVP checks do not have.

| Check | What makes it hard |
| --- | --- |
| MON-050 ServiceMonitor wiring | Full label selectors (`matchExpressions` with `In`, `NotIn`, `Exists`, `DoesNotExist`); namespace selector of the monitor; named and numeric ports; Service `targetPort` to Pods and EndpointSlices; one result per service; one namespace denied while others are readable |
| MON-021 and MON-024 Backend selection | `nil` and empty selectors mean different things; default namespace exclusion; the outcome depends on which backend MON-020 found, so one check needs another check's conclusion |
| TRC-009 Active configuration and pipelines | Follow a Deployment argument and volume mount to a ConfigMap key; parse YAML inside the ConfigMap; resolve every pipeline reference |
| LOG-003, LOG-006, LOG-008 Log paths, custom pipeline rules, configuration evidence | Fluent Bit and FluentD configuration formats that are not YAML; configuration held in Secrets, which the collector does not read; glob patterns against runtime-specific log paths; per-service results |
| MON-048 Generated probe targets | One Probe per configured target; different resource kinds for the Prometheus and VictoriaMetrics backends |
| INF-MON-KAF-001 Kafka monitoring agent | A third-party CR (`KafkaService`); resource names built from the CR name; an environment variable that overrides the CR |
| TRC-003 Java agent injection | Annotations on the namespace or on the Pod template; comparing them with what admitted Pods actually contain |
| US-4 VictoriaLogs link | Finding the user-facing URL from an Ingress or HTTPRoute; building a link with filters and escaping it |

The criteria of each check are in the [check catalog](../../research/telemetry-checks/2026-11-13/catalog.md).

### Method

For each check:

1. Build its snapshot input from the captured responses in `research/rego-feasibility/api/`, in the format of
   [design section 3](../Design.md#3-collector). A catalog value the cluster does not show gets an input edited from a
   captured one, and the edit is noted.
2. Write the rule in Rego with its `needs` block, as [design section 4](../Design.md#4-rules) describes, and its tests
   for every catalog value, a denied read, and a missing API.
3. Where Rego cannot express a step, or expresses it badly, write the signature of the helper it needs and what it
   returns.
4. Record what the collector or the result format lacks for this check.

### Questions to answer

- **Helpers.** Which of these are needed, and does each go in Rego (`rules/lib/`) or in Go as a custom built-in:
  Kubernetes label selector matching, named port resolution, Service to Pod and EndpointSlice resolution, YAML parsing
  (OPA has `yaml.unmarshal`), Fluent Bit and FluentD configuration parsers, glob and path matching (OPA has
  `glob.match`), component version identification and version ranges, URL building and redaction.
- **Dependencies between checks.** Whether a check may read another check's result (MON-050 needs the backend from
  MON-020, MON-021, and MON-024), or whether shared facts, such as "the active backend" or "the services of a
  namespace", are computed once in a shared layer that several checks read.
- **Service scope.** What a "service" is in a per-service result (a Service, a workload, an application label), and how
  per-service results carry their own limitations.
- **Collection scope.** Whether `needs` with anchor namespaces is enough, or whether some checks need reads that depend
  on earlier results, such as the ConfigMap that a Deployment mounts.
- **Secrets.** Whether metadata-only Secret reads (names and keys, no values) are enough for LOG-008 and MON-060.
- **Result format.** Whether `status`, `value`, `reason`, and `evidence` are enough, or a check needs a structured value
  such as a list of pipelines or targets.
- **Snapshot size.** Which reads are cluster-wide for large kinds (Pods, EndpointSlices, ConfigMaps), and whether they
  need to be scoped or projected to a few fields.

### Done when

- Every check has a working rule, its tests, its inputs, and its notes in `research/rego-feasibility/<check-id>/`,
  and `opa test` passes over all of them.
- The result below says how well Rego fits the simple and the complex checks, with the size of each rule and what was
  hard.
- Every question above has an answer in the result below.
- The changes the answers require are made in [Design.md](../Design.md), and in new or amended records under
  [docs/adr](../adr/) where a decision changes.

## Result

Done, with a narrower scope than planned. The owner narrowed the task to its question: whether the hardest checks
require a change in the architecture before the code is written. Checks are then written for real, one at a time,
against the component repositories and tested as they are written. The checks not taken apart here (MON-021, MON-024,
MON-048, LOG-003, INF-MON-KAF-001, TRC-003, and the VictoriaLogs link) are left to that work.

Taken apart, one analysis file each in
[research/rego-feasibility/analyses/](../../research/rego-feasibility/analyses/README.md):

| Check | Rule | Verdict |
| --- | --- | --- |
| LOG-001, LOG-002, MON-010, MON-020 | Written, tested on rendered fixtures and on the T002 captures | Fit Rego |
| MON-050 | Written, tested on the T002 captures | Fits; result entries need a `monitor` field |
| TRC-009 | Written, tested on the T002 capture and two variants patched from it | Fits; needs label-scoped anchors |
| LOG-008 | Not written; answered from the captured objects | Fits; Secret metadata gives names, not keys |
| LOG-006 | Not written; answered from the captured objects | Fits; the custom rules are LoggingService fields |

The rules pass 66 tests with OPA v1.23.0.

**The architecture holds.** Every check fits the snapshot, the evaluator, and Rego rules over the snapshot. Rego covered
full label selectors, YAML parsing, object chains, and owner references with no custom Go built-in. No parser for
Fluent Bit or FluentD configuration is needed, because that configuration sits in Secrets, which are not read.

**The design changed** before the code, in [Design.md](../Design.md) and [Architecture.md](../Architecture.md):
anchors can be a kind with a label; Secrets are read as metadata only; evidence never carries the raw text of a
configuration, and a dumped snapshot is sensitive; the collector reads whole collections and accepts a plain-text
error body; rules keep shared facts in libraries, use total functions and `else` chains; check descriptions follow one
format; component versions follow [ADR-0005](../adr/0005-rule-variants-by-component-version.md). Schema `0.3.0`, with
the `monitor` field of a service entry, is part of [T003](T003-catalog-pipeline.md).

**Not supported, by design:** reading Secret data, interpreting custom filters or Lua scripts, and telling apart states
that differ only in a Helm value.

**Open catalog questions** are listed in the analyses' summary and are settled when each check is written for real.

Answers to the questions of the task:

| Question | Answer |
| --- | --- |
| Helpers | Label selectors, YAML, pipeline resolution, and owner references are Rego in `rules/lib/`; no Go built-in so far |
| Dependencies between checks | Shared facts in libraries; a check never reads another check's result |
| Service scope | One entry per monitor and Service |
| Collection scope | Anchors by installation resource or by a kind with a label; no read depends on a value inside another object |
| Secrets | Metadata only: enough for names and existence, not for keys |
| Result format | `status`, a short `value`, `reason`, and `evidence` with derived values are enough; list-valued results stay a catalog question |
| Snapshot size | All 78 reads of the test cluster take 2.2 MB; the largest are GrafanaDashboards (0.7 MB), Pods, and ConfigMaps. The collector reads only what the rules' `needs` declare, and ConfigMaps only in anchor namespaces, so no projection is needed for now |

## Defects found after the result

On December 1, 2026, the rules for LOG-001, MON-050, and TRC-009 and their libraries were ported to Python and both
versions were run over the same inputs: 46 snapshots (the 41 in `testdata/`, two TRC-009 variants, and three where every
read is denied, unsupported, or failed) and 579 snapshots edited from them, with fields removed, set to `null`, or
emptied, invalid selectors, and unusual YAML. On every unedited snapshot the two versions agree. On the edited ones, the
Rego rules are wrong in the cases below. The
[env-checker study](../../research/env-checker/README.md#5-rule-engine-rego-or-python) records the results and
the [measurement method](../../research/env-checker/README.md#8-how-it-was-measured).

### Defects

| # | Check | Input | The rule returns | Expected | Seen in real data |
| --- | --- | --- | --- | --- | --- |
| D1 | MON-050 | The `VMAgent` or `Prometheus` has no `spec`, a `spec` that is not an object, or `selectAllByDefault: null` | `ok`, "selected and structurally wired": `scrape.selection` is undefined, so the backend step is skipped | The monitor is unselected, as the backend's defaults decide, or a limitation | Unlikely, but an undefined helper must never let a check pass |
| D2 | MON-050 | `namespaceSelector: {matchNames: []}` or `matchNames: null` | `problem`, no selected service: the rule selects no namespace | The monitor's own namespace is selected, as in prometheus-operator's `getNamespacesFromNamespaceSelector` (`pkg/prometheus/promcfg.go`) | Likely: a Helm template can render an empty list |
| D3 | MON-050 | A ServiceMonitor without `spec` or without `spec.selector` | The monitor is missing from the result | An entry for the monitor with a limitation, "selector is invalid" | Unlikely: the CRD requires `selector` |
| D4 | MON-050 | `null` in `matchExpressions`, `matchLabels`, or `values` of a selector | The selector is invalid or selects nothing | `null` is treated as absent, as Kubernetes treats it | Unlikely: the API server drops `null` from fields whose schema is not nullable |
| D5 | MON-050 | An EndpointSlice endpoint with no `conditions.ready` | The endpoint counts as not ready | The endpoint counts as ready: the EndpointSlice API reference says a missing `ready` is to be read as true | Possible |
| D6 | MON-050 | The `PlatformMonitoring` read is denied (HTTP 403) | A limitation with the reason "no single PlatformMonitoring" | The limitation names the denied read, as `k8s.reason` does for other reads | Likely: a restricted account |
| D7 | All three | A read with outcome `ok` and no `items` | Inconsistent: `count()` gives no conclusion, while comprehensions read an empty list and return definite problems, such as "no ready endpoint" for every monitor when EndpointSlices have no `items`. The comment in `lib/kubernetes.rego` says the opposite | One behavior, fixed in the snapshot contract of [design section 3](../Design.md#3-collector): either an `ok` read always carries `items`, or a missing `items` gives a limitation | Depends on whether the collector writes an empty list as `null` |
| D8 | LOG-001 | `spec.fluentbit.aggregator.install: null` | `problem`, "the LoggingService has neither a fluentd nor a fluentbit section" | FluentBit is reported | Unlikely, for the reason in D4 |
| D9 | TRC-009 | A section written as a bare key with no body, such as `receivers:` or `connectors:` | `declared()` is undefined, so references to undeclared components are not reported, or a pipeline is left out of the evidence | The section is read as empty, and the dangling references are reported | Likely: valid YAML that people write |
| D10 | TRC-009 | `args: null` on the collector container | "no --config argument" | The arguments are read as empty | Unlikely, for the reason in D4 |
| D11 | TRC-009 | The configuration volume is an `emptyDir` | "no --config argument" | A limitation that names the volume type | Possible |
| D12 | TRC-009 | The ConfigMap volume maps keys to other paths with `items` | The rule reads a key that the Pod does not mount at that path | The key is resolved through `items` | Possible |
| D13 | TRC-009 | A component key or a pipeline reference is a number in YAML | The reason prints `%!s(int64=1)` | The number is printed as written | Rare |
| D14 | MON-020, MON-050 | `install: null` or `image: null` on a VictoriaMetrics component of the `PlatformMonitoring` | `install: null` counts as not installed, `image: null` as set | `null` is unset: the component is installed unless `install` is `false`, and an image must be set | Unlikely, for the reason in D4 |
| D15 | MON-010 | `matchExpressions: null` in the PodMonitor selector | A limitation, "uses matchExpressions" | `null` is absent, and the `matchLabels` selector is evaluated | Unlikely, for the reason in D4 |
| D16 | LOG-002 | Fluent Bit installed with `containerLogging: true`, and no node in the snapshot, or a node without `status.nodeInfo.containerRuntimeVersion` | `ok`, `Configured`: such a node is skipped | A limitation that names the nodes without a runtime | Unlikely: the kubelet reports the runtime |
| D17 | LOG-002 | An installed collector with `containerLogging` absent or `null` | A limitation, "containerLogging is not set" | `Not configured`: the operator reads the flag into a Go `bool`, so the collector gets no container input | Possible: the chart renders an unset value as `null` |
| D18 | MON-010 | The PodMonitor's `namespaceSelector.matchNames` lists namespaces without the operator's | `ok`, `present` | `problem`, `selector mismatch`: prometheus-operator's `getNamespacesFromNamespaceSelector` scrapes only the listed namespaces | Possible |
| D19 | MON-010 | An endpoint selects its port by `portNumber` or a numeric `targetPort` that the operator's pod does not expose | `ok`, `present`: only `port` names were compared | `problem`, `selector mismatch`; the port is the first of `port`, `portNumber`, and `targetPort` that is set, as in `generatePodMonitorConfig` | Possible |
| D20 | MON-020, MON-050 | A `VMAgent`, `VMSingle`, or `Prometheus` in the `PlatformMonitoring` namespace that the installation does not own | Counted as the installation's backend | Only an object with a controller reference to the `PlatformMonitoring` counts, as `CreateResource` in `controllers/utils/common.go` sets it | Possible: another tool's object in the same namespace |
| D21 | MON-050 | A monitor that the backend does not select, or whose selection cannot be evaluated, and that selects no Service | `problem`, `no selected service` | The backend's verdict: `monitor unselected`, or the limitation that names its cause | Possible |
| D22 | TRC-009 | No pipeline with a receiver and an exporter, or a mode marker (`sentryreceiver`, the `spanmetrics` connector) that no pipeline uses | A mode: `Sentry envelopes`, `span metrics`, or `custom` | `problem`, `no pipeline`, because the collector does not start without one; a marker counts only when a pipeline uses it | Possible: a hand-written `CONFIG_MAP` |
| D23 | LOG-001, LOG-002 | Both collectors with the aggregator; one collector configured and another not; a denied read in LOG-002 | `FluentD; FluentBit HA`, unlisted; a value built from each collector's state; `unknown` beside the listed `Unknown` | Every value listed in the description, tested against the generated catalog entries | Yes: fixtures have each |

D11 and D12 were found by reading the rule; the Python port has the same behavior, so the comparison did not show them.
D14 and D15 were found by a review of these fixes: they are D8 and D4 in libraries the first pass did not reach. D16 to
D23 were found by the review of [pull request #384](https://github.com/Netcracker/qubership-observability/pull/384) and
checked against these sources:

- Logging Operator v14.33.0
  [LoggingService types][loggingservice-types]
  and
  [LoggingService controller][loggingservice-controller].
- Monitoring Operator v0.88.1
  [common helpers][common-helpers]
  and
  [PlatformMonitoring types][platformmonitoring-types].
- Prometheus Operator v0.90.1
  [configuration generation][configuration-generation].
- Qubership OpenTelemetry Collector v1.4.0
  [metrics collector template][otel-metrics-template].

[loggingservice-types]: https://github.com/Netcracker/qubership-logging-operator/blob/v14.33.0/api/v1/loggingservice_types.go
[loggingservice-controller]: https://github.com/Netcracker/qubership-logging-operator/blob/v14.33.0/controllers/loggingservice_controller.go
[common-helpers]: https://github.com/Netcracker/qubership-monitoring-operator/blob/v0.88.1/controllers/utils/common.go
[platformmonitoring-types]: https://github.com/Netcracker/qubership-monitoring-operator/blob/v0.88.1/api/v1/platformmonitoring_types.go
[configuration-generation]: https://github.com/prometheus-operator/prometheus-operator/blob/v0.90.1/pkg/prometheus/promcfg.go
[otel-metrics-template]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/v1.4.0/charts/open-telemetry-collector/templates/metrics_collector_config.yaml

### Fixed when

- Every defect above has a test in `research/rego-feasibility/` that fails on the current rules and passes after the
  fix.
- D7 is settled in [design section 3](../Design.md#3-collector), and the rules and `lib/kubernetes.rego` follow it.
- `opa test --ignore api .` passes.

### Fixed

The defects were fixed on December 1, 2026. Each has a test in `research/rego-feasibility/` that failed on the rules
before the fix and passes after it. A test marked as a control passed before the fix too; it shows that the fixed rule
still gives the expected value next to the failing case.

- D1: `checks/mon_050_test.rego`: `test_a_vmagent_without_spec_leaves_the_monitor_unselected`,
  `test_a_vmagent_with_null_spec_leaves_the_monitor_unselected`,
  `test_select_all_by_default_null_leaves_the_monitor_unselected`,
  `test_a_prometheus_without_spec_leaves_the_monitor_unselected`,
  `test_a_backend_spec_that_is_not_an_object_is_a_limitation`,
  `test_select_all_by_default_that_is_not_a_boolean_is_a_limitation`
- D2: `checks/mon_050_test.rego`: `test_empty_match_names_select_the_monitors_own_namespace`,
  `test_null_match_names_select_the_monitors_own_namespace`
- D3: `checks/mon_050_test.rego`: `test_a_monitor_without_selector_gets_a_limitation`,
  `test_a_monitor_without_spec_gets_a_limitation`
- D4: `lib/selectors_test.rego`: `test_null_match_labels_is_read_as_absent`,
  `test_null_match_expressions_is_read_as_absent`, `test_null_values_of_exists_is_read_as_absent`;
  `checks/mon_050_test.rego`: `test_a_monitor_with_null_match_labels_selects_the_service`
- D5: `checks/mon_050_test.rego`: `test_an_endpoint_without_a_ready_condition_counts_as_ready`,
  `test_an_endpoint_without_conditions_counts_as_ready`
- D6: `checks/mon_050_test.rego`: `test_a_denied_platformmonitoring_read_is_named`
- D7: `lib/kubernetes_test.rego`: `test_an_ok_read_without_items_is_a_failed_read`,
  `test_an_ok_read_with_null_items_is_a_failed_read`, `test_items_in_is_undefined_for_a_read_without_items`;
  `lib/property_test.rego`: `test_all_ok_without_items_gives_only_limitations`; `checks/mon_050_test.rego`:
  `test_endpointslices_without_items_give_a_limitation`, `test_services_without_items_give_a_limitation`;
  `checks/trc_009_test.rego`: `test_configmaps_without_items_give_a_limitation`,
  `test_deployments_without_items_give_a_limitation`
- D8: `checks/log_001_test.rego`: `test_aggregator_install_null_is_fluentbit`
- D9: `checks/trc_009_test.rego`: `test_a_bare_connectors_key_still_reports_dangling_references`,
  `test_a_bare_receivers_key_declares_no_receiver`, `test_a_pipeline_with_a_bare_receivers_key_stays_in_the_evidence`,
  `test_a_pipeline_written_as_a_bare_key_stays_in_the_evidence`
- D10: `checks/trc_009_test.rego`: `test_null_args_leave_the_config_in_command`
- D11: `checks/trc_009_test.rego`: `test_a_configuration_on_an_emptydir_volume_is_a_limitation`,
  `test_two_containers_with_a_config_argument_are_a_limitation`
- D12: `checks/trc_009_test.rego`: `test_a_path_that_items_do_not_list_is_missing`
- D13: `checks/trc_009_test.rego`: `test_a_numeric_reference_is_printed_as_written`
- D14: `checks/mon_020_test.rego`: `test_a_null_vmoperator_install_flag_requests_victoriametrics`, and
  `test_a_null_vmoperator_image_requests_no_backend`, added later for the image half; it passes on the fixed rules and
  fails when `lib/monitoring.rego` reads a `null` image as set
- D15: `checks/mon_010_test.rego`: `test_null_match_expressions_is_read_as_absent`
- D16: `checks/log_002_test.rego`: `test_a_node_without_a_runtime_is_a_limitation`, `test_no_node_is_a_limitation`
- D17: `checks/log_002_test.rego`: `test_an_absent_container_logging_flag_is_not_configured`,
  `test_a_null_container_logging_flag_is_not_configured`,
  `test_a_container_logging_flag_that_is_not_a_boolean_is_a_limitation`
- D18: `checks/mon_010_test.rego`: `test_match_names_without_the_operator_namespace_is_a_mismatch`; control:
  `test_match_names_with_the_operator_namespace_is_present`
- D19: `checks/mon_010_test.rego`: `test_a_port_number_the_pod_does_not_expose_is_a_mismatch`,
  `test_a_numeric_target_port_the_pod_does_not_expose_is_a_mismatch`; controls:
  `test_a_port_number_the_pod_exposes_is_present`, `test_a_port_name_takes_precedence_over_the_port_number`
- D20: `checks/mon_020_test.rego`: `test_a_vmagent_of_another_owner_is_missing`,
  `test_a_vmagent_without_owner_is_missing`; `checks/mon_050_test.rego`:
  `test_a_vmagent_of_another_owner_is_not_the_backend`,
  `test_a_second_vmagent_of_another_owner_leaves_the_backend_selected`
- D21: `checks/mon_050_test.rego`: `test_an_unselected_monitor_without_a_service_is_unselected`,
  `test_a_monitor_without_a_service_keeps_the_backend_limitation`,
  `test_an_unselected_monitor_without_selector_is_unselected`
- D22: `checks/trc_009_test.rego`: `test_a_configuration_without_pipelines_has_no_pipeline`,
  `test_a_pipeline_without_exporters_is_no_pipeline`, `test_an_unwired_sentryreceiver_is_custom`,
  `test_an_unwired_spanmetrics_connector_is_custom`, `test_a_spanmetrics_connector_on_one_side_only_is_custom`;
  controls: `test_a_wired_sentryreceiver_is_sentry_envelopes`, `test_a_wired_spanmetrics_connector_is_span_metrics`,
  `test_both_markers_wired_are_sentry_envelopes`
- D23: `tests/test_described_values.py`: `test_every_returned_value_and_status_is_described`;
  `checks/log_002_test.rego`: `test_mixed_is_partly_configured`

Where the defect table left the outcome open, the fixes decide as follows. A backend `spec` that is absent or `null` is
empty, so the operator's defaults leave the monitor unselected; a `spec` that is not an object, or a
`selectAllByDefault` that is not a boolean, gives a limitation (D1). A ConfigMap volume whose `items` do not list the
`--config` path gives `problem`, `missing`, because Kubernetes projects only the listed keys (D12). Two containers with
a `--config` argument give a limitation rather than a conflict error (D11).

MON-020 names the denied `PlatformMonitoring` read correctly; `test_denied` in `checks/mon_020_test.rego` now asserts
the reason, so that it stays correct.

D16 to D23 decide as follows. LOG-002 reports one collector configured and another not as `Partly configured`, with each
collector's state in the reason, and uses the shared `unknown` for every limitation (D23). The backend objects of an
installation are those `lib/monitoring.rego` finds with `owned`, and MON-020 and MON-050 both read them (D20). MON-050
gives a monitor that selects no Service the backend's verdict before its own (D21). TRC-009 checks the mode markers in
a fixed order, `sentryreceiver` first, so a configuration with both wired is `Sentry envelopes` (D22).

The property tests in `lib/property_test.rego` now require a limitation from every check on each snapshot where no read
succeeded. Before, a check that returned no result passed them, because they failed only on a definite status.

`opa test --ignore api .` passes 142 tests, and `python3 -m unittest discover -s tests` in the same folder passes. The
Python port was changed the same way where it shared a defect (D5, D11, D12, D14) and where the Rego rules now decide
differently (D1, D6, D7, D20, D21, D22, a pipeline written as a bare key); it has no port of LOG-002, MON-010, or
MON-020. Its 38 tests pass, and `python3 -m tools.diff_vs_opa` finds 0 mismatches over the 646 snapshots.

The LOG-001, LOG-002, MON-010, MON-020, and MON-050 rules and unit tests moved to [the rule pack](../../rules/).
The cross-check tests moved to [rule_pack_test.go](../../rules/rule_pack_test.go). The
[TRC-009 analysis](../../research/rego-feasibility/analyses/TRC-009.md) links to the reference rule and tests.
