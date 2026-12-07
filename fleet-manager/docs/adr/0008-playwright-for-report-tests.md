# Test the report template's JavaScript with Playwright

## Status

Accepted

#### Date

2026-12-07

#### Owner

@denifilatoff

#### Participants and approvers

- Project owner, @denifilatoff: approves how the report template is tested.

#### Related ADRs

- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)
- [ADR-0007: Parse the Markdown of check descriptions in Go when the catalog loads, and render it in the report without
  a library](0007-own-markdown-subset-renderer.md)

## Context

Step 6 of [T003](../tasks/T003-catalog-pipeline.md) turns the report prototype into the template that `render` fills,
`web/report.html`, and fixes six review findings in its JavaScript. The template is about 2,900 lines of HTML, CSS, and
JavaScript, and none of it had a test.

Facts that bear on the choice:

- Fleet Manager's tests are Go unit tests and envtest scenarios ([ADR-0004](0004-envtest-and-unit-tests.md)). A test of
  a JavaScript function is a unit test, but ADR-0004 names no tool for it.
- [ADR-0007](0007-own-markdown-subset-renderer.md) chose to parse the check descriptions in Go partly because "no
  JavaScript test setup is needed". The project had none.
- The template's logic falls into two kinds: functions that compute from the report document with no page, such as
  catalog indexing and the fleet statistics, and code that builds the page and reacts to clicks.
- The report opens from disk with no network access ([Design, section 6](../Design.md#6-renderer)). A test has to show
  that the page makes no request and logs no error with each fixture, not only that the functions compute the right
  values.
- GitHub's `ubuntu-latest` runners have Node and Google Chrome installed. The development VM has Node 24 and cached
  Chromium builds from earlier Playwright installs, but no system Chrome.
- While step 6 was planned, a 40-line Node script with no npm packages drove `chrome-headless-shell` over the Chrome
  DevTools Protocol: it opened the prototype offline, clicked every check, and read the errors and requests.

## Decision

We will test the template's JavaScript with Playwright, using `@playwright/test` as the one runner for both kinds of
test.

- `web/package.json` pins `@playwright/test` to an exact version, and `web/package-lock.json` is committed. The tests
  install with `npm ci`.
- The template keeps its pure functions in a `<script id="report-model">` block. Model tests read that block from
  `web/report.html`, run it in a `node:vm` context, and call its functions with no browser.
- Browser tests open reports rendered from the fixtures in `web/testdata` through `file://`, with the network off, and
  fail on a page error, a console error, or any request other than the file itself.
- The tests run in Chromium only. Locally they use the Chromium build of the pinned Playwright version; in CI they use
  the runner's Google Chrome, so CI downloads no browser.
- `make web-test` runs them, and the "Report tests" job of the Fleet Manager workflow runs that target.

### Justification

Playwright gives the browser tests what the plan's hand-written driver would have had to build and maintain: waiting
for elements, clicks, network blocking, error capture, and a report that names the failing step. One runner for both
kinds of test means one command, one report format, and one dependency to update. Renovate updates it like any other
npm dependency. The model tests need no browser, so they stay as fast as `node:test` would be.

### Alternatives considered

- **A1. Node's built-in `node:test` for the model, and a hand-written driver over the Chrome DevTools Protocol for the
  browser.** This was the plan's proposal, and the probe showed it works with no npm packages. Rejected by the project
  owner: the driver, about 120 lines, would be project code to maintain for finding Chrome, starting it, waiting for the
  page, and reporting failures, all of which Playwright provides.
- **A2. Go only: goja to run the model, and chromedp to drive Chrome.** Rejected: it adds two Go dependency trees to the
  module for test code, and goja implements only part of current ECMAScript, so a model test could fail on syntax that
  every browser accepts.

## Consequences

Positive:

- The template has tests: its model functions in Node, and every fixture report in a browser with every check open.
- A request to the network, an error, or markup from the data that reaches the page fails a test.

Negative:

- The module has a second toolchain: Node 22 or newer and npm, with a 19 MB `node_modules` directory that git ignores.
- A local run needs the Chromium build of the pinned Playwright version. A Playwright update can change that build, and
  `make web-browser` downloads it.
- Local runs use Chromium and CI runs use Google Chrome, so the two can differ in browser version.

Neutral:

- ADR-0007's decision stands. Its statement that the project has no JavaScript test setup no longer holds; the Markdown
  parser stays in Go for the other reasons ADR-0007 gives.
