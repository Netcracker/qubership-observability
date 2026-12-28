# Autodiscovery of observability components

Fleet Manager should discover Monitoring, Logging, and Tracing within the selected cluster. Start with the resources
that identify the installation, then follow their references to components. A Service label is useful for finding
candidates. The Service alone does not establish which installation owns it, whether a collector is ready, or whether
telemetry reaches its destination. See the [MVP acceptance criteria](../../../docs/PRD.md#us-1-generate-an-observability-report).

Research date: November 25, 2026. The scope is Qubership chart layouts that can be traced to source. An installation process
can supply its own settings. No cluster inventory was used to establish which chart
revisions, values, or access profiles are standard in production. See the [meeting notes](../../../docs/meetings/2026-11-06-fleet-manager-task-definition/Notes.md).

## Discovery sequence

1. Use Kubernetes API discovery to identify the served resource types and versions. Query known installation anchors
   across namespaces using paginated `list` calls. Use selectors where the chart applies the label to the object being
   listed. A label on a Pod template is useful when matching a Service selector, but does not filter Deployments by
   their top-level labels. [Kubernetes API discovery and pagination](https://kubernetes.io/docs/reference/using-api/api-concepts/),
   [labels and selectors](https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/).
2. Track each candidate by API group, kind, namespace, name, and UID. Follow explicit references or owner UIDs where
   available. When linking a Service to a workload, match its selector against Pod or Pod template labels in the same
   namespace and check the relevant ports. Confirm the workload role with the chart-specific evidence below. An
   EndpointSlice can corroborate routing through its Service reference and endpoint conditions. Keep routing and
   readiness separate from installation identity. [EndpointSlice ownership and conditions](https://kubernetes.io/docs/concepts/services-networking/endpoint-slices/).
3. Run detailed checks against the identified resources and compatible component versions. Keep release names,
   namespaces, and chart version labels as hints where their meaning is verified. Preserve independently identified
   installations. If evidence cannot assign a candidate to a particular installation, report the ambiguity.
4. Resolve report links separately. A collector address, internal Service DNS, or load balancer address does not by
   itself identify the user-facing URL. Use a configured endpoint or a supported route that maps to the verified UI
   Service. If the mapping is missing or ambiguous, report the link as unavailable. See the [navigation requirements](../../../docs/PRD.md#navigation-from-the-report-to-observability-tools).

## Monitoring

Start with a cluster-wide list of `platformmonitorings.monitoring.netcracker.com` (`v1`, namespaced). A
`PlatformMonitoring` object identifies the declared installation. The chart gives it the name `platformmonitoring` and
adds `app.kubernetes.io/processed-by-operator=monitoring-operator` alongside the chart's component and part-of labels.
Use the API type as the primary selector so a name or metadata override cannot hide the CR. Check its spec and the
matching controller and backend resources before drawing a conclusion. [CRD](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/charts/qubership-monitoring-operator/crds/monitoring.netcracker.com_platformmonitorings.yaml#L7-L20),
[rendered CR template](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/charts/qubership-monitoring-operator/templates/operator/platformmonitoring.yaml#L1-L12).

To locate the controller, look for an `apps/v1` Deployment with
`app.kubernetes.io/component=qubership-monitoring-operator` and `app.kubernetes.io/part-of=monitoring`, and corroborate
it with the `monitoring-operator` container and a supported image identity. `monitoringOperator.name` changes its name
and name labels. A controller with no readable installation CR supports a controller observation only. The optional
Service attached to the controller exposes profiling. Start backend discovery from the installation and backend
resources. [Chart label helpers](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/charts/qubership-monitoring-operator/templates/_helpers.tpl#L10-L19),
[operator Deployment](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/charts/qubership-monitoring-operator/templates/operator/deployment.yaml#L46-L62),
[operator Service](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/charts/qubership-monitoring-operator/templates/operator/service.yaml#L1-L22).

In the `PlatformMonitoring` namespace, look for these backend CRs and prefer controller owner references to the
installation UID. The controller sets the owner reference on creation. Existing resources can lack it. Keep those
resources as candidates until the API type, component labels, and relationships corroborate their identity.
[Create and update logic](https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/utils/create_or_update.go#L40-L81).

| Resource | Component label in generated resources | Further evidence |
| --- | --- | --- |
| `monitoring.coreos.com/v1` `Prometheus` | `app.kubernetes.io/component=prometheus` | CR and associated StatefulSet/Pods. The source expects a `prometheus-operated` Service for direct access, with a separate proxy path when configured. |
| `operator.victoriametrics.com/v1beta1` `VMAgent` | `app.kubernetes.io/component=vmagent` | CR and workload. Read its configured `remoteWrite` destinations to associate it with an observed backend. Sanitize URLs before writing evidence. |
| `operator.victoriametrics.com/v1beta1` `VMSingle` | `app.kubernetes.io/component=vmsingle` | CR and workload. Services such as `vmsingle-k8s` are correlation hints. Check the actual Service, selector, and port. |

The inspected operator uses `k8s` for the generated CR names and their `app.kubernetes.io/name` labels. The VictoriaMetrics
handlers also account for legacy `vmagent` and `vmsingle` names. Component labels can be overridden in supported branches.
Preserve declared backend selection and observed backend CRs separately. The controller can prefer VictoriaMetrics
over Prometheus while applying defaults. Use [MON-020 through MON-025](monitoring-core.md#criteria-table) to interpret backend
and scrape selection. [Prometheus builder][mon-prom], [VMAgent builder][mon-agent], [VMSingle builder][mon-single],
[service expectations][mon-services], [backend defaults][mon-defaults].

If the installation declares Grafana, follow `PlatformMonitoring.spec.grafana` to its `grafana.integreatly.org/v1beta1`
`Grafana` CR. Its configured name and namespace can differ from the parent. Look for the Service derived from the
observed Grafana name (`<name>-service` in the inspected controller) and confirm any UI route separately. The Grafana
converter's metrics Service does not establish a Grafana UI. [Grafana placement and naming][mon-grafana],
[Grafana Service reference][mon-grafana-service].

## Logging

Start with a cluster-wide list of `loggingservices.logging.netcracker.com` (`v1`, namespaced). The `LoggingService`
chart marker `app.kubernetes.io/processed-by-operator=logging-operator` corroborates the Qubership installation. Use
the CR's namespace and UID to match operator-generated resources. The default CR name `logging` is a hint. Record
the declared collector configuration from `.spec.fluentd`, `.spec.fluentbit`, and `.spec.fluentbit.aggregator.install`
separately from the roles observed in owned workloads.
[LoggingService CRD][log-crd], [chart template][log-cr].

| Role | Workload | Generated resource name |
| --- | --- | --- |
| FluentD | DaemonSet | `logging-fluentd` |
| Fluent Bit standalone | DaemonSet | `logging-fluentbit` |
| Fluent Bit HA forwarder | DaemonSet | `logging-fluentbit-forwarder` |
| Fluent Bit HA aggregator | StatefulSet | `logging-fluentbit-aggregator` |

The operator creates these workloads and their Services in the CR namespace. Use `ownerReferences` and match the
Service selector to the workload's Pod labels. The controller defaults to `app.kubernetes.io/part-of=logging-service`,
`app.kubernetes.io/component=backend`, and `app.kubernetes.io/managed-by-operator=logging-operator`; its Pod labels
also use the generated name as `app.kubernetes.io/name`. Custom labels can override resource metadata labels.
The update path can preserve existing ownership. Treat competing `LoggingService` objects in one namespace as a
possible collision because they target the same generated names. Keep explicitly linked roles separately, including
FluentD alongside Fluent Bit if both are installed. [Generated names][log-names], [label builder][log-labels],
[owner reference and update logic][log-owner], [standalone gate][log-bit], [HA gate][log-ha].

The operator Deployment itself uses `app.kubernetes.io/name=logging-operator`, `app.kubernetes.io/component=operator`,
and `app.kubernetes.io/part-of=logging-service`. The optional operator Service exposes profiling. Use the workload
mount and volume references for [LOG-008](logging.md#log-008). Standalone FluentD and Fluent Bit and the HA aggregator
reference Secrets. The HA forwarder uses a ConfigMap. Record Secret references without fetching their data.
[Operator Deployment][log-operator], [operator Service][log-operator-service], [Fluent Bit builder][log-bit-builder],
[HA forwarder builder][log-forwarder], [HA aggregator builder][log-aggregator].

VictoriaLogs is a separate chart. Look for a Service with `app.kubernetes.io/component=victorialogs`,
`app.kubernetes.io/part-of=logging-service`, and `app.kubernetes.io/service-role=client`, then confirm its selector
against the VictoriaLogs StatefulSet and its Pods. The headless Service has a separate role. `nameOverride` can
change the resource names and selector values. A local VictoriaLogs installation and the destination configured in
Fluent Bit or FluentD are separate findings until their references match. Apply [LOG-007](logging.md#log-007) to the
configured destination. [VictoriaLogs Service][vl-service], [StatefulSet][vl-statefulset], [label helpers][vl-labels].

For a declared Graylog backend, corroborate with the owned StatefulSet and Service. The inspected controller uses the
names `graylog` and `graylog-service`, and the Service selects `name=graylog`. Use the observed selector and ownership.
[Graylog generator][log-graylog].

The optional browser exposure in this chart routes through the VMAuth Service with
`app.kubernetes.io/service-role=auth-proxy`. Resolve the route's actual host, path, port, and backend reference before
building a link. A direct client Service or an external destination in collector configuration is insufficient to
determine the browser URL. [VMAuth Service][vl-auth], [Ingress][vl-ingress], [HTTPRoute][vl-route].

## Tracing

Start with `apps/v1` Deployments and Services labelled
`app.kubernetes.io/part-of=open-telemetry-collector,app.kubernetes.io/component=backend` for the Qubership OpenTelemetry
Collector (OTeC). Corroborate the candidate with the workload image, its `--config /conf/otel.yaml` flag, and the
volume mounted at `/conf/`. Follow the volume to the actual ConfigMap and confirm the key `data["otel.yaml"]`; use
that reference for TRC-009. `SERVICE_NAME` can rename the resources, and `DEPLOYMENT_RESOURCE_NAME` can change the
Pod name label independently. The Service selects Pods using `app=open-telemetry-collector` alone. Two releases in
one namespace can select the same Pods and produce the same default ConfigMap name. Where possible, follow the
EndpointSlice `targetRef` through the Pod and its controller chain. Mark a shared or unresolved Service association
as ambiguous. [OTeC Deployment][otec-deploy], [config source][otec-config], [Service selector][otec-service].

An OTeC workload with OTLP ports can have only a metrics pipeline. Verify a traces pipeline in the referenced
configuration before reporting a configured trace path. The chart's optional Sentry Ingress exposes a receiver.
[Collector config template][otec-config], [Sentry Ingress][otec-ingress].

For Jaeger, use the Deployment labels `app.kubernetes.io/part-of=jaeger` and
`app.kubernetes.io/component=collector` or `app.kubernetes.io/component=query`. Check the role against the workload
configuration reference and the selecting Service. The default image is shared by the roles. The collector and query
have separate install gates, and `jaeger.serviceName` can rename them. A collector's regular and headless Services can
represent the same workload. Retain Secret references from the volume definitions and leave protected configuration
fields unknown. [Collector Deployment][jaeger-collector], [collector config reference][jaeger-config],
[query Deployment][jaeger-query].

The query Service's `http-query` port is a UI candidate. Confirm the browser endpoint through a configured URL or an
observed Ingress, HTTPRoute, or OpenShift Route targeting that Service. The default chart render supplies no UI route.
Use the route's actual host, path, backend, and TLS settings where they can be identified. Route configuration alone
does not verify public reachability. [Query Service][jaeger-ui], [Ingress][jaeger-ingress],
[HTTPRoute][jaeger-httproute], [OpenShift Route][jaeger-route].

Apply [TRC-008 through TRC-015](tracing.md#collector-and-jaeger-configuration) to the resulting resource references.
Trace pipelines and the collector's configured destination are configuration evidence even when both workloads are ready.

## Access and incomplete results

Automatic discovery across unknown namespaces needs `list` access at that scope for the specific namespaced resources
used as anchors. A label selector narrows the result set within the authorized scope. With namespace-limited access,
use the evidence available in namespaces already known to the collector and report that coverage as partial. A denied
cluster-wide request cannot be interpreted as an empty list. [Kubernetes RBAC scopes](https://kubernetes.io/docs/reference/access-authn-authz/rbac/#rolebinding-and-clusterrolebinding).

| Evidence | Discovery result |
| --- | --- |
| A completed read identifies an installation anchor and its corroborating resources | Record the installation and its evidence. Record readiness and any missing relationships separately. |
| A completed authorized search finds no candidate | Report no supported installation observed in the searched scope. A component is disabled only when an explicit setting supports that conclusion. |
| A required resource type is unavailable in successful API discovery | Mark that path unavailable. Continue checking supported alternative paths. API absence alone does not establish component absence. |
| A request is denied, times out, or stops before all pages return | Preserve available findings and record the read limitation. |
| Candidate identity or ownership cannot be resolved | Show the candidates and the reason they are ambiguous or unverified. Avoid selecting the first match. |

For discovery, start with `list` on each supported anchor kind and `get` or scoped `list` on the Services, workloads,
and ConfigMaps needed to corroborate the match. Read Pods and EndpointSlices when a check needs routing or readiness
evidence. The API resource discovery responses are sufficient to identify served types. Discovery does not require
reading `CustomResourceDefinition` objects for the supported types, Helm release Secrets, or Secret payloads.

## Manual candidate checks

These read-only commands list candidates on a selected cluster. Use `context` for its kubeconfig context. Check API
discovery before querying optional custom resources. The commands show only starting points for the rules above.

```bash
kubectl --context "$context" get platformmonitorings.monitoring.netcracker.com -A
kubectl --context "$context" get loggingservices.logging.netcracker.com -A
kubectl --context "$context" get services -A \
  -l 'app.kubernetes.io/component=victorialogs,app.kubernetes.io/part-of=logging-service,app.kubernetes.io/service-role=client'
kubectl --context "$context" get deployments -A \
  -l 'app.kubernetes.io/part-of=open-telemetry-collector,app.kubernetes.io/component=backend'
kubectl --context "$context" get deployments -A \
  -l 'app.kubernetes.io/part-of=jaeger,app.kubernetes.io/component in (collector,query)'
```

## Chart evidence

Helm 4.1.4 rendered these source revisions offline. Operator-generated objects were traced through the controller
source. Logging workload shapes were also checked against the operator repository's fixtures. These checks establish
chart behavior. They do not establish which revisions are deployed or which controller changes have reconciled.

| Source revision | Rendered examples |
| --- | --- |
| [Monitoring Operator](https://github.com/Netcracker/qubership-monitoring-operator/tree/1c2f00c726b93ea9dbac7dd1e1500244f042821c) | Defaults in a non-default namespace, renamed operator with Prometheus enabled and VM Operator disabled, both requested branches with the optional pprof Service. |
| [Logging Operator and VictoriaLogs](https://github.com/Netcracker/qubership-logging-operator/tree/8678a006361b38eddf545dd9e548de0f5c520250) | Default FluentD, standalone Fluent Bit, HA, FluentD plus HA with renamed `LoggingService` and pprof disabled. VictoriaLogs defaults and `nameOverride` with Ingress and HTTPRoute enabled. |
| [Qubership OTeC](https://github.com/Netcracker/qubership-open-telemetry-collector/tree/9b6dc46f21d14a8d5174a6175ce66ed9df719f7c) | Default chart, renamed collector and namespace in Sentry mode, two separately rendered releases with overlapping selectors, and a metrics-only override with OTLP ports still present. |
| [Qubership Jaeger](https://github.com/Netcracker/qubership-jaeger/tree/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1) | Default collector and query without UI routes, collector-only and query-only profiles with changed service name, and three route types targeting the renamed query Service. |

## Validation before relying on the matches

Compare these rules with sanitized Kubernetes captures from production clusters and record the observed workload
labels, Service selectors, version markers, namespace placement, and required permissions. Include a renamed release,
a non-default namespace, an installation without an optional backend, two independent instances, a similarly labelled
unrelated Service, and a denied list. Check that a Kubernetes context and token both work without component location
inputs. The results should distinguish configuration, observed workload readiness, and unverified delivery.

[mon-prom]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/prometheus/manifest.go#L102-L131
[mon-agent]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/victoriametrics/vmagent/manifest.go#L127-L140
[mon-single]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/victoriametrics/vmsingle/manifest.go#L90-L105
[mon-services]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/utils/vars.go#L24-L56
[mon-defaults]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/api/v1/platformmonitoring_types.go#L2112-L2116
[mon-grafana]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/grafana/manifest.go#L141-L166
[mon-grafana-service]: https://github.com/Netcracker/qubership-monitoring-operator/blob/1c2f00c726b93ea9dbac7dd1e1500244f042821c/controllers/grafana/manifest.go#L1044-L1060
[log-crd]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-logging-operator/crds/logging.netcracker.com_loggingservices.yaml#L14-L23
[log-cr]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-logging-operator/templates/operator/loggingservice.observability.netcracker.com.yaml#L1-L17
[log-names]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/utils/vars.go#L8-L24
[log-labels]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/utils/labels.go#L11-L143
[log-owner]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/reconcilers/reconcilers.go#L80-L119
[log-bit]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/controllers/fluentbit/reconciler.go#L35-L65
[log-ha]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/controllers/fluentbit-forwarder-aggregator/reconciler.go#L36-L73
[log-operator]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-logging-operator/templates/operator/deployment.yaml#L1-L37
[log-operator-service]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-logging-operator/templates/operator/service.yaml#L1-L24
[log-bit-builder]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/builder/fluentbit/fluentbit.go#L59-L102
[log-forwarder]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/builder/forwarderaggregator/forwarder.go#L64-L109
[log-aggregator]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/builder/forwarderaggregator/aggregator.go#L90-L146
[log-graylog]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/internal/builder/graylog/graylog.go#L16-L64
[vl-service]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/service.yaml#L1-L22
[vl-statefulset]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/statefulset.yaml#L13-L39
[vl-labels]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/_helpers.tpl#L153-L199
[vl-auth]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/vmauth-service.yaml#L1-L25
[vl-ingress]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/ingress.yaml#L22-L49
[vl-route]: https://github.com/Netcracker/qubership-logging-operator/blob/8678a006361b38eddf545dd9e548de0f5c520250/charts/qubership-victorialogs/templates/httproute.yaml#L16-L37
[otec-deploy]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/9b6dc46f21d14a8d5174a6175ce66ed9df719f7c/charts/open-telemetry-collector/templates/deployment.yaml#L1-L53
[otec-config]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/9b6dc46f21d14a8d5174a6175ce66ed9df719f7c/charts/open-telemetry-collector/templates/metrics_collector_config.yaml#L1-L12
[otec-service]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/9b6dc46f21d14a8d5174a6175ce66ed9df719f7c/charts/open-telemetry-collector/templates/service.yaml#L1-L61
[otec-ingress]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/9b6dc46f21d14a8d5174a6175ce66ed9df719f7c/charts/open-telemetry-collector/templates/Ingress.yaml#L1-L27
[jaeger-collector]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/collector/deployment.yaml#L6-L49
[jaeger-config]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/collector/deployment.yaml#L200-L217
[jaeger-query]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/query/deployment.yaml#L1-L45
[jaeger-ui]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/query/service.yaml#L16-L46
[jaeger-ingress]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/query/ingress.yaml#L27-L52
[jaeger-httproute]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/query/httproute.yaml#L29-L43
[jaeger-route]: https://github.com/Netcracker/qubership-jaeger/blob/2b3d87a1d3099132aa27d12f00b84ade2e78cdc1/charts/qubership-jaeger/templates/query/route.yaml#L16-L24
