# Fleet Manager MVP: libraries and tooling recommendation

Independent assessment by Claude Opus 5.5 using the November 20, 2026 project snapshot. The local copy includes factual clarifications based on linked documentation.

Sources include the [PRD](../../docs/PRD.md), [meeting notes](../../docs/meetings/2026-11-06-fleet-manager-task-definition/Notes.md), and [check catalog](../telemetry-checks/2026-11-13/catalog.md). The assessment is based on documentation. It did not include a prototype build or cluster run. Items marked *(not fetched)* were not re-read during the assessment.

## 1. Recommendation

| Layer | Choice | Why |
| --- | --- | --- |
| Language/runtime | Go | One executable. The same code can later run as an in-cluster Job via in-cluster authentication. The Kubernetes libraries are first-party. |
| API client | `k8s.io/client-go`: discovery, dynamic client, and the `metadata` client for Secrets | Reads supported and authorized GVRs, including ServiceMonitor, VMServiceScrape, and PlatformMonitoring resources, without pinning operator Go types. A metadata-only response includes the Secret name and omits the keys and values in `.data`. [Kubernetes API](https://kubernetes.io/docs/reference/using-api/api-concepts/#metadata-only-fetches) |
| Collection | Generic "collect what rules declare" over discovery. Every read records an access outcome. | New kinds need no new code. Denied, unsupported and absent stay distinct. |
| Rules | Go functions over the snapshot, one file plus fixtures per check ID, added to a registry | Typed. Reuses Kubernetes label-selector semantics. Unit-testable offline. No new rule language. |
| Shared helpers | `apimachinery` `metav1.LabelSelectorAsSelector` *(not fetched)*, `sigs.k8s.io/yaml`, URL redaction, version identification | This is the logic MON-050 and TRC-009 actually need. |
| Output | Versioned JSON per cluster, validated against a JSON Schema in CI; a combined HTML file built with `html/template` (contextual autoescaping) and `go:embed` assets | Opens offline. Escaping is the default. Works in one run with no service. |
| Tests | Snapshot fixtures plus golden JSON; the fake dynamic client with error reactors for the collector *(not fetched)*; one kind-based RBAC test | Reproducible without a cluster. Denial is tested for real once. |

Origin of each requirement:
- **PRD requirements:** external read-only access; versioned JSON per cluster; static HTML; partial failures stay visible; limitations are not shown as states ([PRD.md](../../docs/PRD.md) US-1/US-2, §4).
- **Meeting proposals:** collector and scheduler kept separate; same module in or out of the cluster; Node, Python or TypeScript were named only as examples ([Notes.md](../../docs/meetings/2026-11-06-fleet-manager-task-definition/Notes.md) §3.2–3.3).
- **Everything else is my recommendation.**

## 2. What the catalog actually demands

**MON-050** ([monitoring-core.md](../telemetry-checks/2026-11-13/monitoring-core.md)) chains five steps:
1. Backend selection (MON-020/021/024) follows the deployed Prometheus or VMAgent selectors. Apply the OpenShift namespace exclusion only where the supported configuration establishes it.
2. `ServiceMonitor.spec.namespaceSelector` selects target namespaces by `any` or `matchNames`, with the monitor's own namespace as the fallback. Backend namespace label selection is a separate step. [Prometheus Operator API](https://prometheus-operator.dev/docs/api-reference/api/#namespaceselector)
3. `spec.selector` matched against Service labels.
4. `endpoints[].port` resolved to a named Service port.
5. Service `targetPort` resolved to Pods and EndpointSlice ready/serving conditions.

Label selector steps need full `LabelSelector` semantics (`matchLabels` plus `matchExpressions` with In, NotIn, Exists and DoesNotExist). The result is a six-value enum plus a list of references. The rule needs `get/list` on six or more kinds, and any of them can be denied.

**TRC-009** ([tracing.md](../telemetry-checks/2026-11-13/tracing.md)) runs:
1. Deployment volume and mount, and the `--config /conf/otel.yaml` argument.
2. ConfigMap `opentelemetry-collector-config` → `.data["otel.yaml"]`.
3. Parse the YAML and resolve each `service.pipelines.*` receiver, processor and exporter ID against declared components.

The result is an enum plus a list of pipelines. LOG-008 is the variant where the configuration lives in a Secret ([logging.md](../telemetry-checks/2026-11-13/logging.md)). Record the reference and mark contents as `unknown` when access is unavailable or the configuration cannot be inspected safely. For MVP, this assessment recommends omitting Secret payload reads.

Shared semantics ([monitoring-core.md](../telemetry-checks/2026-11-13/monitoring-core.md) "How the report interprets evidence"):
- `unknown` covers denied reads, unsupported APIs and unidentified versions.
- `missing` applies only after a successful authorized read.
- `disabled` needs an explicit observed setting.

This tri-state requirement is the main thing the technology choice must make hard to get wrong.

## 3. Alternatives compared

### OPA/Rego (embedded in Go, or `opa eval` over the snapshot)

**For:**
- An established format; rules are files.
- `opa test` with `with input as … with data.x as …` mocking gives per-rule tests ([policy testing](https://www.openpolicyagent.org/docs/policy-testing)).
- `yaml.unmarshal` is a built-in ([built-ins](https://www.openpolicyagent.org/docs/policy-reference/builtins)), so TRC-009 is expressible.
- Embeddable through `github.com/open-policy-agent/opa/v1/rego` ([pkg.go.dev](https://pkg.go.dev/github.com/open-policy-agent/opa/v1/rego)).

**Against, for this catalog:**
- **Undefined is not false.** A missing key, a denied list and an empty list can all make a rule body silently undefined. That is exactly the absence/denied/insufficient-evidence conflation the PRD forbids. You can guard against it with an explicit `access` document and default rules. But every rule author must remember to, and nothing type-checks it.
- **No label-selector built-in.** MON-050 would need a hand-written Rego selector library (I estimate about 40 lines plus tests) that duplicates apimachinery semantics, or a custom Go built-in, which brings back Go anyway.
- **Two languages and two test runners** for a team that has not picked one yet.

**Verdict:** credible second choice. It becomes first choice if rule authors are not Go developers, or if rules must ship and version separately from the binary.

### Steampipe Kubernetes plugin + Powerpipe benchmarks (the ready-made option)

**For:**
- SQL tables over live clusters via `config_path` / `config_context`. Inline kubeconfig is supported.
- `custom_resource_tables` creates tables for CRDs.
- `source_types` includes `manifest`, so captured YAML could act as fixtures ([plugin docs](https://hub.steampipe.io/plugins/turbot/kubernetes)).
- Powerpipe `benchmark run` exports `html` and `json` ([output formats](https://powerpipe.io/docs/run/benchmark/output-format)).
- Export binaries run plugins without Postgres ([Steampipe export](https://steampipe.io/docs/steampipe_export/overview)).

**Against:**
- The usual Steampipe and Powerpipe pairing runs embedded PostgreSQL. Powerpipe also supports SQLite and other database engines. Using one with live Kubernetes would require checking the plugin integration and SQL dialect. [Powerpipe databases](https://powerpipe.io/docs/build/mod-database)
- The HTML/JSON is Powerpipe's own schema, not our versioned per-cluster contract.
- Per-object evidence chains such as MON-050 become multi-join SQL. The assessment did not establish how a forbidden Kubernetes list propagates through the plugin and into the report, or whether findings distinguish it from an empty successful read.
- Turbot states that Steampipe and Powerpipe binaries "are distributed under our commercial terms" ([turbot.com/open-source](https://turbot.com/open-source)). The plugin is Apache-2.0. The CLI repository's license was not confirmed. Check it with legal before embedding it in a fleet tool.

**Verdict:** it does not save work once the output contract and limitation semantics are taken into account. It is useful as an ad hoc exploration tool while writing rules.

### Python (`kubernetes` client with `kubernetes.dynamic`, Jinja2 autoescape, `jsonschema`)

The library coverage is viable *(not fetched)*. Costs relative to Go:
- No label-selector implementation; you would rewrite it.
- Packaging is an interpreter plus a virtualenv, or PyInstaller per OS.
- A Python implementation can run as a Kubernetes Job too. It still needs a packaged Python runtime.

It would win only if the team that maintains the rules is Python-first. TypeScript (`@kubernetes/client-node`) has the same profile, with no advantage for this workload.

### CEL (`cel-go`) as an embedded expression layer

CEL is the expression language used by Kubernetes for policy and validation. It supports collection operations and structured values. The assessment favors expressing MON-050's multistep traversal through Go helpers over encoding it in a long CEL expression. CEL would still need an explicit contract for missing evidence and evaluation errors. [CEL Go implementation](https://github.com/cel-expr/cel-go)

## 4. Architecture outline (recommendation)

```text
inputs (kubeconfig/context/token) ─► Source adapters ─► Snapshot ─► Rules ─► Findings JSON ─► HTML
                                      k8s (MVP)          raw objects  pure     schema v1      html/template
                                      prometheus (later) + outcomes   Go       per cluster    combined file
```

**Snapshot entry for a denied read.** This illustrates the shape; field names are not a schema proposal.

```json
{"source": "kubernetes", "gvr": "monitoring.coreos.com/v1/servicemonitors", "namespace": "app-a",
 "outcome": "forbidden", "httpStatus": 403, "observedAt": "2026-11-20T10:00:00Z", "items": []}
```

Possible outcomes:
- `ok`
- `forbidden`
- `unsupported`: the GVR is not in discovery
- `failed`: timeout or 5xx
- `redacted`: Secret values dropped by design

Report `missing` only when a successful, complete collection of the relevant scope establishes absence.

**Rule contract.** Simplified outline:

```go
var MON050 = rules.Register(rules.Rule{
    ID: "MON-050", Section: "Monitoring/Applications",
    Needs: []rules.Need{
        k8s.List("monitoring.coreos.com/v1", "servicemonitors"),
        k8s.List("v1", "services"), k8s.List("discovery.k8s.io/v1", "endpointslices"),
        k8s.List("v1", "namespaces"), k8s.List("v1", "pods"), backend.Selection, // MON-020/021/024 output
    },
    Compatible: versions.Chart("qubership-monitoring-operator", ">=X"), // per catalog source mapping
    Eval: func(s rules.Snapshot) []finding.Finding {
        sms, lim := s.List("servicemonitors") // lim != nil ⇒ caller must emit Unknown with reason
        // selector match via apimachinery labels; each step appends Evidence{ref, field, value}
    },
})
```

Two framework mechanisms enforce the semantics:
- `s.List` returns a limitation alongside results. The rule must handle it. A custom `go vet`-style check could enforce that in CI.
- A shared test runs **every** registered rule against generated "all denied" and "API unsupported" snapshots. It asserts that no finding comes out as `disabled`, `missing` or a positive state. This turns the catalog's §"How the report interprets evidence" into a property every new rule inherits for free.

**Credentials and configuration safety** (recommendation, following PRD §4 Security):
- If the collector needs Secret identity, request only metadata and do not fall back to full objects. Take referenced key names from workload references where available. Actual Secret keys and values are outside the metadata response. [Kubernetes API](https://kubernetes.io/docs/reference/using-api/api-concepts/#metadata-only-fetches)
- Spec fields that can carry URLs (remote-write, OTLP exporters, Jaeger endpoints) pass through one redaction helper (userinfo, query tokens, known header keys) before entering the snapshot.
- Kubeconfig material stays in the source layer and never reaches the snapshot.
- HTML escaping comes from `html/template`. Links are built through `url.URL` and checked against an allowlist of schemes.

## 5. Cost boundary for extending

| Change | What it costs |
| --- | --- |
| New rule on already-collected kinds (e.g. MON-051 PodMonitor after MON-050) | One Go file, fixture snapshots and a golden test. No core or collector change. |
| Rule needs a new Kubernetes kind or CRD | Add a `Need`. The generic collector fetches it. Regenerate and document the ClusterRole (derived from all `Need`s). Users must grant the new verb/resource; until then the rule reports `forbidden` as a limitation. |
| Rule needs file content inside an object (TRC-009 `otel.yaml`, Fluent Bit config) | Ordinary code in a shared parser helper (YAML, Fluent Bit INI-like). Write it once per format, then reuse. |
| Secret-held config (LOG-008) | Default: a reference only, so `permission restricted`. Reading values needs an explicit opt-in adapter with a field allowlist, which is a security review item, not a rule change. |
| New source (Phase 2 Prometheus, VictoriaLogs, Jaeger APIs) | New adapter implementing `Source`: endpoint discovery input, user-supplied credentials, query execution, and outcomes (`unauthorized`, `unreachable`, `ok`). It emits snapshot entries under its own source key. Kubernetes rules do not change. |
| Future rule mixing wiring and delivery | New rule ID (e.g. `MON-050-D`). It declares a k8s need **and** a backend query need, and reports delivery as a separate finding from MON-050's configured wiring, as PRD US-2 requires. |
| Version support for another chart release | Add a compatibility range plus fixtures captured from that release. Unidentified versions produce `unknown`. |

**Future backend check example.** "Did Prometheus record a successful scrape for each MON-050 target in the last 15 minutes?" This would use `up` for the matching target and window. [Prometheus scrape health metric](https://prometheus.io/docs/concepts/jobs_instances/)
- The Prometheus adapter needs an endpoint (from configuration, or from the MON-020 backend Service via a later port-forward or ingress mapping) and a token from the user's input.
- The rule reads the MON-050 finding's targets plus the query result.
- A `401` becomes `unauthorized`, a limitation, never "no data".
- MON-050 itself is untouched.

**In-cluster reuse.** Swap kubeconfig loading for `rest.InClusterConfig`. Package the same binary as a container image for an on-demand Job. A CronJob is an option if periodic execution is later needed.

## 6. Fixtures, packaging and version compatibility

- **Fixtures.** `collect --dump-snapshot` writes the redacted snapshot. Hand-edited YAML snapshots cover the edge cases: denied namespace, missing CRD, selector `NotIn`, port-name mismatch (the MON-002 pattern), custom `CONFIG_MAP` for TRC-009. Rule tests never touch an API server.
- **Collector tests.** The fake dynamic client with reactors returning `apierrors.NewForbidden` and NotFound.
- **One end-to-end RBAC test** in kind with a restricted ServiceAccount. envtest runs a real kube-apiserver and etcd ([kubebuilder envtest](https://book.kubebuilder.io/reference/envtest.html)), but its default authorization mode was **not confirmed**, so prefer kind for the denial case.
- **Packaging.** `CGO_ENABLED=0` cross-builds for Linux, darwin and windows. Expected dependencies: client-go, apimachinery, `sigs.k8s.io/yaml`, a JSON Schema validator. No OPA, no database.
- **Compatibility.**
  - client-go is versioned `v0.x.y` in step with Kubernetes minors. Older clients work across many cluster versions for the APIs they share ([client-go compatibility](https://github.com/kubernetes/client-go#compatibility-matrix)).
  - The dynamic client plus discovery avoid compiling against Prometheus-operator or VictoriaMetrics CRD versions; `unsupported` is detected at runtime.
  - The Go API of client-go may change between minors, which is an upgrade cost for us, not for clusters.

## 7. What would change the choice

- **Rule authors are SREs who will not write Go, or rules must ship independently of releases.** Keep the Go collector and snapshot, and evaluate rules with embedded OPA. Expose `labels.matches(selector, labels)` and the access outcome as custom built-ins, so the Rego stays thin and the limitation semantics stay enforced in Go.
- **The team is Python-only.** Use Python with the same snapshot, rule registry and fixture design, and accept the packaging cost.
- **The output contract and limitation semantics turn out negotiable** (for example, a quick demo against 10 clusters). Steampipe with an ad hoc Powerpipe mod is the fastest throwaway, subject to the license review.

## 8. Validation exercise (2–3 days, one engineer)

Build a spike covering MON-020 (backend selection, minimal), MON-050, TRC-009 and LOG-008, using fixtures only plus one kind cluster.

Acceptance criteria:
1. `fleet-manager collect --kubeconfig X --context Y` writes `cluster-Y.json` that validates against `schema/v1.json`. `render` produces one HTML file that opens from `file://` with no network requests (check the DevTools network panel or a CSP `default-src 'none'` meta tag).
2. MON-050 produces each of its six enum values from six fixture snapshots, including `NotIn`/`Exists` label selectors, cross-namespace matching, and a named-port mismatch. Each finding lists evidence references (resource, field, observed value).
3. TRC-009 resolves pipelines for the default-mode fixture and a custom `CONFIG_MAP` fixture. It reports `unknown` with a reason for unparsable YAML and for a pipeline that references an undeclared component.
4. In kind, a ServiceAccount without `list servicemonitors` in one namespace yields MON-050 `unknown` / `forbidden` for that namespace only. Other namespaces are evaluated, and the cluster outcome is "partial".
5. Removing the `monitoring.coreos.com` CRD yields `unsupported`, not `missing`.
6. LOG-008 with Secret-held config shows the Secret name, a referenced key when the workload declares one, and the applicable collection limitation. A grep of the JSON and HTML for a planted Secret value, a kubeconfig token, and a `user:pass@` URL returns nothing.
7. The "all denied" property test passes for all registered rules. Adding a test rule on already collected data changes only the rule file, fixtures, and registration if registration is explicit. Go rules require rebuilding the binary.
8. Record wall-clock time for collect and render on the kind cluster, as the first data point for the PRD timing target.

If criterion 2 or 7 proves awkward in Go, repeat MON-050 alone in Rego against the same snapshot and compare line counts and test clarity before committing to a rule format.
