import { execFileSync } from "node:child_process";
import path from "node:path";
import { fixtureDir, fixtures, reportDir } from "./paths.mjs";

/**
 * Fills the report template with every fixture in `web/testdata` through the Go
 * renderer, so the browser tests open the HTML that Fleet Manager writes.
 */
export default function globalSetup() {
  const files = fixtures.map((name) => path.join(fixtureDir, name));
  execFileSync(
    "go",
    ["run", "./tools/report-fixture", "-o", reportDir, ...files],
    { cwd: path.resolve(fixtureDir, "../.."), stdio: "inherit" },
  );
}
