# Fleet Manager PRD

## 1. Executive Summary

### Problem statement

Monitoring, Logging, Tracing, and Profiling settings live in different places. Users cannot check their configuration
and observed status together when a signal is missing, and some installations have disabled or incorrectly working
observability components.

### Proposed solution

Fleet Manager gathers information about Qubership observability installations into one report. Phase 1 reads
configuration from outside the monitored clusters through the Kubernetes API to determine signal states and produces
a static HTML report. Users find signal states, collection evidence, limitations, and links to configured observability
tools in that report.
Full configuration browsing, telemetry data views, and centralized control follow in later phases.

Phase 1 has two milestones. The **MVP** reports on one cluster per run. It checks monitoring operator self-monitoring,
the metrics backend, ServiceMonitor wiring, installed log collectors, and the standard container log input. The
**Fleet** milestone adds many clusters in one report, interrupted and resumed runs, the other signals, and links to
observability tools. Acceptance criteria beyond the MVP are marked *Fleet*.

### Success criteria

| Dimension | Measurement | Target |
| --- | --- | --- |
| Report generation time | Elapsed time from starting collection to a usable HTML report | MVP: single-digit minutes per cluster. *Fleet*: tens of minutes for a large fleet; the validation scenario covers several hundred clusters. Workload, percentile, and pass threshold: TBD. |
| Coverage | Selected targets and supported signal checks represented in the report / selected targets and expected checks | Target and supported installation matrix: TBD. Failed and unsupported checks remain visible. |

## 2. User Experience & Functionality

### User personas and flow

Users generate an observability report and find information in it when investigating missing metrics, logs, traces,
or profiling data. An application engineer finds a workload's signal states in the report. A platform engineer
compares clusters and, when supported, VMs in the report.
Role boundaries and ownership are TBD.

Phase 1 flow: select authorized Kubernetes targets, generate the report, open the HTML, find the relevant clusters
and signals, compare their states and collection limitations, and follow the report's tool links as needed.

### US-1: Generate an observability report

As a platform engineer, I want to generate an HTML report for selected clusters so that I can review their
observability information in one place.

Acceptance criteria:

- The report generator accepts a local Kubernetes context, kubeconfig, or token; exact invocation is TBD.
- In Phase 1, the report generator collects from outside the monitored clusters through the Kubernetes API and produces static HTML.
- For supported standard cloud installations, a Kubernetes context or token for the selected cluster is sufficient
  to automatically discover installed observability components. Users do not need to provide component namespaces,
  resource names, or selectors.
- If insufficient permissions or ambiguous matches prevent discovery, the report explains the limitation and preserves
  the results it could collect.
- The HTML opens as a local file without a running application backend; it may use JavaScript for navigation.
- All user-facing text, including reports and executable messages, is in English.
- To build the report, the collector returns versioned JSON per cluster for a compatible HTML renderer. Schema details are TBD.
- Each selected cluster appears in the report with the collection outcome and observation time, including failures.
- *Fleet*: A failed cluster does not remove other clusters' results from the report or appear successfully collected.
- *Fleet*: After an interruption, the user can open an interim report covering every selected cluster. It shows saved
  outcomes and distinguishes clusters where collection was interrupted from those where it never started.
- *Fleet*: The user can resume the same run. Collection continues for unfinished clusters, preserves completed results
  and their observation times, and lists each selected cluster once.
- *Fleet*: Report generation time is measured against the timing targets using the fleet profile described in section 4.

### US-2: Find a signal's state in the report

As an application engineer, I want to find a signal's state for a selected cluster or workload in the generated report
so that I can decide where to continue investigating missing data.

Acceptance criteria:

- The report lets the user find Monitoring and Logging states for the selected cluster and supported installation variant; *Fleet*: Tracing and Profiling states too.
- For each result, the report shows its check ID, value, Kubernetes resource and field, observation time, and verification details from the check catalog.
- The report separates configuration evidence from observed workload conditions and proof of signal delivery.
- The report displays missing permissions, unsupported versions, failed requests, and inconclusive evidence as collection limitations, rather than disabled or healthy states.
- When collection uses only the Kubernetes API, the report does not claim that metrics, logs, traces, or profiles reach their final destination.

### US-3: Compare installations in the report

As a platform engineer, I want to compare signal states across selected installations in the generated report
so that I can find differences without checking each tool separately.

This story belongs to the *Fleet* milestone as a whole.

Acceptance criteria:

- One report associates each signal state with its cluster and the relevant workload or namespace when available.
- A combined report groups per-cluster JSON results under a cluster hierarchy.
- For a selected check and finding value, the fleet summary lists affected clusters and counts distinct affected
  services where applicable. It also identifies clusters with insufficient evidence or no evaluation for that check.
  The user can open the corresponding cluster or service to inspect the evidence and collection limitations.
- In the report, a reader can distinguish an explicit disabled setting from a collection limitation without relying only on color.
- The report identifies its collection interval so that readers can judge the age of a saved artifact.
- Displaying VMs in the report is a project goal, with the collection method and delivery phase TBD.

### US-4: Find a link to service logs in the report

As an application engineer, I want to find a VictoriaLogs link for the selected service in the report
so that I can continue investigating its logs with the relevant filters already populated.

This story belongs to the *Fleet* milestone as a whole.

Acceptance criteria:

- The service's section in the report shows the logging state and collection limitations.
- The same section provides a VictoriaLogs link when its endpoint and supported context mapping are known.
- The link from the report opens VictoriaLogs with the supported filters for the selected cluster, namespace, and service.
- If the endpoint is missing or ambiguous, or the context cannot be mapped to supported filters, the report explains
  the limitation instead of constructing a guessed link.

#### Navigation from the report to observability tools

The report provides links to configured tools for viewing metrics, logs, traces, and profiles. Navigation is available
for VictoriaLogs and the other observability tools supported by an installation.

- Each link in the report identifies the destination tool and the signal it displays.
- Links from the report carry the selected cluster, namespace, service, and signal context where the destination supports it.
- If a destination cannot accept part of the context, the report identifies which filters the user must set manually.
- Missing or ambiguous endpoints produce an explanation; the report does not invent destinations or search parameters.
- Each tool applies its own access controls. The generated HTML and navigation URLs contain no credentials or access tokens.

### Non-goals for Phase 1

- Deep troubleshooting or root-cause diagnosis.
- Anomaly detection and alerting.
- Configuration changes, overrides, or centralized control.
- Full configuration browsing and counts of collected telemetry, which belong to Phase 2. Settings and verification details for individual checks are part of the MVP.
- Proof of successful delivery through every observability component, unless the available evidence establishes it.
- A mandatory hosted UI, database, or recurring scheduler.
- Optional collection filters before a concrete need is established.

## 3. Concrete report checks

The report groups checks under the four signals, Monitoring, Logging, Profiling, and Tracing, and under Applications.
Each signal starts with a Health group for the readiness of its workloads. Profiling has separate groups for the
Qubership profiler and eBPF tools. Monitoring continues with the Logging Operator's own metrics, followed by the
monitoring components and bundled exporters. Applications holds how applications and infrastructure components expose
their telemetry: scrape wiring, the exporters of infrastructure components, and the tracing and profiling settings of
applications.

The [check catalog](../research/telemetry-checks/2026-11-13/catalog.md) contains the concrete criteria tables.
Each criterion specifies:

- A stable check ID, repository, inspected revision, chart path, and exact Helm key or application setting.
- The Kubernetes resources and fields that expose the rendered setting, including selectors, ports, and references.
- Its section, group, and row label in the report.
- Its value type and allowed values, such as a boolean, enum, text, number, duration, link, or list.
- The rule for calculating the result and the conditions that prevent a conclusion.
- A link to the original implementation and a read-only `kubectl` command for checking the selected cluster.

| Report section | Checks | Detailed criteria |
| --- | --- | --- |
| Monitoring, Logging, Profiling, Tracing / Health | Readiness of the signal's workloads | — |
| Monitoring / Operators and exporters | Logging Operator metrics; monitoring backends; scrape selection; cluster and bundled exporters | [Monitoring core](../research/telemetry-checks/2026-11-13/monitoring-core.md#criteria-table) |
| Logging | Collector installation; standard and custom inputs; path exclusions; system and audit sources; configured destinations; active configuration references | [Logging](../research/telemetry-checks/2026-11-13/logging.md#criteria-table) |
| Profiling / Qubership profiler | Profiler agents and backends; configuration and destination mapping | [Profiling](../research/telemetry-checks/2026-11-13/profiling.md) |
| Profiling / eBPF | Separate identification and configuration checks for supported tools, including Alloy and Beyla; distinguish profiling from metrics and tracing | [eBPF coverage and gaps](../research/telemetry-checks/2026-11-13/profiling.md) |
| Tracing | Destinations; propagation; OTeC and Jaeger configuration | [Tracing](../research/telemetry-checks/2026-11-13/tracing.md) |
| Applications / Metrics | Application ServiceMonitor, PodMonitor, and Probe wiring | [Monitoring core](../research/telemetry-checks/2026-11-13/monitoring-core.md#criteria-table) |
| Applications / Infrastructure components | PostgreSQL, Kafka, Redis, RabbitMQ, Cassandra, MongoDB, Consul, ZooKeeper, ClickHouse, and OpenSearch metrics and scrape configuration | [Infrastructure monitoring](../research/telemetry-checks/2026-11-13/infrastructure-monitoring.md) |
| Applications / Tracing | Application switches and instrumentation; sampling; the trace path through the tracing proxy | [Tracing](../research/telemetry-checks/2026-11-13/tracing.md) |
| Applications / Profiling | Application instrumentation and switches; the profiler destination | [Profiling](../research/telemetry-checks/2026-11-13/profiling.md) |

Each result in the report opens verification details: what was checked, the observed value, the relevant resource and
field, the rule used, the original source link, and a command populated with that cluster's resource context.
Enumerated values describe findings; a dropdown used to filter them does not change cluster settings.
Missing access, inconclusive evidence, and an unidentified version where the check depends on it remain visible as
limitations.

These are configuration checks for the first MVP. Kubernetes workload conditions appear separately from the configuration
results. The catalog does not establish that telemetry reaches a backend. Alloy/Beyla entries identify external reference
checks until a Qubership deployment mapping is verified; they do not establish support for an installation.

## 4. Technical Specifications

### Architecture overview

- Authorized read access to the Kubernetes API.
- A reusable data collection module.
- Versioned JSON results for each cluster.
- A static HTML renderer compatible with the JSON schema and version.

The collection module supports execution inside or outside a cluster. In the first MVP, it runs outside the monitored
clusters and reads the Kubernetes API without installing the collector in those clusters. Orchestration stays separate
from collection. The first MVP may run once without a scheduler.

Running the collector inside a cluster, serving generated files from a cluster, and periodically regenerating reports
remain options for later phases.

The interface, reports, and user-facing messages use English only.
Programming language, packaging, operating systems, Kubernetes versions, and JSON schema are TBD.

### Kubernetes configuration and report fields

Configuration changes go through the owning Helm chart and GitOps repository. The MVP collector reads their rendered
Kubernetes resources. It does not read GitOps repositories at runtime or assume that the original Helm values can be
recovered from a cluster. The check catalog maps chart controls to the resources and fields used in the report.
The collector discovers installed components through read-only Kubernetes API calls. Maintain the discovery rules for
supported installations in the [check catalog](../research/telemetry-checks/2026-11-13/catalog.md).

For monitoring, the report shows exporter installation, monitor configuration, backend selection, and Service/Pod port
wiring as separate findings. For logging, tracing, and profiling, it shows the corresponding source, instrumentation,
collector, and destination settings. A cluster-wide collector does not establish that every application uses it.

Tool links use configured endpoints and the supported mapping of cluster, namespace, and service to navigation
parameters. Building these links does not require querying the tools' data APIs.

### Security

Collection requires authorized cluster access. Safeguards:

- Use read-only access with the minimum resource and namespace permissions needed by the supported checks.
- Keep kubeconfig contents, tokens, and secret values out of HTML and diagnostic output.
- Define an allowlist for displayed configuration fields before adding Phase 2 configuration views.
- Escape collected text when rendering HTML and validate generated links.
- Treat saved reports as infrastructure information; agree on recipients, storage, and retention before sharing them.

Credential input and storage behavior, RBAC instructions, report sensitivity, and any compliance obligations are TBD.

### Validation approach

Validation compares the report with manually verified installations and captured Kubernetes responses.
Verify automatic discovery on a supported standard cloud with a Kubernetes context and with a token. Provide no
component locations in either case. Cover insufficient permissions and ambiguous matches.
User scenarios verify report generation, finding a signal's state, comparing clusters, and following links from the report.
Cases cover each signal, explicit enable/disable settings, conflicting evidence, missing resources, unsupported
variants, denied access, failed requests, and partial fleet failure. Check generated HTML for credential disclosure.
Navigation checks cover context filters, configured tool endpoints, unsupported mappings, and credential-free URLs.

For the *Fleet* milestone, run a validation scenario with several hundred clusters. Record namespace and resource counts per cluster, API latency, permissions
and concurrency. Measure collection time, HTML generation time and time to open a usable fleet summary separately.
Interrupt collection after some results are saved. Verify the interim report accounts for every target, then resume
and verify that saved results are preserved and each cluster appears once. Compare the fleet summary for a selected
check with the expected affected services and clusters, including clusters with incomplete coverage.
Document which measurements use synthetic data and which use live clusters. Agree on workloads, percentiles and
pass thresholds before using timing results as release criteria.

## 5. Risks & Roadmap

### Phased rollout

| Phase | Outcome | Decisions before delivery |
| --- | --- | --- |
| Phase 1 / MVP | One cluster per run, collected from outside through the Kubernetes API; three Monitoring and two Logging checks; static HTML report | Supported installations, state rules, and RBAC |
| Phase 1 / Fleet | Many clusters in one report with a fleet summary; interrupted and resumed runs; Tracing and Profiling checks; context links to observability tools | Target selection, tool endpoints and context mappings, and performance profile |
| Phase 2 / v1.1 | Detailed configuration, data presence and counts in the report; tool APIs may be needed | API access, count definitions and time windows, field redaction, and credentials |
| Phase 3 / v2.0 | Centralized control across installations | Ownership, authorization, conflicts, change review, and recovery from failed changes |

These version labels describe planning phases, not release commitments. Schedule, team capacity, and budget are TBD.
VM support still needs a collection method and delivery phase. Phase 3 needs a separate design: a static report cannot
provide control, although the collector may verify its results.

### Risks and open decisions

| Risk or gap | Consequence | Required next decision or validation |
| --- | --- | --- |
| Check coverage and JSON schema need validation | Source mappings may not match installed versions, and renderer compatibility is unverified | Validate the catalog against selected installations and define the JSON result contract |
| Configuration differs from delivered data | A report could give false reassurance | Review state rules and display evidence limits |
| Version and deployment differences | A valid installation could be misclassified | Agree on the support matrix and verified examples |
| Access restrictions and fleet API load | Reports may be incomplete or miss the time ranges | Define RBAC, partial-result behavior, API load limits, and the performance profile |
| Collector placement after MVP | Network access and credential exposure differ | Evaluate in-cluster and external placement for later phases based on access paths and operational needs |
| Application-owned monitoring resources | Future central changes may conflict with application ownership | Define ownership and control boundaries before Phase 3 |
