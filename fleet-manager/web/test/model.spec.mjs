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

/**
 * Returns a document with the calls renderText makes, whose elements record their tag,
 * attributes, and children, and whose text nodes are `{ text }`.
 */
function fakeDocument() {
  const element = (tag) => ({
    tag,
    attributes: {},
    children: [],
    appendChild(child) {
      this.children.push(child);
      return child;
    },
    setAttribute(name, value) {
      this.attributes[name] = value;
    },
  });
  return {
    createElement: element,
    createDocumentFragment: () => element(null),
    createTextNode: (text) => ({ text }),
  };
}

/** Writes a node of fakeDocument as HTML-like text, with text nodes and textContent unescaped. */
function markup(node) {
  if (node.text !== undefined) return node.text;
  const inner = node.textContent ?? node.children.map(markup).join("");
  if (node.tag === null) return inner;
  const attributes = Object.entries(node.attributes)
    .map(([name, value]) => ` ${name}="${value}"`)
    .join("");
  return `<${node.tag}${attributes}>${inner}</${node.tag}>`;
}

test.describe("renderText", () => {
  const text = (t) => ({ type: "text", text: t });
  const paragraph = (...content) => ({ type: "paragraph", content });

  test("builds each kind of block and inline, and lists nested in list items", () => {
    const { renderText } = loadModel("renderText");
    const blocks = [
      paragraph(
        text("Reads "),
        { type: "code", text: "LoggingService" },
        text("."),
      ),
      {
        type: "list",
        ordered: false,
        items: [
          [
            paragraph(
              { type: "bold", content: [text("FluentD")] },
              text(" installs"),
            ),
          ],
          [
            paragraph({
              type: "link",
              href: "https://example.com/fluent-bit",
              content: [text("FluentBit")],
            }),
            { type: "list", ordered: true, items: [[paragraph(text("HA"))]] },
          ],
        ],
      },
    ];
    expect(markup(renderText(blocks, fakeDocument()))).toBe(
      "<p>Reads <code>LoggingService</code>.</p>" +
        "<ul><li><p><strong>FluentD</strong> installs</p></li>" +
        '<li><p><a href="https://example.com/fluent-bit" target="_blank" rel="noopener noreferrer">FluentBit</a></p>' +
        "<ol><li><p>HA</p></li></ol></li></ul>",
    );
  });

  test("keeps the text of a link whose href is not http or https, and makes no link", () => {
    const { renderText } = loadModel("renderText");
    const blocks = [
      paragraph({
        type: "link",
        href: "javascript:alert(1)",
        content: [text("run it")],
      }),
    ];
    expect(markup(renderText(blocks, fakeDocument()))).toBe("<p>run it</p>");
  });

  test("puts markup in a text field into a text node", () => {
    const { renderText } = loadModel("renderText");
    const fragment = renderText(
      [paragraph(text("<img src=x onerror=alert(1)>"))],
      fakeDocument(),
    );
    expect(fragment.children[0].children).toEqual([
      { text: "<img src=x onerror=alert(1)>" },
    ]);
  });
});

test.describe("fillCommand", () => {
  const command =
    "kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <name> -o yaml";
  const entry = (resource, namespace, name) => ({
    resource,
    namespace,
    name,
    field: "spec",
    value: "x",
  });
  const logging = (namespace, name) =>
    entry("logging.netcracker.com/v1/loggingservices", namespace, name);
  const slice = (namespace, name) =>
    entry("discovery.k8s.io/v1/endpointslices", namespace, name);
  const service = (ns, svc, evidence = []) => ({
    svc,
    ns,
    monitor: `${ns}/monitor`,
    s: "prob",
    v: "named port missing",
    evidence,
  });
  const slicesOfService =
    "kubectl -n <namespace> get endpointslices.discovery.k8s.io -l kubernetes.io/service-name=<name>";

  for (const [name, args, want] of [
    [
      "fills every placeholder that the entries of the object the command reads agree on",
      [
        command,
        "kind-a",
        null,
        [logging("logging", "main"), logging("logging", "main")],
      ],
      "kubectl --context 'kind-a' -n 'logging' get loggingservices.logging.netcracker.com 'main' -o yaml",
    ],
    [
      "leaves a placeholder that the entries disagree on",
      [
        command,
        "kind-a",
        null,
        [logging("logging", "main"), logging("logging", "spare")],
      ],
      "kubectl --context 'kind-a' -n 'logging' get loggingservices.logging.netcracker.com <name> -o yaml",
    ],
    [
      "writes a single quote in a value as '\\''",
      [command, "it's", null, [logging("o'neil", "main")]],
      "kubectl --context 'it'\\''s' -n 'o'\\''neil' get loggingservices.logging.netcracker.com 'main' -o yaml",
    ],
    [
      "leaves the placeholders that no evidence entry settles, and an empty context",
      [command, "", null, []],
      command,
    ],
    [
      "ignores entries of another resource and entries with no name",
      [
        command,
        "kind-a",
        null,
        [
          entry(
            "monitoring.coreos.com/v1/servicemonitors",
            "monitoring",
            "main",
          ),
          logging("logging", ""),
        ],
      ],
      "kubectl --context 'kind-a' -n <namespace> get loggingservices.logging.netcracker.com <name> -o yaml",
    ],
    [
      "takes the focused service entry's evidence before the result's",
      [
        "kubectl -n <namespace> get endpointslices.discovery.k8s.io <name>",
        "kind-a",
        service("apps", "demo", [slice("apps", "demo-abc")]),
        [slice("other", "other-xyz")],
      ],
      "kubectl -n 'apps' get endpointslices.discovery.k8s.io 'demo-abc'",
    ],
    [
      "fills a label selector's name with the focused entry's Service, not with the objects the command lists",
      [
        slicesOfService,
        "kind-a",
        service("apps", "demo", [slice("apps", "demo-abc")]),
        [slice("apps", "demo-xyz")],
      ],
      "kubectl -n 'apps' get endpointslices.discovery.k8s.io -l kubernetes.io/service-name='demo'",
    ],
    [
      "leaves a label selector's placeholders when no focused entry names a Service",
      [
        slicesOfService,
        "kind-a",
        service("apps", ""),
        [slice("apps", "demo-abc")],
      ],
      slicesOfService,
    ],
    [
      "leaves a label selector's placeholders for a result with no focused entry",
      [slicesOfService, "kind-a", null, [slice("apps", "demo-abc")]],
      slicesOfService,
    ],
    [
      "fills from every resource of a comma-separated list, and a core resource by its plural alone",
      [
        "kubectl -n <namespace> get vmagents.operator.victoriametrics.com,services",
        "kind-a",
        null,
        [
          entry(
            "operator.victoriametrics.com/v1beta1/vmagents",
            "monitoring",
            "k8s",
          ),
          entry("v1/services", "monitoring", "vmagent-k8s"),
        ],
      ],
      "kubectl -n 'monitoring' get vmagents.operator.victoriametrics.com,services",
    ],
    [
      "leaves a placeholder that the resources of a comma-separated list disagree on",
      [
        "kubectl -n <namespace> get vmagents.operator.victoriametrics.com,services",
        "kind-a",
        null,
        [
          entry(
            "operator.victoriametrics.com/v1beta1/vmagents",
            "monitoring",
            "k8s",
          ),
          entry("v1/services", "apps", "vmagent-k8s"),
        ],
      ],
      "kubectl -n <namespace> get vmagents.operator.victoriametrics.com,services",
    ],
  ]) {
    test(name, () => {
      const { fillCommand } = loadModel("fillCommand");
      expect(fillCommand(...args)).toBe(want);
    });
  }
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

test.describe("reasonBanner labels the reason by the status of the result that gave it", () => {
  const entry = (s, reason) => ({
    svc: "demo",
    ns: "apps",
    monitor: "apps/demo",
    s,
    v: "x",
    reason,
    evidence: [],
  });
  for (const [name, result, want] of [
    [
      "a problem service entry's reason is a problem",
      {
        s: "prob",
        v: "named port missing",
        svc: [entry("ok"), entry("prob", "port http is not named")],
      },
      { label: "Problem.", status: "prob", reason: "port http is not named" },
    ],
    [
      "a cluster limitation is a limitation",
      { s: "lim", v: "unknown", reason: "list denied" },
      { label: "Limitation.", status: "lim", reason: "list denied" },
    ],
    [
      "a check that was not evaluated says so",
      { s: "none", v: "not evaluated", reason: "the run stopped" },
      { label: "Not evaluated.", status: "none", reason: "the run stopped" },
    ],
    [
      "a disabled result's reason is labelled disabled",
      { s: "off", v: "Not configured", reason: "containerLogging is false" },
      {
        label: "Disabled.",
        status: "off",
        reason: "containerLogging is false",
      },
    ],
    [
      "the cluster reason wins over a service entry's reason",
      {
        s: "lim",
        v: "unknown",
        reason: "list denied",
        svc: [entry("prob", "port http is not named")],
      },
      { label: "Limitation.", status: "lim", reason: "list denied" },
    ],
  ]) {
    test(name, () => {
      const { reasonBanner } = loadModel("reasonBanner");
      expect(reasonBanner(result)).toEqual(want);
    });
  }

  test("a service entry whose status differs from the result's gives no reason", () => {
    const { reasonBanner } = loadModel("reasonBanner");
    const result = {
      s: "lim",
      v: "unknown",
      svc: [entry("ok"), entry("prob", "port http is not named")],
    };
    expect(reasonBanner(result)).toBeNull();
  });

  test("a result with no reason has no banner", () => {
    const { reasonBanner } = loadModel("reasonBanner");
    expect(reasonBanner({ s: "ok", v: "present" })).toBeNull();
  });
});

test("focusEntry takes the first service entry with the result's status, and no other", () => {
  const { focusEntry } = loadModel("focusEntry");
  const entries = [
    { svc: "a", s: "ok" },
    { svc: "b", s: "prob" },
    { svc: "c", s: "prob" },
  ];
  expect({
    problem: focusEntry({ s: "prob", svc: entries }),
    limitation: focusEntry({ s: "lim", svc: entries }),
    "no entries": focusEntry({ s: "na" }),
  }).toEqual({
    problem: { svc: "b", s: "prob" },
    limitation: null,
    "no entries": null,
  });
});
