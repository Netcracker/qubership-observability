import { expect, test } from "@playwright/test";
import { loadModel, readFixture } from "./model.mjs";

// These tests run the report-model block of web/report.html in Node, with no browser.

test("parseReportData returns null for the unfilled report-data block", () => {
  const { parseReportData } = loadModel("parseReportData");
  expect(parseReportData("null")).toBeNull();
});

test("esc escapes every character that has a meaning in HTML text and attributes", () => {
  const { esc } = loadModel("esc");
  expect(esc(`<a title='x' href="y">&</a>`)).toBe(
    "&lt;a title=&#39;x&#39; href=&quot;y&quot;&gt;&amp;&lt;/a&gt;",
  );
});

test.describe("fmtAge", () => {
  const now = Date.parse("2026-12-07T09:00:00Z");
  const minute = 60000;
  for (const [name, age, want] of [
    ["an age under an hour is in minutes", 59 * minute, "59 min"],
    ["an hour is in hours", 60 * minute, "1 h"],
    ["an age under two days is in hours", 47 * 60 * minute, "47 h"],
    ["two days are in days", 48 * 60 * minute, "2 d"],
  ]) {
    test(name, () => {
      const { fmtAge } = loadModel("fmtAge");
      expect(fmtAge(now - age, now)).toBe(want);
    });
  }
});

test("indexCatalog orders checks by the catalog's node order, not by the order of its checks", () => {
  const { indexCatalog } = loadModel("indexCatalog");
  const { catalog } = readFixture("single-cluster.json");
  const index = indexCatalog(catalog);
  expect(catalog.checks.map((c) => c.id)).toEqual([
    "LOG-001",
    "LOG-002",
    "MON-010",
    "MON-020",
    "MON-050",
  ]);
  expect(index.CHECKS_DFS.map((c) => c.id)).toEqual([
    "MON-010",
    "MON-020",
    "MON-050",
    "LOG-001",
    "LOG-002",
  ]);
  expect(index.AREAS.map((a) => a.key)).toEqual(["MON", "LOG"]);
});

test("fromDoc keeps the monitor, status, and reason of each service entry", () => {
  const { fromDoc } = loadModel("fromDoc");
  const cluster = fromDoc(readFixture("single-cluster.json").clusters[0]);
  const entry = cluster.counted.results["MON-050"].svc.find(
    (x) => x.monitor === "demo-app/demo-missing-port",
  );
  expect(entry).toEqual({
    svc: "demo",
    ns: "demo-app",
    monitor: "demo-app/demo-missing-port",
    s: "prob",
    v: "named port missing",
    reason: 'ports {"does-not-exist"} are not named ports of the Service',
    evidence: [],
  });
});

test("groupState gives a component node the bucket its presence check decides", () => {
  const { indexCatalog, fromDoc, groupState } = loadModel(
    "indexCatalog",
    "fromDoc",
    "groupState",
  );
  const doc = readFixture("components.json");
  const { GROUP_BY_ID } = indexCatalog(doc.catalog);
  const run = fromDoc(doc.clusters[0]).counted;
  const bucket = (id) =>
    groupState(run, GROUP_BY_ID[`monitoring.operators.exporters.${id}`]).bucket;
  expect({
    installed: bucket("blackbox"),
    unknown: bucket("cert"),
    "not installed": bucket("json"),
  }).toEqual({ installed: "ok", unknown: "lim", "not installed": "absent" });
});

test("plainText puts paragraphs and list items on lines of their own", () => {
  const { plainText } = loadModel("plainText");
  const text = (t) => ({ type: "text", text: t });
  const blocks = [
    {
      type: "paragraph",
      content: [
        text("Reads "),
        { type: "code", text: "LoggingService" },
        text("."),
      ],
    },
    {
      type: "list",
      ordered: false,
      items: [
        [
          {
            type: "paragraph",
            content: [
              { type: "bold", content: [text("FluentD")] },
              text(" installs"),
            ],
          },
        ],
        [
          {
            type: "paragraph",
            content: [
              {
                type: "link",
                href: "https://example.invalid",
                content: [text("FluentBit")],
              },
            ],
          },
          {
            type: "list",
            ordered: true,
            items: [[{ type: "paragraph", content: [text("HA")] }]],
          },
        ],
      ],
    },
  ];
  expect(plainText(blocks)).toBe(
    "Reads LoggingService.\n• FluentD installs\n• FluentBit\n  1. HA",
  );
});

test.describe("evidenceText", () => {
  for (const [name, entry, want] of [
    [
      "a string value is shown as it is",
      {
        resource: "apps/v1/deployments",
        namespace: "monitoring",
        name: "operator",
        field: "spec.replicas",
        value: "1",
      },
      "apps/v1/deployments monitoring/operator: spec.replicas = 1",
    ],
    [
      "any other value is compact JSON",
      {
        resource: "v1/services",
        namespace: "apps",
        name: "demo",
        field: "spec.ports",
        value: [{ port: 80 }],
      },
      'v1/services apps/demo: spec.ports = [{"port":80}]',
    ],
    [
      "an entry with no field records that the object exists",
      {
        resource: "v1/nodes",
        namespace: "",
        name: "worker",
        field: "",
        value: "exists",
      },
      "v1/nodes worker: exists",
    ],
    [
      "an entry with no name records an empty read",
      {
        resource: "v1/services",
        namespace: "apps",
        name: "",
        field: "",
        value: "none",
      },
      "no v1/services in apps",
    ],
  ]) {
    test(name, () => {
      const { evidenceText } = loadModel("evidenceText");
      expect(evidenceText(entry)).toBe(want);
    });
  }
});

test("an evidence number above 2^53 is shown with the digits the report document holds", () => {
  const { parseReportData, fromDoc, evidenceText } = loadModel(
    "parseReportData",
    "fromDoc",
    "evidenceText",
  );
  const doc = readFixture("single-cluster.json");
  const entry = (value) => ({
    resource: "apps/v1/deployments",
    namespace: "monitoring",
    name: "operator",
    field: "metadata.generation",
    value,
  });
  // JSON.stringify cannot write a number it cannot hold, so the digits replace a marker.
  doc.clusters[0].runs[0].results["MON-020"].evidence = [
    entry("BIG"),
    entry({ observed: "BIG" }),
  ];
  const text = JSON.stringify(doc).replaceAll('"BIG"', "9007199254740993");

  const run = fromDoc(parseReportData(text).clusters[0]).counted;
  expect(run.results["MON-020"].evidence.map(evidenceText)).toEqual([
    "apps/v1/deployments monitoring/operator: metadata.generation = 9007199254740993",
    'apps/v1/deployments monitoring/operator: metadata.generation = {"observed":9007199254740993}',
  ]);
});
