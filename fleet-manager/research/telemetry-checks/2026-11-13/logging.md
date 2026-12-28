# Logging telemetry checks

Repository: `Netcracker/qubership-logging-operator`. Current default-branch commit verified on November 13, 2026: `09bcea09ceb7a2421cd444dc45503ab6239541cc`.

Runtime access is Kubernetes API only. All report values are read-only. Enums describe result values, not controls that change the cluster. Missing access or an unsupported version produces an explicit limitation, not an inferred disabled state.

Replace every angle-bracket placeholder before running a command. Empty JSONPath output is missing evidence, not `false`.
Commands that inspect the LoggingService show declared settings. They do not establish that a current workload mounted
the expected generated configuration. Use LOG-008 to follow the actual volume and mount. When configuration contents
cannot be inspected without exposing credentials, report that part as Unknown. Secret commands below print metadata
and key names only; they still require permission to get the Secret resource.

The default chart was rendered offline: LoggingService `logging` contains FluentD with `containerLogging: true`, no FluentBit section, and CloudEventsReader enabled. Repository source and rendered manifests were inspected; no live cluster commands were run.

## Criteria table

| ID | Repository / chart control (default) | Report group and row | Type / values | Kubernetes evidence | Verification |
| --- | --- | --- | --- | --- | --- |
| LOG-001 | `Netcracker/qubership-logging-operator`; `fluentd.install=true; fluentbit.install=false; fluentbit.aggregator.install=false` | Logging / Cluster / Installed collectors | `list<text>`: FluentD; FluentBit; FluentBit HA; none; unknown | `LoggingService.spec.fluentd, .fluentbit, .fluentbit.aggregator.install` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L675); [kubectl and rule](#log-001) |
| LOG-002 | `Netcracker/qubership-logging-operator`; `fluentd.containerLogging=true; fluentbit.containerLogging=true` | Logging / Cluster / Standard container log input | `enum`: Configured; Not configured; Unknown | `LoggingService.spec.{fluentd,fluentbit}.containerLogging; mounted input configuration` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L778); [kubectl and rule](#log-002) |
| LOG-003 | `Netcracker/qubership-logging-operator`; `fluentd.excludePath=[]; fluentbit.excludePath=""` | Logging / Namespace / Service / Excluded log paths | `list<text>`: Path patterns and matched pod/container references; Unknown when unreadable | `LoggingService.spec.{fluentd,fluentbit}.excludePath; mounted tail input Exclude_Path/exclude_path` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L763); [kubectl and rule](#log-003) |
| LOG-004 | `Netcracker/qubership-logging-operator`; `fluentbit.selfLogging=false` | Logging / Collectors / Collector own logs | `enum`: Included; Excluded; Unknown | `LoggingService.spec.fluentbit.selfLogging; generated Exclude_Path` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L1115); [kubectl and rule](#log-004) |
| LOG-005 | `Netcracker/qubership-logging-operator`; `fluentd/fluentbit.{systemLogging,systemAuditLogging,kubeAuditLogging,kubeApiserverAuditLogging}=true; systemLogType default varlogmessages` | Logging / Cluster / System and audit log sources | `map<enum>`: Each source: Configured; Not configured; Unknown | `LoggingService.spec.{fluentd,fluentbit} source booleans; active configuration includes` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L770); [kubectl and rule](#log-005) |
| LOG-006 | `Netcracker/qubership-logging-operator`; `fluentd/fluentbit.{customInputConf,customFilterConf,customOutputConf}; fluentbit.customLuaScriptConf; fluentbit.aggregator.{customFilterConf,customOutputConf,customLuaScriptConf}; empty by default` | Logging / Collector / Custom pipeline rules | `map<boolean>`: Custom input/filter/output/Lua present or absent; Unknown when unreadable | `LoggingService custom fields; mounted filter-custom.conf/input-custom.conf/output-custom.conf and script keys` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L750); [kubectl and rule](#log-006) |
| LOG-007 | `Netcracker/qubership-logging-operator`; `fluentd/fluentbit.graylogOutput=true when unset; output.loki.enabled=false; output.http.enabled=false; fluentbit.output.otel.enabled=false; HA output keys under fluentbit.aggregator` | Logging / Collector / Configured destinations | `list<object>`: Destination kind; enabled setting; redacted host/port; HA stage; Unknown | `LoggingService.spec component output fields; mounted output includes` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L1440); [kubectl and rule](#log-007) |
| LOG-008 | `Netcracker/qubership-logging-operator`; `fluentd.install; fluentbit.install; fluentbit.aggregator.install` | Logging / Collector / Configuration evidence | `enum + resource reference`: Secret; ConfigMap; Missing; Access denied; Unknown | `Workload volume source and mount; current Secret/ConfigMap keys` | [Helm/source](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/values.yaml#L1597); [kubectl and rule](#log-008) |

## LOG-001

Collector installation. Chart install flags gate whole CR sections. Report every configured collector, because FluentD and FluentBit are not mutually exclusive. Check the matching DaemonSet/StatefulSet separately before calling the collector deployed. An absent section means not configured by this LoggingService, not that every logging agent in the cluster is disabled.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd.install=true; fluentbit.install=false; fluentbit.aggregator.install=false`.

Report: `Logging / Cluster / Installed collectors`. Type: `list<text>`. Values: FluentD; FluentBit; FluentBit HA; none; unknown.

Kubernetes evidence: `LoggingService.spec.fluentd, .fluentbit, .fluentbit.aggregator.install`.

Manual verification (replace placeholders with the report context):

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='{.spec.fluentd.dockerImage}{"\n"}{.spec.fluentbit.dockerImage}{"\n"}{.spec.fluentbit.aggregator.install}{"\n"}'
kubectl --context <context> -n <namespace> get daemonset <collector-daemonset> -o jsonpath='{.metadata.ownerReferences}{"\n"}{.spec.template.spec.containers[*].image}{"\n"}{.status.desiredNumberScheduled}{" "}{.status.numberReady}{"\n"}'
kubectl --context <context> -n <namespace> get statefulset <aggregator-statefulset> -o jsonpath='{.metadata.ownerReferences}{"\n"}{.spec.template.spec.containers[*].image}{"\n"}{.spec.replicas}{" "}{.status.readyReplicas}{"\n"}'
```

Use the StatefulSet command only for HA mode. Workload presence and replica counts are separate from the declared
collector list and do not prove log collection or delivery.

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:291-325](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L291-L325).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:523-557](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L523-L557).
- [internal/controllers/fluentbit/reconciler.go:35-64](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/reconciler.go#L35-L64).

## LOG-002

Standard container log input. Evaluate only installed collectors from LOG-001. The boolean controls the standard tail input, not custom inputs or whether the application writes stdout/stderr. Confirm that the active mounted configuration includes its container input. Do not say that all application logging is disabled when only this standard input is off.

The command below verifies the CR setting only. Resolving the active input also needs the effective container runtime
and the mounted main configuration from LOG-008. Fluent Bit's standard input is included only for `containerd`, `cri-o`,
or `docker`; an unsupported runtime must not produce Configured from `containerLogging=true` alone.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd.containerLogging=true; fluentbit.containerLogging=true`.

Report: `Logging / Cluster / Standard container log input`. Type: `enum`. Values: Configured; Not configured; Unknown.

Kubernetes evidence: `LoggingService.spec.{fluentd,fluentbit}.containerLogging; mounted input configuration`.

Manual verification (replace placeholders with the report context):

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='{.spec.fluentd.containerLogging}{"\n"}{.spec.fluentbit.containerLogging}{"\n"}'
```

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:312-325](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L312-L325).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:544-557](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L544-L557).
- [internal/controllers/fluentbit/fluentbit.configmap/conf.d/inputs/input-containerd.conf:2-10](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/fluentbit.configmap/conf.d/inputs/input-containerd.conf#L2-L10).
- [internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf:44-51](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf#L44-L51).
- [internal/controllers/fluentd/fluentd.configmap/conf.d/inputs/input-k8s-container.conf:1-10](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentd/fluentd.configmap/conf.d/inputs/input-k8s-container.conf#L1-L10).

## LOG-003

Container path exclusions. Map pod and container metadata to the runtime-specific log path before matching an exclusion. FluentD uses a list and FluentBit a comma-separated pattern string; they are not interchangeable regular expression syntax. Also include implicit FluentBit self-exclusions from LOG-004. No-match means no known path exclusion, not proof that later filters retain every record.

The CR command gives declared user exclusions. The pod and node commands supply the metadata needed to construct
candidate paths. They do not inspect the mounted tail configuration; use LOG-008 and retain Unknown for configuration
drift or unreadable keys. A namespace/service match needs the application's actual pod selector, not a guessed label.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd.excludePath=[]; fluentbit.excludePath=""`.

Report: `Logging / Namespace / Service / Excluded log paths`. Type: `list<text>`. Values: Path patterns and matched pod/container references; Unknown when unreadable.

Kubernetes evidence: `LoggingService.spec.{fluentd,fluentbit}.excludePath; mounted tail input Exclude_Path/exclude_path`.

Manual verification (replace placeholders with the report context):

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='{.spec.fluentd.excludePath}{"\n"}{.spec.fluentbit.excludePath}{"\n"}'
kubectl --context <context> -n <application-namespace> get pods -l '<application-pod-selector>' -o custom-columns='POD:.metadata.name,UID:.metadata.uid,NODE:.spec.nodeName,CONTAINERS:.spec.containers[*].name,CONTAINER_IDS:.status.containerStatuses[*].containerID'
kubectl --context <context> get node <node> -o jsonpath='{.status.nodeInfo.containerRuntimeVersion}{"\n"}'
```

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:313-315](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L313-L315).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:544-547](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L544-L547).
- [api/v1/loggingservice_types.go:971-992](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/api/v1/loggingservice_types.go#L971-L992).
- [internal/controllers/fluentd/fluentd.configmap/conf.d/inputs/input-k8s-container.conf:1-10](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentd/fluentd.configmap/conf.d/inputs/input-k8s-container.conf#L1-L10).

## LOG-004

Collector own logs. For `containerd`, `cri-o`, and `docker`, selfLogging=false adds the standalone FluentBit pod path,
or both HA forwarder/aggregator paths, to exclusions. selfLogging=true only removes the automatic exclusions. Included
means eligible for the standard container input: it also requires LOG-002 to be Configured and the relevant paths to
remain outside LOG-003 exclusions. Custom filters or Lua whose effects have not been established require Unknown for
their effect on these logs. This result does not establish that records reached a destination.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentbit.selfLogging=false`.

Report: `Logging / Collectors / Collector own logs`. Type: `enum`. Values: Included; Excluded; Unknown.

Kubernetes evidence: `LoggingService.spec.fluentbit.selfLogging; generated Exclude_Path`.

Manual verification (replace placeholders with the report context):

```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='{.spec.fluentbit.selfLogging}{"\n"}{.spec.fluentbit.containerLogging}{"\n"}{.spec.fluentbit.excludePath}{"\n"}{.spec.containerRuntimeType}{"\n"}{.spec.fluentbit.aggregator.install}{"\n"}'
```

An empty `containerRuntimeType` can mean operator discovery, rather than an unsupported runtime. Use the pod/node
checks in LOG-003 and the mounted input in LOG-008. This command alone cannot confirm generated self-exclusions.

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:544-547](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L544-L547).
- [api/v1/loggingservice_types.go:971-992](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/api/v1/loggingservice_types.go#L971-L992).

## LOG-005

System and audit sources. Show each source separately and apply the collector-installation gate. A configured systemd/file input does not prove the host path exists, audit logging is enabled in the control plane, or records arrive at the destination.

Use the effective `systemLogType` when deciding which system input is configured. The command shows CR settings only;
active include validation still requires LOG-008. An unrecognized systemLogType does not select a standard system
input merely because systemLogging is true.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd/fluentbit.{systemLogging,systemAuditLogging,kubeAuditLogging,kubeApiserverAuditLogging}=true; systemLogType default varlogmessages`.

Report: `Logging / Cluster / System and audit log sources`. Type: `map<enum>`. Values: Each source: Configured; Not configured; Unknown.

Kubernetes evidence: `LoggingService.spec.{fluentd,fluentbit} source booleans; active configuration includes`.

Manual verification (replace placeholders with the report context):

<!-- markdownlint-disable MD013 -->
```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='fluentd: system={.spec.fluentd.systemLogging} type={.spec.fluentd.systemLogType} systemAudit={.spec.fluentd.systemAuditLogging} kubeAudit={.spec.fluentd.kubeAuditLogging} apiserverAudit={.spec.fluentd.kubeApiserverAuditLogging}{"\n"}fluentbit: system={.spec.fluentbit.systemLogging} type={.spec.fluentbit.systemLogType} systemAudit={.spec.fluentbit.systemAuditLogging} kubeAudit={.spec.fluentbit.kubeAuditLogging} apiserverAudit={.spec.fluentbit.kubeApiserverAuditLogging}{"\n"}'
```
<!-- markdownlint-enable MD013 -->

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:312-325](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L312-L325).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:548-557](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L548-L557).
- [internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf:53-79](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf#L53-L79).

## LOG-006

Custom pipeline rules. Record presence and the resource/key reference. Arbitrary custom filters and Lua can change or drop records; do not claim service logs are enabled solely from containerLogging=true. The first pass identifies these controls; it does not execute or fully interpret arbitrary user code, and it does not publish raw configuration that may contain secrets.

Apply the mode gate to each field. Standalone Fluent Bit consumes its input/filter/output/Lua fields. The HA forwarder
consumes the top-level input/filter/Lua fields and always includes its forward output; top-level customOutputConf is
not used in that mode. The HA aggregator consumes its own filter/output/Lua fields. The Lua map can overwrite generated
configuration keys through `maps.Copy`, so record its key names and leave affected input/output conclusions Unknown
until the mounted configuration has been checked.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd/fluentbit.{customInputConf,customFilterConf,customOutputConf}; fluentbit.customLuaScriptConf; fluentbit.aggregator.{customFilterConf,customOutputConf,customLuaScriptConf}; empty by default`.

Report: `Logging / Collector / Custom pipeline rules`. Type: `map<boolean>`. Values: Custom input/filter/output/Lua present or absent; Unknown when unreadable.

Kubernetes evidence: `LoggingService custom fields; mounted filter-custom.conf/input-custom.conf/output-custom.conf and script keys`.

Manual verification (replace placeholders with the report context):

<!-- markdownlint-disable MD013 -->
```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o go-template='{{range $name, $collector := .spec}}{{if or (eq $name "fluentd") (eq $name "fluentbit")}}{{printf "%s: " $name}}input={{if $collector.customInputConf}}present{{else}}absent{{end}} filter={{if $collector.customFilterConf}}present{{else}}absent{{end}} output={{if $collector.customOutputConf}}present{{else}}absent{{end}}{{if eq $name "fluentbit"}} LuaKeys={{range $key, $value := $collector.customLuaScriptConf}}{{printf "%s " $key}}{{end}}{{end}}{{"\n"}}{{if $collector.aggregator}}{{if $collector.aggregator.install}}HA forwarder: top-level custom output is not applied{{"\n"}}HA aggregator: filter={{if $collector.aggregator.customFilterConf}}present{{else}}absent{{end}} output={{if $collector.aggregator.customOutputConf}}present{{else}}absent{{end}} LuaKeys={{range $key, $value := $collector.aggregator.customLuaScriptConf}}{{printf "%s " $key}}{{end}}{{"\n"}}{{end}}{{end}}{{end}}{{end}}'
```
<!-- markdownlint-enable MD013 -->

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:408-413](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L408-L413).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:655-662](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L655-L662).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:875-881](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L875-L881).
- [internal/controllers/fluentbit/manifest.go:49-66](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/manifest.go#L49-L66).
- [internal/controllers/fluentbit-forwarder-aggregator/manifest.go:44-56](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit-forwarder-aggregator/manifest.go#L44-L56).
- [internal/controllers/fluentbit-forwarder-aggregator/forwarder.configmap/conf.d/fluent-bit.conf:90-94](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit-forwarder-aggregator/forwarder.configmap/conf.d/fluent-bit.conf#L90-L94).

## LOG-007

Configured log destinations. Show outputs for every installed collector, not only FluentBit. In HA mode the forwarder sends to the aggregator and its output settings must be inspected. An HTTP ingest endpoint is not automatically a VictoriaLogs UI address. Build navigation links from a verified UI mapping; no backend data API is queried. Exclude credentials and credential-bearing URI parts.

The commands cover destination enable flags, ports, HTTP/OTel routing settings, and the HA stage. Missing component
fields produce empty values, not false. They deliberately omit hosts and raw configuration because those values can
contain credential-bearing URIs. The report's host/port inventory needs a separately sanitized read of the relevant
fields and comparison with the active mounted output configuration. FluentD HTTP and Loki outputs, and Fluent Bit Loki, have no separate CR port field; inspect their sanitized host/URL representation rather than querying a nonexistent port property. Custom outputs remain opaque.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd/fluentbit.graylogOutput=true when unset; output.loki.enabled=false; output.http.enabled=false; fluentbit.output.otel.enabled=false; HA output keys under fluentbit.aggregator`.

Report: `Logging / Collector / Configured destinations`. Type: `list<object>`. Values: Destination kind; enabled setting; redacted host/port; HA stage; Unknown.

Kubernetes evidence: `LoggingService.spec component output fields; mounted output includes`.

Manual verification (replace placeholders with the report context):

<!-- markdownlint-disable MD013 -->
```bash
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='fluentd: graylog={.spec.fluentd.graylogOutput} graylogPort={.spec.fluentd.graylogPort} graylogProtocol={.spec.fluentd.graylogProtocol} loki={.spec.fluentd.output.loki.enabled} http={.spec.fluentd.output.http.enabled} httpRouting={.spec.fluentd.output.http.routing.enabled}{"\n"}'
kubectl --context <context> -n <namespace> get loggingservices.logging.netcracker.com <logging-service> -o jsonpath='fluentbit: graylog={.spec.fluentbit.graylogOutput} graylogPort={.spec.fluentbit.graylogPort} loki={.spec.fluentbit.output.loki.enabled} http={.spec.fluentbit.output.http.enabled} httpPort={.spec.fluentbit.output.http.port} httpRouting={.spec.fluentbit.output.http.routing.enabled} otel={.spec.fluentbit.output.otel.enabled} otelPort={.spec.fluentbit.output.otel.port} otelTarget={.spec.fluentbit.output.otel.target}{"\n"}HA: install={.spec.fluentbit.aggregator.install} graylog={.spec.fluentbit.aggregator.graylogOutput} graylogPort={.spec.fluentbit.aggregator.graylogPort} loki={.spec.fluentbit.aggregator.output.loki.enabled} http={.spec.fluentbit.aggregator.output.http.enabled} httpPort={.spec.fluentbit.aggregator.output.http.port} httpRouting={.spec.fluentbit.aggregator.output.http.routing.enabled} otel={.spec.fluentbit.aggregator.output.otel.enabled} otelPort={.spec.fluentbit.aggregator.output.otel.port} otelTarget={.spec.fluentbit.aggregator.output.otel.target}{"\n"}'
```
<!-- markdownlint-enable MD013 -->

Primary implementation sources:

- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:347-363](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L347-L363).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:579-592](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L579-L592).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:694-784](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L694-L784).
- [charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml:824-836](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L824-L836).
- [internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf:118-135](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/fluentbit.configmap/conf.d/fluent-bit.conf#L118-L135).
- [api/v1/loggingservice_types.go:599-671](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/api/v1/loggingservice_types.go#L599-L671).

## LOG-008

Active configuration storage. Current standalone FluentBit and FluentD configurations are Secrets. In HA mode the
forwarder config is a ConfigMap, while the aggregator config is a Secret. Follow the actual workload volume reference;
old ConfigMaps can be misleading. Metadata access alone cannot establish configuration contents. Read only needed
noncredential keys, and show a permission limitation when unavailable.

Chart: `charts/qubership-logging-operator/values.yaml`; controls: `fluentd.install; fluentbit.install; fluentbit.aggregator.install`.

Report: `Logging / Collector / Configuration evidence`. Type: `enum + resource reference`. Values: Secret; ConfigMap; Missing; Access denied; Unknown.

Kubernetes evidence: `Workload volume source and mount; current Secret/ConfigMap keys`.

Manual verification (replace placeholders with the report context):

```bash
kubectl --context <context> -n <namespace> get daemonset <collector-daemonset> -o jsonpath='{range .spec.template.spec.volumes[*]}{.name}{" secret="}{.secret.secretName}{" configMap="}{.configMap.name}{"\n"}{end}'
kubectl --context <context> -n <namespace> get daemonset <collector-daemonset> -o jsonpath='{range .spec.template.spec.containers[*]}{.name}{" "}{.volumeMounts}{"\n"}{end}'
kubectl --context <context> -n <namespace> get statefulset <aggregator-statefulset> -o jsonpath='{range .spec.template.spec.volumes[*]}{.name}{" secret="}{.secret.secretName}{" configMap="}{.configMap.name}{"\n"}{end}{range .spec.template.spec.containers[*]}{.name}{" "}{.volumeMounts}{"\n"}{end}'
kubectl --context <context> -n <namespace> get secret <configuration-secret> -o go-template='{{.metadata.name}}{{" resourceVersion="}}{{.metadata.resourceVersion}}{{"\n"}}{{range $key, $value := .data}}{{printf "%s\n" $key}}{{end}}'
kubectl --context <context> -n <namespace> get configmap <configuration-configmap> -o go-template='{{.metadata.name}}{{" resourceVersion="}}{{.metadata.resourceVersion}}{{"\n"}}{{range $key, $value := .data}}{{printf "%s\n" $key}}{{end}}'
```

Run only the storage command matching the observed volume reference. A key name proves that a configuration entry
exists, not that a running container loaded its latest content. These commands verify storage, mounts, and key inventory;
they do not disclose or validate complete input/filter/output contents. That remaining limitation applies to LOG-002
through LOG-007 whenever their result depends on those contents.

Primary implementation sources:

- [internal/controllers/fluentbit/manifest.go:28-90](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit/manifest.go#L28-L90).
- [internal/controllers/fluentd/manifest.go:26-66](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentd/manifest.go#L26-L66).
- [internal/controllers/fluentbit-forwarder-aggregator/manifest.go:31-75](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit-forwarder-aggregator/manifest.go#L31-L75).
- [internal/controllers/fluentbit-forwarder-aggregator/manifest.go:78-131](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/controllers/fluentbit-forwarder-aggregator/manifest.go#L78-L131).
- [internal/builder/fluentbit/volumes.go:83-89](https://github.com/Netcracker/qubership-logging-operator/blob/09bcea09ceb7a2421cd444dc45503ab6239541cc/internal/builder/fluentbit/volumes.go#L83-L89).

## Coverage and remaining work

- Covered the current Kubernetes Logging Operator chart, CR rendering, standard FluentD and FluentBit container/system/audit inputs, standalone/HA storage, exclusions, custom pipeline controls, and configured output routing.
- Log production inside each application is not established by a node collector being configured. Component-specific application logging flags require additional chart inspection; do not treat a log severity setting as a universal logging enable switch.
- CloudEventsReader deployment and event-to-log routing, external VM logging installers, application file-only logging and unsupported collector implementations remain separate expansion work. VM collection is outside the Kubernetes-only MVP.
- No end-to-end log delivery, output credentials, backend API availability, or real VictoriaLogs search result was verified.
- A boolean field missing inside an existing component must be interpreted against that component/version and the active rendered input, not against the defaults of a different chart release.
