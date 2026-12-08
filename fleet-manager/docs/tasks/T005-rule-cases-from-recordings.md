# T005: Rule cases from recordings, and rules that decide from the cluster's contents

| Field | Value |
| --- | --- |
| Status | In review |
| Starts | Ready: the decisions and the scenarios it builds on exist |
| Lands in | Pull request #384, branch `feat/fleet-manager` |

It builds on [ADR-0005](../adr/0005-rule-variants-by-component-version.md) and
[ADR-0009](../adr/0009-rule-cases-from-recordings.md), and on the four scenarios of [T003](T003-catalog-pipeline.md)
in `testdata/scenarios/`.

## Task

Build what ADR-0005 and ADR-0009 decided. Each check is tested on the recorded scenarios and on cases derived from them,
in memory, through the evaluator; the check folders keep only `check.md` and `rule.rego`; and MON-020 and MON-050 stop
copying the monitoring operator's defaulting. The target design is in [Design.md](../Design.md): section 4, "API
versions" and "Writing rules"; section 7, the notes on MON-020 and MON-050; and section 9, "Case tests" and "Adding a
check". Agents get a skill, installed from an APM package at the repository root, that walks them through adding a
check.

### Steps

1. **Case test.** In `internal/scenario`, build each case as Design section 9, "Case tests", describes: start from
   the scenario as the replay sees it, with its own denials, omitted CRDs, and absences; apply the case's `edits`
   (patch, add, delete), `deny`, and `omitCRDs`; select anchored reads again; validate the custom resources against
   their CRD schemas; run the evaluator, failing on any defect; and compare every check with `expect` and `expected/`.
   As a control, build each scenario without a case and compare it with its `expected/`; settle how that comparison
   treats the API server's own `default/kubernetes` Service and EndpointSlice, which a replay reads from envtest and
   the recording holds from kind.
2. **Dry run of built-in objects.** In the envtest scenario test, send each built-in object that a case of the
   scenario patches or adds to the API server as a server-side dry run, and fail with the case, the object, and the
   field when the API server rejects it.
3. **Rule pack tests.** Run `TestRulePackValues` and `TestRulePackOneDeniedRead` over the scenarios and the cases
   instead of the hand-made inputs. Move `TestMON050MonitorEndpointColumns` onto a scenario or a case. Move
   `TestMON050MalformedReadsRemainLimitations` into the evaluator's tests: a successful read without `items` is not a
   state a change to a recording can produce, and Design section 3 already defines its outcome. Keep
   `TestMON050PreservesScanResults` in `internal/evaluate/mon050_test.go` as it is: it compares the indexed MON-050
   rule's whole output on five generated large snapshots with the output of the unindexed rule, so it guards the
   equivalence and the speed of the indexing, not a situation a check meets. When step 8 changes MON-050's results on
   those snapshots, update its baseline files in the same commit and record why in the result.
4. **Rule coverage.** Let the evaluator take OPA's coverage tracer (`github.com/open-policy-agent/opa/v1/cover`) in
   tests without changing how the binary evaluates. Add the test that fails on a line of a check's rule that no
   scenario and no case evaluates, leaving out only each rule's `default result` line.
5. **Check folder test.** Fail when a check folder holds anything other than `check.md`, `rule.rego`, and
   `since_<release>/rule.rego`.
6. **Move the 66 hand-made inputs into cases.** For each input in `rules/checks/*/testdata/` (LOG-001 10, LOG-002 9,
   MON-010 9, MON-020 10, MON-050 28), decide one of: a scenario already gives that result, so the input goes; a case
   with a realistic `why` replaces it; it is a corner case and goes on the review list below; or it tests the evaluator
   and moves there (step 3). Then remove every `rule_test.rego` and `testdata/` from the check folders.
7. **Served API versions.** Add `served_version` to `rules/lib/kubernetes.rego`, as Design section 4, "API versions",
   describes, with a Rego test whose inline inputs cover:
   - only the older version served, which it returns;
   - only the newer version served, which it returns;
   - both served, with the keys newest first, where it returns the newer one;
   - both served, with a rule that prefers the older one and lists it first, where it returns the older one;
   - neither served, where it returns the first key, and `limitation_for` gives "the cluster does not serve";
   - the preferred version served but `forbidden`, and again `failed`, with the other version readable, where it
     returns the preferred key and `limitation_for` gives that read's limitation, with no fallback.

   No current rule reads a resource that the supported components serve in a second API version. If one is found,
   record a scenario that serves that version before a rule declares it.
8. **MON-020 and MON-050.** Remove the copy of `IsInstall()` and the operator's defaulting from
   `rules/lib/monitoring.rego`. MON-020 compares the explicit `install: true` of a backend with the backend objects
   whose controller is the `PlatformMonitoring`, and MON-050 takes the active backend from those objects. Agree with the
   project owner on MON-020's values for a `PlatformMonitoring` that requests no backend explicitly, for a cluster where
   no backend object exists, and for one that requests both backends. Then update MON-020's `check.md`, regenerate
   `expected/` with `-update`, and add the cases the new values need.
9. **APM package at the repository root.** Add `apm.yml` and a local `.apm/` package with the "add a check" skill,
   `.apm/skills/<name>/SKILL.md`, and its paired `.apm/instructions/<name>.instructions.md`. `apm install` deploys
   them, and `apm compile` renders the root `AGENTS.md`, which points to `fleet-manager/AGENTS.md`; agents start from
   the repository root. The skill links to Design.md "Adding a check", "API versions", and "Case tests" instead of
   repeating them. It also says how an agent asks the project owner to approve a corner case or a version variant.
   Point the "Checks" section of `fleet-manager/AGENTS.md` to the skill.
10. **Build and CI.** `make rego-test` runs only the tests of `rules/lib/`. The case and coverage tests run in
   `make unit-test` and in the workflow's unit test job. Check that the workflow's path filters include the cases.
11. **Documents.** Remove from Design.md the "until T005" statements and the target-design notes, and update section
    9's measurements if the case test adds noticeable time.

### Corner cases for the owner's review

These MON-050 inputs test a missing, null, or invalid field. Each needs a `why` that names where the field takes that
form in a real cluster; otherwise it is a corner case, which the project owner approves or rejects. When a rejected
input was the only one to reach a branch, the coverage test reports the branch. Removing the case does not show that
the branch is dead: remove the code only with evidence that no real cluster reaches it, such as the CRD schema
rejecting the input, or keep it covered by another realistic case.

| Input | What it sets |
| --- | --- |
| `vmagent-without-spec` | A VMAgent with no `spec` |
| `vmagent-null-spec` | A VMAgent with `spec: null` |
| `prometheus-without-spec` | A Prometheus with no `spec` |
| `invalid-backend-spec` | A backend `spec` that is not an object |
| `null-select-all` | `selectAllByDefault: null` |
| `invalid-select-all` | `selectAllByDefault` that is not a boolean |
| `no-spec` | A ServiceMonitor with no `spec` |
| `no-selector` | A ServiceMonitor with no `selector` |
| `null-match-labels` | A selector with `matchLabels: null` |
| `null-match-names` | A namespace selector with `matchNames: null` |
| `empty-match-names` | A namespace selector with `matchNames: []` |
| `no-ready-condition` | An endpoint whose conditions have no `ready` |
| `no-endpoint-conditions` | An endpoint with no `conditions` |
| `endpoint-without-port` | A monitor endpoint with neither `port` nor `targetPort` |

The schema check rejects some of these: the `t002-kind` CRDs require `spec`, `spec.selector`, and `spec.endpoints` of a
ServiceMonitor and `spec` of a Prometheus. An input of any other check that has no realistic `why` goes on this list
too.

## Done when

- Every check folder holds only `check.md` and `rule.rego`. The check folder test fails on a file added to one, shown by
  a red run.
- Every case has a `why`, and every corner case has the owner's approval.
- The case test passes. Red runs show it failing on:
  - a case without `why`;
  - a patch that breaks a CRD schema;
  - a check listed in `expect` whose result does not change;
  - a check whose result changes but is not listed;
  - a removed service entry that `expect` does not list;
  - a rule whose status and value match `expect` but which produces an evaluator defect.
- The envtest scenario test passes, and a red run shows it rejecting a case that sets a Service's `spec.type` to
  `Bogus`, which is a valid string but not a valid Service type.
- Each scenario built in memory without a case gives its `expected/`; for `denied`, LOG-001 is the limitation for the
  403 on `loggingservices`.
- Every value in each `check.md` is given by a scenario or a case, and the rule coverage test passes. A red run shows
  the coverage test failing when the only case that reaches a branch is removed.
- The single-denied-read test runs over the scenarios and the cases.
- `rules/lib/monitoring.rego` copies no operator logic. MON-020's values are agreed with the owner and described in its
  `check.md`, and MON-050 takes the active backend from the objects the operator created.
- `served_version` exists and its Rego test covers every input of step 7.
- `make unit-test`, `make rego-test`, `make envtest`, and `make web-test` pass locally and in CI.
- From a fresh clone, `apm install` deploys the skill, `apm compile` renders a root `AGENTS.md` that points to
  `fleet-manager/AGENTS.md`, and an agent started at the repository root finds the skill.
- Design.md describes what is built, with no "until T005" statements left.

## Result

The four scenario recordings and 61 derived cases replace the 66 hand-made snapshots. The case test validates
patched and added custom resources against the recorded CRD schemas. Envtest dry-runs built-in edits. The four
recordings produce their expected results in both test paths, including LOG-001's 403 in `denied` and the
`default/kubernetes` service entry. Existing workflow path filters cover the case directories.

`TestRulePackValues`, `TestRulePackUnavailableReads`, and `TestRulePackOneDeniedRead` run on the recordings
and their cases. MON-050 summarizes
its service entries, so a denied read can leave an independent problem in the summary even if other entries
become limitations. The denial test checks the service verdicts against their own declared reads and checks
the summary against the worst remaining entry.

The migration dispositions by check are:

| Inputs | Disposition |
| --- | --- |
| LOG-001 (10) | The combined collectors and denied and omitted API reads are recordings. Cases cover the other collector combinations and installation counts. |
| LOG-002 (9) | The denied recording covers missing access. Cases cover collector choices, input flags, and Node runtime conditions. |
| MON-010 (9) | Recordings cover the present PodMonitor. Cases cover the missing installation, Deployment and PodMonitor, list failures, selector drift, expressions, and endpoint ports. |
| MON-020 (10) | Recordings cover explicit materialized backends and the omitted VMAgent API. Cases cover missing objects, ownership, denied reads, and the explicit and observed request outcomes. The no-backend-requested problem is superseded by the recorded findings below. |
| MON-050 (28) | The VM recording covers its wiring and missing port. Cases cover Prometheus after cleanup, target selection, readiness, missing objects, and denials. Two malformed list inputs moved to the evaluator test. The removed and deferred inputs are listed below. |

On 2026-12-08 the owner approved using `recorded` when neither backend is explicitly requested and the cluster
shows which backend objects exist. `recorded` is a regular outcome for a check that reports an observed value.
The owner also approved removing `no-spec`, `no-selector`, and `prometheus-without-spec` because the recorded CRD
schemas require those fields. The `unselected-monitor-without-selector` input used the same rejected ServiceMonitor
shape as `no-selector`. The ServiceMonitor selector fallback and the missing Prometheus spec default are gone.

MON-050 reports a limitation on the Prometheus switch recording because the installation still owns both
Prometheus and VMAgent. The Prometheus-only case covers cleanup. The unindexed MON-050 rule from `78d71bf`
was rerun with the new backend library and the required ServiceMonitor selector. Four
`TestMON050PreservesScanResults` baselines gained the read of the other backend, which establishes that the
active backend is unique. All five indexed outputs match the scan outputs.

### Red runs

| Test | Reverted mutation and diagnostic |
| --- | --- |
| `TestRulePackFiles` | Add `checks/mon_020/unexpected.txt`. The test reports `unexpected check folder entry`. |
| `TestRuleCases/vm-backend` | Remove the PodMonitor case's `why`. The test reports `why is required`. |
| `TestRuleCases/vm-backend/mon_050-selector-typo.yaml` | Replace `spec.endpoints` with an object. CRD validation reports `spec.endpoints in body must be of type array`. |
| `TestRuleCases/vm-backend/mon_010-no-podmonitor.yaml` | Add the unchanged LOG-001 verdict to `expect`. The test reports `LOG-001 listed in expect but result did not change`. |
| `TestRuleCases/vm-backend/mon_010-no-podmonitor.yaml` | Remove the MON-010 expectation. The test reports `MON-010 changed without an expect entry`. |
| `TestRuleCases/vm-backend/mon_050-no-ready-condition.yaml` | Omit the removed `demo-missing-port` service entry. The test reports that it `was removed without an expect entry`. |
| `TestRuleCases/vm-backend/mon_020-vmagent-denied.yaml` | Return an undeclared read with the same `limitation/unknown` verdict. The test reports the MON-020 evaluator defect `reads contains a key outside its declared needs`. |
| `TestRuleCoverage` | Remove the selector typo case. OPA reports the MON-050 invalid-selector branch at `checks/mon_050/rule.rego:106`. |
| `TestScenarios/vm-backend` | Set the demo Service's `spec.type` to `Bogus`. The API server rejects the dry-run update and names the case, Service, and field. |

### Awaiting the owner

- Confirm `recorded / no backend observed` when the installation has no explicit request and no owned backend
  objects. An explicitly requested backend still uses the missing-object and read-limitation findings.
- Confirm `recorded / both backends requested` when both install requests are explicit. This reports both
  requests without assigning precedence.
- Choose dispositions for `vmagent-without-spec`, `vmagent-null-spec`, `invalid-backend-spec`, `null-select-all`,
  `invalid-select-all`, `null-match-labels`, and `null-match-names`. No real occurrence was established for these
  forms. The invalid field types conflict with the recorded schemas, and the related optional null fields lack
  a nullable declaration. The four other unapproved inputs have cases with cluster explanations:
  `empty-match-names`, `no-ready-condition`, `no-endpoint-conditions`, and `endpoint-without-port`.
- Decide whether to retain the LOG-002 fallback for a non-boolean `containerLogging`. Both collector fields
  have boolean schemas. No scenario or approved case can reach [the non-boolean branch](../../rules/checks/log_002/rule.rego#L58).
  `TestRuleCoverage` still reports that line. Coverage checks only the check modules. Defensive branches that
  handle invalid backend specs or invalid `selectAllByDefault` are in the shared scrape library.

### Verification

`TestRuleCases` passed on the four recordings and 61 cases. One local run took 6.8 seconds while the other
suites were running. `make unit-test` and `make envtest` fail on the uncovered LOG-002 line. The envtest replay
and built-in dry runs pass. `make rego-test` passed all 28 cases. `make web-test` passed 168 browser tests,
with the CLI-rendered report test skipped by that target. `go vet` passed. APM 0.35.0 reproduced the committed
root instructions and deployed skills from a fresh local clone. CI remains pending for the coordinated push.
