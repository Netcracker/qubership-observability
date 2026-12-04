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
2. **Catalog tree.** Move the tree of catalog nodes (signals, areas, groups, components) out of the `catalog-data`
   block of the prototype's `report.html` into a file of its own, which check descriptions refer to.
3. **Schema `0.3.0`.** Add the check description fields (`summary`, `steps`, `limits`, `values[].when`,
   `values[].meaning`, `rule`), the result's `evidence`, and the `monitor` of a service entry; drop the replaced fields.
4. **Catalog build.** Build the catalog from the descriptions and the node tree, validate it against the schema, and
   add the rule pack test: every check has a description and a rule, and every value a rule returns is described.
5. **Scenarios.** Turn the T002 recordings into `testdata/scenarios/<name>/`, trimmed to the resources the rules
   declare, with `versions.yaml` and `expected/`, and run the four MVP checks and MON-050 on them in envtest.
6. **Results and report.** Build `clusterResult` documents from the rule results, put the new check card into the
   report template with a bundled Markdown renderer and sanitizer, and render a report of the `vm-backend` scenario.

### Review findings to settle

The review of [pull request #384](https://github.com/Netcracker/qubership-observability/pull/384) found these defects
in the research tools and the prototype. Each is fixed in the step that uses that code: step 5 builds scenarios from
recordings that the capture and install scripts produce and the converter turns into snapshots, and step 6 turns the
prototype into the report template.

| Finding | Step | Defect | Settled when |
| --- | --- | --- | --- |
| F10 | 5 | `capture_to_snapshot.py` rejects the discovery files and the standalone CRD file that `capture.sh` writes | A capture directory, unchanged, converts, and a test shows it |
| F11 | 5 | A failed CRD lookup in `capture.sh` leaves the files of an earlier capture in place and still reports success | Enumeration failures stop the capture, and each capture goes to a fresh directory |
| F12 | 5 | One denied ConfigMap namespace discards the successful reads of other namespaces before the snapshot is scoped | Per-namespace items and outcomes are kept and combined after the rule's scope is chosen |
| F29 | 5 | `install-otel.sh` succeeds with the collector missing and the Java sample not ready | A required install or readiness failure fails the script, and its diagnostics are kept |
| F32 | 5 | A single request can block the proxy readiness loop of `capture.sh` or its cleanup | Each request and the proxy start have a deadline that covers the last attempt |
| F33 | 5 | A response that is not JSON stops the conversion of the whole capture | That read is recorded as `failed` with the file named, and the other reads are kept |
| F42 | 5 | MON-050 rescans Services and EndpointSlices for each monitor and target | A large snapshot is measured, and the collections are indexed if the scans dominate |
| F17 | 6 | The fleet history takes status and saved observations from one run | The latest attempt and the latest usable observations are chosen separately, by time |
| F24 | 6 | Fleet finding rows count monitor results as services | Distinct cluster, namespace, and Service identities are counted; monitor-only entries are not services |
| F25 | 6 | An unknown exporter presence counts as installed | Unknown presence is shown apart, and only confirmed installations count |
| F38 | 6 | Normalizing a namespace prefix inside a service name splits one finding across fleet rows | Rows group by catalog value, or whole fields are normalized |
| F40 | 6 | A confirmed problem with a reason gets a Limitation banner | The banner label comes from the status of the result that gave the reason |
| F41 | 6 | The worst-status sort recomputes check totals on every comparison | The sort key is computed once per cluster, with the same tie-break |

### Done when

- The probe's numbers and findings are in the result below.
- The catalog of the four MVP checks and MON-050 builds, validates against schema `0.3.0`, and passes the rule pack
  test.
- The scenarios run in envtest and match `expected/`.
- A report of the `vm-backend` scenario opens offline and shows the new card for every check.
- Every finding under "Review findings to settle" is fixed, with a test where the defect is in code.

## Result

Not started.
