# Fleet Manager task definition

Meeting of November 6, 2026. The participants agreed to start with a prototype that reads one cluster's Kubernetes API,
produces JSON, and renders the result as a static HTML report. Data collection is kept separate from scheduling and
deployment. Changing configuration centrally is a later, separate phase. The next step was to describe the checks one
by one and give the task definition to an agent to build the prototype.

## 1. Next steps

- Write a check catalog: for each check, the action that checks it and the expected result. Start with one signal,
  such as Monitoring.
- Combine the catalog and these notes into one task definition, effectively a PRD, for an agent to work from.
- Build the prototype, review the result together, and demonstrate it on a small set of real clusters rather than the
  whole fleet.

## 2. Problem and phases

### 2.1 What is missing

There is no single place to see which observability signals are enabled in a cluster. The information is spread over
metric targets, log collector configuration, tracing settings, and profiler settings. Log collector configuration can
sit in a Secret that the person investigating cannot read. Missing data in a backend does not say which part of the
pipeline failed.

### 2.2 Users and scenarios

- An engineer gets a cluster and cannot see a whole class of data: metrics, logs, or traces. The report should show
  whether collection is enabled, across the four signals, by namespace or service.
- An engineer cannot find one service's logs. The first phase shows how collection is configured; a later phase can add
  links to the logs with a prepared filter.
- A platform team needs a report over many clusters with a way to open one cluster. An application team needs to check
  only its own cluster, with the access it already has. Both use the same checks with a different scope.

### 2.3 Phases

| Phase | Scope | Boundary |
| --- | --- | --- |
| 1. Configuration | Current settings and enabled signals, read from the Kubernetes API | Work starts here |
| 2. Data | Whether data arrives and how much, for example which services sent traces recently | Needs the APIs of the storage and processing tools, and access to them |
| 3. Management | Changing configuration centrally: in one cluster, for one setting across clusters, or across VMs | A separate system, later; the checks of phases 1 and 2 can verify what it changes |

Complex troubleshooting, such as finding out whether an application embeds a telemetry SDK and why its tracing setting
differs from the expected one, is deferred. Anomaly detection and alerting are outside the report's purpose.

### 2.4 What can be checked for each signal

These are the sources discussed, not a finished catalog.

| Signal | Sources | Limitation |
| --- | --- | --- |
| Metrics | Monitoring configuration, ServiceMonitor and PodMonitor resources, the exporters the monitoring stack installs | ServiceMonitor and PodMonitor resources belong to the applications, and a direct change to them can be overwritten by the next deployment |
| Logs | Fluent Bit configuration, including exclusions of the standard pod log paths | Configuration can be in a ConfigMap or a Secret. Simple exclusions are feasible to check; arbitrary filters are not. Whether logs actually arrive is a phase 2 check |
| Tracing | Enablement settings on pods and deployments; separately, whether a service appears in the tracing backend | The two belong to different phases |
| Profiler | Whether it is enabled | No criterion or method was defined; the profiler is expected to be a hard case for the catalog |

## 3. First prototype structure

### 3.1 Report

The output is a static HTML file that opens in a browser. It may use JavaScript, for example to collapse details. It
shows one or more clusters with expandable details. It can be downloaded, served from an endpoint, or embedded in
another system; no host was chosen. The prototype depends on no particular portal, because none of the portals
considered had a ready place for observability status.

### 3.2 Collector, JSON, and presentation

The collector reads one cluster's Kubernetes API and returns JSON. The HTML report renders that JSON, and the two
formats are versioned together. The same collector works inside or outside the cluster, so moving it does not require
rewriting checks. Scheduling, scanning many clusters, and run frequency are separate from the collector; the first
prototype may have no scheduler.

A report over many clusters needs the same JSON for each cluster and one more level in the HTML template. That level is
built-in from the start, so results from several clusters can later be combined into one page. VMs remain part of the
direction, with other data sources; work starts with Kubernetes.

### 3.3 Execution and inputs

The prototype is a program that a user runs locally against a cluster they can reach, and that produces HTML. JSON
stays the collector's intermediate format. Node, Python, and TypeScript were named as examples; no language was chosen.
The input is a local kubeconfig; a context and a token were also mentioned. Filters for selecting checks are left out
of the first phase.

### 3.4 Access and scale

The user scenario assumes read access to the Kubernetes API; the exact permissions were not defined. Central access to
many clusters looks feasible, but where the credentials for it would come from was not established. A periodic scan of the fleet was discussed without an agreed
interval.

## 4. Alternatives discussed

### 4.1 An agent in every cluster or an external collector

An agent inside each cluster or VM could reach services directly, but rolling out a new component across the fleet
takes long. An external collector is limited to the Kubernetes API and endpoints reachable from outside. The first
implementation reads only the Kubernetes API, so it does not have to choose; the external option comes first because it
installs nothing in the cluster. A static page inside a cluster (a periodic Job writing JSON and HTML, served by a web
server) was noted as a later hosting option.

### 4.2 HTML report or service interface

One view was that the result should be a portable HTML file; the other, that a service interface is needed from the
start for later integration. They agreed to separate the user-facing format from how the result is served: the first
artifact is a local report, and the collector can be exposed through an endpoint later.

### 4.3 What "collecting" means

A short list of states (collecting, error, not collecting) was proposed, and the counter-view was that each state needs
an agreed observation for each signal first. They agreed to describe the checks in advance as design input.

### 4.4 Central management

Remote configuration combined with pipelines was discussed, with Grafana Alloy and OpAMP as examples. No mechanism was
chosen. Managing only OpenTelemetry collectors does not cover the full set of observability components.

## 5. Open questions

1. **Status semantics.** Which objects and fields establish each signal's state, and how the report tells apart
   "enabled in configuration", "not enabled", "the check failed", and data actually arriving. Tracing and the profiler
   are the hard cases.
2. **Sources and permissions.** Which checks can rely on the Kubernetes API alone, which need direct service access, and
   what permissions the checks need on ConfigMaps, Secrets, workloads, and other objects.
3. **JSON and the fleet report.** The result schema for one cluster, version compatibility between JSON and HTML, and how
   several clusters are combined. The format for VMs is open.
4. **Hosting and scheduling.** Where the fleet report lives, who runs the fleet scan, and how often.
5. **Configuration changes.** How a future management system works with GitOps, with the applications that own their
   monitors, and with the separate monitoring installation. Outside the first prototype.
