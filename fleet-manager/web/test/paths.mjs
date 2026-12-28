import { readdirSync } from "node:fs";
import path from "node:path";

const web = path.resolve(import.meta.dirname, "..");

/** The report template as committed, with `null` in its report-data block. */
export const templatePath = path.join(web, "report.html");

/** The report documents the tests render, one complete document per file. */
export const fixtureDir = path.join(web, "testdata");

/** Where the global setup writes the report documents it generates, such as the fixture of `workloads.mjs`. */
export const generatedDir = path.resolve(web, "../bin/web/generated");

/** Where the global setup writes `<fixture>.html` for each fixture, generated ones included. */
export const reportDir = path.resolve(web, "../bin/web/reports");

/** The file name of every report document in `fixtureDir`, sorted. */
export const fixtures = readdirSync(fixtureDir)
  .filter((name) => name.endsWith(".json"))
  .sort();
