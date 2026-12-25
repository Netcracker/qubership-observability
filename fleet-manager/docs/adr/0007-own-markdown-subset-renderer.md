# Parse the Markdown of check descriptions in Go when the catalog loads, and render it in the report without a library

## Status

Accepted

### Date

2026-12-07

### Owner

@denifilatoff

### Participants and approvers

- Project owner, @denifilatoff: approves how the report shows the text of check descriptions.

### Related ADRs

- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)

## Context

The check card shows text written in the check descriptions: what the check reports, what each step's output shows,
when each value is given and what it means, and the limits of the check ([Design, section 4, "Check
descriptions"](../Design.md#check-descriptions)). The design allows Markdown in these fields, limited to paragraphs,
lists, inline code, bold, and links, with no raw HTML, images, or tables. Before this record, the design had the report
render them "with a sanitizer bundled into the page, because the report opens offline", and
[T003](../tasks/T003-catalog-pipeline.md) planned "a bundled Markdown renderer and sanitizer". Neither named a library.

Facts that bear on the choice:

- The report is one HTML file that opens from disk with no network access, so whatever renders the text is inside the
  file ([Design, section 6](../Design.md#6-renderer)).
- The descriptions are Markdown files next to the rules, and the project owner edits them by hand. `--rules-dir`, a
  later feature, will load descriptions from a directory the user supplies, and the text then comes from outside the
  repository ([Design, section 4](../Design.md#4-rules)).
- The four descriptions written for the study use paragraphs and inline code in their prose fields
  ([LOG-001](../../rules/checks/log_001/check.md), [LOG-002](../../rules/checks/log_002/check.md),
  [MON-010](../../rules/checks/mon_010/check.md), [MON-020](https://github.com/Netcracker/qubership-observability/blob/f327465c72f09d391b22d1ea4248b6590e5d63ae/fleet-manager/rules/checks/mon_020/check.md)).
- The research mockup loaded [marked 12.0.2 from a CDN](https://cdn.jsdelivr.net/npm/marked@12.0.2/marked.min.js).
  It assigned the output of `marked.parse` to `innerHTML` without sanitizing it. The CDN required a network
  connection, and both links and HTML tags in descriptions reached the page.
- The minified builds of `marked` 12.0.2 and DOMPurify 3.2.6, a common pair for this, are 35 KB and 22 KB.
- Fleet Manager's tests are Go unit tests and envtest scenarios ([ADR-0004](0004-envtest-and-unit-tests.md)). The
  project has no JavaScript test setup.

## Decision

We will keep the check descriptions as Markdown files, the only source of their text, and parse their prose fields in
Go each time Fleet Manager loads the catalog, accepting only the Markdown the design allows. The report document that
`render` writes carries the parsed tree, and the report builds page elements from it; it parses no Markdown and no
HTML, and it carries no third-party code for this.

- The binary embeds the description files themselves. No file with parsed or generated text is kept in the repository,
  so a fix to a description is an edit of its Markdown file.
- The prose fields are `summary`, `steps[].shows`, `limits`, `values[].when`, and `values[].meaning`.
  `steps[].command` and `rule.source` are shell and Rego, not Markdown: the report shows them as written, and fills
  the command's placeholders as the design describes.
- The parser accepts paragraphs, bulleted and numbered lists, inline code, bold, and links whose URL is `http` or
  `https`. Text that the subset gives no meaning to, such as a lone `*`, stays text.
- A construct outside the subset, such as a heading inside a field, a table, an image, raw HTML, or a link with another
  scheme, is an error that names the description file and the line. The rule pack test loads every embedded
  description, so such an error fails the tests before a release; with `--rules-dir`, the command stops with it.
- The report creates every element with `createElement`, and sets text with `textContent` and links with
  `setAttribute`, as it already does for collected text ([Design, section 6](../Design.md#6-renderer)).
- Adding a construct to the subset is a change to the parser, its tests, the schema of the tree, and the report's
  renderer, made when a description needs it.

### Justification

A fixed subset makes the full Markdown language unnecessary: the descriptions are short and their shape is fixed by the
description template, so a parser for five constructs covers them, and an author who needs more learns it from the
tests, not from a broken report. Parsing in Go puts the only parser where the project's tests run, so the check of the
descriptions and the renderer cannot disagree about what a text means, and no JavaScript test setup is needed. Parsing
when the catalog loads, from the embedded Markdown, keeps the descriptions the one place to edit. A tree that the report
turns into elements one by one cannot carry markup, so there is nothing to sanitize, including for text from
`--rules-dir`.

### Alternatives considered

- **A1. Bundle a Markdown library and a sanitizer into the report, such as `marked` and DOMPurify.** Rejected: it adds
  57 KB of third-party code to every report and a dependency to update for security fixes, renders the whole Markdown
  language when five constructs are allowed, and still needs a separate check of the descriptions to reject what the
  subset excludes.
- **A2. A Markdown parser for the subset in the report's JavaScript.** Rejected: the descriptions still need a parser
  in Go to reject unsupported constructs, so the project would keep two parsers that must agree, one of them without
  tests.
- **A3. Parse at build time and commit the parsed catalog as a generated file.** Rejected by the project owner: the
  text would then exist twice, and a hand edit of the generated file would be lost at the next build.
- **A4. Plain text with no formatting.** Rejected: the descriptions already write resource names, fields, and
  placeholders such as `<namespace>` as inline code, and plain text would show the backticks.

## Consequences

Positive:

- The report carries no third-party code and no HTML built from description text.
- A description that uses an unsupported construct fails the tests, with the file and line that have it.

Negative:

- The report document holds the prose fields as trees, not as Markdown strings, so its JSON is harder to read by eye.
  Schema `0.3.0`, which T003 adds, will define the tree.
- Each new construct costs a change to the parser and the renderer.

Neutral:

- Section 4 of the design and steps 3 and 6 of T003 refer to this record instead of a bundled sanitizer.
