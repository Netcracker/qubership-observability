---
name: fleet-manager-add-check
description: Add a check to Fleet Manager, or change what an existing check returns, with its Rego rule, its check description, and cases on recorded scenarios.
---

# Add a Fleet Manager check

Fleet Manager is the `fleet-manager/` module of the `qubership-observability` repository. Paths and commands below are
relative to that module.

A check is a folder, `rules/checks/<check_id>/`, named by the check ID in lower case with an underscore: `log_001`
for LOG-001. The folder holds two files, the rule `rule.rego` and the description for people `check.md`; the rule
pack test rejects any other file. A check's tests are the recorded scenarios under `testdata/scenarios/` and the
cases written on them, not files in its folder.

## Steps

1. Write `rule.rego` with the resources it reads in `needs`, following [Writing a rule](references/rules.md). Declare
   every API version of each resource the rule reads and read it through `served_version`.
2. Write `check.md` from a copy of `docs/templates/check-description.md`, following
   [Writing check.md](references/check-description.md). Give every value the rule returns a `when` and a `meaning`,
   `unknown` included.
3. Run `go test -short ./tools/scenario ./internal/scenario`. It checks, without envtest, that the recorded scenarios
   hold a list for every scope the rule declares and one expected file per check. An error names the scenario, the
   resource, the scope, and the recorder command to run. For a scope no scenario records, rebuild the scenarios from
   the raw captures with `go run ./tools/scenario -capture "$FLEET_MANAGER_CAPTURES" -all` and review the diff of the
   new reads, objects, and CRDs. A capture that lacks the list needs a new capture (see
   [New scenarios](references/cases.md#new-scenarios)).
4. Run `go test ./internal/scenario -run TestScenarios -update` with envtest binaries in `KUBEBUILDER_ASSETS`, as
   `make envtest` sets them. It rewrites each scenario's `result.json` and `expected/`. Review every new and changed
   result.
5. For each value in `check.md` that no scenario gives, find where it happens in a real cluster and write a case for
   it in the scenario closest to that situation, following [Writing a case](references/cases.md). A situation that
   needs a resource, an API version, or a component version no scenario has needs a new scenario recorded on kind
   (see [New scenarios](references/cases.md#new-scenarios)).
6. Regenerate the report fixture with `go test ./web -run TestSingleClusterFixtureMatchesTheVMBackendScenario -update`.
   Review the fixture diff after changing a rule or its description.
7. Run `make unit-test` until the case tests and the rule coverage pass. The coverage run also checks the described
   status/value pairs. Run `make envtest` so the API server validates the ordered edits and the admitted objects
   produce the offline verdicts. The first edited case can use the recording's seeded baseline. Subsequent edited
   cases restore it before admission.
   The offline denials run in `make unit-test`. They cover every readable resource on the recordings. In a case
   they cover readable resources declared by checks in `expect` and by checks whose results differ from the
   recording. They also cover reads that are readable for a check only in the case, and the legacy
   `mongodbMonitorAuth` fact wherever readable. The test lists additional case denials where the full matrix
   found a difference from the recording.
8. Run `make denial-matrix-full` before every pull request and after changing the collector, shared Rego libraries,
   or denial selection. It runs every offline single-read denial and checks that omitted case denials give the same
   results as the corresponding recording denials.

Use `make scenario-race-full` to check the whole scenario package for races. It runs the offline tests,
including the reduced denial matrix, alongside envtest replay, case admission, and API server controls.
The owner has yet to choose between running it before every integration merge and running it nightly and
before pull requests.

## What needs the project owner's approval

Stop and ask the project owner before each of these, and wait for the answer:

- **A corner case.** A case whose `why` names no place where the situation happens outside the test. Show the input,
  the result, and the rule branch that needs it. If the owner does not approve it and no other case or scenario
  reaches the branch, remove the branch.
- **A split by component version.** Show how the same served API and the same fields mean different things, and which
  releases need each meaning. The approved reason goes into `check.md`, in the step the difference affects.

## Commands

| Command | What it runs |
| --- | --- |
| `make unit-test` | All short Go tests (6m), plus race checks and a fixed scenario sample (3m) |
| `make rego-test` | Runs OPA tests in `rules/lib/` and `internal/scenario/denials_test.rego` with the HLT-005, LOG-007, and MON-050 rule modules. |
| `make envtest` | Scenario replay, case admission, and API server controls, with a 16-minute timeout |
| `make denial-matrix-full` | All offline denials and a comparison of omitted case denials with the recordings |
| `make scenario-race-full` | All scenario tests under the race detector, including envtest (120m) |
| `go test -short ./tools/scenario ./internal/scenario` | Scenario coverage, the capture and recorder tests, and the case tests |
