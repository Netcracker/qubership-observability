# T003: Catalog pipeline and envtest scenarios

| Field | Value |
| --- | --- |
| Status | Planned |
| Starts | Ready: T002's recordings, CRD definitions included, are captured; the scenarios commit only the parts the rules read |

## Task

Turn the material of [T001](T001-rego-feasibility.md) into the pipeline the MVP builds on: check descriptions become a
catalog, rules run over scenarios in envtest, results become `clusterResult` documents, and the report shows the new
check card. The design is in [Design.md](../Design.md), sections 4 and 9, and
[ADR-0004](../adr/0004-envtest-and-unit-tests.md).

### Steps

1. **Probe envtest.** Start envtest on a Linux host, load the `vm-backend` recording (CRDs, namespaces, objects, status), and
   read back the lists the four MVP checks need. Record the start time, the memory, the objects that do not load and
   why, and whether the responses match the recording.
2. **Catalog tree.** Move the tree of catalog nodes (signals, areas, groups, components) out of the prototype's
   `catalog.json` into a file of its own, which check descriptions refer to.
3. **Schema `0.3.0`.** Add the check description fields (`summary`, `steps`, `limits`, `values[].when`,
   `values[].meaning`, `rule`), the result's `evidence`, and the `monitor` of a service entry; drop the replaced fields.
4. **Catalog build.** Build the catalog from the descriptions and the node tree, validate it against the schema, and
   add the rule pack test: every check has a description and a rule, and every value a rule returns is described.
5. **Scenarios.** Turn the T002 recordings into `testdata/scenarios/<name>/`, trimmed to the resources the rules
   declare, with `versions.yaml` and `expected/`, and run the four MVP checks and MON-050 on them in envtest.
6. **Results and report.** Build `clusterResult` documents from the rule results, put the new check card into the
   report template with a bundled Markdown renderer and sanitizer, and render a report of the `vm-backend` scenario.

### Done when

- The probe's numbers and findings are in the result below.
- The catalog of the four MVP checks and MON-050 builds, validates against schema `0.3.0`, and passes the rule pack
  test.
- The scenarios run in envtest and match `expected/`.
- A report of the `vm-backend` scenario opens offline and shows the new card for every check.

## Result

Not started.
