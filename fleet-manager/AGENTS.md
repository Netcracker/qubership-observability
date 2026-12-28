# Fleet Manager

Fleet Manager collects information about Qubership observability installations in one place.
The project starts with visibility into observability components; managing those components is a later goal.

## Project documents

- Write project documents in English. Translations and raw source material, such as meeting recordings and
  transcripts, are kept outside the repository.
- Keep the PRD, architecture, design, ADRs, tasks, and meetings under `docs/`.
- `research/` holds reference material only. Nothing there is built, run, tested, linted as code, or included in
  build artifacts. Record what each study measured, the data and versions it used, and what it found. Cite
  repository paths and upstream commits or fixed tags.
- Store a meeting as `docs/meetings/YYYY-MM-DD-short-meeting-name/Notes.md`, using the meeting date and an English
  name. The notes record what was agreed, the next steps, and the open questions.
- Keep what a source said separate from proposed requirements and unresolved questions.
- Use `docs/PRD.md` for product requirements.

## Where to write what

| Document | Write there | Do not write there |
| --- | --- | --- |
| `docs/PRD.md` | What users need and why: scenarios, acceptance criteria, phases | Technology, design |
| `docs/Architecture.md` | Goals, constraints, context, key principles, building blocks, runtime and deployment views, risks | Command flags, file formats, rule syntax, work plans, a list of ADRs |
| `docs/Design.md` | Low-level design: commands and flags, file and result formats, rule format, repository layout, tests | Decisions that were argued over; record those as ADRs and cite them |
| `docs/adr/NNNN-<subject>.md` | One decision that was argued over, in a discussion or a meeting, and had to be made. Use the `adr-authoring` skill and cite the research that informed it | A choice nobody disputed; it belongs in `docs/Design.md` |
| `docs/tasks/TNNN-<subject>.md` | One work item: the task, when it is done, and its result, all in the one file | Design that outlives the task; move it to `docs/Design.md` when the task ends |
| `research/` | Reference reports and excerpts that inform decisions | Decisions, runnable tools, test fixtures, raw captures, logs |

## Checks

Describe every check in `check.md` in the check's folder, `rules/checks/<check_id>/`, next to its `rule.rego`, starting
from a copy of [docs/templates/check-description.md](docs/templates/check-description.md). The format, and what each
part of the check card shows, is in [docs/Design.md](docs/Design.md), section 4, "Check descriptions". A check without a
description, or a description that leaves out a value the rule returns, is not finished.

Use the [Fleet Manager check authoring skill](../.agents/skills/fleet-manager-add-check/SKILL.md) when adding a check.

## Review scope

- Compare ordinary runs of the same cluster by rendering their saved `collect` results together. Resumed, failed,
  and not-started attempts are report fixture scenarios. Extend or harden those views when Fleet Manager produces
  the corresponding outcomes.
- `tools/capture/capture.sh`, the scenario recorder, `tools/scenario`, and `tools/report-fixture` are maintainer
  tools. Use the existing capture, recorder, scenario, and report tests for their corresponding workflows.
  Exhaustive negative unit tests are optional for these tools.
- Report verification commands reproduce recorded connection settings, including the context, kubeconfig selection
  via `--kubeconfig` or `KUBECONFIG`, and impersonation. Verification assumes the collection's kubeconfig and network
  setup or equivalent access. Keep recorded prerequisites in scope. Treat proof that the reader's context resolves
  to the same API endpoint and reproduction of unrecorded proxy settings as outside the scope of report reviews
  and fixes.

## Keeping the skill and the design in step

The check authoring skill, `../.apm/skills/fleet-manager-add-check/`, repeats parts of `docs/Design.md`: the rule
format, check descriptions, case tests, and the commands. When a change touches either side, check that the other one
still agrees.
