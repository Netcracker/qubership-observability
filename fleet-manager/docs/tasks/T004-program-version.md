# T004: Program version in reports

| Field | Value |
| --- | --- |
| Status | Done |

## Task

Record the Fleet Manager versions that collected the data and rendered the report. A reader who receives the HTML file
can identify both builds and distinguish runs made by different collectors.

## Done when

- `fleet-manager version` and `fleet-manager --version` identify the executable. A release can set its version at link
  time, and a local build identifies its Git commit and dirty state when Go embeds them.
- Live collections and snapshot replays record the collector version. A rendered report records the renderer version
  and shows the collector version for each run, including in the comparison table.
- Earlier results can render with an unknown collector version. Scenario results and browser fixtures are reproducible.

## Result

Schema `0.3.0` is still unreleased. The schema keeps that version because both new fields are optional and it can
still validate existing results and report documents. A renderer built before T004 rejects the new run property under
its embedded schema. New collections write `runs[].collectorVersion`, and rendering writes `report.rendererVersion`.
The [version command](../Design.md#version) documents the build version format and the release build command.

The display described here moved after this task. The header and the cluster card no longer show versions: the
renderer version and the collector of the run on the card appear in the report's About panel. The run selector, the
run comparison, and the expanded fleet rows show collector versions only when a cluster's runs differ in one.
[Renderer](../Design.md#6-renderer) describes the current display.

The documented regeneration commands updated the four scenario results and the single-cluster report fixture.
The individual check results in `expected/` regenerated to identical files. Scenario replays use
`v0.0.0-scenario` and the generated report fixture uses `v0.0.0-report-fixture`.

### Red runs

The assertions ran against the implementation at `eb10191` before the feature was added.

- `go test ./internal/cli -run ...` ran `TestVersionUsesTheLinkerVersion`,
  `TestCollectWritesResultAndSnapshot`, `TestCollectFromSnapshotWithoutClusterAccess`, and `TestRenderWritesReport`.
  The linked binary rejected both `version` and `--version` with exit code 1. Live collection and replay produced
  no `collectorVersion`, and the embedded report document had no `rendererVersion`.
- `make report-test VERSION=v0.0.0-report-test` found neither the renderer version in the header nor the collector
  version in the run card.
- `npx playwright test report.spec.mjs -g 'the run comparison names each collector version'` from `web/` found zero
  comparison headers with each expected version or the unknown marker.

As a negative control, a Go build overlay ignored the linker variable. Both subtests of
`TestVersionUsesTheLinkerVersion` saw `0.0.0-dev+eb101919344e-dirty` where they expected `v0.0.0-linker-test`.

### Final review red runs

- S1. The CLI tests rejected a missing commit time, an extra line after `--version`, and output sent to stderr.
  The command test also rejected an injected command error.
- S2. Playwright rejected a renderer version that differed from the embedded report document, a duplicate header entry,
  and an `unknown` label in place of `—` on a report without a renderer version.
- S3. Swapping the two known collector versions and displaying `unknown` for the older unversioned run failed the
  assertions for each run's comparison column, selector button, and selected card.
- S4. The validators accepted an empty string after the minimum length was relaxed and accepted null and numbers after
  the string type was widened. A two-character minimum rejected the one-character control. Each change failed the
  matching assertions for both fields.
- S5. The build info table caught reversed release precedence, an ignored module version, a displayed `(devel)`
  marker, a wrong development fallback, 11- and 13-character truncation, and a reversed dirty-state check.
- S6. The expanded fleet row test failed for all five observations before the metadata was shown. Substituting
  the latest attempt's collector on the counted row showed `v0.2.0` for the `stage-01` observations from `v0.1.0`.
  The age-cell test also rejected an incorrect placeholder for a missing observation.
- S7. The repository layout entry was checked against the build version package.

### Verification

A plain build from the dirty checkout printed `0.0.0-dev+eb101919344e-dirty` and `Modified: true`. With
`-buildvcs=false` it printed `0.0.0-dev`. A binary built with `make build VERSION=v0.1.0` replayed a
snapshot and wrote `v0.1.0` into the result. Rendering that result with the plain build preserved the collector
version and recorded the renderer's development version.
