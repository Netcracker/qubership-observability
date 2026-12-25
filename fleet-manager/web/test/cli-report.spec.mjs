import { existsSync, readFileSync } from "node:fs";
import process from "node:process";
import { expect, test } from "@playwright/test";
import {
  cardSections,
  expandEveryCheck,
  offline,
  open,
  reportDocument,
  showState,
  textsOf,
} from "./page.mjs";

// The report the command-line program writes: `make report-test` renders the vm-backend
// scenario's result file with `fleet-manager render` and sets FLEET_REPORT to the HTML.
// The other specs open fixtures that Go test code fills the template with; this one opens
// what a user gets.
const file = process.env.FLEET_REPORT;
const missing = file && !existsSync(file);
if (missing && process.env.CI) {
  // A skipped test in CI would pass without opening anything.
  throw new Error(
    `FLEET_REPORT names ${file}, which does not exist; make report-test renders it before the test runs`,
  );
}
const skipped = !file
  ? "FLEET_REPORT is not set, so the report the CLI renders is not tested; make report-test renders it and sets FLEET_REPORT"
  : missing
    ? `FLEET_REPORT names ${file}, which does not exist; run make report-test`
    : null;
// The list reporter does not show why a test was skipped. Workers load this file too, and
// only the runner, which has no worker index, prints the reason.
if (skipped && process.env.TEST_WORKER_INDEX === undefined)
  process.stderr.write(`cli-report.spec.mjs: ${skipped}\n`);

// The runs and checks the report must show come from the result file it was rendered
// from, not from the report itself, so a card the report drops fails the test.
const source = JSON.parse(
  readFileSync(
    new URL("../../testdata/scenarios/vm-backend/result.json", import.meta.url),
    "utf8",
  ),
);
const sourceRuns = source.runs.map((run) => run.id);
const sourceChecks = Object.keys(source.runs[0].results).sort();

offline();

test("the report the CLI renders opens offline and shows the card of every check", async ({
  page,
}) => {
  test.skip(skipped !== null, skipped);
  const doc = reportDocument(file);
  const { url, problems, requests } = await open(page, file);

  await page.locator("#about-btn").click();
  await expect
    .soft(page.locator("#about dt", { hasText: "Rendered by" }).locator("+ dd"))
    .toHaveText(`Fleet Manager ${doc.report.rendererVersion}`);
  expect(doc.clusters).toHaveLength(1);
  const [cluster] = doc.clusters;
  expect(cluster.runs.map((run) => run.id)).toEqual(sourceRuns);
  expect(doc.catalog.checks.map((check) => check.id).sort()).toEqual(
    sourceChecks,
  );
  for (const run of cluster.runs) {
    await showState(page, { run: run.id });
    await expect(page.locator(".chead h2")).toHaveText(cluster.cluster.name);
    await expect
      .soft(
        page.locator("#about dt", { hasText: "Collected by" }).locator("+ dd"),
        `collector of run ${run.id}`,
      )
      .toHaveText("Fleet Manager v0.0.0-scenario");
    expect(await expandEveryCheck(page), `open checks of run ${run.id}`).toBe(
      sourceChecks.length,
    );
    const podMonitors = run.results["MON-051"].services;
    const podMonitorTable = page.locator("#chk-MON-051 .detail table.services");
    await expect(podMonitorTable.getByRole("columnheader")).toHaveText([
      "Monitor",
      "Result",
      "Value",
      "Evidence",
    ]);
    await expect(podMonitorTable.locator("tbody tr td:first-child")).toHaveText(
      podMonitors.map((row) => row.monitor),
    );
    const kafkaTable = page.locator("#chk-MON-053 .detail table.services");
    await expect(kafkaTable.getByRole("columnheader")).toHaveText([
      "Installation",
      "Monitor",
      "Result",
      "Value",
      "Evidence",
    ]);
    const kafkaRows = kafkaTable.locator("tbody tr");
    await expect(kafkaRows.locator("td:first-child")).toHaveText([
      "kafka/kafka",
      "kafka/kafka",
      "kafka/kafka",
    ]);
    await expect(kafkaRows.locator("td:nth-child(2)")).toHaveText([
      "kafka/kafka-lag-exporter-service-monitor",
      "kafka/kafka-service-monitor",
      "kafka/kafka-service-monitor-jmx-exporter",
    ]);
    for (const check of doc.catalog.checks) {
      expect
        .soft(
          await textsOf(page.locator(`#chk-${check.id} .detail h4`)),
          `${check.id} sections in run ${run.id}`,
        )
        .toEqual(cardSections(check, run.results[check.id]));
    }
  }

  expect.soft(problems).toEqual([]);
  expect(requests).toEqual([url]);
});
