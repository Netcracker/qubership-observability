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
import { largeWorkloadFixture, workloadReport } from "./workloads.mjs";

offline();

const reportFile = (fixture) =>
  path.join(reportDir, fixture.replace(/\.json$/, ".html"));

/** Returns the `data-run` value of every element `locator` matches. */
const runsOf = (locator) =>
  locator.evaluateAll((elements) => elements.map((e) => e.dataset.run));

/** Returns the ID of every check of `catalog` that no other check shares its area with. */
const soleChecks = (catalog) => {
  const area = (c) => c.node.split(".").slice(0, 2).join(".");
  return catalog.checks
    .filter((c) => catalog.checks.filter((x) => area(x) === area(c)).length === 1)
    .map((c) => c.id);
};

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
      // A report with one cluster opens as its card and marks its fleet table with view=fleet. The sole check of an
      // area has no column: its area's column shows it.
      const fleetView = doc.clusters.length === 1 ? { view: "fleet" } : {};
      const ids = [
        ...doc.catalog.nodes
          .filter((n) => n.id.split(".").length > 2)
          .map((n) => n.id),
        ...doc.catalog.checks.map((c) => c.id),
      ];
      const sole = new Set(soleChecks(doc.catalog));
      const columns = ids.filter((id) => !sole.has(id));
      for (const id of ids) {
        await showState(page, { ...fleetView, check: id, cols: ids.join(",") });
        const headers = await page.locator("thead th.chkcol[id], thead th.grpcol[id]")
          .evaluateAll((elements) => elements.map((element) => element.id.slice(3)));
        expect(headers.toSorted()).toEqual(columns.toSorted());
        await expect(page.locator(`.fs [data-rmcol="${id}"]`)).toHaveCount(sole.has(id) ? 0 : 1);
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
  test.slow();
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
  const brokenMonitor = page.locator("#chk-MON-050 table.services tr", {
    hasText: "demo-app/demo-missing-port",
  });
  await expect(brokenMonitor.locator("td")).toHaveText([
    "demo-app/demo",
    "demo-app/demo-missing-port",
    "✕Problem",
    'named port missingports {"does-not-exist"} are not named ports of the Service',
    /does-not-exist/,
    "No link",
  ]);
  expect(await textsOf(brokenMonitor.locator(".evidence > div"))).toEqual([
    "monitoring.coreos.com/v1/servicemonitors demo-app/demo-missing-port: metadata.name = demo-missing-port",
    "operator.victoriametrics.com/v1beta1/vmservicescrapes demo-app/demo-missing-port: metadata.name = demo-missing-port",
    "v1/secrets monitoring/vmagent-k8s: scrape_configs[].job_name = serviceScrape/demo-app/demo-missing-port/0",
    "operator.victoriametrics.com/v1beta1/vmagents monitoring/k8s: metadata.name = k8s",
    "monitoring.netcracker.com/v1/platformmonitorings monitoring/platformmonitoring: metadata.name = platformmonitoring",
    "operator.victoriametrics.com/v1beta1/vmservicescrapes demo-app/demo-missing-port: spec.endpoints[0].port = does-not-exist",
    'v1/services demo-app/demo: spec.ports[].name = ["http"]',
  ]);

  const commands = await textsOf(page.locator("#chk-MON-010 .step .cmd code"));
  // The replayed result has no kubeconfig context, so the placeholder stays.
  for (const command of commands)
    expect.soft(command).toContain("--context <context> ");
  expect(commands).toEqual([
    expect.stringContaining("get platformmonitorings.monitoring.netcracker.com -A"),
    expect.stringContaining("-n 'monitoring' get deployments.apps"),
    expect.stringContaining(
      "-n 'monitoring' get podmonitors.monitoring.coreos.com 'monitoring-operator'",
    ),
  ]);
  expect(
    await page
      .locator("#chk-MON-010 .step .cmd [data-copy]")
      .evaluateAll((buttons) => buttons.map((b) => b.dataset.copy)),
  ).toEqual(commands);

  const banner = page.locator("#chk-MON-050 .banner[data-banner]");
  await expect(banner).toHaveClass(/\bprob\b/);
  await expect(banner).toHaveText(
    'Problem. ports {"does-not-exist"} are not named ports of the Service',
  );
  expect(problems).toEqual([]);
});

test("the UI routes reason keeps a separate line for each UI", async ({ page }, testInfo) => {
  const scenario = JSON.parse(readFileSync(
    new URL("../../testdata/scenarios/shared-lab/result.json", import.meta.url), "utf8",
  ));
  const [run] = scenario.runs;
  const outcome = run.results["HLT-005"];
  const file = testInfo.outputPath("ui-routes.html");
  const doc = readFixture("single-cluster.json");
  doc.clusters[0].runs[0].results["HLT-005"] = outcome;
  const template = readFileSync(templatePath, "utf8");
  writeFileSync(file, template.replace('id="report-data" type="application/json">null', () =>
    `id="report-data" type="application/json">${JSON.stringify(doc).replaceAll("<", "\\u003c")}`,
  ));
  await open(page, file);
  await page.locator('[data-toggle="HLT-005"]').click();
  const reason = page.locator("#chk-HLT-005 .banner[data-banner]");
  await expect(reason).toHaveCSS("white-space", "pre-line");
  const lines = (await reason.innerText()).split("\n");
  expect(lines).toEqual([
    expect.stringMatching(/^Problem\. Grafana .*Service monitoring\/grafana-service has ready endpoints/),
    expect.stringMatching(/^Jaeger query .*Service jaeger\/jaeger-query has ready endpoints/),
    expect.stringMatching(/^VMAlert .*Service monitoring\/vmauth-k8s has ready endpoints/),
    expect.stringMatching(/^VMAlertmanager .*Service monitoring\/vmalertmanager-k8s has ready endpoints/),
    expect.stringMatching(/^VMAuth .*Service monitoring\/vmauth-k8s has ready endpoints/),
    expect.stringMatching(/^VMSingle .*Ingress not created while VMAuth is installed; use the VMAuth route/),
  ]);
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
  const step = '#chk-LOG-001 .cmd:has-text("-o jsonpath=")';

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
  const full =
    "Latest attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03 UTC.";
  const brief = row("stage-01")
    .locator(".attempt-note")
    .getByText("Latest attempt failed", { exact: true });
  await expect(brief).toBeVisible();
  await expect(brief).toHaveAttribute("title", full);
  await expect(row("stage-01").locator("td.sticky")).toHaveAccessibleName(
    `stage-01▸ 2 runs ${full}`,
  );
  await expect(row("stage-01").locator("td").nth(1)).toHaveText("✕Failed");
  // prod-us-02 lists its partial run of the day before after its completed one
  await expect(row("prod-us-02").locator("td").nth(1)).toHaveText("✓");
  await expect(row("prod-us-02").locator(".attempt-note")).toHaveCount(0);
  expect(problems).toEqual([]);
});

test("the latest-attempt note leaves the Cluster column as wide as it is without the note", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { problems } = await open(
    page,
    reportFile("fleet.json"),
    "cols=MON-010,MON-020,LOG-001,LOG-002",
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

// "Latest attempt interrupted" is the longest short note
for (const [outcome, replacements] of [
  ["failed", []],
  [
    "interrupted",
    [['"observed":"2026-12-07T08:30:20Z","outcome":"failed"', '"outcome":"interrupted"']],
  ],
]) {
  test(`stage-01's row with the note "Latest attempt ${outcome}" is at most twice as tall as a one-line row in a 1440 px window`, async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const file = editedFleetReport(testInfo, `${outcome}.html`, replacements);
    const { problems } = await open(page, file);
    const row = (name) =>
      page.locator("tbody tr", {
        has: page.locator(`.cname[data-open="${name}"]`),
      });
    const height = (name) =>
      row(name).evaluate((tr) => tr.getBoundingClientRect().height);
    await expect(
      row("stage-01")
        .locator(".attempt-note")
        .getByText(`Latest attempt ${outcome}`, { exact: true }),
    ).toBeVisible();
    // prod-eu-01 has one run, no note, and a one-line cell in every column
    const [noted, plain] = [await height("stage-01"), await height("prod-eu-01")];
    expect(
      noted,
      `height of stage-01's row in px, against ${plain} px of prod-eu-01's`,
    ).toBeLessThanOrEqual(2 * plain);
    expect(problems).toEqual([]);
  });
}

/** Returns the term and the description of every row of the About panel, in order. */
test("the collection header includes both dates for a multi-day report", async ({ page }) => {
  await open(page, reportFile("fleet.json"));
  await expect(page.locator("#meta")).toHaveText("Collected 2026-12-05 08:20–2026-12-07 08:41 UTC");
});

test("the collection header prints a same-day date once", async ({ page }) => {
  await open(page, reportFile("single-cluster.json"));
  await expect(page.locator("#meta")).toHaveText("Collected 2026-12-07 00:00–00:00 UTC");
});

for (const filter of ["all", "problems"]) {
  test(`service search shows a matching broken monitor with the ${filter} filter`, async ({ page }) => {
    await open(page, reportFile("single-cluster.json"));
    await showState(page, { view: "fleet", cols: "MON-050" });
    if (filter !== "all") await page.locator(`[data-filter=${filter}]`).click();
    for (const query of ["demo", "demo-app/demo"]) {
      await page.locator("#q").fill(query);
      await expect(clusterRows(page)).toHaveText(["vm-backend"]);
      await expect(page.locator('td[data-chk="MON-050"]')).toHaveAttribute("title", /demo: named port missing/);
    }
  });
}

test("service search requires the matching namespace for a qualified name", async ({ page }) => {
  await open(page, reportFile("single-cluster.json"));
  await showState(page, { view: "fleet", cols: "MON-050" });
  await page.locator("#q").fill("kafka/kafka-1");
  await expect(page.locator('td[data-chk="MON-050"]')).toHaveAttribute("title", /kafka-1: selected and structurally wired/);
  await page.locator("#q").fill("demo-app/kafka-1");
  await expect(page.locator("#main")).toContainText("No cluster matches");
  await page.locator("#q").fill("kafka/not-present");
  await expect(page.locator("#main")).toContainText("No cluster matches");
});

test("the check disclosures and fleet link work from the keyboard", async ({ page }) => {
  await open(page, reportFile("single-cluster.json"));
  const tabTo = async (control) => {
    const tabStops = await page.locator("a[href], button, input, select, textarea, summary, [tabindex]").count();
    for (let i = 0; i < tabStops + 2; i++) {
      if (await control.evaluate((element) => element === document.activeElement)) return;
      await page.keyboard.press("Tab");
    }
    await expect(control).toBeFocused();
  };
  for (const [id, key] of [["MON-050", "Enter"], ["LOG-001", "Space"]]) {
    const control = page.getByRole("button", { name: new RegExp(id) });
    await tabTo(control);
    await page.keyboard.press(key);
    await expect(control).toBeFocused();
    await expect(control).toHaveAttribute("aria-expanded", "true");
    await expect(page.locator(`#chk-${id} .detail`)).toContainText("How to check it (read-only)");
  }
  await tabTo(page.getByRole("link", { name: "← All clusters" }));
  await page.keyboard.press("Enter");
  await expect(page.locator(".cname")).toHaveText("vm-backend");
});

test("the Recorded filter is separate from As expected", async ({ page }) => {
  await open(page, reportFile("fleet.json"), "c=stage-01&run=stage-01-a");
  const filter = page.getByRole("combobox", { name: "Filter checks" });
  await filter.selectOption({ label: "As expected" });
  await expect(page.locator("#chk-LOG-002")).toHaveCount(0);
  await filter.selectOption({ label: "Recorded" });
  await expect(page.locator("#chk-LOG-002")).toContainText("Partly configured");
});

const aboutRows = (page) =>
  page
    .locator("#about dt")
    .evaluateAll((terms) =>
      terms.map((dt) => [dt.textContent, dt.nextElementSibling.textContent]),
    );

test("the About panel of a card lists the report's details and the run on the card", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("single-cluster.json"));
  await expect(page.locator("#about")).toBeHidden();
  await page.locator("#about-btn").click();
  await expect(page.locator("#about")).toBeVisible();
  await expect(page.locator("#about-btn")).toHaveAttribute(
    "aria-expanded",
    "true",
  );
  expect(await aboutRows(page)).toEqual([
    ["Rendered by", "Fleet Manager v0.0.0-report-fixture"],
    ["Generated", "2026-12-07 09:05 UTC"],
    [
      "Check catalog",
      `qubership-fleet-manager ${readFixture("single-cluster.json").catalog.catalog.date}`,
    ],
    ["Result schema", "0.3.0"],
    ["Run ID", "vm-backend"],
    ["Collected by", "Fleet Manager v0.0.0-scenario"],
  ]);
  // the panel is the one place that names the renderer
  await expect(page.getByText("v0.0.0-report-fixture")).toHaveCount(1);
  expect(problems).toEqual([]);
});

for (const [fixture, rows] of [
  [
    "fleet.json",
    [
      ["Rendered by", "Fleet Manager v0.0.0-report-fixture"],
      ["Generated", "2026-12-07 09:00 UTC"],
      ["Check catalog", "qubership-fleet-manager 2026-12-07"],
      ["Result schema", "0.3.0"],
    ],
  ],
  [
    "empty.json",
    [
      ["Rendered by", "Fleet Manager —"],
      ["Generated", "2026-12-07 09:00 UTC"],
      ["Check catalog", "exporter-fixture 2026-12-07"],
      ["Result schema", "0.3.0"],
    ],
  ],
]) {
  test(`the About panel of the ${fixture} fleet table lists only the report's details`, async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile(fixture));
    await page.locator("#about-btn").click();
    expect(await aboutRows(page)).toEqual(rows);
    expect(problems).toEqual([]);
  });
}

test("Escape closes the About panel and returns the focus to its button", async ({
  page,
}) => {
  await open(page, reportFile("single-cluster.json"));
  const button = page.locator("#about-btn");
  await button.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("#about")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.locator("#about")).toBeHidden();
  await expect(button).toBeFocused();
  await expect(button).toHaveAttribute("aria-expanded", "false");
});

test("a click closes the About panel only when it lands outside the panel", async ({
  page,
}) => {
  await open(page, reportFile("single-cluster.json"));
  await page.locator("#about-btn").click();
  await page.locator("#about dd").first().click();
  await expect(page.locator("#about")).toBeVisible();
  await page.locator(".chead h2").click();
  await expect(page.locator("#about")).toBeHidden();
});

test("the About panel names the run and collector of each run the card shows", async ({
  page,
}) => {
  const name = "prod-us-02";
  const { runs } = readFixture("fleet.json").clusters.find(
    (cluster) => cluster.cluster.name === name,
  );
  await open(page, reportFile("fleet.json"));
  for (const run of runs) {
    await showState(page, { c: name, run: run.id });
    await page.locator("#about-btn").click();
    expect.soft((await aboutRows(page)).slice(4), `${run.id} card`).toEqual([
      ["Run ID", run.id],
      ["Collected by", `Fleet Manager ${run.collectorVersion ?? "—"}`],
    ]);
    await page.keyboard.press("Escape");
  }
});

for (const [fixture, cluster, versions] of [
  // runs listed failed, new, old: unknown, v0.2.0, v0.1.0
  [
    "fleet.json",
    "prod-us-02",
    ["Fleet Manager —", "Fleet Manager v0.2.0", "Fleet Manager v0.1.0"],
  ],
  // both runs by v0.0.0-scenario
  ["components.json", "exporters-mixed", []],
]) {
  test(`the run selector and comparison of ${cluster} name collectors only when its runs differ in one`, async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile(fixture));
    await showState(page, { c: cluster });
    await page.locator("#cmpRuns").check();
    expect
      .soft(
        await textsOf(page.locator(".toolbar .seg button .ver")),
        "selector",
      )
      .toEqual(versions);
    expect
      .soft(
        await textsOf(page.locator("#allchecks thead th .ver")),
        "comparison",
      )
      .toEqual(versions);
    expect(problems).toEqual([]);
  });
}

function writeReportFixture(testInfo, filename, doc) {
  const file = testInfo.outputPath(filename);
  const template = readFileSync(templatePath, "utf8");
  writeFileSync(file, template.replace('id="report-data" type="application/json">null', () =>
    `id="report-data" type="application/json">${JSON.stringify(doc).replaceAll("<", "\\u003c")}`,
  ));
  return file;
}

test("Service verdict changes appear in the comparison count, table, and fleet history", async ({
  page,
}, testInfo) => {
  const doc = readFixture("single-cluster.json");
  const cluster = doc.clusters[0];
  const [before] = cluster.runs;
  const beforeServices = before.results["MON-050"].services;
  const problem = beforeServices.find(
    (service) => service.status === "problem",
  );
  const remains = { ...problem, name: "stable" };
  const repairedInOtherNamespace = { ...remains, namespace: "kafka" };
  const repairedByOtherMonitor = {
    ...remains,
    monitor: "demo-app/another-monitor",
    status: "limitation",
    value: "unknown",
    reason: "endpoint data unavailable",
  };
  beforeServices.push(
    remains,
    repairedInOtherNamespace,
    repairedByOtherMonitor,
  );
  cluster.services.push({ namespace: remains.namespace, name: remains.name });
  const after = structuredClone(before);
  after.id = "after-service-repair";
  after.started = after.observed = "2026-12-07T01:00:00Z";
  after.results["LOG-001"].value = "FluentBit";
  const { services } = after.results["MON-050"];
  const added = {
    ...problem,
    name: "new-service",
    status: "ok",
    value: "selected and structurally wired",
  };
  services.push(added);
  for (const original of [
    problem,
    repairedInOtherNamespace,
    repairedByOtherMonitor,
  ]) {
    const repaired = services.find(
      (service) =>
        service.monitor === original.monitor &&
        service.namespace === original.namespace &&
        service.name === original.name,
    );
    repaired.status = "ok";
    repaired.value = added.value;
  }
  const unevaluated = structuredClone(before);
  unevaluated.id = "check-not-evaluated";
  unevaluated.started = unevaluated.observed = "2026-12-07T00:30:00Z";
  unevaluated.results["MON-050"] = {
    status: "not_evaluated",
    value: "not evaluated",
  };
  cluster.runs = [after, unevaluated, before];

  await open(
    page,
    writeReportFixture(testInfo, "service-comparison.html", doc),
  );
  await expect(page.getByLabel("Compare runs (2 differ)")).toBeVisible();
  await page.getByLabel("Compare runs (2 differ)").check();
  await expect(page.locator("[data-cmpopen]")).toHaveCount(2);
  const comparison = page.locator('[data-cmpopen="MON-050"]');
  const repairCell = comparison.locator(`[data-cmp-run="${after.id}"]`);
  await expect(comparison.locator(".cmpcell.changed")).toHaveCount(1);
  await expect(repairCell).toHaveClass(/\bchanged\b/);
  const changes = repairCell.locator(".service-changes li");
  await expect(changes).toHaveCount(4);
  const repair = changes.filter({
    has: page.getByText(`${problem.namespace}/${problem.name}`, {
      exact: true,
    }),
  });
  await expect(repair).toContainText(
    `Problem ${problem.value} → ✓As expected ${added.value}`,
  );
  const addition = changes.filter({
    has: page.getByText(`${added.namespace}/${added.name}`, { exact: true }),
  });
  await expect(addition).toContainText(
    `No entry → ✓As expected ${added.value}`,
  );

  await showState(page, { view: "fleet", cols: "LOG-001,MON-050" });
  await page.locator('[data-runs="vm-backend"]').click();
  const earlier = page.locator(
    'tr.run [data-run="vm-backend"][data-chk="MON-050"]',
  );
  await expect(earlier).toHaveClass(/\bchanged\b/);
  const logging = page.locator(
    'tr.run [data-run="vm-backend"][data-chk="LOG-001"]',
  );
  await expect(logging).toHaveClass(/\bchanged\b/);
  const unchanged = page.locator(
    'tr.run [data-run="vm-backend"][data-area="MON"]',
  );
  await expect(unchanged).toBeVisible();
  await expect.soft(unchanged).not.toHaveClass(/\bchanged\b/);
  await expect
    .soft(unchanged)
    .not.toHaveAttribute("title", /differs from the counted run/);

  await page.locator("#q").fill(`${remains.namespace}/${remains.name}`);
  await expect(earlier).toContainText(`${remains.name}: ${remains.value}`);
  await expect.soft(earlier).not.toHaveClass(/\bchanged\b/);
  await expect
    .soft(earlier)
    .not.toHaveAttribute("title", /differs from the counted run/);

  await page.locator("#q").fill(`${problem.namespace}/${problem.name}`);
  await expect(earlier).toContainText(`${problem.name}: ${problem.value}`);
  await expect(earlier).toHaveClass(/\bchanged\b/);
  await expect(earlier).toHaveAttribute(
    "title",
    /differs from the counted run/,
  );
});

test("historical cards and copied commands use the selected run's connection settings", async ({
  page,
}, testInfo) => {
  await page.addInitScript(() => {
    Object.defineProperty(globalThis.navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: async (text) => {
          globalThis.__copied = text;
        },
      },
    });
  });
  const doc = readFixture("single-cluster.json");
  const cluster = doc.clusters[0];
  const [reader] = cluster.runs;
  reader.verificationTarget = {
    context: "reader",
    connection: {
      kubeconfigFromEnv: true,
      flags: ["as", "as-group", "as-uid", "token-file"],
      proxyEnvironment: ["https_proxy", "no_proxy"],
    },
  };
  const redirected = {
    ...reader,
    id: "redirected",
    verificationTarget: {
      context: "source-context",
      explicitKubeconfig: true,
      connection: { flags: ["proxy-url", "server"] },
    },
  };
  const contextFree = {
    ...reader,
    id: "context-free",
    verificationTarget: {
      context: "",
      explicitKubeconfig: true,
      connection: { noContext: true, flags: ["server", "token-file"] },
    },
  };
  const inCluster = {
    ...reader,
    id: "in-cluster",
    verificationTarget: {
      context: "",
      connection: { inCluster: true, kubeconfigFromEnv: true },
    },
  };
  const legacy = {
    ...reader,
    id: "legacy",
    verificationTarget: { context: "legacy-context", explicitKubeconfig: true },
  };
  const redactedLegacy = {
    ...reader,
    id: "redacted-legacy",
    verificationTarget: { context: "protected-[redacted]" },
  };
  const admin = {
    ...reader,
    id: "admin",
    started: "2026-12-07T01:00:00Z",
    observed: "2026-12-07T01:01:00Z",
    verificationTarget: { context: "admin", connection: {} },
  };
  cluster.cluster.context = "admin";
  cluster.runs.push(
    redirected,
    contextFree,
    inCluster,
    legacy,
    redactedLegacy,
    admin,
  );

  await open(
    page,
    writeReportFixture(testInfo, "verification-target.html", doc),
  );
  await showState(page, { view: "fleet", cols: "MON-010" });
  await page.locator('[data-runs="vm-backend"]').click();
  await page
    .locator('tr.run [data-run="vm-backend"][data-chk="MON-010"]')
    .click();
  const card = page.locator("#chk-MON-010");
  const header = page.locator(".card .kv .mono");
  const command = card.locator(".cmd code").first();
  const note = card.locator(".connection-note");
  const expectCopy = async (prefix) => {
    await expect(command).toHaveText(prefix);
    await card.getByRole("button", { name: "Copy" }).first().click();
    await expect
      .poll(() => page.evaluate(() => globalThis.__copied))
      .toBe(await command.textContent());
  };

  await expect(header).toHaveText("reader");
  await expect(note).toContainText(
    "original KUBECONFIG list, in the same order",
  );
  await expect(note).toContainText("--as, --as-group, --as-uid, --token-file");
  await expect(note).toContainText("https_proxy, no_proxy");
  await expectCopy(
    /^HTTPS_PROXY='<https_proxy>' NO_PROXY='<no_proxy>' KUBECONFIG='<kubeconfig files>' kubectl '<connection-flags>' --context 'reader'/,
  );

  await showState(page, { run: redirected.id });
  await expect(header).toHaveText("source-context");
  await expect(note).toContainText("Replace <kubeconfig>");
  await expect(note).toContainText("--proxy-url, --server");
  await expect(note).toContainText(
    "Set proxy-url on the verification kubeconfig cluster",
  );
  await expectCopy(
    /^kubectl --kubeconfig '<kubeconfig>' '<connection-flags>' --context 'source-context' /,
  );

  await showState(page, { run: contextFree.id });
  await expect(header).toHaveCount(0);
  await expect(note).toContainText(
    "Use the original kubeconfig with no current context",
  );
  await expect(note).toContainText("--server, --token-file");
  await expect(note).toContainText(
    "Set tokenFile on the verification kubeconfig user",
  );
  await expect(command).not.toContainText("--context");
  await expectCopy(
    /^kubectl --kubeconfig '<kubeconfig>' '<connection-flags>' /,
  );

  await showState(page, { run: inCluster.id });
  await expect(header).toHaveCount(0);
  await expect(note).toContainText("the Pod's in-cluster access and identity");
  await expect(note).not.toContainText("original KUBECONFIG list");
  await expectCopy(
    /^kubectl --kubeconfig '<verification kubeconfig>' --context <context> /,
  );

  await showState(page, { run: legacy.id });
  await expect(note).toContainText(
    "Confirm that your configuration uses the original cluster and identity",
  );
  await expectCopy(
    /^kubectl --kubeconfig '<kubeconfig>' '<connection-flags>' --context 'legacy-context' /,
  );

  await showState(page, { run: redactedLegacy.id });
  await expect(header).toHaveText("protected-[redacted]");
  await expect(note).toContainText("Replace <context>");
  await expectCopy(/^kubectl '<connection-flags>' --context <context> /);

  await showState(page, { run: admin.id });
  await expect(header).toHaveText("admin");
  await expectCopy(/^kubectl --context 'admin' /);
  await expect(note).toHaveCount(0);
});

test("expanded fleet rows tie each observation to its collector", async ({
  page,
}) => {
  await open(page, reportFile("fleet.json"));
  for (const [cluster, observations] of [
    [
      "prod-us-02",
      [
        ["2026-12-07 08:23 UTC", "Fleet Manager v0.2.0"],
        ["2026-12-06 08:24 UTC", "Fleet Manager v0.1.0"],
        ["2026-12-05 08:20 UTC", "Fleet Manager —"],
      ],
    ],
    [
      "stage-01",
      [
        ["2026-12-07 07:03 UTC", "Fleet Manager v0.1.0"],
        ["2026-12-07 08:30 UTC", "Fleet Manager v0.2.0"],
      ],
    ],
  ]) {
    await page.locator(`[data-runs="${cluster}"]`).click();
    for (const [observed, version] of observations) {
      const row = page.locator("tbody tr", {
        has: page.locator(`.age[title="${observed}"]`),
      });
      await expect
        .soft(row.locator(".ver"), `${cluster} observations at ${observed}`)
        .toHaveText(version);
    }
  }
});

test("expanded fleet rows name no collector for a cluster whose runs share one", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  // dev-03 records no version for any of its three runs; prod-us-02 is the control
  await page.locator('[data-runs="dev-03"]').click();
  await page.locator('[data-runs="prod-us-02"]').click();
  expect(await textsOf(page.locator("tbody .ver"))).toEqual([
    "Fleet Manager v0.2.0",
    "Fleet Manager v0.1.0",
    "Fleet Manager —",
  ]);
  expect(problems).toEqual([]);
});

for (const [fixture, state, items] of [
  [
    "single-cluster.json",
    { run: "vm-backend" },
    ["Data collected 2026-12-07 00:00 UTC"],
  ],
  [
    "fleet.json",
    { c: "prod-eu-01" },
    [
      "fm-reader@prod-eu-01",
      "OpenShift 4.16, Kubernetes 1.31.2",
      "Data collected 2026-12-07 08:12 UTC",
    ],
  ],
]) {
  test(`the card of ${state.c ?? "vm-backend"} names only the context, platform, and observation its result records`, async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile(fixture));
    await showState(page, state);
    expect(await textsOf(page.locator(".card .kv > span"))).toEqual(items);
    expect(problems).toEqual([]);
  });
}

test("a cluster name in the fleet table carries the context and platform its result records as its title", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  const title = (name) =>
    page.locator(`.cname[data-open="${name}"]`).getAttribute("title");
  expect
    .soft(await title("prod-eu-01"), "prod-eu-01")
    .toBe("fm-reader@prod-eu-01 · OpenShift 4.16, Kubernetes 1.31.2");
  expect
    .soft(await title("prod-us-02"), "prod-us-02")
    .toBe("fm-reader@prod-us-02");
  expect.soft(await title("dev-03"), "dev-03").toBeNull();
  expect(problems).toEqual([]);
});

for (const [fixture, state, where, section] of [
  [
    "single-cluster.json",
    { run: "vm-backend" },
    // demo-app/demo is selected by three monitors and counts once among 13 Services
    "1 of 13 services: demo-app/demo",
    "Services (13)",
  ],
  [
    "fleet.json",
    { c: "prod-us-02", run: "prod-us-02-new" },
    // 17 entries: 14 Services, demo-app/demo among them three times, and a monitor that selects none
    "2 of 14 services: demo-app/demo, port/port-api · 1 monitor without a Service",
    "Services (14)",
  ],
]) {
  test(`the card of ${state.c ?? "vm-backend"} counts MON-050's distinct Services`, async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile(fixture));
    await showState(page, state);
    await expect
      .soft(
        page.locator('#main table.stack tr[data-goto="MON-050"] .act .small'),
      )
      .toHaveText(where);
    await page.locator('[data-toggle="MON-050"]').click();
    await expect
      .soft(page.locator("#chk-MON-050 .detail h4", { hasText: /^Services / }))
      .toHaveText(section);
    expect(problems).toEqual([]);
  });
}

for (const [count, summary] of [
  [4, "4 of 4 services: demo-app/a, demo-app/b, demo-app/c, demo-app/d"],
  [5, "5 of 5 services: demo-app/a, demo-app/b, demo-app/c, demo-app/d …"],
]) {
  test(`MON-050 names the first four of ${count} affected Services`, async ({ page }, testInfo) => {
    const doc = readFixture("single-cluster.json");
    const result = doc.clusters[0].runs[0].results["MON-050"];
    const problem = result.services.find((service) => service.status === "problem");
    result.services = [..."abcde"].slice(0, count).map((name) => ({ ...problem, name }));
    const file = testInfo.outputPath("service-summary.html");
    const html = readFileSync(templatePath, "utf8");
    writeFileSync(file, html.replace('id="report-data" type="application/json">null', () =>
      `id="report-data" type="application/json">${JSON.stringify(doc).replaceAll("<", "\\u003c")}`,
    ));
    await open(page, file);
    await expect(page.locator('#main table.stack tr[data-goto="MON-050"] .act .small')).toHaveText(summary);
  });
}

for (const [fixture, state, header] of [
  ["single-cluster.json", { run: "vm-backend" }, ["vm-backend"]],
  [
    "fleet.json",
    { c: "prod-us-02", run: "prod-us-02-old" },
    ["prod-us-02", "Collection partial"],
  ],
  [
    "fleet.json",
    { c: "stage-01", run: "stage-01-b" },
    ["stage-01", "Collection failed"],
  ],
  [
    "fleet.json",
    { c: "dev-03", run: "dev-03-a" },
    ["dev-03", "Collection interrupted"],
  ],
  [
    "fleet.json",
    { c: "dev-03", run: "dev-03-c" },
    ["dev-03", "Collection not started"],
  ],
]) {
  test(`the card header of ${state.run} names the outcome only of a run that did not complete`, async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile(fixture));
    await showState(page, state);
    expect(await textsOf(page.locator(".chead > *"))).toEqual(header);
    expect(problems).toEqual([]);
  });
}

test("the card states its problem count once, as the heading of its problems", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("single-cluster.json"));
  await expect(page.locator("#main .sec > h3").first()).toHaveText("4 problems");
  await expect(page.locator("#main").getByText("4 problems", { exact: true })).toHaveCount(1);
  expect(problems).toEqual([]);
});

test("a problem in All checks is its status icon and its value in the problem color", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("single-cluster.json"));
  const value = page.locator("#chk-MON-050 .val");
  await expect(value).toHaveText("✕named port missing");
  await expect(value.locator(".st")).toHaveAttribute("aria-label", "Problem");
  await expect(value.locator(".t")).toHaveCSS("color", "rgb(180, 35, 24)");
  expect(problems).toEqual([]);
});

test("a limitation in All checks is its status icon and its value, under a plain count", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  await showState(page, { c: "prod-us-02", run: "prod-us-02-old" });
  await expect(page.locator("#main .sec > h3").nth(1)).toHaveText(
    "2 limitations",
  );
  const value = page.locator("#chk-LOG-001 .val");
  await expect(value).toHaveText("?unknown");
  await expect(value.locator(".st")).toHaveAttribute(
    "aria-label",
    "Limitation",
  );
  await expect(value.locator(".t")).toHaveCSS("color", "rgb(138, 90, 0)");
  expect(problems).toEqual([]);
});

test("a check not evaluated in All checks is its status icon and its value, under a plain count", async ({
  page,
}) => {
  const { problems } = await open(page, reportFile("fleet.json"));
  // the interrupted run evaluated two of its five checks
  await showState(page, { c: "dev-03", run: "dev-03-a" });
  await expect(page.locator("#main .sec > h3").nth(1)).toHaveText(
    "3 not evaluated",
  );
  const value = page.locator("#chk-LOG-001 .val");
  await expect(value).toHaveText("○not evaluated");
  await expect(value.locator(".st")).toHaveAttribute(
    "aria-label",
    "Not evaluated",
  );
  await expect(value.locator(".t")).toHaveCSS("color", "rgb(107, 79, 163)");
  expect(problems).toEqual([]);
});

test("the summary of a check affecting one cluster and one Service uses the singular", async ({
  page,
}) => {
  const { problems } = await open(
    page,
    reportFile("single-cluster.json"),
    "view=fleet&check=MON-050",
  );
  await expect(page.locator(".fs .fshead div.small")).toHaveText(
    "Expected selected and structurally wired · 1 affected cluster · 1 affected service",
  );
  expect(problems).toEqual([]);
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

test("a ServiceMonitor check with only a monitor row still shows its missing Service", async ({
  page,
}, testInfo) => {
  const doc = readFixture("single-cluster.json");
  const result = doc.clusters[0].runs[0].results["MON-050"];
  const [entry] = result.services;
  result.services = [{ ...entry, name: "", status: "problem", value: "no selected service" }];
  result.value = "no selected service";
  const { problems } = await open(
    page,
    writeReportFixture(testInfo, "service-monitor-without-service.html", doc),
  );
  await expandEveryCheck(page);
  const card = page.locator("#chk-MON-050 .detail");
  await expect(card.getByRole("heading", { name: "Services (0)" })).toBeVisible();
  await expect(card.getByRole("columnheader", { name: "Service", exact: true })).toBeVisible();
  await expect(card.locator("tbody tr td").getByText("no Service", { exact: true })).toBeVisible();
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
    "Data collected 1970-01-01 00:00 UTC",
  );
  await showState(page, { c: "dev-03", run: "dev-03-c" });
  await expect(page.locator("#main")).toContainText("Data collected —");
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
    // The catalog exceeds the default column limit. Explicit columns follow catalog order.
    await expect(page.locator("thead th.chkcol")).toHaveCount(0);
    await showState(page, {
      view: "fleet",
      cols: "TRC-013,TRC-012,TRC-008,LOG-002,LOG-009,LOG-001,MON-051,MON-050,MON-033,SCR-001,MON-011,MON-010,HLT-005",
    });
    await expect(page.locator("thead th.chkcol .cid")).toHaveText([
      "HLT-005",
      "MON-010",
      "MON-011",
      "SCR-001",
      "MON-033",
      "LOG-001",
      "LOG-009",
      "LOG-002",
      "TRC-008",
      "TRC-012",
      "TRC-013",
      "MON-050",
      "MON-051",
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
  test("are every check of a small catalog that shares its area with another when the URL has no cols parameter", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("fleet.json"));
    // MON-050 is the sole check of Applications / Metrics
    await expect(page.locator("thead th.chkcol .cid")).toHaveText([
      "MON-010",
      "MON-020",
      "LOG-001",
      "LOG-002",
    ]);
    expect(problems).toEqual([]);
  });

  test("leave out the sole check of an area, whose area cell shows it, even when the URL names it", async ({
    page,
  }) => {
    const { problems } = await open(
      page,
      reportFile("tree.json"),
      "cols=MON-001,INF-001",
    );
    await expect(page.locator("thead th.chkcol .cid")).toHaveText(["INF-001"]);
    await expect(
      page.locator('td[data-open="east-01"][data-area="MOH"]'),
    ).toHaveText("✕2 of 14 workloads: vmagent Cr…");
    expect(problems).toEqual([]);
  });

  test("offer no column to the sole check of an area, in the navigator or the check's summary", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "check=MON-001");
    await expect(page.locator('#nav input[data-col="MON-001"]')).toHaveCount(0);
    await expect(page.locator('#nav input[data-col="INF-001"]')).toHaveCount(1);
    await expect(
      page.locator('.fs [data-addcol="MON-001"], .fs [data-rmcol="MON-001"]'),
    ).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test("are those of the report a URL opens when the URL was saved while another report showed its default columns", async ({
    page,
  }) => {
    await open(page, reportFile("fleet.json"));
    await expect(page.locator("thead th.chkcol")).toHaveCount(4);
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
      "cols=MON-020",
    );
    await expect(page.locator("thead th.chkcol .cid")).toHaveText(["MON-020"]);
    expect(problems).toEqual([]);
  });
});

test.describe("the tree of health areas and Applications", () => {
  const row = (page, name) =>
    page.locator("tbody tr", {
      has: page.locator(`.cname[data-open="${name}"]`),
    });

  test("groups the fleet table's area columns under the four signals, each with Health first, then Applications", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "cols=");
    await expect(page.locator("thead th.rootcol")).toHaveText([
      "Monitoring",
      "Logging",
      "Profiling",
      "Tracing",
      "Applications",
    ]);
    // Logging / Logging is not the only area of its root, so it goes by its name rather than "All checks"
    await expect(page.locator('thead th[data-sort^="area:"]')).toHaveText([
      "Health",
      "Operators and exporters",
      "Health",
      "Logging",
      "Health",
      "Health",
      "Metrics",
      "Infrastructure components",
    ]);
    // tree.json lists the four Health areas before the other areas, as rules/nodes.yaml does
    const headers = await page
      .locator('thead th[data-sort^="area:"]')
      .evaluateAll((cells) =>
        cells.map((th) => th.dataset.sort.slice("area:".length)),
      );
    for (const name of ["east-01", "west-02"]) {
      const cells = await row(page, name)
        .locator("td[data-area]")
        .evaluateAll((tds) => tds.map((td) => td.dataset.area));
      expect.soft(cells, `areas of ${name}'s cells, in order`).toEqual(headers);
    }
    expect(problems).toEqual([]);
  });

  test("the header of an area that holds one check names that check", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "cols=");
    await expect(
      page.locator('thead th[data-sort="area:MOH"]'),
    ).toHaveAttribute(
      "title",
      "Monitoring / Health · shows MON-001 Workloads ready. Click to sort.",
    );
    expect(problems).toEqual([]);
  });

  test("an area that holds one check sorts the clusters as that check's column does", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "cols=");
    // Tracing / Health holds TRC-001: not applicable on east-01, as expected on west-02. Neither has a problem, a
    // limitation, or an unevaluated check there, so counts alone would leave the clusters in name order.
    await page.locator('thead th[data-sort="area:TRH"]').click();
    await expect(page.locator("tbody tr .cname")).toHaveText([
      "west-02",
      "east-01",
    ]);
    expect(problems).toEqual([]);
  });

  test("the cell of an area whose one check was not evaluated shows that check's status", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("fleet.json"), "cols=");
    await page.locator('[data-runs="dev-03"]').click();
    // dev-03-a evaluated MON-010 but not MON-050, which Applications / Metrics holds alone
    await expect(
      page.locator('tr.run td[data-area="APM"][data-run="dev-03-a"]'),
    ).toHaveText("○not evaluated");
    expect(problems).toEqual([]);
  });

  test("an area cell shows the status and value of its check only when the area holds one check", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "cols=");
    // Monitoring / Health holds MON-001 alone
    const health = row(page, "east-01").locator('td[data-area="MOH"]');
    await expect(health).toHaveText("✕2 of 14 workloads: vmagent Cr…");
    await expect(health).toHaveAttribute(
      "title",
      "MON-001: 2 of 14 workloads: vmagent CrashLoopBackOff",
    );
    // Applications / Infrastructure components holds INF-001, as expected, and INF-002, a limitation
    await expect(
      row(page, "east-01").locator('td[data-area="APC"]'),
    ).toHaveText("?1");
    expect(problems).toEqual([]);
  });

  test("the cell of an area that holds one check opens that check on the cluster card", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "cols=");
    await row(page, "west-02").locator('td[data-area="LOH"]').click();
    await expect(page.locator(".chead h2")).toHaveText("west-02");
    await expect(page.locator("#chk-LOG-010 .detail")).toBeVisible();
    expect(problems).toEqual([]);
  });

  test("the check navigator lists the four signals, then Applications", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await expect(page.locator("#nav .roothead")).toHaveText([
      "Monitoring",
      "Logging",
      "Profiling",
      "Tracing",
      "Applications",
    ]);
    expect(problems).toEqual([]);
  });
});

test.describe("a workload-scoped check", () => {
  // tree.json's MON-001 on east-01: vmagent in CrashLoopBackOff and vmalertmanager in ImagePullBackOff, among 14
  // workloads of the monitoring namespace
  const card = (page) => page.locator("#chk-MON-001 .detail");
  const rows = (page) => card(page).locator("table.workloads tbody tr");

  test("names its root, area, and node in the card's problems table", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    const row = page.locator('#main table.stack tr[data-goto="MON-001"]');
    await expect(row.locator("td").first().locator(".small")).toHaveText(
      "MON-001 · Monitoring / Health / Workloads",
    );
    await expect(row.locator(".act")).toHaveText(
      "CrashLoopBackOff2 of 14 workloads: monitoring/vmagent, monitoring/vmalertmanager",
    );
    await expect(row.locator("td").nth(2)).toHaveText("Deployment monitoring/vmagent");
    expect(problems).toEqual([]);
  });

  test("names an area named like its root, as its column does, in the card's problems table", async ({
    page,
  }) => {
    // Logging / Logging is the Logging root's only area in fleet.json, so its column is headed by the root alone
    const { problems } = await open(page, reportFile("fleet.json"), "c=dev-03");
    await expect(
      page
        .locator('#main table.stack tr[data-goto="LOG-001"] td')
        .first()
        .locator(".small"),
    ).toHaveText("LOG-001 · Logging / Collectors");
    expect(problems).toEqual([]);
  });

  test("marks the documented workload value under a counted summary", async ({ page }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await expect(page.locator("#chk-MON-001 .val")).toHaveText(
      "✕2 of 14 workloads: vmagent CrashLoopBackOff",
    );
    await page.locator('[data-toggle="MON-001"]').click();
    await expect(card(page).locator("table.values tr.cur .st")).toHaveText(
      "✕CrashLoopBackOff",
    );
    expect(problems).toEqual([]);
  });

  test("lists the workloads that are not ok and counts those that are ok in one row", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await page.locator('[data-toggle="MON-001"]').click();
    await expect(card(page).locator('h4:text-is("Workloads (14)")')).toBeVisible();
    await expect(card(page).locator("table.workloads thead th")).toHaveText([
      "Workload",
      "Result",
      "Details",
    ]);
    await expect(rows(page)).toHaveText([
      /^Deployment monitoring\/vmagent✕CrashLoopBackOff37 restarts/,
      /^StatefulSet monitoring\/vmalertmanager✕ImagePullBackOff0 restarts/,
      "✓12 workloads ok Show",
    ]);
    await expect(card(page).locator("[data-okrows]")).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    expect(problems).toEqual([]);
  });

  test("lists the workloads that are ok after its Show button, and counts them again after Hide", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await page.locator('[data-toggle="MON-001"]').click();
    await card(page).locator("[data-okrows]").click();
    await expect(card(page).locator("[data-okrows]")).toHaveText("Hide");
    await expect(card(page).locator("[data-okrows]")).toHaveAttribute(
      "aria-expanded",
      "true",
    );
    await expect(card(page).locator("[data-okrows]")).toBeFocused();
    await expect(rows(page)).toHaveCount(15);
    await expect(rows(page).nth(3)).toHaveText(
      "Deployment monitoring/monitoring-operator✓readyapps/v1/deployments monitoring/monitoring-operator: status.readyReplicas = 1",
    );
    await expect(rows(page).last()).toHaveText(
      /^Pod monitoring\/version-exporter✓ready/,
    );
    await card(page).locator("[data-okrows]").click();
    await expect(rows(page)).toHaveCount(3);
    expect(problems).toEqual([]);
  });

  test("whose workloads are all ok shows only their count", async ({ page }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=west-02");
    await page.locator('[data-toggle="MON-001"]').click();
    await expect(rows(page)).toHaveText(["✓5 workloads ok Show"]);
    expect(problems).toEqual([]);
  });

  test("keeps the workloads that are ok listed on its card of another cluster after Show", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await page.locator('[data-toggle="MON-001"]').click();
    await card(page).locator("[data-okrows]").click();
    await showState(page, { c: "west-02" });
    await expect(page.locator(".chead h2")).toHaveText("west-02");
    await expect(card(page).locator("[data-okrows]")).toHaveText("Hide");
    await expect(rows(page)).toHaveCount(6);
    expect(problems).toEqual([]);
  });

  test("whose workloads all have a problem has no count row", async ({
    page,
  }, testInfo) => {
    const doc = readFixture("tree.json");
    const result = doc.clusters[0].runs[0].results["MON-001"];
    result.workloads = result.workloads.filter((w) => w.status === "problem");
    const { problems } = await open(
      page,
      writeReportFixture(testInfo, "workload-problems.html", doc),
      "c=east-01",
    );
    await page.locator('[data-toggle="MON-001"]').click();
    await expect(card(page).locator('h4:text-is("Workloads (2)")')).toBeVisible();
    await expect(rows(page)).toHaveCount(2);
    await expect(card(page).locator("[data-okrows]")).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test("is a check of the card's All checks, after which the card has no other section", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await expect(page.locator("#main .card > .sec").last()).toHaveAttribute(
      "id",
      "allchecks",
    );
    await expect(page.locator("#allchecks #chk-MON-001")).toHaveCount(1);
    expect(problems).toEqual([]);
  });

  test("counts distinct workloads in its fleet summary", async ({ page }) => {
    const { problems } = await open(page, reportFile("tree.json"), "check=MON-001");
    await expect(page.locator(".fs .fshead div.small")).toHaveText(
      "Expected ready · 1 affected cluster · 2 affected workloads",
    );
    await expect(
      page.locator(".fs table.dist tr").evaluateAll((trs) =>
        trs.map((tr) => [...tr.cells].slice(1).map((td) => td.textContent)),
      ),
    ).resolves.toEqual([
      ["CrashLoopBackOff", "1 cluster", "1 workload"],
      ["ImagePullBackOff", "1 cluster", "1 workload"],
      ["ready", "2 clusters", "17 workloads"],
    ]);
    expect(problems).toEqual([]);
  });

  test("whose result has no workload entries says so on its card", async ({
    page,
  }) => {
    const { problems } = await open(page, reportFile("tree.json"), "c=east-01");
    await page.locator('[data-toggle="TRC-001"]').click();
    const section = page.locator(
      '#chk-TRC-001 .detail div:has(> h4:text-is("Workloads (0)"))',
    );
    await expect(section.locator(".box")).toHaveText("No workload entries.");
    expect(problems).toEqual([]);
  });
});

test.describe("a workload-scoped check with several hundred workload entries", () => {
  // the generated fixture: APT-001 on big-01 has 300 workloads, 70 disabled, 18 unknown, and 212 enabled
  const file = reportFile(largeWorkloadFixture);
  const card = (page) => page.locator("#chk-APT-001 .detail");
  const rows = (page) => card(page).locator("table.workloads tbody tr");

  test("lists all 300 workloads after Show, offline and with no error", async ({
    page,
  }) => {
    const { url, problems, requests } = await open(page, file, "c=big-01");
    await page.locator('[data-toggle="APT-001"]').click();
    await card(page).locator("[data-okrows]").click();
    // 88 workloads that are not ok, the count row, and 212 that are ok
    await expect(rows(page)).toHaveCount(301);
    expect(problems).toEqual([]);
    expect(requests).toEqual([url]);
  });

  test("names the first four of its 70 workloads with a problem in the card's problems table", async ({
    page,
  }) => {
    const { problems } = await open(page, file, "c=big-01");
    await expect(
      page.locator('#main table.stack tr[data-goto="APT-001"] .act .small'),
    ).toHaveText(
      "70 of 300 workloads: team-01/app-000, team-02/app-001, team-10/app-009, team-08/app-017 …",
    );
    expect(problems).toEqual([]);
  });

  test("shows its worst workload in the fleet table and its whole value in the cell's title", async ({
    page,
  }) => {
    const { problems } = await open(page, file);
    const cell = page.locator('td[data-open="big-01"][data-area="APT"]');
    await expect(cell).toHaveText("✕70 of 300 workloads: app-000 …");
    await expect(cell).toHaveAttribute(
      "title",
      "APT-001: 70 of 300 workloads: app-000 disabled",
    );
    await expect(page.locator('td[data-open="big-02"][data-area="APT"]')).toHaveText("✓");
    expect(problems).toEqual([]);
  });

  test("lists its problems, then its limitations, then counts the workloads that are ok", async ({
    page,
  }) => {
    const { problems } = await open(page, file, "c=big-01");
    await page.locator('[data-toggle="APT-001"]').click();
    await expect(card(page).locator('h4:text-is("Workloads (300)")')).toBeVisible();
    await expect(rows(page)).toHaveCount(89);
    await expect(rows(page).locator("td:nth-child(2) .st.prob")).toHaveCount(70);
    await expect(rows(page).nth(69).locator(".st")).toHaveClass(/\bprob\b/);
    await expect(rows(page).nth(70).locator(".st")).toHaveClass(/\blim\b/);
    await expect(rows(page).last()).toHaveText("✓212 workloads ok Show");
    expect(problems).toEqual([]);
  });

  test("counts each cluster's workloads apart in its fleet summary", async ({
    page,
  }) => {
    const { problems } = await open(page, file, "check=APT-001");
    await expect(page.locator(".fs .fshead div.small")).toHaveText(
      "Expected enabled · 1 affected cluster · 70 affected workloads",
    );
    await expect(
      page.locator(".fs table.dist tr").evaluateAll((trs) =>
        trs.map((tr) => [...tr.cells].slice(1).map((td) => td.textContent)),
      ),
    ).resolves.toEqual([
      ["disabled", "1 cluster", "70 workloads"],
      ["unknown", "1 cluster", "18 workloads"],
      ["enabled", "2 clusters", "462 workloads"],
    ]);
    expect(problems).toEqual([]);
  });
});

test("the card of a resumed run says which results it kept from the interrupted run", async ({
  page,
}) => {
  // dev-03-b resumed from dev-03-a. The card marks a check as kept when it is under Monitoring / Operators and
  // exporters, Applications / Metrics, or Applications / Infrastructure components. MON-050 is under Applications /
  // Metrics, and LOG-001 under Logging.
  const { problems } = await open(page, reportFile("fleet.json"), "c=dev-03");
  const kept = "2026-12-07 06:01 UTC (kept from the interrupted run)";
  for (const id of ["MON-050", "LOG-001"])
    await page.locator(`[data-toggle="${id}"]`).click();
  await expect(page.locator("#chk-MON-050 .resbox")).toContainText(kept);
  await expect(page.locator("#chk-LOG-001 .resbox")).not.toContainText(kept);
  expect(problems).toEqual([]);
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
  // with no report there is nothing to tell about it
  await expect(page.locator("#about-btn")).toBeHidden();
  expect(problems).toEqual([]);
  expect(requests).toEqual([url]);
});

test("an unavailable Service list does not imply a monitor selected no Service", async ({ page }, testInfo) => {
  const doc = readFixture("single-cluster.json");
  const result = doc.clusters[0].runs[0].results["MON-050"];
  result.status = "problem";
  result.value = "conversion owner mismatch";
  result.services = [
    { ...result.services[0], name: "", status: result.status, value: result.value, reason: "access denied" },
  ];
  const file = writeReportFixture(testInfo, "unknown-service.html", doc);
  const { problems } = await open(page, file);
  await expandEveryCheck(page);
  const row = page.locator("#chk-MON-050 .detail tbody tr").filter({ hasText: "access denied" });
  await expect(row).toBeVisible();
  await expect(row).not.toContainText(/no Service|without a Service/);
  await expect(page.locator("#chk-MON-050 .detail")).toContainText("Services and monitors");
  expect(problems).toEqual([]);
});

test("a cluster limitation is selectable even when every visible workload is healthy", async ({ page }, testInfo) => {
  const doc = workloadReport([
    { name: "partial", enabled: 1, disabled: 0, unknown: 0 },
    { name: "complete", enabled: 1, disabled: 0, unknown: 0 },
  ]);
  const result = doc.clusters[0].runs[0].results["APT-001"];
  result.status = "limitation";
  result.value = "unknown";
  const file = writeReportFixture(testInfo, "partial-workloads.html", doc);
  const { problems } = await open(page, file, "check=APT-001");
  const rows = page.locator(".fs table.dist tr");
  await expect(rows.filter({ hasText: "enabled" }).locator("td").nth(2)).toHaveText("2 clusters");
  const unknown = rows.filter({ hasText: "unknown" });
  await expect(unknown.locator("td").nth(3)).toHaveText("0 workloads");
  await unknown.click();
  await expect(page.locator('.cname[data-open="partial"]')).toBeVisible();
  await expect(page.locator('.cname[data-open="complete"]')).toHaveCount(0);
  expect(problems).toEqual([]);
});
