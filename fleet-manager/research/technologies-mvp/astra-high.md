# Fleet Manager MVP: library and reusable-tool recommendation

Independent assessment by GPT-6 Astra (High) using the November 20, 2026 project snapshot.

**Recommendation.** Choose Go, Kubernetes `client-go`, an embedded OPA/Rego evaluator, a YAML parser, and Go’s standard JSON and HTML libraries. Ship one on-demand executable with versioned rule files and embedded report assets. Keep collection, evaluation, and rendering separate. This is my recommendation, not an existing project decision.

Go alone with independently registered check functions would have fewer dependencies. Rego earns its additional cost here because the catalog contains independently evolving, multi-object checks that must return structured findings and evidence. Validate that benefit before committing to it.

## Basis and scope

The meeting proposed Kubernetes-only collection, per-cluster JSON, static HTML, and separation from scheduling. Python and TypeScript were examples, not selections. In-cluster Jobs and hosting were future options. See the [meeting notes](../../docs/meetings/2026-11-06-fleet-manager-task-definition/Notes.md#3-first-prototype-structure).

[PRD.md](../../docs/PRD.md), sections 2–4, requires external read-only collection, versioned JSON, locally opening HTML, partial results, evidence, and explicit limitations. It leaves language, packaging, versions, and schema undecided. [AGENTS.md](../../AGENTS.md) requires English documentation and separation of source statements from recommendations.

The decision below follows [catalog.md](../telemetry-checks/2026-11-13/catalog.md) and its monitoring, tracing, and logging criteria. These describe configuration evidence, not verified telemetry delivery.

This was documentation-only research. No files were edited, dependencies installed, prototypes run, or clusters/backends accessed. No implementation-source inspection beyond published documentation was necessary. Capabilities are documented; integration behavior, packaging size, and performance remain unexercised.

## API clients and runtime choices

| Option | Suitable libraries and advantages | Cost and decision |
| --- | --- | --- |
| **Go** | `client-go` provides typed clients, discovery, and dynamic access; use typed built-ins and unstructured CRs. Its documented compatibility matrix makes version selection explicit. | Best packaging fit and direct OPA embedding. Kubernetes dependencies are substantial; pin compatible `client-go`, `api`, and `apimachinery` versions. [Client documentation](https://github.com/kubernetes/client-go) |
| **Python** | Official `kubernetes` client supports kubeconfig loading and publishes version compatibility guidance. Dictionaries suit heterogeneous evidence; independent Python check modules are straightforward. | Strong alternative for a Python-owning team. Requires a Python environment or bundled distribution; Rego through a separate executable adds another artifact. [Client documentation](https://github.com/kubernetes-client/python) |
| **TypeScript/Node.js** | Official `@kubernetes/client-node` supports Kubernetes access, with convenient JSON handling and shared report types. | Viable with strong TypeScript ownership. Runtime validation is still necessary. Its documented credential-cache collision across kubeconfigs needs explicit fleet isolation testing. [Client documentation](https://github.com/kubernetes-client/javascript) |

None eliminates collection planning, error classification, configuration parsing, or compatibility rules. Avoid shelling out to `kubectl` for routine collection: retain it for report verification commands.

For Go, use maintained [`go.yaml.in/yaml/v3`](https://pkg.go.dev/go.yaml.in/yaml/v3) for embedded configuration. Normalize parsed data to JSON-compatible values while preserving missing fields, nulls, booleans, strings, and numbers. Do not silently turn absent settings into false or zero.

## Collection contract

Collect an in-memory snapshot using discovery and bounded `get`/`list` requests. Record source, resource identity, API version, observation time, resource version, requested scope, pagination completeness, and sanitized errors. Reuse collected objects across checks; avoid per-rule network requests.

Keep collection outcome separate from finding value:

| Situation | Required interpretation |
| --- | --- |
| Successful complete lookup finds no expected object | `absent`, within the recorded scope |
| HTTP 403 | `access_denied`; dependent conclusions remain unknown |
| API unavailable or component mapping unsupported | `unsupported_api` or `unsupported_version` |
| Missing reference, ambiguous mapping, incomplete list, unresolved substitution | `insufficient_evidence`, with reason |
| Timeout or request failure | Collection error; preserve successful observations |
| Explicit supported disable setting | A disabled finding, supported by field evidence |

A 404 alone does not distinguish a missing object from an unavailable API. Discovery failure must itself remain visible. Lists across resource types are not an atomic cluster snapshot; report the collection interval.

Expose sanitized object fields and reusable structural helpers to rules. Keep kubeconfigs, tokens, authentication plugins, transport, retries, concurrency, and live queries exclusively in the source layer. Later in-cluster execution changes credential construction and orchestration, not Kubernetes rules.

## Rules evaluation

OPA can be embedded through its low-level Go `rego` API without a server or management plane. Rego supports structured documents and results; `opa test` supports isolated policy tests. Use a pinned Rego version and evaluate prepared queries over snapshots. [Embedding](https://www.openpolicyagent.org/docs/integration), [language](https://www.openpolicyagent.org/docs/policy-language), [testing](https://www.openpolicyagent.org/docs/policy-testing).

Recommend one rule module, metadata record, and fixture suite per check. Metadata declares required evidence and supported component mappings. This is a result/dependency contract, not a new rule language.

Rego’s main costs are another language, debugging unfamiliar joins, and careful handling of undefined results. An undefined result or evaluation error must never become “healthy.” Restrict available built-ins, excluding network access and other nondeterministic behavior; rules receive neither credentials nor live clients.

Two credible alternatives:

- **Ordinary language modules:** separate pure Go/Python/TypeScript functions with a common result interface. These are independently testable without hardcoding all checks into one core switch. Go additions require rebuilding; dynamically loaded modules execute trusted application code. Prefer this if the validation exercise shows that Rego mostly wraps host functions.
- **CEL:** supports typed expressions, lists, maps, field-presence tests, and bounded collection operations. It fits short predicates well. MON-050’s joins and evidence-rich outputs would require more surrounding code or long expressions. Its documented canonical Go implementation is now `cel.dev/cel-go`; the former Google repository is a compatibility wrapper. [CEL documentation](https://github.com/google/cel-go).

## Grounding in the catalog

For **MON-050**, preserve the whole chain:

1. Identify compatible backend configuration, including MON-021/024 selection semantics.
2. Resolve backend selection of ServiceMonitors and their namespaces.
3. Apply each ServiceMonitor’s namespace selection and label selector to Services.
4. Match endpoint `port` to the Service port name.
5. Follow Service `targetPort`, Pod selection, and EndpointSlice ports/conditions.

Do not collapse the two namespace-selection stages. Preserve omitted, null, and empty selectors according to the identified backend version. Prometheus Operator documents distinct selector semantics; VictoriaMetrics needs its own mapping. [Prometheus Operator API](https://prometheus-operator.dev/docs/api-reference/api/).

The source layer supplies objects and completeness. Shared helpers implement Kubernetes selector/port semantics. Rego joins these observations and emits individual failures or configured candidates, retaining path, scheme, relabeling, and sanitized TLS/Secret references. Endpoint readiness supports routing evidence only.

A denied Pod list can coexist with proven backend selection and Service-port consistency. Preserve those findings; mark the Pod-dependent portion unknown. See [monitoring-core.md](../telemetry-checks/2026-11-13/monitoring-core.md), MON-050.

For **TRC-009**, follow the actual workload arguments, volume mount, volume source, and ConfigMap key to `otel.yaml`. A familiar ConfigMap name is insufficient. Parse YAML into structured data, then resolve every declared receiver, processor, and exporter reference in `service.pipelines`. Defined components are not necessarily enabled; pipelines reference the enabled components. [Collector configuration](https://opentelemetry.io/docs/collector/configuration/).

Custom configuration overrides mode-derived assumptions. Unresolved environment/file providers remain insufficient evidence; do not resolve them using the collector machine’s environment. Checksums and Pod annotations support configuration provenance, not process acceptance. See [tracing.md](../telemetry-checks/2026-11-13/tracing.md), TRC-009.

## Steampipe family: credible reuse, conditional savings

Steampipe’s Kubernetes plugin supports configurable custom-resource tables, which matters for ServiceMonitor and backend CRs. Configure only required resources and `source_types = ["deployed"]`; exclude Helm and manifest sources. [Plugin configuration](https://github.com/turbot/steampipe-plugin-kubernetes).

Distinguish the family’s components:

- Steampipe CLI includes PostgreSQL locally.
- The plugin also offers a SQLite extension and a standalone database-free exporter.
- Powerpipe supplies SQL/HCL controls and benchmarks and can use several database engines independently of Steampipe. [Plugin distribution options](https://hub.steampipe.io/plugins/turbot/kubernetes), [Powerpipe documentation](https://powerpipe.io/docs).

Powerpipe genuinely saves control grouping and basic reporting work: benchmark execution supports HTML and JSON export. Its controls require `status`, `reason`, and `resource`, with optional dimensions. These are useful but do not directly define Fleet Manager’s arbitrary typed fields and linked evidence. [Export CLI](https://powerpipe.io/docs/reference/cli/benchmark), [control contract](https://powerpipe.io/docs/powerpipe-hcl/control).

SQL can express MON-050 joins, but selector semantics still need implementation. TRC-009 needs YAML preprocessing and mount resolution. Denied reads, partial pagination, custom-resource schema preservation, and credential sanitization need validation around the plugin. Native HTML’s offline completeness and evidence presentation were not exercised.

Choose this route if an existing SQL/Powerpipe team demonstrates both checks with less adaptation. Otherwise, plugin configuration, preprocessing, database/query tooling, and result conversion outweigh the reporting savings. Hosted Pipes, scheduling, Flowpipe orchestration, and Tailpipe log processing are unnecessary for this MVP.

## Extension boundary and output

Adding a rule on existing sanitized data costs a rule file, metadata, and fixtures. It needs no collector change or extra RBAC.

A new field omitted by sanitization requires a reviewed projection change. A new Kubernetes kind or namespace requires a collection-plan extension and potentially new RBAC. A new configuration syntax requires ordinary parser code. Authentication, version identification, pagination, redaction, and rendering remain ordinary code.

A future Prometheus, VictoriaLogs, tracing, or profiler integration adds a source adapter with explicit endpoint
configuration, credentials, timeouts, query windows, and response normalization. It emits separately namespaced
observations; new backend rules consume them. Existing Kubernetes rules and fixtures remain unchanged. Even a successful
backend query proves only the queried signal, identity, and interval.

Use versioned JSON containing typed fields, applicability, limitations, rule version, component mapping, evidence references, and verification commands. For example, this **simplified proposed fragment** preserves a partial result:

```json
{
  "checkId": "MON-050",
  "fields": {
    "servicePortMatched": {"type": "boolean", "value": true},
    "podPortMatched": {"type": "boolean", "value": null}
  },
  "limitations": [{"code": "access_denied", "resource": "pods"}],
  "evidenceRefs": ["service-port-1", "pods-read-1"]
}
```

Render self-contained HTML with [`html/template`](https://pkg.go.dev/html/template), embedded CSS, and optional local navigation JavaScript. No CDN, server, or runtime JSON fetch is needed. Reject incompatible schema majors explicitly.

Never serialize whole ConfigMaps or workloads by default. Allowlist evidence fields, sanitize URLs, retain Secret references without payloads, and escape text. Secret-key filtering after a read does not reduce Kubernetes permissions. The catalog’s LOG-008 and MON-060 require this distinction.

## Proposed validation exercise

Timebox an offline comparison of Go/Rego and the strongest alternative. Use synthetic fixtures and a local HTTP stub, without cluster credentials.

Acceptance criteria:

- MON-050 covers selector differences, cross-namespace selection, missing named ports, multiple endpoints, absent readiness, and denied reads.
- TRC-009 covers mount resolution, replacement configuration, dangling references, malformed YAML, and unresolved substitutions.
- Partial pagination and one failed cluster preserve all independent findings.
- A new existing-data rule requires no collector edits; a simulated backend adapter leaves Kubernetes results unchanged.
- Golden JSON preserves types and evidence; HTML opens offline and contains no injected credential sentinels or executable collected markup.
- Repeated fixture runs are deterministic apart from declared timestamps; unsupported versions remain explicit.
- Record build size, memory, runtime, authoring effort, and target-platform packaging. Set performance thresholds only after defining the PRD’s missing workload profile.

Keep Go/Rego if rules remain readable and independently maintainable. Prefer ordinary modules if most logic migrates into host helpers; prefer Powerpipe only if its measured reporting savings survive the evidence and partial-failure requirements.
