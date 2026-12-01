# Rego on Kubernetes API responses

Working material for [T001](../../docs/tasks/T001-rego-feasibility.md): Rego rules for Fleet Manager checks, their
inputs, and what writing them showed about the design. The task's result section holds the conclusions; this page
describes the material and the interim findings.

## Layout

| Path | Contents |
| --- | --- |
| `lib/kubernetes.rego` | Reads of the Kubernetes part of the snapshot, read outcomes, `limitation_for`, evidence entries, fields read with `null` as absent, `matchLabels` selectors |
| `lib/selectors.rego` | Full Kubernetes label selectors: `matchLabels` and `matchExpressions` with `In`, `NotIn`, `Exists`, `DoesNotExist` |
| `lib/logging.rego`, `lib/monitoring.rego` | Facts several checks share: the installed collectors, the one `PlatformMonitoring`, the requested backend, the objects the operator created for it |
| `lib/property_test.rego` | Runs every check over snapshots where every read is forbidden, unsupported, or failed, or is `ok` without `items`; fails on any result other than a limitation, no result included |
| `checks/<check>.rego`, `checks/<check>_test.rego` | One rule per check, and its tests |
| `tests/captured_test.rego` | The MVP checks over snapshots of the real test cluster |
| `tests/test_described_values.py` | Builds the catalog entries from the check descriptions and fails on a value or status a rule returns on a fixture that its description does not list |
| `testdata/<check>/<case>/data.json` | Snapshots built from rendered charts, loaded as `data.testdata["<check>"]["<case>"].snapshot` |
| `testdata/captured/<variant>/data.json` | Snapshots built from the real API responses, trimmed to the reads the rules declare |
| `api/<variant>/` | Raw API responses from the test cluster ([T002](../../docs/tasks/T002-test-cluster.md)): `vm-backend`, `prometheus-backend`, `denied`, `no-crd`. Not in the repository: 27 MB, most of it CRD definitions and objects no rule reads |
| `tools/build_fixtures.py` | Builds `testdata/<check>/` from `helm template` of the Qubership charts |
| `tools/capture_to_snapshot.py` | Builds a snapshot from one `api/<variant>/` folder, optionally with another laid over it |
| `tools/trim_snapshot.py` | Keeps in a snapshot only the reads the rules declare in `needs`, scoped to their anchor namespaces |
| `tools/evaluate.sh` | Prints every check's result for one snapshot |
| `checks/<CHECK-ID>.md` | Check descriptions in the format of [docs/Design.md](../../docs/Design.md), section 4 |
| `tools/build_catalog.py` | Builds catalog entries from the check descriptions |
| `check-card-mockup.html` | The check card rendered from those entries and from results on the test cluster |

## Running the tests

```bash
opa check --strict --ignore api .
opa test --ignore api .
```

OPA v1.23.0 runs them. `opa test` takes the folder as its root, so the fixtures load under `data.testdata`; `--ignore
api` keeps the raw responses out of `data`.

To check that every value the described checks return on the fixtures is listed in their descriptions, with PyYAML
installed and `opa` on the `PATH`:

```bash
python3 -m unittest discover -s tests
```

To rebuild the captured snapshots from a capture of the test cluster and see every check's result on one of them:

```bash
python3 tools/capture_to_snapshot.py api/vm-backend > /tmp/vm-backend.json
python3 tools/capture_to_snapshot.py api/vm-backend api/no-crd > /tmp/no-crd.json
python3 tools/trim_snapshot.py checks /tmp/vm-backend.json /tmp/no-crd.json
tools/evaluate.sh /tmp/vm-backend.json
```

A trimmed snapshot holds what the collector would read. A rule that reads a resource or a namespace it does not
declare finds nothing there, so its tests on the captured snapshots fail.

To rebuild the fixtures, render the charts from local clones of the two operator repositories:

```bash
python3 tools/build_fixtures.py \
  <qubership-monitoring-operator>/charts/qubership-monitoring-operator \
  <qubership-logging-operator>/charts/qubership-logging-operator \
  testdata
```

The current fixtures come from `qubership-monitoring-operator` at `45a26a4` and `qubership-logging-operator` at
`5c2646f`.

## Snapshot format

```json
{
  "cluster": "name",
  "kubernetes": {
    "logging.netcracker.com/v1/loggingservices": {"outcome": "ok", "items": [{"metadata": {}, "spec": {}}]},
    "v1/nodes": {"outcome": "forbidden", "items": []}
  }
}
```

The key is `<group>/<version>/<resource>`, or `<version>/<resource>` for the core group. `outcome` is `ok`,
`forbidden`, `unsupported`, or `failed`. Items have the shape of a list response: no `kind` or `apiVersion` per item.
An `ok` read always carries `items` as an array; `lib/kubernetes.rego` treats an `ok` read without one as `failed`.

## Rules written

| Check | Rule, lines of code | Tests | Fixtures |
| --- | --- | --- | --- |
| LOG-001 Installed collectors | 49 | 13 | 10 |
| LOG-002 Standard container log input | 93 | 14 | 9 |
| MON-020 Requested and materialized backend | 81 | 13 | 9 |
| MON-010 Monitoring operator self-monitor | 104 | 16 | 9 |
| Shared libraries | 109 | 5 property tests, 4 on read outcomes | all |
| Label selector helper | 49 | 17 | none |
| MON-050 ServiceMonitor wiring | 114, plus 119 in `lib/scrape.rego` | 25 on a snapshot built-in the tests, 6 on real snapshots | captured only |
| TRC-009 Active configuration and pipelines | 148 | 22 on a snapshot built-in the tests, 3 on real snapshots | captured only, two patched in tests |

Lines of code exclude comments and empty lines.

## Analyses

The results on the real cluster and what each check showed about the design are in [analyses/](analyses/), one file
per check.
