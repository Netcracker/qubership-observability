import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fixtureDir, fixtures, generatedDir, reportDir } from "./paths.mjs";
import { largeWorkloadFixture, workloadReport } from "./workloads.mjs";

/**
 * Fills the report template with every fixture in `web/testdata`, and with the generated
 * fixture of `workloads.mjs`, through the Go renderer, so the browser tests open the HTML that
 * Fleet Manager writes. The renderer validates each document against the report schema.
 */
export default function globalSetup() {
  mkdirSync(generatedDir, { recursive: true });
  const generated = path.join(generatedDir, largeWorkloadFixture);
  writeFileSync(generated, JSON.stringify(workloadReport()));
  const files = [
    ...fixtures.map((name) => path.join(fixtureDir, name)),
    generated,
  ];
  execFileSync(
    "go",
    ["run", "./tools/report-fixture", "-o", reportDir, ...files],
    { cwd: path.resolve(fixtureDir, "../.."), stdio: "inherit" },
  );
}
