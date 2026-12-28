import { readFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { loadModel, loadModelWithoutRawJSON, readFixture } from "./model.mjs";
import { workloadReport } from "./workloads.mjs";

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
    "HLT-001",
    "HLT-002",
    "HLT-003",
    "HLT-004",
    "HLT-005",
    "LOG-001",
    "LOG-002",
    "LOG-003",
    "LOG-005",
    "LOG-006",
    "LOG-007",
    "LOG-009",
    "MON-001",
    "MON-010",
    "MON-011",
    "MON-030",
    "MON-032",
    "MON-033",
    "MON-040",
    "MON-041",
    "MON-042",
    "MON-043",
    "MON-044",
    "MON-045",
    "MON-046",
    "MON-047",
    "MON-050",
    "MON-051",
    "MON-052",
    "MON-053",
    "MON-054",
    "MON-055",
    "MON-056",
    "MON-057",
    "MON-061",
    "MON-062",
    "MON-063",
    "MON-064",
    "PRF-EBPF-001",
    "PRF-QUB-001",
    "PRF-QUB-002",
    "PRF-QUB-004",
    "SCR-001",
    "TRC-001",
    "TRC-004",
    "TRC-005",
    "TRC-008",
    "TRC-012",
    "TRC-013",
  ]);
  expect(index.CHECKS_DFS.map((c) => c.id)).toEqual([
    "HLT-001",
    "HLT-005",
    "MON-001",
    "MON-010",
    "MON-011",
    "SCR-001",
    "MON-033",
    "MON-030",
    "MON-032",
    "MON-040",
    "MON-041",
    "MON-042",
    "MON-043",
    "MON-044",
    "MON-045",
    "MON-046",
    "MON-047",
    "HLT-002",
    "LOG-001",
    "LOG-009",
    "LOG-003",
    "LOG-002",
    "LOG-005",
    "LOG-006",
    "LOG-007",
    "HLT-004",
    "PRF-QUB-001",
    "PRF-EBPF-001",
    "HLT-003",
    "TRC-008",
    "TRC-012",
    "TRC-013",
    "MON-050",
    "MON-051",
    "MON-052",
    "MON-053",
    "MON-055",
    "MON-061",
    "MON-057",
    "MON-056",
    "MON-062",
    "MON-054",
    "MON-063",
    "MON-064",
    "TRC-001",
    "TRC-005",
    "TRC-004",
    "PRF-QUB-002",
    "PRF-QUB-004",
  ]);
  expect(index.AREAS.map((a) => a.key)).toEqual([
    "MOH", "MON", "LOH", "LOG", "PRH", "PRQ", "PRE", "TRH", "TRC", "APM", "APC", "APT", "APP",
  ]);
});

test("indexCatalog names the root of each area and check, Applications included", () => {
  const { indexCatalog } = loadModel("indexCatalog");
  const { AREAS, BY_ID } = indexCatalog(readFixture("tree.json").catalog);
  expect(AREAS.map((a) => [a.root, a.name])).toEqual([
    ["Monitoring", "Health"],
    ["Monitoring", "Operators and exporters"],
    ["Logging", "Health"],
    ["Logging", "Logging"],
    ["Profiling", "Health"],
    ["Tracing", "Health"],
    ["Applications", "Metrics"],
    ["Applications", "Infrastructure components"],
  ]);
  expect(BY_ID["INF-001"].root).toBe("Applications");
});

test.describe("soleCheck", () => {
  // tree.json's Monitoring / Health holds MON-001, and Applications / Infrastructure components INF-001 and INF-002
  const soleCheckOf = (key) => {
    const { indexCatalog, soleCheck } = loadModel("indexCatalog", "soleCheck");
    const { AREA } = indexCatalog(readFixture("tree.json").catalog);
    return soleCheck(AREA[key])?.id ?? null;
  };

  test("returns the check of an area that holds one", () => {
    expect(soleCheckOf("MOH")).toBe("MON-001");
  });

  test("returns null for an area that holds two", () => {
    expect(soleCheckOf("APC")).toBeNull();
  });
});

test.describe("defaultColumns", () => {
  const catalogOf = (ids) => ids.map((id) => ({ id }));

  test("shows every check of a catalog with 10 checks, in the order given", () => {
    const { defaultColumns } = loadModel("defaultColumns");
    const ids = [
      "MON-010",
      "MON-020",
      "MON-030",
      "MON-040",
      "MON-050",
      "LOG-001",
      "LOG-002",
      "LOG-009",
      "LOG-004",
      "LOG-005",
    ];
    expect(defaultColumns(catalogOf(ids))).toEqual(ids);
  });

  test("leaves out the sole check of each area, since the area's cell shows it", () => {
    const { indexCatalog, defaultColumns } = loadModel(
      "indexCatalog",
      "defaultColumns",
    );
    // each of tree.json's nine checks is the sole check of its area, except INF-001 and INF-002 in Infrastructure
    // components
    const { CHECKS_DFS } = indexCatalog(readFixture("tree.json").catalog);
    expect(defaultColumns(CHECKS_DFS)).toEqual(["INF-001", "INF-002"]);
  });

  test("shows no check of a catalog with 11 checks", () => {
    const { defaultColumns } = loadModel("defaultColumns");
    expect(
      defaultColumns(
        catalogOf([
          "MON-010",
          "MON-020",
          "MON-030",
          "MON-040",
          "MON-050",
          "LOG-001",
          "LOG-002",
          "LOG-009",
          "LOG-004",
          "LOG-005",
          "LOG-006",
        ]),
      ),
    ).toEqual([]);
  });
});

test("fromDoc keeps the monitor, status, reason, and evidence of each service entry", () => {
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
    evidence: [
      {
        resource: "monitoring.coreos.com/v1/servicemonitors",
        namespace: "demo-app",
        name: "demo-missing-port",
        field: "metadata.name",
        value: "demo-missing-port",
      },
      {
        resource: "operator.victoriametrics.com/v1beta1/vmservicescrapes",
        namespace: "demo-app",
        name: "demo-missing-port",
        field: "metadata.name",
        value: "demo-missing-port",
      },
      {
        resource: "v1/secrets",
        namespace: "monitoring",
        name: "vmagent-k8s",
        field: "scrape_configs[].job_name",
        value: "serviceScrape/demo-app/demo-missing-port/0",
      },
      {
        resource: "operator.victoriametrics.com/v1beta1/vmagents",
        namespace: "monitoring",
        name: "k8s",
        field: "metadata.name",
        value: "k8s",
      },
      {
        resource: "monitoring.netcracker.com/v1/platformmonitorings",
        namespace: "monitoring",
        name: "platformmonitoring",
        field: "metadata.name",
        value: "platformmonitoring",
      },
      {
        resource: "operator.victoriametrics.com/v1beta1/vmservicescrapes",
        namespace: "demo-app",
        name: "demo-missing-port",
        field: "spec.endpoints[0].port",
        value: "does-not-exist",
      },
      {
        resource: "v1/services",
        namespace: "demo-app",
        name: "demo",
        field: "spec.ports[].name",
        value: ["http"],
      },
    ],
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
    "installed, with a limitation on its probes": bucket("blackbox"),
    unknown: bucket("cert"),
    "not installed": bucket("json"),
  }).toEqual({
    "installed, with a limitation on its probes": "lim",
    unknown: "lim",
    "not installed": "absent",
  });
});

test.describe("the family and group views of one component agree on its presence", () => {
  const P = { id: "P", presence: true };
  const S = { id: "S" };
  const g = { id: "g", name: "g", component: true, checks: [P, S] };
  const f = { id: "f", checks: [P, S], components: [g] };
  test("a requested but missing workload counts as a problem and is absent", () => {
    const { familyState, groupState } = loadModel("familyState", "groupState");
    const run = {
      results: {
        P: { s: "prob", v: "workload missing", installed: false },
        S: { s: "na" },
      },
    };
    const family = familyState(run, f);
    expect(family.present).toEqual([]);
    expect(family.absent).toEqual([g]);
    expect(family.o.prob).toBe(1);
    expect(groupState(run, g)).toMatchObject({ bucket: "prob", o: { prob: 1 } });
  });

  test("a limitation on an absent component stays visible, and confirmed absence is absent", () => {
    const { familyState, groupState } = loadModel("familyState", "groupState");
    const limited = {
      results: { P: { s: "lim", v: "unknown", installed: false }, S: { s: "na" } },
    };
    expect(familyState(limited, f)).toMatchObject({ present: [], o: { lim: 1 } });
    expect(groupState(limited, g)).toMatchObject({ bucket: "lim", o: { lim: 1 } });
    const confirmed = {
      results: { P: { s: "info", v: "not requested", installed: false }, S: { s: "na" } },
    };
    expect(groupState(confirmed, g)).toMatchObject({ bucket: "absent" });
  });

  for (const [name, p, s, want] of [
    [
      "a presence check not evaluated and a secondary check not applicable",
      "none",
      "na",
      { family: "unknown", bucket: "none" },
    ],
    [
      "a presence check with a limitation and a secondary check not applicable",
      "lim",
      "na",
      { family: "unknown", bucket: "lim" },
    ],
    [
      "a disabled presence check and a secondary check not applicable",
      "off",
      "na",
      { family: "absent", bucket: "absent" },
    ],
    [
      "a presence check as expected and a secondary check not applicable",
      "ok",
      "na",
      { family: "present", bucket: "ok" },
    ],
  ]) {
    test(name, () => {
      const { familyState, groupState } = loadModel(
        "familyState",
        "groupState",
      );
      const run = { results: { P: { s: p }, S: { s } } };
      const st = familyState(run, f);
      expect({
        family: ["present", "unknown", "absent"].find((k) => st[k].includes(g)),
        bucket: groupState(run, g).bucket,
      }).toEqual(want);
    });
  }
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
      "fills a metadata.name field selector from the focused monitor's converted object",
      [
        "kubectl -n <namespace> get vmpodscrapes.operator.victoriametrics.com --field-selector metadata.name=<name>",
        "kind-a",
        service("apps", "", [
          entry("monitoring.coreos.com/v1/podmonitors", "apps", "demo"),
          entry("operator.victoriametrics.com/v1beta1/vmpodscrapes", "apps", "demo-converted"),
        ]),
        [entry("operator.victoriametrics.com/v1beta1/vmpodscrapes", "other", "other-name")],
      ],
      "kubectl -n 'apps' get vmpodscrapes.operator.victoriametrics.com --field-selector metadata.name='demo-converted'",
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
      const [command, context, focus, evidence] = args;
      expect(fillCommand(command, { context, connection: {} }, focus, evidence)).toBe(want);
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
  doc.clusters[0].runs[0].results["MON-010"].evidence = [
    entry("BIG"),
    entry({ observed: "BIG" }),
  ];
  const text = JSON.stringify(doc).replaceAll('"BIG"', "9007199254740993");

  const run = fromDoc(parseReportData(text).clusters[0]).counted;
  expect(run.results["MON-010"].evidence.map(evidenceText)).toEqual([
    "apps/v1/deployments monitoring/operator: metadata.generation = 9007199254740993",
    'apps/v1/deployments monitoring/operator: metadata.generation = {"observed":9007199254740993}',
  ]);
});

test("the evidence formatter works without JSON.rawJSON", () => {
  const { parseReportData, evidenceText } = loadModelWithoutRawJSON("parseReportData", "evidenceText");
  const [scalar, nested] = parseReportData(`[
    {"resource":"apps/v1/deployments","namespace":"monitoring","name":"operator","field":"metadata.generation","value":9007199254740993},
    {"resource":"apps/v1/deployments","namespace":"monitoring","name":"operator","field":"metadata.generation","value":{"observed":9007199254740993}}
  ]`);
  expect(scalar.value).toBe(9007199254740992);
  expect(evidenceText(scalar)).toBe("apps/v1/deployments monitoring/operator: metadata.generation = 9007199254740992");
  expect(evidenceText(nested)).toBe('apps/v1/deployments monitoring/operator: metadata.generation = {"observed":9007199254740992}');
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

test("fromDoc keeps the identity, status, reason, and evidence of each workload entry", () => {
  const { fromDoc } = loadModel("fromDoc");
  const cluster = fromDoc(readFixture("tree.json").clusters[0]);
  expect(cluster.counted.results["MON-001"].wl[0]).toEqual({
    ns: "monitoring",
    kind: "Deployment",
    name: "vmagent",
    s: "prob",
    v: "CrashLoopBackOff",
    reason: "37 restarts",
    evidence: [
      {
        resource: "v1/pods",
        namespace: "monitoring",
        name: "vmagent-k8s-6d9f7c5b8-x2xkq",
        field: "status.containerStatuses[].state.waiting.reason",
        value: "CrashLoopBackOff",
      },
      {
        resource: "v1/pods",
        namespace: "monitoring",
        name: "vmagent-k8s-6d9f7c5b8-x2xkq",
        field: "status.containerStatuses[].restartCount",
        value: 37,
      },
    ],
  });
});

test("fromDoc reads an empty workloads array as no workload entries", () => {
  const { fromDoc } = loadModel("fromDoc");
  const doc = clusterDoc(["run", "completed", null, "2026-12-07T08:03:00Z"]);
  doc.runs[0].results["MON-001"] = {
    status: "not_applicable",
    value: "not applicable",
    workloads: [],
  };
  expect(fromDoc(doc).counted.results["MON-001"].wl).toBeUndefined();
});

test("focusEntry takes the first workload entry with the result's status", () => {
  const { focusEntry } = loadModel("focusEntry");
  const entries = [
    { kind: "Deployment", name: "a", s: "ok" },
    { kind: "Deployment", name: "b", s: "prob" },
    { kind: "Pod", name: "c", s: "prob" },
  ];
  expect(focusEntry({ s: "prob", wl: entries })).toEqual(entries[1]);
});

test.describe("workloadTally", () => {
  const entry = (ns, kind, name) => ({ ns, kind, name });
  for (const [name, entries, want] of [
    ["counts an empty list as no workloads", [], []],
    [
      "counts a workload listed twice once",
      [entry("apps", "Deployment", "api"), entry("apps", "Deployment", "api")],
      ["apps/Deployment/api"],
    ],
    [
      "counts one name in two namespaces twice",
      [entry("apps", "Deployment", "api"), entry("web", "Deployment", "api")],
      ["apps/Deployment/api", "web/Deployment/api"],
    ],
    [
      "counts one name of two kinds twice",
      [entry("apps", "Deployment", "api"), entry("apps", "StatefulSet", "api")],
      ["apps/Deployment/api", "apps/StatefulSet/api"],
    ],
  ]) {
    test(name, () => {
      const { workloadTally } = loadModel("workloadTally");
      expect(
        workloadTally(entries).map((x) => `${x.ns}/${x.kind}/${x.name}`),
      ).toEqual(want);
    });
  }
});

test.describe("workloadValue", () => {
  const entry = (name, s, v) => ({ ns: "monitoring", kind: "Deployment", name, s, v });
  for (const [name, result, want] of [
    [
      "names the first workload with the result's status and counts the workloads that share it",
      {
        s: "prob",
        v: "CrashLoopBackOff",
        wl: [
          entry("grafana", "ok", "ready"),
          entry("vmagent", "prob", "CrashLoopBackOff"),
          entry("vmalert", "prob", "ImagePullBackOff"),
        ],
      },
      "2 of 3 workloads: vmagent CrashLoopBackOff",
    ],
    [
      "uses the singular for a result with one workload",
      { s: "lim", v: "unknown", wl: [entry("vmagent", "lim", "unknown")] },
      "1 of 1 workload: vmagent unknown",
    ],
    [
      "is the value of the first entry of a result that is ok",
      {
        s: "ok",
        v: "ready",
        wl: [entry("vmagent", "ok", "ready"), entry("vmalert", "ok", "ready")],
      },
      "ready",
    ],
    [
      "is the result's own value when no entry has its status",
      {
        s: "lim",
        v: "unknown",
        reason: "access denied",
        wl: [entry("vmagent", "ok", "ready")],
      },
      "unknown",
    ],
    [
      "is the result's own value when it has no workload entries",
      { s: "na", v: "not applicable" },
      "not applicable",
    ],
  ]) {
    test(name, () => {
      const { workloadValue } = loadModel("workloadValue");
      expect(workloadValue(result)).toBe(want);
    });
  }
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

/**
 * Returns a cluster result document with the given runs, each `[id, outcome, started,
 * observed]` as the result file writes them, and no check results.
 */
const clusterDoc = (...runs) => ({
  cluster: { name: "c" },
  services: [],
  tools: [],
  runs: runs.map(([id, outcome, started, observed]) => ({
    id,
    outcome,
    started,
    observed,
    results: {},
  })),
});

test.describe("fromDoc chooses the latest attempt and the counted run by time, not by position", () => {
  const T1 = "2026-12-06T08:00:00Z";
  const T1end = "2026-12-06T08:03:00Z";
  const T2 = "2026-12-07T08:00:00Z";
  const T2end = "2026-12-07T08:03:00Z";
  for (const [name, runs, want] of [
    [
      "a failed attempt after a completed run is the attempt, and the completed run is counted",
      [
        ["done", "completed", T1, T1end],
        ["broke", "failed", T2, T2end],
      ],
      { attempt: "broke", counted: "done" },
    ],
    [
      "the usable run observed last is counted when the runs are listed newest first",
      [
        ["new", "completed", T2, T2end],
        ["old", "partial", T1, T1end],
      ],
      { attempt: "new", counted: "new" },
    ],
    [
      "a run that never started ranks after every started run",
      [
        ["done", "completed", T1, T1end],
        ["skipped", "not_started", null, null],
      ],
      { attempt: "done", counted: "done" },
    ],
    [
      "with no usable run, the run started last is both",
      [
        ["later", "failed", T2, T2end],
        ["earlier", "failed", T1, T1end],
      ],
      { attempt: "later", counted: "later" },
    ],
    [
      "a run started later but observed earlier is the attempt, and the run observed last is counted",
      [
        ["long", "completed", "2026-12-07T06:00:00Z", "2026-12-07T09:00:00Z"],
        ["short", "completed", "2026-12-07T07:00:00Z", "2026-12-07T07:30:00Z"],
      ],
      { attempt: "short", counted: "long" },
    ],
    [
      "a completed run with no observation is not counted",
      [
        ["done", "completed", T1, T1end],
        ["blank", "completed", T2, null],
      ],
      { attempt: "blank", counted: "done" },
    ],
    [
      "with no usable run observed, the latest attempt is counted",
      [
        ["blank", "completed", T1, null],
        ["broke", "failed", T2, T2end],
      ],
      { attempt: "broke", counted: "broke" },
    ],
    [
      "times a tenth of a millisecond apart are ordered",
      [
        [
          "early",
          "completed",
          "2026-12-07T08:00:00.0001Z",
          "2026-12-07T08:01:00.0001Z",
        ],
        [
          "late",
          "completed",
          "2026-12-07T08:00:00.0002Z",
          "2026-12-07T08:01:00.0002Z",
        ],
      ],
      { attempt: "late", counted: "late" },
    ],
    [
      "times with a UTC offset are ordered by the instant they name",
      [
        [
          "utc",
          "completed",
          "2026-12-07T08:00:00.0001Z",
          "2026-12-07T08:01:00.0001Z",
        ],
        [
          "offset",
          "completed",
          "2026-12-07T09:00:00.0002+01:00",
          "2026-12-07T09:01:00.0002+01:00",
        ],
      ],
      { attempt: "offset", counted: "offset" },
    ],
    [
      "a UTC offset that moves a time into the year 10000 orders it after the end of 9999",
      [
        [
          "late",
          "completed",
          "9999-12-31T23:30:00-01:00",
          "9999-12-31T23:30:00-01:00",
        ],
        ["early", "completed", "9999-12-31T23:59:59Z", "9999-12-31T23:59:59Z"],
      ],
      { attempt: "late", counted: "late" },
    ],
    [
      "seconds count in a time a UTC offset moves into the year 10000",
      [
        [
          "first",
          "completed",
          "9999-12-31T23:30:00-01:00",
          "9999-12-31T23:30:00-01:00",
        ],
        [
          "second",
          "completed",
          "9999-12-31T23:30:01-01:00",
          "9999-12-31T23:30:01-01:00",
        ],
      ],
      { attempt: "second", counted: "second" },
    ],
  ]) {
    test(name, () => {
      const { fromDoc } = loadModel("fromDoc");
      const { attempt, counted } = fromDoc(clusterDoc(...runs));
      expect({ attempt: attempt.id, counted: counted.id }).toEqual(want);
    });
  }
});

test.describe("fromDoc orders a leap second as the renderer does", () => {
  const at = (id, t) => [id, "completed", t, t];
  for (const [name, runs, want] of [
    [
      "after the second before it",
      [
        at("before", "2016-12-31T23:59:59.999Z"),
        at("leap", "2016-12-31T23:59:60Z"),
      ],
      "leap",
    ],
    [
      "before a later fraction of itself",
      [
        at("leap", "2016-12-31T23:59:60Z"),
        at("later", "2016-12-31T23:59:60.5Z"),
      ],
      "later",
    ],
    [
      "before the following midnight",
      [at("leap", "2016-12-31T23:59:60Z"), at("after", "2017-01-01T00:00:00Z")],
      "after",
    ],
  ]) {
    test(name, () => {
      const { fromDoc } = loadModel("fromDoc");
      const { attempt, counted } = fromDoc(clusterDoc(...runs));
      expect({ attempt: attempt.id, counted: counted.id }).toEqual({
        attempt: want,
        counted: want,
      });
    });
  }

  test("and shows it as the last minute of its day", () => {
    const { fromDoc, countedBanner } = loadModel("fromDoc", "countedBanner");
    const cl = fromDoc(
      clusterDoc(
        ["leap", "completed", "2016-12-31T23:59:60Z", "2016-12-31T23:59:60Z"],
        ["broke", "failed", "2017-01-01T00:00:00Z", "2017-01-01T00:00:01Z"],
      ),
    );
    expect(countedBanner(cl, cl.runs[1])).toBe(
      "The fleet counts the run started at 2016-12-31 23:59 UTC and observed at 2016-12-31 23:59 UTC. This run started later.",
    );
  });
});

test("attemptNote names the latest attempt and the run the fleet counts when they differ", () => {
  const { fromDoc, attemptNote } = loadModel("fromDoc", "attemptNote");
  const fleet = readFixture("fleet.json").clusters.map(fromDoc);
  const note = (name) => attemptNote(fleet.find((cl) => cl.name === name));
  expect({
    "stage-01": note("stage-01"),
    "prod-us-02": note("prod-us-02"),
  }).toEqual({
    "stage-01":
      "Latest attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03 UTC.",
    "prod-us-02": null,
  });
});

test("attemptNote names the observed run the fleet counts, not a completed run with no observation", () => {
  const { fromDoc, attemptNote } = loadModel("fromDoc", "attemptNote");
  const cl = fromDoc(
    clusterDoc(
      ["done", "completed", "2026-12-06T08:00:00Z", "2026-12-06T08:03:00Z"],
      ["blank", "completed", "2026-12-07T08:00:00Z", null],
    ),
  );
  expect(attemptNote(cl)).toBe(
    "Latest attempt completed at 2026-12-07 08:00 UTC; showing observations from 2026-12-06 08:03 UTC.",
  );
});

test.describe("attemptNote without a start time", () => {
  const OBS = "2026-12-07T08:03:00Z";
  for (const [name, runs, want] of [
    [
      "says a not-started attempt did not start",
      [
        ["skip", "not_started", null, null],
        ["done", "completed", null, OBS],
      ],
      "Latest attempt did not start; showing observations from 2026-12-07 08:03 UTC.",
    ],
    [
      "gives a failed attempt's outcome and no time",
      [
        ["broke", "failed", null, null],
        ["done", "completed", null, OBS],
      ],
      "Latest attempt failed; showing observations from 2026-12-07 08:03 UTC.",
    ],
  ]) {
    test(name, () => {
      const { fromDoc, attemptNote } = loadModel("fromDoc", "attemptNote");
      expect(attemptNote(fromDoc(clusterDoc(...runs)))).toBe(want);
    });
  }
});

test.describe("attemptBrief names only the outcome of a latest attempt that is not counted", () => {
  const T1 = "2026-12-06T08:00:00Z";
  const T1end = "2026-12-06T08:03:00Z";
  const T2 = "2026-12-07T08:00:00Z";
  for (const [name, runs, want] of [
    [
      "a failed attempt",
      [
        ["done", "completed", T1, T1end],
        ["broke", "failed", T2, null],
      ],
      "Latest attempt failed",
    ],
    [
      "a partial attempt with no observation",
      [
        ["done", "completed", T1, T1end],
        ["cut", "partial", T2, null],
      ],
      "Latest attempt partial",
    ],
    [
      "an interrupted attempt with no observation",
      [
        ["done", "completed", T1, T1end],
        ["stopped", "interrupted", T2, null],
      ],
      "Latest attempt interrupted",
    ],
    [
      "a completed attempt with no observation",
      [
        ["done", "completed", T1, T1end],
        ["blank", "completed", T2, null],
      ],
      "Latest attempt completed",
    ],
    [
      // with no start times the first run listed is the attempt
      "an attempt that did not start",
      [
        ["skip", "not_started", null, null],
        ["done", "completed", null, T1end],
      ],
      "Latest attempt not started",
    ],
    [
      "an attempt that is the counted run gets no note",
      [
        ["done", "completed", T1, T1end],
        ["redo", "completed", T2, "2026-12-07T08:03:00Z"],
      ],
      null,
    ],
  ]) {
    test(name, () => {
      const { fromDoc, attemptBrief } = loadModel("fromDoc", "attemptBrief");
      expect(attemptBrief(fromDoc(clusterDoc(...runs)))).toBe(want);
    });
  }
});

test("fromDoc keeps the attempt note of each cluster, so the view formats it once", () => {
  const { fromDoc } = loadModel("fromDoc");
  const fleet = readFixture("fleet.json").clusters.map(fromDoc);
  expect(Object.fromEntries(fleet.map((cl) => [cl.name, cl.note]))).toEqual({
    "prod-eu-01": null,
    "prod-us-02": null,
    "stage-01":
      "Latest attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03 UTC.",
    "dev-03": null,
  });
});

test.describe("runLabel names a run by its start, and tells an unknown start from a run that did not start", () => {
  for (const [name, run, want] of [
    [
      "a started run",
      ["a", "failed", "2026-12-07T08:30:00Z", null],
      "12-07 08:30",
    ],
    [
      "a run that did not start",
      ["b", "not_started", null, null],
      "not started",
    ],
    [
      "a run with no start time",
      ["c", "completed", null, "2026-12-07T08:03:00Z"],
      "start unknown",
    ],
  ]) {
    test(name, () => {
      const { fromDoc, runLabel } = loadModel("fromDoc", "runLabel");
      expect(runLabel(fromDoc(clusterDoc(run)).runs[0])).toBe(want);
    });
  }
});

test.describe("countedBanner says which run the fleet counts, and orders the runs only by their start times", () => {
  for (const [cluster, run, want] of [
    [
      "stage-01",
      "stage-01-b",
      "The fleet counts the run started at 2026-12-07 07:00 UTC and observed at 2026-12-07 07:03 UTC. This run started later.",
    ],
    [
      "prod-us-02",
      "prod-us-02-old",
      "The fleet counts the run started at 2026-12-07 08:20 UTC and observed at 2026-12-07 08:23 UTC. This run started earlier.",
    ],
    [
      "dev-03",
      "dev-03-c",
      "The fleet counts the run started at 2026-12-07 08:40 UTC and observed at 2026-12-07 08:41 UTC.",
    ],
    ["stage-01", "stage-01-a", null],
  ]) {
    test(`${run} of ${cluster}`, () => {
      const { fromDoc, countedBanner } = loadModel("fromDoc", "countedBanner");
      const cl = readFixture("fleet.json")
        .clusters.map(fromDoc)
        .find((c) => c.name === cluster);
      expect(
        countedBanner(
          cl,
          cl.runs.find((r) => r.id === run),
        ),
      ).toBe(want);
    });
  }

  test("a counted run with no start time is named by its observation", () => {
    const { fromDoc, countedBanner } = loadModel("fromDoc", "countedBanner");
    const cl = fromDoc(
      clusterDoc(
        ["done", "completed", null, "2026-12-07T08:03:00Z"],
        ["broke", "failed", "2026-12-07T09:00:00Z", "2026-12-07T09:00:10Z"],
      ),
    );
    expect(countedBanner(cl, cl.runs[1])).toBe(
      "The fleet counts the run observed at 2026-12-07 08:03 UTC, whose start time is unknown.",
    );
  });

  test("a counted run that did not start is named so", () => {
    const { fromDoc, countedBanner } = loadModel("fromDoc", "countedBanner");
    const cl = fromDoc(
      clusterDoc(
        ["skip", "not_started", null, null],
        ["broke", "failed", null, null],
      ),
    );
    expect(countedBanner(cl, cl.runs[1])).toBe(
      "The fleet counts a run that did not start.",
    );
  });

  test("a run that started at the same time as the counted one is not called earlier or later", () => {
    const { fromDoc, countedBanner } = loadModel("fromDoc", "countedBanner");
    const cl = fromDoc(
      clusterDoc(
        ["done", "completed", "2026-12-07T08:00:00Z", "2026-12-07T08:03:00Z"],
        ["twin", "failed", "2026-12-07T08:00:00Z", "2026-12-07T08:00:10Z"],
      ),
    );
    expect(countedBanner(cl, cl.runs[1])).toBe(
      "The fleet counts the run started at 2026-12-07 08:00 UTC and observed at 2026-12-07 08:03 UTC.",
    );
  });
});

test.describe("checkStats", () => {
  const MON050 = { id: "MON-050", scope: "service" };
  const entry = (ns, svc, monitor, s, v) => ({
    ns,
    svc,
    monitor,
    s,
    v,
    evidence: [],
  });
  const cluster = (name, s, v, svc) => ({
    name,
    counted: { results: { "MON-050": { s, v, svc } } },
  });
  const summary = (stats) => ({
    rows: stats.rows.map((r) => ({
      s: r.s,
      v: r.v,
      clusters: r.clusters.size,
      svcs: r.svcs,
      monitors: r.monitors,
    })),
    affectedSvc: stats.affectedSvc,
  });

  test("counts a Service once however many monitors select it, and a monitor with no Service as a monitor", () => {
    const { checkStats } = loadModel("checkStats");
    const fleet = [
      cluster("a", "prob", "no selected service", [
        entry(
          "apps",
          "demo",
          "apps/one",
          "ok",
          "selected and structurally wired",
        ),
        entry(
          "apps",
          "demo",
          "apps/two",
          "ok",
          "selected and structurally wired",
        ),
        entry(
          "orders",
          "",
          "orders/orders-monitor",
          "prob",
          "no selected service",
        ),
      ]),
    ];
    expect(summary(checkStats(MON050, fleet))).toEqual({
      rows: [
        {
          s: "prob",
          v: "no selected service",
          clusters: 1,
          svcs: 0,
          monitors: 1,
        },
        {
          s: "ok",
          v: "selected and structurally wired",
          clusters: 1,
          svcs: 1,
          monitors: 0,
        },
      ],
      affectedSvc: 0,
    });
  });

  test("groups entries by status and value as written, whatever their namespace and Service are called", () => {
    const { checkStats } = loadModel("checkStats");
    const fleet = [
      cluster("a", "prob", "named port missing", [
        entry("apps", "api", "apps/api", "prob", "named port missing"),
      ]),
      cluster("b", "prob", "named port missing", [
        entry(
          "port",
          "port-api",
          "port/port-api",
          "prob",
          "named port missing",
        ),
      ]),
    ];
    expect(summary(checkStats(MON050, fleet))).toEqual({
      rows: [
        {
          s: "prob",
          v: "named port missing",
          clusters: 2,
          svcs: 2,
          monitors: 0,
        },
      ],
      affectedSvc: 2,
    });
  });

  for (const [name, fleet] of [
    [
      "counts Services of one name in two namespaces apart",
      [
        cluster("a", "prob", "named port missing", [
          entry("apps", "api", "apps/api", "prob", "named port missing"),
          entry("web", "api", "web/api", "prob", "named port missing"),
        ]),
      ],
    ],
    [
      "counts one namespace and Service name in two clusters apart",
      [
        cluster("a", "prob", "named port missing", [
          entry("apps", "api", "apps/api", "prob", "named port missing"),
        ]),
        cluster("b", "prob", "named port missing", [
          entry("apps", "api", "apps/api", "prob", "named port missing"),
        ]),
      ],
    ],
  ]) {
    test(name, () => {
      const { checkStats } = loadModel("checkStats");
      const stats = summary(checkStats(MON050, fleet));
      expect({
        svcs: stats.rows.map((r) => r.svcs),
        affectedSvc: stats.affectedSvc,
      }).toEqual({ svcs: [2], affectedSvc: 2 });
    });
  }

  test("counts a result with an empty services array as one with none", () => {
    const { checkStats, fromDoc } = loadModel("checkStats", "fromDoc");
    const doc = (name, result) => {
      const d = clusterDoc(["run", "completed", null, "2026-12-07T08:03:00Z"]);
      d.cluster.name = name;
      d.runs[0].results["MON-050"] = result;
      return d;
    };
    const na = { status: "not_applicable", value: "not applicable" };
    const fleet = [
      doc("omitted", na),
      doc("empty", { ...na, services: [] }),
    ].map(fromDoc);
    expect(summary(checkStats(MON050, fleet))).toEqual({
      rows: [
        { s: "na", v: "not applicable", clusters: 2, svcs: 0, monitors: 0 },
      ],
      affectedSvc: 0,
    });
  });

  test("counts vm-backend's MON-050 Services once each", () => {
    const { checkStats, fromDoc } = loadModel("checkStats", "fromDoc");
    const fleet = readFixture("single-cluster.json").clusters.map(fromDoc);
    expect(summary(checkStats(MON050, fleet)).rows).toEqual([
      { s: "prob", v: "named port missing", clusters: 1, svcs: 1, monitors: 0 },
      {
        s: "ok",
        v: "selected and structurally wired",
        clusters: 1,
        svcs: 13,
        monitors: 0,
      },
    ]);
  });
});

test.describe("checkStats of a workload-scoped check", () => {
  const APT001 = { id: "APT-001", scope: "workload" };
  const summary = (stats) => ({
    rows: stats.rows.map((r) => ({
      s: r.s,
      v: r.v,
      clusters: r.clusters.size,
      wls: r.wls,
    })),
    affectedWl: stats.affectedWl,
  });

  test("counts the workloads of several hundred entries per cluster, each cluster's apart", () => {
    const { checkStats, fromDoc } = loadModel("checkStats", "fromDoc");
    // both clusters name their workloads app-000 onwards, so a name shared by the clusters counts once in each
    const fleet = workloadReport([
      { name: "big-01", enabled: 212, disabled: 70, unknown: 18 },
      { name: "big-02", enabled: 250, disabled: 0, unknown: 0 },
    ]).clusters.map(fromDoc);
    expect(summary(checkStats(APT001, fleet))).toEqual({
      rows: [
        { s: "prob", v: "disabled", clusters: 1, wls: 70 },
        { s: "lim", v: "unknown", clusters: 1, wls: 18 },
        { s: "ok", v: "enabled", clusters: 2, wls: 462 },
      ],
      affectedWl: 70,
    });
  });

  test("counts a workload that a result lists twice once", () => {
    const { checkStats } = loadModel("checkStats");
    const api = { ns: "apps", kind: "Deployment", name: "api", s: "prob", v: "disabled" };
    const fleet = [
      { name: "a", counted: { results: { "APT-001": { s: "prob", v: "disabled", wl: [api, api] } } } },
    ];
    expect(summary(checkStats(APT001, fleet))).toEqual({
      rows: [{ s: "prob", v: "disabled", clusters: 1, wls: 1 }],
      affectedWl: 1,
    });
  });

  test("counts a result with no workload entries by its own status and value", () => {
    const { checkStats } = loadModel("checkStats");
    const fleet = [
      { name: "a", counted: { results: { "APT-001": { s: "na", v: "not applicable" } } } },
    ];
    expect(summary(checkStats(APT001, fleet))).toEqual({
      rows: [{ s: "na", v: "not applicable", clusters: 1, wls: 0 }],
      affectedWl: 0,
    });
  });
});

test("familyState counts only confirmed installations as present, and a limitation as unknown", () => {
  const { indexCatalog, fromDoc, familyState } = loadModel(
    "indexCatalog",
    "fromDoc",
    "familyState",
  );
  const doc = readFixture("components.json");
  const { GROUP_BY_ID } = indexCatalog(doc.catalog);
  const run = fromDoc(doc.clusters[0]).counted;
  const st = familyState(run, GROUP_BY_ID["monitoring.operators.exporters"]);
  const names = (groups) => (groups || []).map((g) => g.name);
  expect({
    present: names(st.present),
    unknown: names(st.unknown),
    absent: names(st.absent),
    // the limitation of EXP-004, on the Blackbox exporter that EXP-001 found;
    // EXP-002's limitation is the Cert exporter's unknown installation
    limitations: st.lim,
  }).toEqual({
    present: ["Blackbox exporter"],
    unknown: ["Cert exporter"],
    absent: ["JSON exporter"],
    limitations: 1,
  });
});

test.describe("presence of a component with no presence check reads all its checks", () => {
  const A = { id: "A" };
  const B = { id: "B" };
  const g = { id: "g", name: "g", component: true, checks: [A, B] };
  for (const [name, a, b, want] of [
    ["one check as expected and one with a limitation", "ok", "lim", "present"],
    ["a problem and a check not applicable", "prob", "na", "present"],
    ["only limitations", "lim", "lim", "unknown"],
    ["a limitation and a check not applicable", "lim", "na", "unknown"],
    ["one check not evaluated and one not applicable", "none", "na", "unknown"],
    ["one check disabled and one not applicable", "off", "na", "absent"],
  ]) {
    test(name, () => {
      const { presence } = loadModel("presence");
      expect(presence({ results: { A: { s: a }, B: { s: b } } }, g)).toBe(want);
    });
  }
});

test.describe("sortClusters", () => {
  const keys = { d: 2, a: 1, c: 1, b: 2, e: 0 };
  for (const [direction, dir, want] of [
    ["ascending", 1, ["e", "a", "c", "b", "d"]],
    ["descending", -1, ["b", "d", "a", "c", "e"]],
  ]) {
    test(`computes each cluster's key once and orders ${direction}, ties by name`, () => {
      const { sortClusters } = loadModel("sortClusters");
      let calls = 0;
      const rows = Object.keys(keys).map((name) => ({ name }));
      const sorted = sortClusters(rows, dir, (cl) => {
        calls++;
        return keys[cl.name];
      });
      expect({ order: sorted.map((cl) => cl.name), calls }).toEqual({
        order: want,
        calls: rows.length,
      });
    });
  }
});

test.describe("collectorsDiffer", () => {
  for (const [name, versions, want] of [
    ["is false for runs by one known version", ["v0.1.0", "v0.1.0"], false],
    [
      "is false for runs that all lack a version",
      [undefined, undefined],
      false,
    ],
    ["is true for two known versions", ["v0.1.0", "v0.2.0"], true],
    [
      "is true for a known version beside a missing one",
      ["v0.1.0", undefined],
      true,
    ],
    ["is false for a single run", ["v0.1.0"], false],
  ]) {
    test(name, () => {
      const { collectorsDiffer } = loadModel("collectorsDiffer");
      const runs = versions.map((collectorVersion) => ({ collectorVersion }));
      expect(collectorsDiffer(runs)).toBe(want);
    });
  }
});

test.describe("serviceTally", () => {
  const entry = (ns, svc) => ({ ns, svc, monitor: `${ns}/m` });
  for (const [name, entries, want] of [
    [
      "counts an empty list as no Services and no monitors",
      [],
      { services: [], monitors: 0 },
    ],
    [
      "counts a Service that several monitors select once",
      [entry("apps", "api"), entry("apps", "api")],
      { services: ["apps/api"], monitors: 0 },
    ],
    [
      "counts one Service name in two namespaces twice",
      [entry("apps", "api"), entry("web", "api")],
      { services: ["apps/api", "web/api"], monitors: 0 },
    ],
    [
      "counts an entry with an empty name as a monitor without a Service",
      [entry("apps", "api"), entry("orders", "")],
      { services: ["apps/api"], monitors: 1 },
    ],
  ]) {
    test(name, () => {
      const { serviceTally } = loadModel("serviceTally");
      const tally = serviceTally(entries);
      expect({
        services: tally.services.map((x) => `${x.ns}/${x.svc}`),
        monitors: tally.monitors,
      }).toEqual(want);
    });
  }
});

test.describe("platformText", () => {
  for (const [name, platform, k8s, want] of [
    [
      "names a platform and a Kubernetes version",
      "OpenShift 4.16",
      "1.31.2",
      "OpenShift 4.16, Kubernetes 1.31.2",
    ],
    ["names a platform alone", "OpenShift 4.16", "", "OpenShift 4.16"],
    ["names a Kubernetes version alone", "", "1.31.2", "Kubernetes 1.31.2"],
    ["is empty for a result that records neither", "", "", ""],
  ]) {
    test(name, () => {
      const { platformText } = loadModel("platformText");
      expect(platformText({ platform, k8s })).toBe(want);
    });
  }
});

test("run comparison matches Service verdicts by monitor, namespace, and name", () => {
  const { differs } = loadModel("differs");
  const demo = { monitor: "apps/main", ns: "apps", svc: "api", s: "prob", v: "missing" };
  const duplicateName = { ...demo, ns: "other", s: "ok", v: "wired" };
  const anotherMonitor = { ...demo, monitor: "apps/other", v: "unready" };
  const before = { s: "prob", v: "missing", svc: [demo, duplicateName, anotherMonitor] };
  const compared = (svc) => ({ ...before, svc });
  for (const [label, after, want] of [
    ["reordered tied problems change only the displayed value", { ...compared([anotherMonitor, demo, duplicateName]), v: "unready" }, false],
    ["changed explanation", compared([{ ...demo, reason: "different message" }, duplicateName, anotherMonitor]), false],
    ["changed Service status", compared([{ ...demo, s: "lim" }, duplicateName, anotherMonitor]), true],
    ["changed Service value", compared([{ ...demo, v: "unready" }, duplicateName, anotherMonitor]), true],
    ["changed Service name", compared([{ ...demo, svc: "web" }, duplicateName, anotherMonitor]), true],
    ["changed Service namespace", compared([{ ...demo, ns: "third" }, duplicateName, anotherMonitor]), true],
    ["changed monitor", compared([{ ...demo, monitor: "apps/new" }, duplicateName, anotherMonitor]), true],
    ["added entry", compared([...before.svc, { ...demo, svc: "web" }]), true],
    ["removed entry", compared([duplicateName, anotherMonitor]), true],
    ["all entries removed", { s: before.s, v: before.v }, true],
    ["changed check status", { ...before, s: "lim" }, true],
    ["not evaluated", { s: "none", v: "not evaluated" }, false],
  ]) {
    expect.soft(differs(before, after), label).toBe(want);
  }
  expect(differs({ s: "ok", v: "wired" }, { s: "ok", v: "wired", svc: [] })).toBe(false);
  expect(differs({ s: "prob", v: "agent missing" }, { s: "prob", v: "storage missing" })).toBe(true);
});

test("run comparison matches workload verdicts by namespace, kind, and name", () => {
  const { differs } = loadModel("differs");
  const agent = { ns: "monitoring", kind: "Deployment", name: "vmagent", s: "prob", v: "CrashLoopBackOff" };
  const grafana = { ...agent, name: "grafana", s: "ok", v: "ready" };
  const before = { s: "prob", v: "CrashLoopBackOff", wl: [agent, grafana] };
  const compared = (wl) => ({ ...before, wl });
  for (const [label, after, want] of [
    ["reordered entries", compared([grafana, agent]), false],
    ["changed explanation", compared([{ ...agent, reason: "38 restarts" }, grafana]), false],
    ["changed workload status", compared([{ ...agent, s: "lim", v: "unknown" }, grafana]), true],
    ["changed workload value", compared([{ ...agent, v: "ImagePullBackOff" }, grafana]), true],
    ["changed workload kind", compared([{ ...agent, kind: "StatefulSet" }, grafana]), true],
    ["changed workload namespace", compared([{ ...agent, ns: "other" }, grafana]), true],
    ["added entry", compared([agent, grafana, { ...grafana, name: "vmalert" }]), true],
    ["removed entry", compared([agent]), true],
  ]) {
    expect.soft(differs(before, after), label).toBe(want);
  }
});

test("the comparison carries both verdicts for changed Service identities", () => {
  const { resultDifference } = loadModel("resultDifference");
  const kept = {
    monitor: "apps/main",
    ns: "apps",
    svc: "api",
    s: "prob",
    v: "port missing",
  };
  const removed = { ...kept, svc: "old-api" };
  const added = { ...kept, svc: "new-api", s: "ok", v: "wired" };
  const updated = { ...kept, v: "endpoint missing" };
  const unchanged = { ...kept, ns: "other" };
  const after = {
    s: "prob",
    v: "port missing",
    svc: [added, unchanged, updated],
  };
  const before = { ...after, svc: [removed, kept, unchanged] };

  const changes = resultDifference(before, after);
  expect(changes).toEqual([
    { entry: removed, before: [removed], after: [] },
    { entry: kept, before: [kept], after: [updated] },
    { entry: added, before: [], after: [added] },
  ]);
});

test("proxy templates restore precedence and clear unspecified bypass settings", () => {
  const { verificationSettings } = loadModel("verificationSettings");
  for (const [proxyEnvironment, want] of [
    [
      ["https_proxy"],
      "HTTPS_PROXY='<https_proxy>' NO_PROXY='' no_proxy='' kubectl",
    ],
    [
      ["http_proxy", "no_proxy"],
      "HTTP_PROXY='<http_proxy>' NO_PROXY='<no_proxy>' kubectl",
    ],
  ]) {
    const target = { context: "reader", connection: { proxyEnvironment } };
    expect(verificationSettings(target).invocation).toBe(want);
  }
});

test.describe("verification commands in a multi-command step", () => {
  const commands = [
    "kubectl --context <context> get pods -A",
    "kubectl --context <context> get services -A",
    "fleet-manager collect --context <context> --output <result>",
  ];
  for (const [name, target, prefix, flags] of [
    [
      "explicit kubeconfig and impersonation",
      { context: "demo", explicitKubeconfig: true, connection: { flags: ["as", "as-group"] } },
      "",
      " --kubeconfig '<kubeconfig>' '<connection-flags>' --context 'demo'",
    ],
    [
      "KUBECONFIG with no context",
      { context: "", connection: { kubeconfigFromEnv: true, noContext: true } },
      "KUBECONFIG='<kubeconfig files>' ",
      " '<connection-flags>'",
    ],
  ]) {
    test(name, () => {
      const { fillCommand } = loadModel("fillCommand");
      expect(fillCommand(commands.join("\n"), target, null, [])).toBe(
        [
          prefix + "kubectl" + flags + " get pods -A",
          prefix + "kubectl" + flags + " get services -A",
          prefix + "fleet-manager collect" + flags + " --output <result>",
        ].join("\n"),
      );
    });
  }
});

test("collect keeps the quoted cluster name when the context may point elsewhere", () => {
  const { fromDoc, fillCommand } = loadModel("fromDoc", "fillCommand");
  for (const connection of [
    { noContext: true, flags: ["server"] },
    { flags: ["server"] },
    { flags: ["cluster"] },
    { inCluster: true },
  ]) {
    const doc = readFixture("single-cluster.json").clusters[0];
    doc.cluster.name = "east's <context>";
    doc.runs[0].verificationTarget = {
      context: connection.noContext || connection.inCluster ? "" : "source",
      connection,
    };
    const target = fromDoc(doc).runs[0].verificationTarget;
    const [collect, kubectl] = fillCommand(
      "fleet-manager collect --context <context> --output <result>\nkubectl --context <context> get pods",
      target,
      null,
      [],
    ).split("\n");
    expect(collect).toContain("--cluster-name 'east'\\''s <context>'");
    expect(kubectl).not.toContain("--cluster-name");
  }
});

test("exporter counts follow observed workloads on the recordings", () => {
  const { indexCatalog, fromDoc, familyState } = loadModel(
    "indexCatalog",
    "fromDoc",
    "familyState",
  );
  const { GROUP_BY_ID } = indexCatalog(readFixture("single-cluster.json").catalog);
  const family = GROUP_BY_ID["monitoring.operators.exporters"];
  for (const [scenario, count] of [["vm-backend", 3], ["shared-lab", 9]]) {
    const file = new URL(`../../testdata/scenarios/${scenario}/result.json`, import.meta.url);
    const run = fromDoc(JSON.parse(readFileSync(file, "utf8"))).counted;
    const state = familyState(run, family);
    expect(state.present, scenario).toHaveLength(count);
    expect(state.absent, scenario).toHaveLength(10 - count);
  }
});

test("observed exporters count during rollout and when their monitor is unreadable", () => {
  const { presence } = loadModel("presence");
  const component = { checks: [{ id: "A" }] };
  for (const s of ["info", "lim", "off"]) {
    expect(presence({ results: { A: { s, installed: true } } }, component)).toBe("present");
  }
  expect(presence({ results: { A: { s: "prob", installed: false } } }, component)).toBe("absent");
});
