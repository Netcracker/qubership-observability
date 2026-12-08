import { expect, test } from "@playwright/test";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { readFixture } from "./model.mjs";
import {
  cardSections,
  expandEveryCheck,
  offline,
  open,
  showState,
  textsOf,
} from "./page.mjs";
import { fixtures, reportDir, templatePath } from "./paths.mjs";

offline();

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
    if (doc.clusters.length > 0) {
      // Every node and check as a column, then the fleet summary of each, exercises every cell and summary.
      // A report with one cluster opens as its card and marks its fleet table with view=fleet.
      const fleetView = doc.clusters.length === 1 ? { view: "fleet" } : {};
      const ids = [
        ...doc.catalog.nodes
          .filter((n) => n.id.split(".").length > 2)
          .map((n) => n.id),
        ...doc.catalog.checks.map((c) => c.id),
      ];
      for (const id of ids) {
        await showState(page, { ...fleetView, check: id, cols: ids.join(",") });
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
      .toEqual(cardSections(check, result));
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

test("a fleet row shows its latest attempt's outcome beside the counted run's observations", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  const row = (name) =>
    page.locator("tbody tr", {
      has: page.locator(`.cname[data-open="${name}"]`),
    });
  await expect(row("stage-01").locator(".attempt-note")).toHaveText(
    "Latest attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03 UTC.",
  );
  await expect(row("stage-01").locator("td").nth(1)).toHaveText("✕Failed");
  // prod-us-02 lists its partial run of the day before after its completed one
  await expect(row("prod-us-02").locator("td").nth(1)).toHaveText("✓");
  await expect(row("prod-us-02").locator(".attempt-note")).toHaveCount(0);
  expect(problems).toEqual([]);
});

test("the latest-attempt note wraps inside the Cluster column and leaves its width as it is without the note", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { problems } = await open(
    page,
    reportFile("fleet.json"),
    "cols=MON-010,MON-020,MON-050,LOG-001,LOG-002",
  );
  const row = page.locator("tbody tr", {
    has: page.locator('.cname[data-open="stage-01"]'),
  });
  await expect(row.locator(".attempt-note")).toBeVisible();
  const [withNote, withoutNote] = await row
    .locator("td.sticky")
    .evaluate((td) => {
      const width = td.getBoundingClientRect().width;
      td.querySelector(".attempt-note").style.display = "none";
      return [width, td.getBoundingClientRect().width];
    });
  expect(withNote, "width of stage-01's Cluster cell in px").toBe(withoutNote);
  expect(problems).toEqual([]);
});

test("a report without a renderer version shows an unknown version in the header", async ({
  page,
}) => {
  await open(page, reportFile("empty.json"));
  await expect(
    page.locator("#meta").getByText(/^Rendered by Fleet Manager /),
  ).toHaveText(["Rendered by Fleet Manager —"]);
});

test("the run comparison, selector, and selected card identify each collector", async ({
  page,
}) => {
  const name = "prod-us-02";
  const { runs } = readFixture("fleet.json").clusters.find(
    (cluster) => cluster.cluster.name === name,
  );
  await open(page, reportFile("fleet.json"));
  await showState(page, { c: name, run: "prod-us-02-new" });
  await page.locator("#cmpRuns").check();
  const headers = page.locator("#allchecks thead th");

  for (const run of runs) {
    const start = run.started.slice(5, 16).replace("T", " ");
    const collector = `Collector ${run.collectorVersion ?? "—"}`;
    const selector = page.locator(`button[data-run=${JSON.stringify(run.id)}]`);
    await expect
      .soft(headers.filter({ hasText: start }), `${run.id} comparison column`)
      .toContainText(collector);
    await expect.soft(selector, `${run.id} selector`).toContainText(collector);
  }

  for (const run of runs) {
    await page.locator(`button[data-run=${JSON.stringify(run.id)}]`).click();
    await expect
      .soft(page.locator(".card .kv").getByText(/^Collector /), `${run.id} card`)
      .toHaveText(`Collector ${run.collectorVersion ?? "—"}`);
  }
});

test("expanded fleet rows identify the collectors of their observations", async ({
  page,
}) => {
  await open(page, reportFile("fleet.json"));
  for (const [cluster, observations] of [
    [
      "prod-us-02",
      [
        ["2026-12-07 08:23 UTC", "v0.2.0"],
        ["2026-12-06 08:24 UTC", "v0.1.0"],
        ["2026-12-05 08:20 UTC", "—"],
      ],
    ],
    [
      "stage-01",
      [
        ["2026-12-07 07:03 UTC", "v0.1.0"],
        ["2026-12-07 08:30 UTC", "v0.2.0"],
      ],
    ],
  ]) {
    await page.locator(`[data-runs="${cluster}"]`).click();
    for (const [observed, version] of observations) {
      const row = page.locator("tbody tr", {
        has: page.locator(`.age[title="${observed}"]`),
      });
      await expect
        .soft(
          row.getByText(/^Collector /),
          `${cluster} observations at ${observed}`,
        )
        .toHaveText(`Collector ${version}`);
    }
  }
});

test("the fleet summary of MON-050 counts Services and monitors without one apart", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  await showState(page, { check: "MON-050" });
  const row = page.locator(".fs table.dist tr", {
    hasText: "no selected service",
  });
  await expect(row.locator("td").nth(3)).toHaveText(
    "0 services · 1 monitor without a Service",
  );
  expect(problems).toEqual([]);
});

test("a family cell shows confirmed installations, unknown ones, and other limitations apart", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("components.json"));
  await showState(page, { cols: "monitoring.operators.exporters" });
  const cell = (name) =>
    page
      .locator("tbody tr", { has: page.locator(`.cname[data-open="${name}"]`) })
      .locator('td[data-grp="monitoring.operators.exporters"]');
  // exporters-mixed: EXP-004 on the present Blackbox exporter is a limitation, and
  // EXP-002 leaves the Cert exporter's installation unknown
  await expect(cell("exporters-mixed")).toHaveText("1/3?1?1 unknown");
  await expect(cell("exporters-all")).toHaveText("3/3✕1");
  expect(problems).toEqual([]);
});

test("the summary of a family with a problem shows the cluster it affects", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("components.json"));
  await showState(page, { check: "monitoring.operators.exporters" });
  const row = page.locator(".fs table.dist tbody tr", {
    hasText: "Blackbox exporter",
  });
  await expect(row.locator("td").nth(1)).toHaveText("2 clusters");
  await expect(row.locator("td").nth(2)).toHaveText("✕1 ?1");
  expect(problems).toEqual([]);
});

test.describe("a cluster whose latest attempt is not the counted run", () => {
  const names = (page) =>
    page
      .locator("tbody tr:not(.run) .cname")
      .evaluateAll((spans) => spans.map((span) => span.dataset.open));

  test("is counted and filtered as incomplete by its latest attempt", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    const incomplete = page.locator('button[data-filter="incomplete"]');
    await expect(incomplete).toHaveText("Incomplete 1");
    await expect(incomplete).toHaveAttribute("title", "failed: 1");
    await incomplete.click();
    expect(await names(page)).toEqual(["stage-01"]);
    expect(problems).toEqual([]);
  });

  test("puts the cluster first in the default worst-state order by its failed latest attempt", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    expect(await names(page)).toEqual([
      "stage-01",
      "prod-us-02",
      "dev-03",
      "prod-eu-01",
    ]);
    expect(problems).toEqual([]);
  });

  test("sorts by its latest attempt's outcome", async ({ page }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    await page.locator('th[data-sort="outcome"]').click();
    expect(await names(page)).toEqual([
      "stage-01",
      "dev-03",
      "prod-eu-01",
      "prod-us-02",
    ]);
    expect(problems).toEqual([]);
  });

  test("shows the age of the counted run's observation", async ({ page }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    const row = page.locator("tbody tr", {
      has: page.locator('.cname[data-open="stage-01"]'),
    });
    await expect(row.locator(".age")).toHaveAttribute(
      "title",
      "2026-12-07 07:03 UTC",
    );
    expect(problems).toEqual([]);
  });

  test("says on its card which run the fleet counts", async ({ page }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    await showState(page, { c: "stage-01" });
    await page.locator('button[data-run="stage-01-b"]').click();
    await expect(page.locator(".banner.lim")).toHaveText(
      "The fleet counts the run started at 2026-12-07 07:00 UTC and observed at 2026-12-07 07:03 UTC. This run started later.",
    );
    expect(problems).toEqual([]);
  });
});

test("a run observed in a leap second opens and shows the last minute of its day", async ({
  page,
}, testInfo) => {
  // dev-03-a's times, as the renderer writes them with sorted keys
  const [started, observed] = [
    '"started":"2026-12-07T06:00:00Z"',
    '"observed":"2026-12-07T06:01:00Z","outcome":"interrupted"',
  ];
  const html = readFileSync(reportFile("fleet.json"), "utf8");
  expect(html.split(started)).toHaveLength(2);
  expect(html.split(observed)).toHaveLength(2);
  const file = testInfo.outputPath("leap-second.html");
  writeFileSync(
    file,
    html
      .replace(started, '"started":"2016-12-31T23:59:59Z"')
      .replace(
        observed,
        '"observed":"2016-12-31T23:59:60Z","outcome":"interrupted"',
      ),
  );
  const { problems } = await open(page, file);
  await page.locator('[data-runs="dev-03"]').click();
  const row = page.locator("tr.run", {
    has: page.locator('[data-run="dev-03-a"]'),
  });
  await expect(row.locator("td").first()).toHaveText("↳ 12-31 23:59");
  await expect(row.locator(".age")).toHaveAttribute(
    "title",
    "2016-12-31 23:59 UTC",
  );
  expect(problems).toEqual([]);
});

/**
 * Writes the rendered `fleet.json` report with each `[from, to]` replacement made once in
 * its JSON, which the renderer writes with sorted keys, and returns the file's path.
 */
function editedFleetReport(testInfo, name, replacements) {
  let html = readFileSync(reportFile("fleet.json"), "utf8");
  for (const [from, to] of replacements) {
    expect(html.split(from), from).toHaveLength(2);
    html = html.replace(from, to);
  }
  const file = testInfo.outputPath(name);
  writeFileSync(file, html);
  return file;
}

test("the Age sort orders a leap second after the fraction of the second before it", async ({
  page,
}, testInfo) => {
  const file = editedFleetReport(testInfo, "age-sort.html", [
    // prod-eu-01's only run, and stage-01's counted run
    ['"observed":"2026-12-07T08:12:30Z"', '"observed":"2016-12-31T23:59:60Z"'],
    [
      '"observed":"2026-12-07T07:03:00Z"',
      '"observed":"2016-12-31T23:59:59.999Z"',
    ],
  ]);
  const { problems } = await open(page, file);
  await page.locator('th[data-sort="observed"]').click();
  await expect(page.locator("tbody tr:not(.run) .cname")).toHaveText([
    "stage-01",
    "prod-eu-01",
    "prod-us-02",
    "dev-03",
  ]);
  expect(problems).toEqual([]);
});

test("an observation at the epoch is shown, and a missing one is not", async ({
  page,
}, testInfo) => {
  const file = editedFleetReport(testInfo, "epoch.html", [
    ['"observed":"2026-12-07T08:12:30Z"', '"observed":"1970-01-01T00:00:00Z"'],
  ]);
  const { problems } = await open(page, file);
  const epochRow = page.locator("tbody tr", {
    has: page.locator('.cname[data-open="prod-eu-01"]'),
  });
  await expect(epochRow.locator(".age")).toHaveAttribute(
    "title",
    "1970-01-01 00:00 UTC",
  );
  await page.locator('[data-runs="dev-03"]').click();
  const unobserved = page.locator("tr.run", {
    has: page.locator('[data-run="dev-03-c"]'),
  });
  await expect(unobserved.locator("td:nth-child(3) > span")).toHaveText("—");

  await showState(page, { c: "prod-eu-01" });
  await expect(page.locator("#main")).toContainText(
    "Observed 1970-01-01 00:00 UTC",
  );
  await showState(page, { c: "dev-03", run: "dev-03-c" });
  await expect(page.locator("#main")).toContainText("Observed —");
  expect(problems).toEqual([]);
});

test("a result with an empty services array is a summary row that selects its cluster", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  await showState(page, { check: "MON-050" });
  const row = page.locator(".fs table.dist tr", { hasText: "not applicable" });
  await expect(row.locator("td").nth(2)).toHaveText("1 cluster");
  await expect(row.locator("td").nth(3)).toHaveText("0 services");
  await row.click();
  await expect(page.locator("tbody tr:not(.run) .cname")).toHaveText([
    "stage-01",
  ]);
  expect(problems).toEqual([]);
});

test("a family cell with no confirmed installation and an unknown one says so", async ({
  page,
}) => {
  const family = "monitoring.operators.exporters";
  const { problems } = await open(page, reportFile("components.json"));
  await showState(page, { cols: family });
  await page.locator('[data-runs="exporters-mixed"]').click();
  const cell = page.locator(`tr.run td[data-grp="${family}"]`);
  await expect(cell).toHaveText("0/3?1 unknown");
  await expect(cell.locator(".present-count")).toHaveAttribute(
    "title",
    "No confirmed installations",
  );
  expect(problems).toEqual([]);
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

/** Locates the name of each cluster row in the fleet table, in the order the table lists them. */
const clusterRows = (page) => page.locator("tbody tr:not(.run) .cname");

test.describe("a report with one cluster", () => {
  test("opens as the cluster's card, with a link to the fleet table", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("single-cluster.json"));
    await expect(page.locator(".chead h2")).toHaveText("vm-backend");
    await expect(page.locator("[data-back]")).toHaveText("← All clusters");
    expect(problems).toEqual([]);
  });

  test("keeps the fleet table its card links to open across a reload", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("single-cluster.json"));
    await page.locator("[data-back]").click();
    await expect(clusterRows(page)).toHaveText(["vm-backend"]);
    await page.reload();
    await expect(clusterRows(page)).toHaveText(["vm-backend"]);
    await expect(page.locator("thead th.chkcol .cid")).toHaveText([
      "MON-010",
      "MON-020",
      "MON-050",
      "LOG-001",
      "LOG-002",
    ]);
    await expect(page.locator(".chead")).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test("goes from the fleet table back to the card and forward again through the browser history", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("single-cluster.json"));
    await page.locator("[data-back]").click();
    await expect(clusterRows(page)).toHaveText(["vm-backend"]);
    await page.goBack();
    await expect(page.locator(".chead h2")).toHaveText("vm-backend");
    await page.goForward();
    await expect(clusterRows(page)).toHaveText(["vm-backend"]);
    expect(problems).toEqual([]);
  });
});

test("a report with several clusters opens as the fleet table with no cluster selected", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  await expect(clusterRows(page)).toHaveText([
    "stage-01",
    "prod-us-02",
    "dev-03",
    "prod-eu-01",
  ]);
  await expect(page.locator(".chead")).toHaveCount(0);
  expect(
    new URLSearchParams(new URL(page.url()).hash.slice(1)).get("c"),
  ).toBeNull();
  expect(problems).toEqual([]);
});

test.describe("the check columns of the fleet table", () => {
  test("are every check of a small catalog when the URL has no cols parameter", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    await expect(page.locator("thead th.chkcol .cid")).toHaveText([
      "MON-010",
      "MON-020",
      "MON-050",
      "LOG-001",
      "LOG-002",
    ]);
    expect(problems).toEqual([]);
  });

  test("are those of the report a URL opens when the URL was saved while another report showed its default columns", async ({
    page,
  }) => {
    await open(page, reportFile("fleet.json"));
    await expect(page.locator("thead th.chkcol")).toHaveCount(5);
    const saved = new URL(page.url()).hash.slice(1);
    // components.json, a catalog of other checks, stands for the same report rendered again with a changed catalog
    const { problems } = await open(page, reportFile("components.json"), saved);
    await expect(page.locator("thead th.chkcol .cid")).toHaveText([
      "EXP-001",
      "EXP-004",
      "EXP-002",
      "EXP-003",
    ]);
    expect(problems).toEqual([]);
  });

  test("are none when the URL names an empty list", async ({ page }) => {
    const { problems } = await open(page, reportFile("fleet.json"), "cols=");
    await expect(clusterRows(page)).toHaveCount(4);
    await expect(page.locator("thead th.chkcol")).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test("are the checks the URL names", async ({ page }) => {
    const { problems } = await open(
      page,
      reportFile("fleet.json"),
      "cols=MON-050",
    );
    await expect(page.locator("thead th.chkcol .cid")).toHaveText(["MON-050"]);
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
