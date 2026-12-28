import { readFileSync } from "node:fs";
import vm from "node:vm";
import path from "node:path";
import { fixtureDir, templatePath } from "./paths.mjs";

/**
 * Runs the template's `report-model` script block in a fresh context with no DOM and
 * returns the declarations named in `names`. The block's top-level declarations are
 * script-scoped, so they are read by name rather than from the context's global object.
 */
export function loadModel(...names) {
  return loadReportModel({}, names);
}

export function loadModelWithoutRawJSON(...names) {
  return loadReportModel({ JSON: { parse: JSON.parse, stringify: JSON.stringify } }, names);
}

function loadReportModel(globals, names) {
  const html = readFileSync(templatePath, "utf8");
  const block = /<script id="report-model">([\s\S]*?)<\/script>/.exec(html);
  if (!block) {
    throw new Error(`${templatePath} has no <script id="report-model"> block`);
  }
  const context = vm.createContext(globals);
  vm.runInContext(block[1], context, {
    filename: `${templatePath}#report-model`,
  });
  return vm.runInContext(`({ ${names.join(", ")} })`, context);
}

/** Reads a report document from `web/testdata`. */
export function readFixture(name) {
  return JSON.parse(readFileSync(path.join(fixtureDir, name), "utf8"));
}
