import { readFileSync } from "node:fs";
import { pathToFileURL, URLSearchParams } from "node:url";
import { test } from "@playwright/test";

/**
 * Makes every test of the calling spec file open reports from disk with the network off.
 * Requests to any http or https URL are aborted as well, so a request the page makes fails
 * the request check instead of reaching a server.
 */
export function offline() {
  test.use({ offline: true });
  test.beforeEach(async ({ context }) => {
    await context.route(/^https?:/, (route) => route.abort());
  });
}

/**
 * Opens `file`, with `hash` as its URL fragment when given, and records page errors,
 * console errors, and the URL of every request the page makes.
 */
export async function open(page, file, hash) {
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
  await page.goto(hash === undefined ? url : `${url}#${hash}`);
  return { url, problems, requests };
}

/**
 * Sets the URL hash, which the report reads as its state, without loading the page again,
 * and returns once the report has rendered that state.
 */
export async function showState(page, params) {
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
export async function expandEveryCheck(page) {
  const ids = await page
    .locator(".chrow:not(.open) > [data-toggle]")
    .evaluateAll((rows) => rows.map((r) => r.dataset.toggle));
  for (const id of ids) await page.locator(`[data-toggle="${id}"]`).click();
  return page.locator(".chrow.open .detail").count();
}

/** Returns the `textContent` of every element `locator` matches. */
export const textsOf = (locator) =>
  locator.evaluateAll((elements) => elements.map((e) => e.textContent));

/**
 * Returns the section titles the card of `check` shows, in order, for its `result` as the
 * report document holds it. The Services section counts distinct Services by namespace and
 * name, so a Service that several monitors select counts once and a monitor that selects
 * none, an entry with an empty name, does not count. The PodMonitor check shows monitor rows
 * under Monitors. The Workloads section counts distinct workloads by namespace, kind, and name.
 */
export const cardSections = (check, result) => [
  "What it checks",
  "How to check it (read-only)",
  "Result",
  ...(check.id === "MON-051" ? [`Monitors (${result.services?.length ?? 0})`] : []),
  ...(check.scope === "service" && check.id !== "MON-051"
    ? [
        `${check.node.startsWith("applications.infrastructure.") ? "Installations" : "Services"} (${
          new Set(
            (result.services || [])
              .filter((s) => s.name)
              .map((s) => `${s.namespace}/${s.name}`),
          ).size
        })`,
      ]
    : []),
  ...(check.scope === "workload"
    ? [
        `Workloads (${
          new Set(
            (result.workloads || []).map(
              (w) => `${w.namespace}/${w.kind}/${w.name}`,
            ),
          ).size
        })`,
      ]
    : []),
  "Limits",
  "Automation",
  "Sources",
];

/** Returns the report document in the `report-data` block of the HTML report `file`. */
export function reportDocument(file) {
  const block =
    /<script id="report-data" type="application\/json">([\s\S]*?)<\/script>/.exec(
      readFileSync(file, "utf8"),
    );
  if (!block) throw new Error(`${file} has no report-data block`);
  return JSON.parse(block[1]);
}
