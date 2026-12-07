# T003: Catalog pipeline and envtest scenarios

| Field | Value |
| --- | --- |
| Status | Done |
| Starts | Ready: T002's recordings, CRD definitions included, are captured; the scenarios commit only the parts the rules read |

## Task

Turn the material of [T001](T001-rego-feasibility.md) into the pipeline the MVP builds on: check descriptions become a
catalog, rules run over scenarios in envtest, results become `clusterResult` documents, and the report shows the new
check card. The design is in [Design.md](../Design.md), sections 4 and 9, and
[ADR-0004](../adr/0004-envtest-and-unit-tests.md).

### Steps

1. **Probe envtest.** Start envtest on a Linux host, load the `vm-backend` recording (CRDs, namespaces, objects,
   status), and read back the lists the four MVP checks need. Record the start time, the memory, the objects that do
   not load and why, and whether the responses match the recording.
2. **Catalog tree.** Move the tree of catalog nodes (signals, areas, groups, components) out of the `catalog-data`
   block of the prototype's `report.html` into a file of its own, which check descriptions refer to.
3. **Schema `0.3.0`.** Add the check description fields (`summary`, `steps`, `limits`, `values[].when`,
   `values[].meaning`, `rule`), with the text fields `summary`, `steps[].shows`, `limits`, `values[].when`, and
   `values[].meaning` as parsed Markdown trees ([ADR-0007](../adr/0007-own-markdown-subset-renderer.md)), the
   result's `evidence`, and the `monitor` of a service entry; drop the replaced fields.
4. **Catalog build.** Build the catalog from the descriptions and the node tree, validate it against the schema, and
   add the rule pack test: every check has a description and a rule, and every value a rule returns is described.
5. **Scenarios.** Turn the T002 recordings into `testdata/scenarios/<name>/`, trimmed to the resources the rules
   declare, with `versions.yaml` and `expected/`, and run the four MVP checks and MON-050 on them in envtest.
6. **Results and report.** Build `clusterResult` documents from the rule results, put the new check card into the
   report template with the renderer of ADR-0007, and render a report of the `vm-backend` scenario.
7. **Collect.** Add the `collect` command for a kubeconfig context: read the cluster, evaluate the rules, and write
   the `clusterResult`, with the exit codes of Design section 1. Token and in-cluster access come with a later task.
8. **End to end on a real cluster.** On the project owner's Mac, install kind with the Qubership monitoring and
   logging operators by the T002 scripts, run `fleet-manager collect` and `render` against it, and check the report
   in a browser against what is installed. The positive run is the healthy installation, where each check gives the
   value the installed configuration implies. The negative runs break the cluster on purpose, one change at a time,
   such as a removed self-monitor, a ServiceMonitor whose named port is missing, a collector turned off, and a user
   denied a read, and each must turn the expected check to its `problem` or `limitation` value without changing
   the others. Each run keeps its commands, its result file, and screenshots of the report. For the project owner, the
   runs are also written up in Russian with the screenshots, outside the repository.

### Plan of step 5

A scenario carries only what the implemented checks read: the CRDs that serve their `needs` and the objects of those
reads, not the whole recording. Step 5 needs a collector and an evaluator, which do not exist yet, so it is done in
parts, each a commit with its tests:

| Part | What | Depends on |
| --- | --- | --- |
| 5a | `internal/snapshot`: snapshot types with per-namespace reads, the parser of `needs`, and the view of the snapshot each rule reads | — |
| 5b | `internal/evaluate`: rules from `fs.FS`, no nondeterministic built-ins, undefined results and timeouts as limitations, values and statuses against the catalog, `reads` enforcement; `reads` in the rules that need them, and the one-denied-read property test | 5a |
| 5c | F42: a benchmark of MON-050 on generated large snapshots, and indexes in Rego where the scans dominate | 5b |
| 5d | `internal/collect`: discovery, two passes, pagination, metadata-only Secrets, stripping, outcomes; unit tests with a substituted transport | 5a |
| 5e | A Go recorder that cuts a scenario from a raw capture and the current `needs`; it replaces `capture_to_snapshot.py` and `trim_snapshot.py` for scenarios and settles F10, F12, and F33 | 5a |
| 5f | `capture.sh` and `install-otel.sh`: F11, F29, F32 | — |
| 5g | The scenario harness in envtest and the `vm-backend`, `prometheus-backend`, `denied`, and `no-crd` scenarios with `expected/` | 5b, 5d, 5e |

Adding a check later: the scenario coverage test fails while a scenario lacks a resource that a rule now reads, and
names the command that cuts the scenario again from the raw capture.

The project owner decided on 2026-12-07:

- The T002 scripts are fixed, not retired: a new recording is how a check gets data that the old ones lack.
- The raw captures stay out of git, on the VM and the owner's Mac; each scenario records the SHA-256 of the archive it
  was cut from.
- When a recording lacks a resource a new check reads, a scenario may carry a reviewed exception that names it, as long
  as at least one scenario carries every resource the rules read.
- Without the envtest binaries, the scenario tests fail with the command that installs them; `-short` skips them.

### Plan of step 6

The report template moves from the prototype into the module, the results become report documents, and the check
card renders the parsed description text. Each part is a commit with its tests:

| Part | What | Depends on |
| --- | --- | --- |
| 6a | `web/report.html` from the prototype without the synthetic generator, reading one `report-data` JSON block, its script split into a DOM-free model and a view; the template's tests with Playwright, ADR-0008 | — |
| 6b | `internal/result`: the `clusterResult` of a run, validated and written | — |
| 6c | The new check card, built from the ADR-0007 trees; F40 | 6a |
| 6d | F17, F24, F25, F38, F41 in the template's model | 6c |
| 6e | `internal/render`: results into the report document, `not_evaluated` for missing checks, the template filled | 6b |
| 6f | `cmd/fleet-manager` with the `render` command only | 6a, 6e |
| 6g | The scenario tests write `result.json`; the `vm-backend` report is rendered and checked in a browser for every check; a CI job | 6c, 6d, 6f |

The project owner decided on 2026-12-07:

- The template's JavaScript is tested with Playwright rather than a hand-written browser driver.
- Step 6 builds the command-line program with `render` only. `collect` for a kubeconfig context follows as step 7,
  so that step 8 tests the program end to end on a real cluster on the owner's Mac.
- The prototype stays as the frozen mockup of schema `0.2.0`; the review findings are fixed in `web/` only.
- The exporter presence code stays, and F25 is fixed and tested on hand-made report documents, since exporter checks
  come next in the PRD.

### Review findings to settle

The review of [pull request #384](https://github.com/Netcracker/qubership-observability/pull/384) found these defects in
the research tools and the prototype. Each is fixed in the step that uses that code: step 5 builds scenarios from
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
| F42 | 5 | MON-050 rescans Services and EndpointSlices for each monitor and target | A large snapshot is measured, and the collections are indexed if the scans dominate. Settled in [part 5c](#step-5). |
| F17 | 6 | The fleet history takes status and saved observations from one run | The latest attempt and the latest usable observations are chosen separately, by time. Settled in [part 6d](#step-6). |
| F24 | 6 | Fleet finding rows count monitor results as services | Distinct cluster, namespace, and Service identities are counted; monitor-only entries are not services. Settled in [part 6d](#step-6). |
| F25 | 6 | An unknown exporter presence counts as installed | Unknown presence is shown apart, and only confirmed installations count. Settled in [part 6d](#step-6). |
| F38 | 6 | Normalizing a namespace prefix inside a service name splits one finding across fleet rows | Rows group by catalog value, or whole fields are normalized. Settled in [part 6d](#step-6). |
| F40 | 6 | A confirmed problem with a reason gets a Limitation banner | The banner label comes from the status of the result that gave the reason. Settled in [part 6c](#step-6). |
| F41 | 6 | The worst-status sort recomputes check totals on every comparison | The sort key is computed once per cluster, with the same tie-break. Settled in [part 6d](#step-6). |

### Done when

- The probe's numbers and findings are in the result below.
- The catalog of the four MVP checks and MON-050 builds, validates against schema `0.3.0`, and passes the rule pack
  test.
- The scenarios run in envtest and match `expected/`.
- A report of the `vm-backend` scenario opens offline and shows the new card for every check.
- Every finding under "Review findings to settle" is fixed, with a test where the defect is in code.
- `fleet-manager collect` and `render`, run against a kind cluster with the monitoring and logging operators, give a
  report whose values match what is installed; each deliberate break changes only the check it targets; the runs are
  recorded in the result below.

## Result

Done: all eight steps are done, and every item under "Done when" is met.

### Step 1: envtest probe

The probe is [research/envtest-probe/](../../research/envtest-probe/main.go). It starts envtest with the recorded CRDs
and creates every object of a snapshot, namespaces first. Where a recorded object has a status and its resource has a
`status` subresource, the probe writes the status right after creating the object. The namespaces envtest creates
itself (`default`, `kube-system`, `kube-public`, `kube-node-lease`) get the recorded labels and annotations written over
theirs. The probe then lists every resource of the snapshot cluster-wide and matches the listed items with the recorded
ones by namespace and name, in any order. The comparison leaves out `apiVersion`, `kind`, and the metadata fields the
API server sets: `uid`, `resourceVersion`, `creationTimestamp`, `generation`, `managedFields`, `selfLink`, and
`deletionTimestamp`. A key that one side lacks differs from the same key set to `null` on the other, and numbers are
compared as written.

The raw capture of T002 is not in the repository. The probe used the copy kept on the machine where T002 ran (archive
SHA-256 `850e4765facc398d79374ba1d6244c20140f16da4d3199f1cdcc58eb6466cc6a`); its CRDs are the 67 definitions in
`api/crds/customresourcedefinitions.json`.

It ran on two inputs, with Kubernetes 1.35.0 from `setup-envtest`, the version of the T002 cluster:

| Input | Reads | Objects | CRDs |
| --- | --- | --- | --- |
| Full: `capture_to_snapshot.py api/vm-backend`, untrimmed | 78 | 339 | all 67 |
| Scenario-sized: `testdata/captured/vm-backend`, trimmed by `tools/trim_snapshot.py` | 14 | 161 | the 8 that serve those reads |

The scenario-sized input has the reads of the four research rules, which include `ServiceMonitor` and `VMServiceScrape`
for MON-050 and TRC-009, but not all ten resources of the MVP `ClusterRole` in [Design](../Design.md) section 7: it has
no `DaemonSet` and no `StatefulSet` read. It has no Secrets either.

**Time and memory.** On a VM with 4 vCPUs and 15 GiB, six runs or more of each input with the service range of the
recorded cluster; the list times are from the last three, which time the list calls alone, as the client observes
them:

| Input | Start | Load | First list of every read | Second list | kube-apiserver RSS | etcd RSS |
| --- | --- | --- | --- | --- | --- | --- |
| Scenario-sized | 5.8–15.2 s | 1.4–4.6 s | 1.2–1.4 s | 0.11–0.13 s | 466–531 MiB, peak 602 MiB | 79–87 MiB, peak 102 MiB |
| Full | 11.0–28.3 s | 4.8–7.1 s | 30–40 s | 0.3–0.6 s | 895–983 MiB, peak 1114 MiB | 132–140 MiB, peak 146 MiB |

On a host with 12 CPUs, the scenario-sized input started in 7.0–7.6 s with 443–478 MiB for kube-apiserver, and the full
input in 12.8 s with 895 MiB. The start includes installing the CRDs and waiting until they are served. The client is
not the limit: envtest gives it 1000 requests per second with a burst of 2000.

Almost all of the first-list time goes to custom resources the snapshot has no objects of. In the full input, 27 to 37
such lists took 0.5–1.4 s each; every other list, of a built-in or a custom resource, took under 0.2 s, and the same
lists a second time took milliseconds. In the scenario-sized input, the one slow list is the empty `prometheuses`, at
1.1–1.2 s. Why an empty custom resource is slow on its first list is a guess: the API server may prepare a resource's
storage on its first use, which a create pays for during the load.

ADR-0004 estimated 3–10 s to start and 200–300 MB. A scenario with the CRDs of its reads takes 6–15 s to start and
about 0.6 GiB for kube-apiserver and etcd together; with all 67 CRDs of the test cluster, the memory doubles.

**Objects that do not load, and why.**

- envtest creates its own `default/kubernetes` Service and EndpointSlice, so the recorded ones fail: the Service because
  `10.96.0.1` is already allocated, the EndpointSlice as `AlreadyExists`. The listed ones have envtest's address and
  port, and differ from the recorded ones in `spec.ports[0].targetPort`, `endpoints[0].addresses[0]`, and
  `ports[0].port`.
- With envtest's default service range, 28 of the 37 Service creates fail as well: their `spec.clusterIPs` from the
  kind cluster (`10.96.0.0/16`) are outside the range, `failed to allocate IP ...: the provided network does not match
  the current range`. The list then misses 27 recorded Services, since envtest supplies `default/kubernetes`. With
  `--service-cluster-ip-range=10.96.0.0/16`, 36 of 37 load, and only `default/kubernetes` fails.
- The 43 Secrets of the full input are recorded as `PartialObjectMetadata`, because the collector reads them as metadata
  only, and the API server rejects that kind on create. The probe creates each as a `Secret` with the recorded metadata
  and no data; its `type` becomes `Opaque`, which the recording does not have, so all 43 differ in `type`.

Every other object loads: 337 of 339 in the full input, 195 of them with a status, and 159 of 161 in the scenario-sized
input, 104 with a status.

**Do the responses match the recording.** Apart from the objects above, the differences depend on the input.

- Full input: every listed object equals the recorded one except `spec.taints` of the three Nodes, which the API server
  sets when a Node is created. Of the resources in the MVP `ClusterRole`, `prometheuses` is empty on both sides, so the
  comparison says nothing about Prometheus objects.
- Scenario-sized input: the same Node taints, and 16 objects whose `metadata.annotations` is an empty map in the
  snapshot and absent from the listed object. The trimmer removes every annotation key containing `last-applied`,
  including `operator.victoriametrics/last-applied-spec`, the only annotation of `VMAgent` and `VMSingle`
  `monitoring/k8s`, and leaves the empty map behind; the API server drops an empty map.
- Both inputs: `kube-system` has two ConfigMaps the recording does not, `extension-apiserver-authentication` and
  `kube-apiserver-legacy-service-account-token-tracking`. The API server creates them. They are outside the recorded
  scope: the capture listed ConfigMaps in 11 namespaces, not including `kube-system`, while the probe lists
  cluster-wide. The probe does not exercise namespace-scoped requests at all.

**Probe follow-up.** The recorder keeps only the declared resources and their CRDs, and removes empty annotation
maps. One envtest serves the scenario package. The loader drops allocated Service IPs, retains headless Services,
replays Secrets from metadata, and keeps envtest's own `default/kubernetes` Service and EndpointSlice. The fidelity
comparison accounts for those objects, Secret type, and Node taints. The collector exercises real namespace-scoped
lists. The scenarios need no ConfigMaps. See [Scenario tests on envtest](../Design.md#scenario-tests-on-envtest).

### Step 2: catalog tree, and the rules moved to `rules/`

The tree of report sections is [rules/nodes.yaml](../../rules/nodes.yaml): the 51 nodes of the `catalog-data` block
of the prototype's `report.html`, in the same order and with the same fields. Read back as YAML, the file equals the
block's `nodes` list. In the block, every node a check names is a leaf, and every leaf has a check. The prototype keeps
its own copy as sample data, since it opens without a build; the file is the source from now on.

The rules start over in `rules/`, copied from [research/rego-feasibility](../../research/rego-feasibility/), which stays
as T001 left it. Each check is a folder, `rules/checks/<check_id>/`, with `rule.rego`, `rule_test.rego`, `check.md`,
and `testdata/`, as the project owner chose; section 4 of the design describes the layout. The copy holds the four
MVP checks with their descriptions, MON-050 without one yet, `lib/`, and the inputs of the rule tests; `opa test rules`
passes 107 tests. TRC-009 is outside this task and stays in the research folder. The captured snapshots and their tests
stay there too, since step 5 replaces them with envtest scenarios.

The copy differs from the research files only where the layout or the left-out files require it:

- The packages lost the `fleet.` prefix and follow the folders: `checks.log_001`, `lib.kubernetes`.
- The check ID is the folder's name, so `id` and `rule` left the descriptions' front matter, and `check` and the
  `title` that repeated the description left the rules' `# METADATA`. MON-050 keeps its `title` until it has a
  description.
- A test reads its inputs from `data.checks.<check_id>.testdata` instead of `data.testdata["<check-id>"]`.
- The property test required at least six checks; it now requires five.
- The property test took its resources from every test input, the captured snapshots included, and only those
  snapshots had five of the eight reads of MON-050, whose tests build their input inline. It now adds those five by
  name, so its snapshots hold all eight reads, and MON-050 is tested with all of them forbidden, unsupported, or failed
  at once. A read that fails while the others succeed is a case for MON-050's own tests. Step 4 replaces the property
  test with the Go test of the rule pack, which takes the resources from the rules' `needs`.

The descriptions keep lines longer than 120 characters from the research copies: one-line YAML values in the front
matter, source URLs, and `kubectl` commands. They are left as they are until step 4 reworks the descriptions.

The tree has sections for all 103 checks of the prototype, while the catalog holds only the checks the binary
implements (section 4 of the design). The project owner decided on 2026-12-07 that the catalog keeps only the nodes on
the path to an implemented check, so the report shows no empty sections; section 4 of the design says so.

### Step 3: schema `0.3.0`

The schema is [schema/fleet-report.schema.json](../../schema/fleet-report.schema.json), made from the prototype's
`0.2.0`, which stays as it is. It implements section 4 of the design, "Catalog entries", and the evidence and service
entries of section 5:

- A check entry has the description's fields, with the text fields as the parsed trees of ADR-0007, and none of the
  eight fields they replace. A text field and every list and content in it are not empty, a bold holds no bold, a link
  holds no link, and a link goes to `http` or `https`. `rule.file` is a relative path with no `.` or `..` segment.
- A result and each service entry may carry `evidence`. An entry names a snapshot key as `resource`; an entry with an
  empty `name` has an empty `field` and the value `none`. A service entry has a `monitor` of the form
  `<namespace>/<name>`.

The design's example of an evidence entry had `apiVersion`, `kind`, and a string value. The rules write the snapshot
key and values of any JSON type, such as `true` from LOG-001, so the design now describes what the rules write.

The package `schema` embeds the file and validates a whole report, `ValidateReport`, or one cluster result,
`ValidateClusterResult`, with `github.com/santhosh-tekuri/jsonschema/v6` v6.0.3 (Apache-2.0). An error names the
location in the document and the reason. Its tests validate a report with LOG-001 and MON-050 results and reject 53
documents, each one change away from it; removing a constraint from the schema fails the cases that need it. The
review checked that LOG-001's result on its `fluentbit-ha` input and MON-050's 15 service entries on the captured
`vm-backend` snapshot validate unchanged.

### Step 4: catalog build

[The catalog builder](../../internal/catalog/catalog.go) reads the rules filesystem and validates its output against
schema `0.3.0`. It builds five checks with 32 described values and keeps the nine section nodes those checks name or
descend from. The caller passes the rule pack's ID and date so a rebuild can produce the same identity. Step numbers
define the order in `check.md`, while the catalog stores the titles without the numbers.

The [rules package](../../rules/rules.go) embeds the node tree, each check's description and rule, and the five library
modules. A test compares the compiler's embed list with the source files and rejects test modules and fixtures in the
binary. The catalog takes one rule source per check and rejects version variants in input rule packs.

Goldmark v1.7.16 (MIT) parses the Markdown and the builder walks its AST. Errors name the physical source line in
literal and folded YAML prose. The builder rejects link titles and preserves escaped entities in text and link
destinations. It reads YAML scalar and key locations with `go.yaml.in/yaml/v3` v3.0.6 (MIT and Apache-2.0). The rule
pack test uses the OPA Go SDK v1.23.0 (Apache-2.0), the same version as the CLI.

[MON-050](../../rules/checks/mon_050/check.md) describes the precedence of its seven values and shows where to find the
result's reason. It reads its 25 existing scenarios from files. Three more inputs cover a missing named Service port, a
cluster without monitors, and a monitor with an endpoint missing both port fields. The JSONPath test runs the card's
command expression against the wired monitor and the monitor with the empty endpoint. MON-020 gains an input for an
installation that requests no backend. The four existing descriptions decode to the same YAML and have the same Markdown
bodies after folding long prose scalars.

The Go rule pack test requires all five check IDs, evaluates 66 fixture snapshots, and tests 20 combinations of check
and unavailable-read outcome. Both sets check that cluster results and service entries use the documented value and
status. Unavailable reads must also return a limitation. The test obtains the resources for those outcomes from OPA's
parsed `needs` annotations. This replaces `lib/property_test.rego`. The test for one denied read needed by an otherwise
definite conclusion belongs with the evaluator's `reads` enforcement. The Rego suite passes 106 tests.

Deliberate changes in a temporary copy triggered the rule pack guards for missing files, an invalid description, shipped
test files, a mismatched package, an undocumented cluster or service value, a mismatched status, a value with no
fixture, a check with no fixtures, missing `needs`, an undefined result, and a definite result for each unavailable-read
outcome.

### Step 5

**5a.** The [snapshot package](../../internal/snapshot) parses the rules' OPA needs annotations, merges their
collection scopes, and projects the snapshot into each rule's input. Lists by namespace retain their own outcomes.
A rule considers only its selected namespaces. If reads there disagree, `unsupported` ranks below `forbidden` and
above `not_collected`. Label selectors use the shared cluster-wide anchor list. The parser checks the declarations.
Validation of namespaced and cluster-scoped resources against discovery is pending step 5d. The rule pack test
uses the new parser and covers `not_collected` across all five checks.

**5b.** The [evaluator](../../internal/evaluate) compiles the embedded rules with deterministic OPA built-ins and
checks each result against the catalog and its view of the snapshot. It validates result JSON with
`schema.ValidateResult` and sends one record per affected check through the caller's logger. When a declared
read is unavailable, the evaluator limits the affected verdict and preserves the service identities and
unaffected entries. The cluster summary reflects the worst enforced service verdict, and loading requires
`unknown` with status `limitation` in every check description. A malformed service entry invalidates the
whole check. The single-denied-read test found that MON-010 must list only PlatformMonitoring when no
installation exists because its anchored views are empty and readable even when the backing lists are denied.
The evaluator shares each scoped view and conversion across checks and stops between steps at the deadline.
An in-flight conversion can overrun the deadline. A follow-up run with 200,000 small objects and 1 ms limits
returned both timeout results after 405 ms. The red runs reproduced stale cluster verdicts, both invalid
catalogs loading successfully, a conversion after the deadline, and a repeated failed conversion.

**5c.** F42 is settled. MON-050 indexes Services by namespace, EndpointSlices by namespace and Service label, and
converted VMServiceScrapes by namespace and name. Monitors with `namespaceSelector.any` still scan all Services.
The [benchmark](../../internal/evaluate/mon050_bench_test.go) ran three iterations per case on a Linux/amd64 VM with
four vCPUs on an AMD EPYC 7C13, Go 1.27.4, and OPA 1.23.0. Each VictoriaMetrics snapshot has 500 namespaces, one
EndpointSlice per Service, and one cluster-wide monitor per 100 monitors. The baseline uses 10-minute evaluator
deadlines in a temporary copy. The indexed runs use the evaluator's 10 s per check and 25 s shared deadlines.

| Services and EndpointSlices each | ServiceMonitors | MON-050 before | MON-050 indexed | All five before | All five indexed |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 500 | 200 | 1.50 s | 0.30 s | 1.45 s | 0.17 s |
| 2,000 | 800 | 22.55 s | 0.96 s | 23.12 s | 1.08 s |
| 5,000 | 2,000 | 155.24 s | 3.72 s | 140.96 s | 3.81 s |

Across the two size intervals, MON-050 time grows by 3.88× and 4.30× per doubling before indexing, and 1.79× and
2.79× per doubling with indexes. The Rego profile at 500 Services shifts from repeated namespace tests and
resource scans to label matching and index lookups. The [equivalence test](../../internal/evaluate/mon050_test.go)
compares complete Rego results with the unindexed rule at `78d71bf`, including entry order and read dependencies.

**5f.** F11, F29, and F32 are settled. The [capture script](../../research/test-cluster/capture.sh) requires a new
directory, stops on failed enumeration or required reads, and bounds proxy startup, requests, and cleanup. It
preserves the expected 403 and 404 bodies. The [OpenTelemetry installer](../../research/test-cluster/install-otel.sh)
fails on required install and readiness errors and prints Pod diagnostics. Tests exercise both scripts with fake
cluster commands. Each regression test was run to failure against the baseline scripts or with a deliberate
regression. No CI job runs Go tests for this module yet; adding one is outside this task.

**5d.** The [collector](../../internal/collect) uses the HTTP transport from `rest.Config` to discover each needed API
group version and to retain the HTTP status and a bounded diagnostic for non-JSON errors. It returns a typed error
with the snapshot when discovery receives only HTTP 401 responses or receives no HTTP response. It validates anchored
needs against discovery before merging the rule declarations, then runs cluster-wide lists before namespace lists.
It requires a context deadline, defaults to 500 objects per page, and restarts a list once on an expired continue
token. It discards partial lists and requires an items array on each page and matching supplied resource versions
within each attempt. Secret lists request and retain only metadata. Transport tests cover these behaviors and verify
that connection credentials are redacted from the snapshot cluster name, request diagnostics, and collector logs.
The collector runs exec plugins without stdin. Bounding exec credential acquisition and refresh remains open for
`internal/target` because client-go runs plugins outside the request context.

**5e.** The [Go recorder](../../tools/scenario) replaces `capture_to_snapshot.py` and `trim_snapshot.py` for scenarios
and settles F10, F12, and F33. It recognises discovery and list filenames, marks each non-JSON response as a failed
read, and uses the selected namespace scope before combining reads. Four scenarios share eight CRDs from T002.
Their manifests retain the archive hash and index each declared scope separately, including empty lists. The
coverage test runs without envtest and requires at least one captured list for every scope, including scopes
with reviewed waivers elsewhere. Regeneration applied the same archive twice with byte-identical results.
Regression runs showed that the coverage gate accepted missing files and incorrect counts, coverage diagnostics
omitted scenario, scope, or check details, the recorder retained server metadata and overwrote a shared CRD,
and the Python converter raised `JSONDecodeError` on a plain-text response.

**5g.** The [scenario harness](../../internal/scenario/replay_test.go) replays all four recordings in one envtest.
It checks the running Kubernetes version against each recording, verifies discovery and read outcomes, and
compares listed objects with recorded data before evaluating the embedded rules. Fidelity errors give the path
and both values through the JSON comparator shared with the research probe. Focused tests cover namespace
finalization and loading Secrets from recorded metadata. All 20 schema-valid expected results match. MON-020
identifies VictoriaMetrics and Prometheus in the complete recordings. Both report the deliberately missing Service
port in MON-050.
The denied scenario returns limitations for LoggingServices and ServiceMonitors. Pods are listed in the denial
manifest but no current check reads them. The no-CRD scenario returns limitations for the missing LoggingService
and VMAgent APIs. F10, F12, and F33 are settled by part 5e, and F11, F29, and F32 by part 5f.
Regression runs caught lost headless Service fields and Node taints, path-only diagnostics, rounded JSON integers,
a version guard tied to the asset pin, skipped namespace finalization, and retained Secret data.

### Step 6

**Tests in CI.** The project owner asked for the module's tests to run on GitHub, after the monitoring operator's
`test-sonar-go-coverage.yaml`. The [Makefile](../../Makefile) has `unit-test`, `rego-test`, and `envtest` targets that
install OPA v1.23.0 and setup-envtest v0.25.3 under `bin/`, and the
[Fleet Manager test workflow](../../../.github/workflows/fleet-manager-tests.yaml) runs each in its own job behind a
gate job. Pull requests and `main` pushes run the tests when they change the module or the workflow; every push to a
`feat/fleet-manager-**` branch runs them. Local times: 22 s, 67 s (mostly building OPA), and 169 s from an empty
`bin/`. The capture script's request deadline test now allows 10 s instead of 3 s for the whole script, since it
failed once on a loaded machine; the stalled fakes sleep 60 s, so a missing request timeout still fails it.

The first GitHub run failed the proxy readiness test: a stalled probe kept the capture script's output open for the
full 6 s request timeout after `timeout` killed the probe loop. The script now gives each probe at most the time left
before the proxy deadline and keeps the output of deadline-bound requests in files, and so does the OpenTelemetry
installer for its diagnostics. Tests put the fake child in its own process group, check that a retry gets only the
remaining budget, and time each bound from when the fake request starts, not from the script's start.

**6b.** The [result builder](../../internal/result) assembles and validates a schema `0.3.0` cluster result from the
catalog, snapshot, evaluator results, and caller-supplied run details. It derives counts from successful cluster
lists, deduplicates named Services from service-scoped checks, and records each unavailable read by scope. The
writer validates the document, then renames a temporary file over the destination. Deliberate regressions caused
the Service test to report three `apps/demo` entries and the limitations test to report one denied read for two
namespaces, and a writer that appended a timestamp failed the byte comparison of two written results.

**6e.** The [renderer](../../internal/render) reads schema `0.3.0` results, merges runs by cluster, reconciles check
results with the embedded catalog, and validates the joined document. It fills one JSON marker in a caller-supplied
template and replaces the destination HTML by renaming a temporary file. The production template and its offline
checks belong to the frontend work. In deliberate regression runs, disabling the escaping guard let all five
forbidden characters through, removing missing-check synthesis left `MON-020` absent, and removing `UseNumber` rounded
the evidence integer `9007199254740993` to `9007199254740992`. First-input metadata selection failed
`TestAssembleSelectsClusterMetadata`, and bypassing report validation failed `TestAssembleRejectsAnInvalidReport`.

**6a.** The [report template](../../web/report.html) is the prototype without the synthetic data: the generated
profiles and the inline catalog, the generator functions, the Demo badge and the dataset switch, and the fixed report
times are gone, and the page reads one `report-data` block. Its script is a `report-model` block with no page code and
a `report-view` block, and both use the schema `0.3.0` catalog fields. The check card shows the text trees as plain
text until 6c. Run IDs in `data-run` attributes are escaped, and a document with no clusters shows "No results."
[`render.FromDocument`](../../internal/render/document.go) validates a whole report document so that fixtures with
their own catalog fill the template. The template tests run with Playwright 1.65.2
([ADR-0008](../adr/0008-playwright-for-report-tests.md)): 14 model tests in Node, and browser tests that open four
fixture reports offline and expand every check of every run. `single-cluster.json` is generated from the `vm-backend`
expected results through the result builder and the renderer, and `fleet.json` and `components.json` are written by
hand. `make web-test` took 6 s on the VM with the Playwright Chromium; CI uses the runner's Google Chrome. Deliberate
regressions failed the tests: unescaped `data-run` attributes broke the fleet history and the markup test, a thrown
error in the check card left open checks at 2 of 5 with the page errors listed, an injected image request failed the
request check, and a second marker, an `@import`, and an external script each failed the Go template tests.
The final review found six gaps, now closed. `JSON.parse` rounded the evidence integer `9007199254740993` to
`9007199254740992` on display, and the new parse-to-display model test failed that way until the template kept the
document's digits. The browser test now runs over every fixture it finds, `empty.json` included, checks that the card
selected each run, and shows a markup run ID in the area, family, group, and check cells of an evaluated run. Removing
`esc` from the family cell failed that test, showing only the counted run failed the run check for two fixtures, and
removing either `try` around storage access failed the new denied-storage test. The draft summary no longer calls
draft values synthetic. F17, F24, F25, F38, F40, and F41 stay in the model for 6c and 6d.

**6c.** The check card is built from elements, in the order of the design's check descriptions: the reason banner,
what it checks, the numbered steps with each command in a code block and a Copy button, the Result table, the
Services table of a service-scoped check, limits, the rule file and source, and the sources. `renderText` in the
template's model turns the ADR-0007 trees into elements of the document it is given, so its tests pass a fake
document, and it makes links only for `http` and `https` URLs. `fillCommand` fills `<context>`, and `<namespace>` and
`<name>` when the evidence of the object the command reads agrees on them, as single-quoted shell words; a `<name>` in
a label selector takes the focused entry's Service instead, and the catalog build rejects a filled placeholder inside
quotes. On `vm-backend` it fills every placeholder but two: MON-010 step 1 and MON-020 step 4 keep `<namespace>`,
since no evidence names a Deployment or a Prometheus. F40 is settled: the banner takes its label and colour from the
result or service entry that gave the reason, and MON-050's banner reads "Problem.". A service entry is focused only
when it has the result's status, so an entry's reason always carries the result's status. Moved unchanged into the
model, the old banner code failed the new tests for a problem entry and for a disabled result, labelling both
"Limitation."; with that code back, the browser test of the MON-050 card failed too. Links for any URL failed the
`javascript:` test, and taking the first evidence value instead of an agreed one failed the disagreement test.

The final review of 6c found eight gaps, now closed. The fill took the selector's `<name>` in MON-050 step 7 from an
EndpointSlice: given EndpointSlice `demo-abc` of Service `demo`, the old code wrote `service-name='demo-abc'`, and the
new tests require `'demo'`. Reading only the first, or only the last, resource of a comma list failed the new
disagreement test; falling back to the first service entry failed the focus test; showing Services only when the
field exists failed the test of a service-scoped card with no entries; a fallback copy that reports success whatever
the browser did failed the copy test, and copying the unfilled command failed the clipboard test. The card test now
compares the text of each section with the catalog: empty code text and a section out of order each failed it. In
the catalog build, removing the quote check failed three cases of the new test, and ignoring backslash escapes
failed the escaped-quote case. The current descriptions build unchanged.

**6d.** The fleet view settles F17, F24, F25, F38, and F41 in the template's model; each function was first moved into
the model unchanged and failed its new test there. `selectRuns` chooses a cluster's latest attempt by `started` and its
counted run by `observed` among the completed, partial, and interrupted runs, so the order of the runs in the document
no longer matters. The old code, which took the last run listed, returned `done` instead of `broke` as the attempt after
a later failure, and `old` instead of `new` when the newest run was listed first. The outcome chip, the incomplete
filter, and the outcome that the outcome and worst-state sorts rank first use the latest attempt; the cells, the age,
the problem and limitation filters, and the area, group, and check sorts use the counted run's observations. stage-01
in `fleet.json` now says "Latest attempt failed at 2026-12-07 08:30 UTC; showing observations from 2026-12-07 07:03
UTC.", written with `textContent`.
`checkStats` counts distinct cluster, namespace, and Service identities and counts monitors without a Service apart: the
old code counted 14 services in the "selected and structurally wired" row of `vm-backend`'s MON-050 instead of 13,
because `demo-app/demo` under two monitors counted twice, and it counted an empty-name entry as an affected Service. It
groups rows by status and value as written, and the namespace-prefix normalization is gone; the old code split one value
over two rows. `presence` returns present, absent, or unknown: the old `groupPresent` counted Cert exporter, whose check
is a Limitation, as installed in `components.json`, and had no unknown state. `sortClusters` computes each key once and
keeps the old comparator's order, ties broken by name; the old sort computed the key on every comparison, more than five
times for five clusters. Browser tests check stage-01's note and outcome, MON-050's monitor count, and an unknown
exporter in a family cell. MON-010's description now says that step 2's `<name>` is the PodMonitor's name, which the
chart sets to the operator's name; the rule is unchanged, and `single-cluster.json` and `fleet.json` carry the new text.

The final review of 6d found nine gaps, now closed. The family summary threw on `p++`, because the presence of a
component shadowed its problem counter: with a problem added to `components.json` on EXP-004, a secondary Blackbox
check, the summary of the exporter family never opened. A completed run with no observation was counted when no other
usable run had one: the attempt-and-counted test gave `blank` instead of `broke`. Times now compare by a key that keeps
the result's nanoseconds and the instant a UTC offset names; with milliseconds, runs 0.1 ms apart tied and the first
listed won, so the tests got `early` instead of `late` and `utc` instead of `offset`. A component whose presence check
was not evaluated and whose secondary check was not applicable was unknown to its family but absent to its group; the
group bucket is now "none", where the old code gave "absent". The card of a run the fleet does not count said "Older
run; the fleet counts 2026-12-07 07:00 UTC." on stage-01's later failed run; it now names the counted run's start and
observation times and calls the run earlier or later only when the start times say so. The family cell dropped a
limitation on a check of a present component: it read "1/3?1 unknown" without EXP-004's limitation, and now shows it
as its own count. New tests cover runs started and observed in different orders, and the incomplete filter, the
incomplete total, the outcome sort, and the age of stage-01, whose attempt and counted run differ; choosing the counted
run by start time, and taking each of those four from the wrong run, each failed one of them. Service identities that
dropped the namespace or the cluster each failed a new case. MON-010 step 2 now prints `namespaceSelector.any` before
`matchNames`, so an empty line means the PodMonitor's own namespace and `true` means every namespace; `fleet.json`
carries the new text, and `single-cluster.json` is regenerated with part 6g.

The second review of 6d found seven more gaps, now closed. A leap second crashed the report: `timeKey` threw a
`RangeError` on `23:59:60`, so the fleet never rendered and the new browser test timed out; it now keys a leap second
after every fraction of the second before it and before the next second, as the renderer does, and shows it as the
second before it. With no start times, the note read "Latest attempt undefined at 1970-01-01 00:00 UTC" for a
not-started attempt and "failed at 1970-01-01 00:00 UTC" for a failed one; it now says "did not start" and leaves out
a time it does not have. The card named a counted run with no start time "a run that did not start", and run buttons
and columns now say "start unknown" apart from "not started". A result with `services: []` counted in the status total
but had no summary row, so MON-050's not-applicable row in `fleet.json` was missing; an empty array now reads as an
omitted one. A family cell with no confirmed installation and one unknown said "No exporter present"; it now says "No
confirmed installations". Each fleet row formatted its note twice and looked its cluster up from the start of the
fleet; `fromDoc` now keeps the note and the view indexes clusters by name once, and the new model test of the kept
note failed with `undefined`. A new test of the default worst-state order failed when that sort took the counted run's
outcome.

The third review found five more. `timeKey` built its key from an ISO string, so `9999-12-31T23:30:00-01:00`, in the
year 10000 in UTC, became `+010000-…`, sorted before `9999-12-31T23:59:59Z`, and lost its seconds: the new cases chose
`early` instead of `late` and `first` instead of `second`. The key is now the UTC seconds since 1970, shifted and padded
to a fixed width, then the leap mark and the fraction. The Age sort compared display milliseconds and put a run
observed at `23:59:60Z` before one at `23:59:59.999Z`; it now sorts by the observation key. An observation at
`1970-01-01T00:00:00Z` showed as "—" in the fleet row and the card, because zero read as missing; the new test found
no age in that row. A component with no presence check now has cases of its own: reading only flagged checks failed
five of them, and counting a limitation as installed failed the two limitation-only ones. The comment on `groupState`
now says that a node whose checks were all not evaluated is not evaluated before it says when a node is absent.

**6g (results).** All four scenario replays now write and compare a schema-validated `result.json` alongside
`expected/`. The short-mode coverage test rejected a deliberate change to the `vm-backend` MON-050 result, and, after
the final review, an `expected/` file with a second JSON value appended. The fixtures are formatted with Prettier, as
the repository's JSON linter expects. The single-cluster fixture generator reads that scenario's saved result.
`make report` renders it with the CLI, and the Report tests job retains the HTML as an artifact for five days.

**6g.** CI now opens the report the CLI renders in a browser, not only the fixtures that Go test code fills the
template with. `make report-test` runs `make report` and then `web/test/cli-report.spec.mjs` on `bin/vm-backend.html`,
named by `FLEET_REPORT`: the report logs no page or console error, requests nothing but its own file, and the card of
every catalog check shows its sections in order. The section list is shared with the single-cluster card test through
`web/test/page.mjs`, which now holds the page helpers both specs use. `make web-test` does not build the program, so it
skips this test and prints why; the Report tests job runs `make report-test` after uploading the rendered report. A
`FLEET_REPORT` that names a missing file skips the test locally and fails the run when `CI` is set, since a skipped test
would pass without opening anything. Rendered from a template whose card titled Limits "Notes", the report failed the
section check of every card; with a template that throws after loading, it failed on "page error: broken template";
and with `CI=1` and a missing file, Playwright exited with status 1 before starting a browser. The final review found
that the test took the checks it expects from the report under test, so a report rendered without MON-050 passed; the
runs and checks now come from the scenario's `result.json`, and the same report fails on the missing `MON-050`. It also
found that `make web-test` opened a report when the caller's environment set `FLEET_REPORT`; the target now clears it.

Step 6 is done: a report of the `vm-backend` scenario, rendered by the CLI, opens offline and shows the new card for
every check, and every step-6 finding is settled.

### Step 7

**7a.** The [target resolver](../../internal/target) loads kubeconfigs and connection flags, returns a redacted cluster
name and a non-interactive client configuration, and marks setup errors for exit code 1. `collect.RunTarget` carries the
input credentials into read diagnostics so it can mask them. When wiring the CLI, call
`ConfigureKubernetesLogging` after resolving the target to send client-go's klog records through credential redaction.
Tests cover current and explicit contexts, explicit kubeconfig paths, the merge order for two `KUBECONFIG` files,
impersonation, a context-free token target, and the client certificate and key flags. They cover a valid, missing, or
whitespace-only token file and conflicting token flags. Client-go's in-cluster resolver reads fixed service-account
files under `/var/run/secrets` and exposes no injectable file paths or provider, so there is no dedicated in-cluster
test. The exec plugin deadline exception is recorded in [Design section 2](../Design.md#2-cluster-access).

Before the fixes, `TestResolveRejectsBearerTokenOverHTTP` observed an Authorization header from `--token-file` and found
the token in the cluster name for both flags. `TestResolveRedactsKubeconfigCredentials` found the URL username and
password in the read diagnostic. With the klog bridge deliberately forwarding records without redaction,
`TestConfigureKubernetesLoggingRedactsCredentials` found a planted token in the log and zero redactions. All three tests
pass with the fixes. Earlier deliberate regressions exposed planted credentials in the cluster name and collection log
when name redaction was disabled, and returned `unnamed` when the required cluster name was omitted.

**6f.** The [CLI](../../cmd/fleet-manager) ships `render` with result file or directory inputs and `-o`. It builds the
report with the embedded catalog and the current time, then fills the embedded template and writes the HTML atomically.
The CLI test extracts the embedded JSON and validates it against the report schema. The command returns 1 for missing
inputs, a schema `0.2.0` result, or an unwritable destination. The root accepts `--log-level` and `--log-format` and
writes diagnostics to stderr. The replay regression in step 7 also checks that the diagnostic names both paths when
the snapshot and result refer to the same file.

**7b.** The [collect command](../../internal/cli/collect.go) resolves the target, reads the embedded rules' declared
resources, and writes a validated result to a file or stdout. It can save a snapshot or replay one without loading a
kubeconfig. The `vm-backend` envtest invokes the command and compares its result with the scenario's expected checks.
In deliberate regression runs, mapping unavailable discovery to exit code 1 failed the unauthorized and unreachable
cases of `TestCollectExitCodes`. Writing `completed` after a stalled API list reached the deadline failed
`TestCollectWritesPartialResultOnDeadline`, which expected `partial`.
Before the fixes, `TestCollectProtectsReplayInputThroughSymlink` observed exit code 0 and found that the result had
replaced the original snapshot. `TestCollectWritesPartialResultWhenRateLimitExceedsDeadline` observed `completed`
with `not_collected` reads at `--qps 0.01 --burst 1 --timeout 1s`. Its control with `--qps 1000` reported `completed`
as expected. Both regressions pass with the fixes.

Step 7 is done: `collect` reads a cluster through a kubeconfig context, evaluates the embedded rules, and writes a
validated result with the exit codes of Design section 1; step 8 ran it against a real cluster.

### Step 8

The runs used a kind cluster `fleet-manager-e2e` on the project owner's Mac (Darwin arm64, kind v0.31.0, one
control-plane and two worker nodes on `kindest/node:v1.35.0`). It was installed by the T002 lab scripts with the
monitoring operator v0.88.1 on VictoriaMetrics, the logging operator v14.33.0 with Fluent Bit and FluentD, and the
podinfo demo Service with its ServiceMonitor. Each expectation was written down before its run, from Design sections 1
and 7 and the check descriptions. Each negative run made one change, collected, and restored the change; the collection
after each restore matched the positive result in every field except the run ID and times.

| Run | Change | Exit | Result |
| --- | --- | ---: | --- |
| 01 positive | None | 0 | MON-010 `present`, MON-020 `VictoriaMetrics`, MON-050 `selected and structurally wired` on nine Services, LOG-001 `FluentD; FluentBit`, LOG-002 `Configured` |
| 02 no self-monitor | The operator's PodMonitor deleted | 0 | MON-010 `missing` (problem); the other checks as in 01 |
| 03 missing named port | The demo ServiceMonitor's endpoint port renamed to `e2e-missing` | 0 | MON-050 `named port missing` (problem) on `demo-app/demo` only; the other checks as in 01 |
| 04 collector off | Fluent Bit turned off in the LoggingService | 0 | LOG-001 `FluentD`; LOG-002 stays `Configured` from FluentD; the other checks as in 01 |
| 05 denied read | A user denied the list of LoggingServices | 0 | LOG-001 and LOG-002 `unknown` (limitation) naming the HTTP 403; the monitoring checks as in 01 |
| 06 unreachable | A kubeconfig pointing at a closed port | 2 | No result file; "Kubernetes discovery could not reach the API server or authenticate" |
| 07 bad context | `--context` naming no context | 1 | No result file; "invalid Kubernetes target: kubeconfig context does not exist" |
| 09 final positive | None, with the binary of `e2823b7` | 0 | `completed`; the whole result equals 01's apart from the run ID and times |

Runs 01 to 07 used the binary of `ec8785a`. The first render of their results found F40 on the real cluster: both
problem cards, MON-010 in 02 and MON-050 in 03, carried a "Limitation." banner. With the binary of `e2823b7`, every
result rendered with exit code 0. Those two banners now read "Problem. no PodMonitor monitoring-operator in namespace
monitoring" and "Problem. ports {"e2e-missing"} are not named ports of the Service", and the denied-read cards keep
"Limitation. access denied (HTTP 403) when listing logging.netcracker.com/v1/loggingservices". Headless Chrome opened
all eight reports offline. Each page requested only its own file and logged no console or page error, and the browser
pass completed its 137 assertions. Rendered together, the six results share one cluster name and show as one cluster
with six runs. The fleet table was therefore also checked on copies renamed after their scenarios: it showed two
clusters with problems, and one with limitations.

The 04 run changes LOG-001's value but not its status: the check reports which collector is configured, and FluentD
alone is a healthy configuration. The positive cluster also had an etcd scrape failing TLS and two cert-exporter targets
timing out; MON-050 checks structural wiring, which those Services met.

The commands, result files, browser evidence, and screenshots stay on the owner's Mac in `~/fleet-manager-e2e/`, with a
copy of the reports and screenshots on the Linux host; the Russian write-up with the screenshots is published outside
the repository.
