# Writing check.md

`check.md` is the check's description for people. Fleet Manager builds the check's catalog entry from it, and the report
shows it as the check card. Start from a copy of `docs/templates/check-description.md` and fill every field.

## Front matter

- `title`: the row title in the report.
- `node`: a leaf of the report's section tree in `rules/nodes.yaml`, below an area, never a root or an area itself. The
  roots are the four signals and Applications, which holds the checks of how applications and infrastructure
  components expose their telemetry. The schema fixes the roots and their areas (`docs/Design.md`, section 4, "Check
  descriptions"). A signal's health check sits on the one leaf of its Health area, such as
  `monitoring.health.workloads`. Component checks usually leave readiness to the health check for their signal.
  Dedicated exporter checks assess their own workloads. A node other than a root has its parent's ID, a dot, and
  one more segment as its ID. The file lists a parent before its children.
  Add a leaf there when none fits. When the leaf has `draft: true` and the check is reviewed, remove `draft` from the
  leaf and its ancestors.
- `scope`: `cluster`, `service` for a check that returns service entries, or `workload` for a check that returns
  workload entries, one per workload, such as the health check of a signal or a check of application workloads.
- `presence: true` when the check establishes whether its component node is installed; `draft: true` when the check is
  not in the reviewed catalog. Both are optional.
- `values`: one entry per value the rule can return, `unknown` included, each with `value`, `status`, `when`, and
  `meaning`. `unknown` has status `limitation`; the evaluator refuses to load a catalog without it.
- `sources`: what the check relies on, each with `text` and a `url` that starts with `https://`.

Missing required fields, unknown fields, and duplicate fields or values fail the catalog build.

## Body

The body has three headings in this order: `## What it checks`, `## How to check it`, `## Limits`.

- `## What it checks`: one short paragraph, the fact the check reports and what goes wrong for the reader without it.
- `## How to check it`: one `###` per step, numbered from 1 (`### 1. Find the installation`). Each step has one fenced
  `bash` block with one or more commands and prose about what the output shows, line by line.
- `## Limits`: what the result does not establish, such as that pods run or that data arrives.

## Rules for the text

- **Explain what the output shows.** Describe which output gives each value once,
  in that value's `when`, with a reference to the steps ("Step 2, line 1 is `true`."). Do not describe the rule's logic
  a second time.
- **The `when` of `unknown` names the general causes once for the whole check:** a denied step, a resource type the
  cluster does not have, several installations.
- **A value is the conclusion only**, as short as possible: `monitor unselected`. Put supporting facts in the evidence.
- **Use read-only commands.** Run `fleet-manager collect` to repeat collection. Start each command on a new line.
  For `kubectl`, use fully qualified resource names (`loggingservices.logging.netcracker.com`).
  `-o jsonpath` prints only the fields the step needs. For repeated objects whose fields can be absent, print delimited
  records.
- **Placeholders.** The report fills `<context>` from the selected run's kubeconfig context. It fills `<namespace>`
  and `<name>` from the evidence entries of the resource the command reads. Where `<name>` is not the object the command
  gets, as in a label selector, both come from the Service the reader selected. A placeholder is filled only when all
  its sources agree on one non-empty value, and it is quoted as one shell word; otherwise it stays for the reader.
  Write these three outside single and double quotes; the catalog build rejects one inside quotes.
- **Text fields are a Markdown subset:** paragraphs, lists, inline code, bold, and inline links to `http` or `https`
  URLs without titles. No raw HTML, images, tables, or angle-bracket links. A soft line break becomes a space. The text
  fields are `## What it checks`, the prose of each step, `## Limits`, and each value's `when` and `meaning`.

## Catalog date

Set `CatalogDate` in `rules/rules.go` to the day of the change whenever a check, its description, or
`rules/nodes.yaml` changes.
