import { expect, test } from "@playwright/test";
import path from "node:path";
import { pathToFileURL, URLSearchParams } from "node:url";
import { readFixture } from "./model.mjs";
import { fixtures, reportDir, templatePath } from "./paths.mjs";

// Each test opens a report from disk with the network off. Requests to any http or
// https URL are aborted as well, so a request the page makes fails the request check
// instead of reaching a server.
test.use({ offline: true });
test.beforeEach(async ({ context }) => {
  await context.route(/^https?:/, (route) => route.abort());
});

/**
 * Opens `file` and records page errors, console errors, and the URL of every request
 * the page makes.
 */
async function open(page, file) {
  const problems = [];
  const requests = [];
  page.on("pageerror", (error) =>
    problems.push(`page error: ${error.message}`),
  );
  page.on("console", (message) => {
    if (message.type() === "error")
      problems.push(`console error: ${message.text()}`);
  });
  page.on("request", (request) => requests.push(request.url()));
  const url = pathToFileURL(file).href;
  await page.goto(url);
  return { url, problems, requests };
}

/**
 * Sets the URL hash, which the report reads as its state, without loading the page again,
 * and returns once the report has rendered that state.
 */
async function showState(page, params) {
  await page.evaluate((hash) => {
    const { location } = globalThis;
    if (location.hash === `#${hash}`) return undefined;
    // The browser fires hashchange after the assignment returns. The report's own listener
    // was added first, so it has rendered the new state when this one runs.
    return new Promise((resolve) => {
      globalThis.addEventListener("hashchange", resolve, { once: true });
      location.hash = hash;
    });
  }, new URLSearchParams(params).toString());
}

/**
 * Clicks the row of every check the cluster card lists closed, one at a time, and returns
 * how many rows then show their details. The report keeps a check open when the card
 * switches to another run or cluster, so a row may be open already.
 */
async function expandEveryCheck(page) {
  const ids = await page
    .locator(".chrow:not(.open) > [data-toggle]")
    .evaluateAll((rows) => rows.map((r) => r.dataset.toggle));
  for (const id of ids) await page.locator(`[data-toggle="${id}"]`).click();
  return page.locator(".chrow.open .detail").count();
}

const reportFile = (fixture) =>
  path.join(reportDir, fixture.replace(/\.json$/, ".html"));

/** Returns the `data-run` value of every element `locator` matches. */
const runsOf = (locator) =>
  locator.evaluateAll((elements) => elements.map((e) => e.dataset.run));

for (const fixture of fixtures) {
  test(`${fixture} opens offline, shows every check of every run, and logs no error`, async ({
    page,
  }) => {
    const doc = readFixture(fixture);
    const { url, problems, requests } = await open(page, reportFile(fixture));

    if (doc.clusters.length === 0) {
      await expect(page.locator("#main")).toContainText("No results.");
    }
    if (doc.clusters.length > 1) {
      // Every node and check as a column, then the fleet summary of each, exercises every cell and summary.
      const ids = [
        ...doc.catalog.nodes
          .filter((n) => n.id.split(".").length > 2)
          .map((n) => n.id),
        ...doc.catalog.checks.map((c) => c.id),
      ];
      for (const id of ids) {
        await showState(page, { check: id, cols: ids.join(",") });
        await expect(page.locator(".fs h3")).toBeVisible();
      }
      const runToggles = page.locator("[data-runs]");
      for (let i = 0; i < (await runToggles.count()); i++)
        await runToggles.nth(i).click();
    }

    for (const cluster of doc.clusters) {
      for (const run of cluster.runs) {
        await showState(
          page,
          doc.clusters.length === 1
            ? { run: run.id }
            : { c: cluster.cluster.name, run: run.id },
        );
        await expect(page.locator(".chead h2")).toHaveText(
          cluster.cluster.name,
        );
        if (cluster.runs.length > 1) {
          expect(await runsOf(page.locator("button[data-run].on"))).toEqual([
            run.id,
          ]);
        }
        if (
          Object.values(run.results).some((r) => r.status !== "not_evaluated")
        ) {
          expect
            .soft(await expandEveryCheck(page), `open checks of run ${run.id}`)
            .toBe(doc.catalog.checks.length);
        } else {
          // A run that evaluated nothing shows why in a banner and lists no checks.
          await expect(page.locator(".card .banner").first()).toBeVisible();
          await expect(page.locator("#allchecks")).toHaveCount(0);
        }
      }
    }

    expect.soft(problems).toEqual([]);
    expect(requests).toEqual([url]);
  });
}

/** Returns the text of a catalog text field as the page's `textContent` holds it. */
function treeText(blocks) {
  const inline = (items) =>
    items.map((x) => (x.content ? inline(x.content) : x.text)).join("");
  return blocks
    .map((b) =>
      b.type === "list" ? b.items.map(treeText).join("") : inline(b.content),
    )
    .join("");
}

/** Returns the `textContent` of every element `locator` matches. */
const textsOf = (locator) =>
  locator.evaluateAll((elements) => elements.map((e) => e.textContent));

test("the vm-backend card of each check shows the catalog's text, the cluster's value, and its evidence", async ({
  page,
}) => {
  const doc = readFixture("single-cluster.json");
  const results = doc.clusters[0].runs[0].results;
  const { problems } = await open(page, reportFile("single-cluster.json"));
  expect(await expandEveryCheck(page)).toBe(doc.catalog.checks.length);
  const part = (card, title) =>
    card.locator(`div:has(> h4:text-is("${title}"))`);

  for (const check of doc.catalog.checks) {
    const card = page.locator(`#chk-${check.id} .detail`);
    const result = results[check.id];
    expect
      .soft(await textsOf(card.locator("h4")), `${check.id} section order`)
      .toEqual([
        "What it checks",
        "How to check it (read-only)",
        "Result",
        ...(check.scope === "service"
          ? [`Services (${result.services.length})`]
          : []),
        "Limits",
        "Automation",
        "Sources",
      ]);
    expect
      .soft(
        await textsOf(part(card, "What it checks").locator(".md")),
        `${check.id} summary`,
      )
      .toEqual([treeText(check.summary)]);
    expect
      .soft(
        await textsOf(card.locator(".step > .small")),
        `${check.id} step titles`,
      )
      .toEqual(check.steps.map((s, i) => `${i + 1}. ${s.title}`));
    expect
      .soft(
        await textsOf(card.locator(".step .shows")),
        `${check.id} step output`,
      )
      .toEqual(check.steps.map((s) => treeText(s.shows)));
    expect
      .soft(
        await card
          .locator("table.values tbody tr")
          .evaluateAll((rows) =>
            rows.map((row) =>
              [...row.cells].slice(1).map((c) => c.textContent),
            ),
          ),
        `${check.id} values`,
      )
      .toEqual(
        check.values.map((v) => [treeText(v.when), treeText(v.meaning)]),
      );
    const current = card.locator("table.values tr.cur");
    await expect
      .soft(current.locator(".st"), `${check.id} marked value`)
      .toHaveText(
        new RegExp(`^.${result.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`),
      );
    await expect
      .soft(current.locator(".evidence > div"), `${check.id} evidence`)
      .toHaveCount((result.evidence || []).length);
    expect
      .soft(
        await textsOf(part(card, "Limits").locator(".md")),
        `${check.id} limits`,
      )
      .toEqual([treeText(check.limits)]);
    await card.locator("details summary").click();
    expect
      .soft(
        await textsOf(card.locator("details summary")),
        `${check.id} rule file`,
      )
      .toEqual([check.rule.file]);
    await expect
      .soft(card.locator("details pre"), `${check.id} rule source`)
      .toBeVisible();
    expect
      .soft(
        await textsOf(card.locator("details pre")),
        `${check.id} rule source`,
      )
      .toEqual([check.rule.source]);
    expect
      .soft(
        await card
          .locator(".sources a")
          .evaluateAll((links) =>
            links.map((a) => [a.getAttribute("href"), a.textContent, a.rel]),
          ),
        `${check.id} sources`,
      )
      .toEqual(
        check.sources.map((s) => [s.url, s.text, "noopener noreferrer"]),
      );
  }

  expect(
    await textsOf(page.locator("#chk-LOG-001 tr.cur .evidence > div")),
  ).toEqual([
    "logging.netcracker.com/v1/loggingservices logging/logging: spec.fluentd = present",
    "logging.netcracker.com/v1/loggingservices logging/logging: spec.fluentbit = present",
  ]);
  expect(
    await page
      .locator("#chk-MON-050 table.services tr", {
        hasText: "demo-app/demo-missing-port",
      })
      .evaluateAll((rows) =>
        rows.map((row) => [...row.cells].map((c) => c.textContent)),
      ),
  ).toEqual([
    [
      "demo-app/demo",
      "demo-app/demo-missing-port",
      "✕Problem",
      'named port missingports {"does-not-exist"} are not named ports of the Service',
      "",
      "No link",
    ],
  ]);

  const commands = await textsOf(page.locator("#chk-MON-020 .step .cmd code"));
  // The replayed result has no kubeconfig context, so the placeholder stays.
  for (const command of commands)
    expect.soft(command).toContain("--context <context> ");
  expect(commands[1]).toContain(
    "-n 'monitoring' get platformmonitorings.monitoring.netcracker.com 'platformmonitoring'",
  );
  expect(commands[2]).toContain("-n 'monitoring' get vmagents");
  expect(
    await page
      .locator("#chk-MON-020 .step .cmd [data-copy]")
      .evaluateAll((buttons) => buttons.map((b) => b.dataset.copy)),
  ).toEqual(commands);

  const banner = page.locator("#chk-MON-050 .banner[data-banner]");
  await expect(banner).toHaveClass(/\bprob\b/);
  await expect(banner).toHaveText(
    'Problem. ports {"does-not-exist"} are not named ports of the Service',
  );
  expect(problems).toEqual([]);
});

test("the card of a service-scoped check with no Service entries says so", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  await showState(page, { c: "stage-01", run: "stage-01-a" });
  await page.locator('[data-toggle="MON-050"]').click();
  const card = page.locator("#chk-MON-050 .detail");
  await expect(card.locator('h4:text-is("Services (0)")')).toBeVisible();
  await expect(
    card.locator('div:has(> h4:text-is("Services (0)")) .box'),
  ).toHaveText("No Service entries.");
  expect(problems).toEqual([]);
});

test.describe("the Copy button of a step", () => {
  const step = "#chk-LOG-001 .step:nth-child(3) .cmd";

  test("writes the command as shown, on all its lines, to the clipboard", async ({
    page,
  }) => {
    await page.addInitScript(() => {
      Object.defineProperty(globalThis.navigator, "clipboard", {
        configurable: true,
        value: {
          writeText: (text) => {
            globalThis.__copied = text;
            return Promise.resolve();
          },
        },
      });
    });
    const { problems } = await open(page, reportFile("single-cluster.json"));
    await page.locator('[data-toggle="LOG-001"]').click();
    const shown = await page.locator(`${step} code`).textContent();
    expect(shown).toContain("\\\n  -o jsonpath=");
    await page.locator(`${step} .copy`).click();
    await expect(page.locator("#toast")).toHaveText("Command copied");
    expect(await page.evaluate(() => globalThis.__copied)).toBe(shown);
    expect(problems).toEqual([]);
  });

  test("says the copy failed when the browser copies nothing", async ({
    page,
  }) => {
    await page.addInitScript(() => {
      Object.defineProperty(globalThis.navigator, "clipboard", {
        configurable: true,
        value: undefined,
      });
      globalThis.document.execCommand = () => false;
    });
    const { problems } = await open(page, reportFile("single-cluster.json"));
    await page.locator('[data-toggle="LOG-001"]').click();
    await page.locator(`${step} .copy`).click();
    await expect(page.locator("#toast")).toHaveText(
      "Could not copy; select the command and copy it manually",
    );
    expect(problems).toEqual([]);
  });
});

test.describe("a run ID with markup in it stays the attribute value", () => {
  test("of the row of a run that evaluated nothing and of the run button", async ({
    page,
  }) => {
    const runId = 'prod-us-02-failed"><img src=x onerror="window.__xss=1">';
    const { problems } = await open(page, reportFile("fleet.json"));
    await page.locator('[data-runs="prod-us-02"]').click();
    expect(await runsOf(page.locator("td[data-run]"))).toContain(runId);
    await showState(page, { c: "prod-us-02" });
    expect(await runsOf(page.locator("button[data-run]"))).toContain(runId);

    expect(await page.locator("img").count()).toBe(0);
    expect(await page.evaluate(() => globalThis.__xss)).toBeUndefined();
    expect(problems).toEqual([]);
  });

  test("of the area, family, group, and check cells of an evaluated run", async ({
    page,
  }) => {
    const runId =
      'exporters-mixed-older"><img src=x onerror="globalThis.__xss=2">';
    const family = "monitoring.operators.exporters";
    const group = `${family}.blackbox`;
    const { problems } = await open(page, reportFile("components.json"));
    await showState(page, { cols: [family, group, "EXP-001"].join(",") });
    await page.locator('[data-runs="exporters-mixed"]').click();

    for (const [cell, selector] of [
      ["area", "td[data-area][data-run]"],
      ["family", `td[data-grp="${family}"][data-run]`],
      ["group", `td[data-grp="${group}"][data-run]`],
      ["check", 'td[data-chk="EXP-001"][data-run]'],
    ]) {
      expect
        .soft(await runsOf(page.locator(selector)), `${cell} cell`)
        .toEqual([runId]);
    }
    expect(await page.locator("img").count()).toBe(0);
    expect(await page.evaluate(() => globalThis.__xss)).toBeUndefined();
    expect(problems).toEqual([]);
  });
});

test("a report opens and switches its theme when the browser denies storage", async ({
  page,
}) => {
  await page.addInitScript(() => {
    Object.defineProperty(globalThis, "localStorage", {
      configurable: true,
      get() {
        throw new Error("Storage is disabled.");
      },
    });
  });
  const { url, problems, requests } = await open(
    page,
    reportFile("single-cluster.json"),
  );
  await expect(page.locator(".chead h2")).toHaveText("vm-backend");
  await page.locator("#theme-btn").click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  expect(problems).toEqual([]);
  expect(requests).toEqual([url]);
});

test("the template as committed says it holds no report data", async ({
  page,
}) => {
  const { url, problems, requests } = await open(page, templatePath);
  await expect(page.locator("#main")).toContainText("No report data.");
  expect(problems).toEqual([]);
  expect(requests).toEqual([url]);
});
