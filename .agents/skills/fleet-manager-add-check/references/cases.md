# Writing a case

A case describes one situation as a change to a recorded scenario. It is a YAML file in
`testdata/scenarios/<scenario>/cases/`, named `<check_id>-<situation>.yaml` after the check it was written for. The
folder it is in is its scenario. Pick the scenario closest to the situation, so the case needs the fewest edits.

`testdata/scenarios/vm-backend/cases/mon_010-no-podmonitor.yaml` removes the monitoring operator's PodMonitor:

```yaml
change: The operator has no PodMonitor.
why: Installing the monitoring chart with monitoringOperator.podMonitor.install set to false creates no PodMonitor.
edits:
  - object:
      resource: monitoring.coreos.com/v1/podmonitors
      namespace: monitoring
      name: monitoring-operator
    delete: true
expect:
  MON-010:
    status: problem
    value: missing
```

## Fields

- `change`, required: the change to the scenario, in one sentence.
- `why`, required: where the situation happens in a real cluster, such as a chart value, a line of operator code, an
  incident, or a break reproduced on kind. A case whose `why` names no such place is a corner case and needs the
  project owner's approval before it is added.
- `edits`: changes to objects, applied in order.
- `deny`: resource keys whose reads become `forbidden`.
- `omitCRDs`: CRD names, `<plural>.<group>`, whose resources become `unsupported` with no objects.
- `scrapeSecret`: replace the simulated VMAgent scrape configuration read with `absent`, `forbidden`, `malformed`, or
  `empty`.
- `addScrapeJobs`: map VMAgent `namespace/name` to distinct synthetic job names. The case harness appends these names
  after extraction to an existing readable VMAgent fact.
- `expect`, required: the result of every check the case changes.

A case has at least one of `edits`, `deny`, `omitCRDs`, `scrapeSecret`, and `addScrapeJobs`.

## Edits

Each item of `edits` changes one object:

- `object` (`resource`, `namespace`, `name`) with `patch`, a list of JSON patch operations, patches a recorded object.
- `object` with `delete: true` deletes a recorded object.
- `object` with only `resource`, and `add`, a whole object, adds an object; its namespace and name come from its
  `metadata`.

The test fails when an item patches or deletes an object the scenario does not hold, adds one it already holds, or
names a resource the scenario's `needs.json` does not list as present. An edit that moves an anchor into a namespace
the scenario did not record fails too. A wrong name or a duplicate object is a mistake in the case: fix the edit. A
resource or namespace the scenario did not record needs a scenario that holds it: another recorded scenario, or a new
one.

`make unit-test` checks each case offline against its expected results. `make envtest` applies the edits in order to a
fresh replay of the recorded scenario. Kubernetes validates each operation, including status updates and CRD CEL
rules. The evaluator checks that the admitted objects produce the same results as the offline case.

## Expect

An entry of `expect` gives the `status` and `value` of the check's cluster result, and optionally `reasonContains`, a
text the `reason` must contain. For a service-scoped check, list under `services` every service entry the case adds,
changes, or removes, identified by `namespace`, `name`, and `monitor`. For a workload-scoped check, list them under
`workloads`, identified by `namespace`, `kind`, and `name`. An added or changed entry gives `status` and `value`,
optionally `reasonContains`; a removed entry gives `removed: true`.

The HLT-001 part of `shared-lab/cases/hlt_001-attribute-health-fixtures.yaml` lists all three changed workloads.

```yaml
expect:
  HLT-001:
    status: problem
    value: unhealthy
    workloads:
      - namespace: fm-health
        kind: Deployment
        name: crashing
        status: problem
        value: unhealthy
        reasonContains: CrashLoopBackOff
      - namespace: fm-health
        kind: Pod
        name: never-ready
        status: problem
        value: unhealthy
        reasonContains: pod never-ready is not ready
      - namespace: fm-health
        kind: Pod
        name: unschedulable
        status: problem
        value: unhealthy
        reasonContains: didn't match Pod's node affinity/selector
```

A check is changed by a case when its whole result, `reason` and `evidence` included, differs from the scenario's
`expected/<CHECK-ID>.json`. The test fails when:

- a changed check is missing from `expect`;
- a check listed in `expect` did not change;
- a listed check's result does not match its entry;
- any check, listed or not, gives an evaluator defect, such as a malformed result or a `reads` key outside the rule's
  needs.

Write `expect` by hand. `-update` rewrites the scenarios' `expected/`, never a case; after a rule change, review each
failing case and edit its `expect`.

## Rule coverage

The coverage test runs the rules over every scenario and case and fails on any line of a `rule.rego` that no run
evaluates, naming the file and line. Only the `default result` line is left out. An uncovered line needs a case from
a real situation, or it is dead code to remove once it is shown to be unreachable. A line reachable only by a corner
case needs the owner's approval for that case; without it, the line goes.

## New scenarios

A scenario is a recorded kind cluster in `testdata/scenarios/<name>/`: `versions.yaml` with the capture source, the
Kubernetes and component versions, and `observedAt` for replay. The tools write `needs.json`, `objects/`, and
`expected/`. Record a new one only when a situation needs a resource, a namespace, an API version, or a component
version no scenario has. A case covers everything else. All scenarios replay on one envtest API server, and their
`kubernetes` versions must match it. Supporting a second version requires changes to replay and CI.

`go run ./tools/scenario ... -all` rebuilds scenarios from the raw captures it is given. When the error says a list is
missing or too narrow in a capture, capture the cluster again. `capture.sh` lists each custom resource only in the
CRD's storage version, so a non-storage version needs the script extended first.

1. Install the variant on a kind cluster and run `tools/capture/capture.sh <dir>` from the module root, where `<dir>`
   does not exist yet. `KCTX` selects the Kubernetes context.
2. Keep the raw captures outside Git, archive them, and write the new scenario's `versions.yaml` from an existing
   one: `source.capture` is the capture directory within the archive, `source.archiveSHA256` the archive's SHA-256,
   and `source.crds` the shared CRD directory when the scenario takes its CRDs from there. Set `observedAt` to the
   recorded observation time in RFC 3339 format. The top-level `crds` names
   the shared CRD set under `testdata/scenarios/`. Scenarios in one set must have identical CRDs; give a scenario
   whose CRDs differ a set of its own.
3. With `FLEET_MANAGER_CAPTURES` pointing to the parent directory of the extracted captures, run
   `go run ./tools/scenario -capture "$FLEET_MANAGER_CAPTURES" -all`.
4. Run `go test ./internal/scenario -run TestScenarios -update` and review the new `expected/`.
