/**
 * The file name of the report document that the global setup writes from {@link workloadReport} over
 * {@link LARGE_FLEET} and renders beside the fixtures of `web/testdata`.
 */
export const largeWorkloadFixture = "workloads-large.json";

/**
 * The clusters of the generated fixture and how many workload entries of each value APT-001 returns on each. On
 * big-01 the 212 entries that are ok collapse into one row of the check's card.
 */
export const LARGE_FLEET = [
  { name: "big-01", enabled: 212, disabled: 70, unknown: 18 },
  { name: "big-02", enabled: 250, disabled: 0, unknown: 0 },
];

const text = (value) => [
  { type: "paragraph", content: [{ type: "text", text: value }] },
];
const value = (value, status, when, meaning) => ({
  value,
  status,
  when: text(when),
  meaning: text(meaning),
});

const catalog = {
  schemaVersion: "0.3.0",
  catalog: { id: "workloads-fixture", date: "2026-12-17" },
  nodes: [
    { id: "applications", parent: null, name: "Applications" },
    { id: "applications.tracing", parent: "applications", name: "Tracing" },
    {
      id: "applications.tracing.instrumentation",
      parent: "applications.tracing",
      name: "Instrumentation",
    },
  ],
  checks: [
    {
      id: "APT-001",
      node: "applications.tracing.instrumentation",
      title: "Tracing enabled",
      scope: "workload",
      summary: text("Whether each application workload exports traces."),
      steps: [
        {
          title: "Read the workloads",
          command:
            "kubectl --context <context> get deployments.apps,statefulsets.apps,daemonsets.apps -A",
          shows: text("One row per workload."),
        },
      ],
      values: [
        value(
          "enabled",
          "ok",
          "Step 1 shows the tracing agent in the workload's pod template.",
          "The workload exports traces.",
        ),
        value(
          "disabled",
          "problem",
          "Step 1 shows OTEL_SDK_DISABLED set to true.",
          "The workload exports no traces.",
        ),
        value(
          "unknown",
          "limitation",
          "Step 1 is denied, or the setting comes from a reference.",
          "The check cannot tell whether the workload exports traces. The reason names the cause.",
        ),
      ],
      limits: text("Configuration only."),
      rule: {
        file: "checks/apt_001/rule.rego",
        source: "package checks.apt_001\n",
      },
      sources: [],
    },
  ],
};

const resources = {
  Deployment: "apps/v1/deployments",
  StatefulSet: "apps/v1/statefulsets",
  DaemonSet: "apps/v1/daemonsets",
  Pod: "v1/pods",
};
const kindOf = (i) =>
  i % 20 === 0
    ? "StatefulSet"
    : i % 20 === 1
      ? "DaemonSet"
      : i % 50 === 2
        ? "Pod"
        : "Deployment";

/**
 * Returns the workload entries of one cluster: `enabled`, `disabled`, and `unknown` entries of the values the counts
 * name, interleaved, one workload each, `app-000` onwards in ten namespaces, `team-01` to `team-10`.
 */
function entries({ enabled, disabled, unknown }) {
  const values = [
    ...Array(disabled).fill("disabled"),
    ...Array(unknown).fill("unknown"),
    ...Array(enabled).fill("enabled"),
  ];
  // 37 is prime and divides neither cluster's number of entries in LARGE_FLEET, so i * 37 visits every position once
  const order = values.map((_, i) => values[(i * 37) % values.length]);
  return order.map((v, i) => {
    const namespace = `team-${String((i % 10) + 1).padStart(2, "0")}`;
    const name = `app-${String(i).padStart(3, "0")}`;
    const kind = kindOf(i);
    const entry = {
      namespace,
      kind,
      name,
      status: { enabled: "ok", disabled: "problem", unknown: "limitation" }[v],
      value: v,
    };
    if (v === "unknown")
      entry.reason = "OTEL_SDK_DISABLED comes from a ConfigMap reference";
    else
      entry.evidence = [
        {
          resource: resources[kind],
          namespace,
          name,
          field: "spec.template.spec.containers[].env.OTEL_SDK_DISABLED",
          value: v === "disabled" ? "true" : "false",
        },
      ];
    return entry;
  });
}

/**
 * Returns a report document whose catalog holds APT-001, a workload-scoped check and the sole check of Applications /
 * Tracing, with one completed run per cluster of `fleet`. Each run's APT-001 result carries the workload entries
 * {@link entries} builds from the cluster's counts, and the status and value of the worst of them.
 */
export function workloadReport(fleet = LARGE_FLEET) {
  return {
    schemaVersion: "0.3.0",
    report: {
      rendererVersion: "v0.0.0-report-fixture",
      generatedAt: "2026-12-17T09:00:00Z",
      collectionStart: "2026-12-17T08:00:00Z",
      collectionEnd: "2026-12-17T08:05:00Z",
    },
    catalog,
    clusters: fleet.map((counts) => {
      const workloads = entries(counts);
      const worst =
        workloads.find((w) => w.status === "problem") ??
        workloads.find((w) => w.status === "limitation") ??
        workloads[0];
      return {
        schemaVersion: "0.3.0",
        catalog: catalog.catalog,
        cluster: { name: counts.name, context: counts.name },
        services: [],
        tools: [],
        runs: [
          {
            id: `${counts.name}-run`,
            outcome: "completed",
            started: "2026-12-17T08:00:00Z",
            observed: "2026-12-17T08:05:00Z",
            limitations: [],
            results: {
              "APT-001": {
                status: worst.status,
                value: worst.value,
                workloads,
              },
            },
          },
        ],
      };
    }),
  };
}
