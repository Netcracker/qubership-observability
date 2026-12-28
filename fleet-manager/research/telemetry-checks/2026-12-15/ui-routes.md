# UI routes for HLT-005

HLT-005 checks, one UI at a time, that a route the installation settings ask for exists and points to a Service with
ready endpoints. This report traces, for each UI the Qubership observability stack ships, the setting that asks for the
route, the object the operator or chart creates, and the Service it targets. It answers open question 2 of
[T006](../../../docs/tasks/T006-check-selection.md#open-questions). The UIs fall into two groups. The Monitoring
operator creates its routes from `PlatformMonitoring`, which Fleet Manager already reads. The Logging, VictoriaLogs,
Jaeger, Goldpinger, and profiler charts render their routes from Helm values, and no custom resource records those
values.

Research date: December 15, 2026. The source was read at the default-branch commits below. No Helm render, operator
run, or cluster capture was made, so the mappings come from templates and controller code only. They do not establish
which revisions or values run in production clusters.

## Sources

| Repository | Inspected commit | What was read |
| --- | --- | --- |
| [Netcracker/qubership-monitoring-operator][m-tree] | `693fa284a9c519111fa58dafad11d819d084b5e2`, `main`, 2026-12-15 | `api/v1/platformmonitoring_types.go`; Ingress and HTTPRoute code in `controllers/` for every component; `controllers/gateway/gateway_routes.go`; label and create helpers in `controllers/utils/`; the chart's `platformmonitoring.yaml` template, `_helpers.tpl`, and values of the parent, `grafana`, `victoriametrics`, `prometheus`, and `goldpingerExporter` charts; the CRD. |
| [Netcracker/qubership-logging-operator][l-tree] | `bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9`, `main`, 2026-12-15 | Graylog Ingress and HTTPRoute templates, Graylog values and helpers, the Graylog Service builder; the `qubership-victorialogs` chart's Ingress, HTTPRoute, VMAuth Service, helpers, and values. |
| [Netcracker/qubership-jaeger][j-tree] | `6527760b69739db8722e19b45bb51fadb88e6b64`, `main`, 2026-12-15 | Query Ingress, HTTPRoute, OpenShift Route, and Service templates; query values; exposure and gateway helpers. |
| [Netcracker/qubership-profiler-agent][p-tree] | `eb0ab728fad8769f8a258a82be4a4bafb0f33921`, `main`, 2026-12-15 | `deploy/charts/profiler-backend`: query Ingress, HTTPRoute, Service, helpers, values; `apps/ui/README.md` and `apps/profiler-backend/cmd/query.go` for where the UI is served. |
| [Netcracker/qubership-open-telemetry-collector][o-tree] | `a5ec6f9515a2c02b003285c9d750588ff71ae568` | Repository tree only. Its one Ingress template exposes the Sentry receiver, as the 2026-11-13 autodiscovery report found; it is not a UI. |
| [Netcracker/qubership-grafana-reporter][r-tree], [Netcracker/qubership-graylog-auth-proxy][g-tree] | `a90838db960294f6295b54b858e9c47f160307c0`, `d0371f7e8dc5186da94252fbaa679a52de345573` | Repository trees only. Neither has an Ingress, HTTPRoute, or Route template. |

The 2026-11-13 reports pinned older commits of the same repositories. `Netcracker/qubership-profiler-backend` is
archived and was not read, as in [the profiling report](../2026-11-13/profiling.md#source-coverage-and-revisions). A
code search across the `Netcracker` organization returned no results, so other repositories that might ship a UI were
not found this way.

## How the Monitoring operator creates routes

The Monitoring operator builds every UI route through the same code path. These rules hold for all its rows below.

- **Request.** Each component in `PlatformMonitoring.spec` has an `ingress` block of type `Ingress` and an `httpRoute`
  block of type `GatewayHTTPRoute`. An Ingress is requested only by `ingress.install: true`; an unset value means
  false. An HTTPRoute is requested only by `httpRoute.install: true`, independently of the Ingress.
  [Types][m-types-ing], [HTTPRoute type][m-types-route], [`IsInstall`][m-types-isinstall].
- **Chart.** The chart writes a component's `ingress` block into the CR only when `<component>.ingress.install` is
  `"true"`, and writes `httpRoute` only inside that block. Through Helm, an HTTPRoute therefore needs the Ingress
  setting too; a CR edited directly does not. When no host is given, the chart sets
  `<prefix>-<release namespace>.<CLOUD_PUBLIC_HOST>`. [Template for VMSingle][m-chart-vmsingle],
  [`monitoring.ingress` helper][m-chart-helper].
- **Ingress.** The operator creates `networking.k8s.io/v1` Ingress named `<PlatformMonitoring namespace>-<suffix>` in
  the CR's namespace, only when the API serves Ingress v1. When the setting is turned off, it deletes the Ingress. A
  user `rules` list replaces the default rule and can name any Service and port. [VMSingle reconciler][m-vmsingle-rec],
  [VMSingle Ingress builder][m-vmsingle-ing].
- **HTTPRoute.** The operator creates an HTTPRoute named `<namespace>-<suffix>-http-route` with one `PathPrefix /` rule
  and a `backendRef` it sets itself. Its hostnames come from `httpRoute.hostnames`, else from `ingress.host`; with
  neither, reconciliation fails with `can not reconcile HTTPRoute without hostnames`. When the Gateway API is not
  served, the operator logs `Skip Gateway API resource reconciliation because API is not available` and creates
  nothing. The route's API group is the `group` of its `parentRefs`, `gateway.networking.k8s.io` by default.
  [Gateway route reconciler][m-gw-reconcile], [route builder][m-gw-build], [group choice][m-gw-group].
- **Identity.** Both kinds get a controller owner reference to the `PlatformMonitoring` object on creation. The Ingress
  carries `name` and `app.kubernetes.io/name` equal to its own name, `app.kubernetes.io/component=<component>`,
  `app.kubernetes.io/part-of=monitoring`, `app.kubernetes.io/managed-by=monitoring-operator`, and
  `app.kubernetes.io/managed-by-operator=monitoring-operator`; `ingress.labels` can override any of them. The
  HTTPRoute carries only `name`, `app.kubernetes.io/name`, `app.kubernetes.io/instance`, and
  `app.kubernetes.io/version`. [Create with owner reference][m-create], [label helpers][m-labels],
  [route owner reference][m-gw-owner].
- **Services.** The fixed Service names and ports are in [`controllers/utils/vars.go`][m-vars]. The VictoriaMetrics
  Services are created by the VictoriaMetrics operator for the `k8s` custom resources.

## UIs and their routes

`<ns>` is the namespace of the `PlatformMonitoring` object. "Chart" means a Helm value that no custom resource records.

| UI | Component | Setting path and default | Created object kind and name | Target Service and port | How to identify it | Limits |
| --- | --- | --- | --- | --- | --- | --- |
| Grafana | Monitoring operator | `spec.grafana.ingress.install`, unset (chart `grafana.ingress: {}`); `spec.grafana.httpRoute.install`, unset. Grafana itself is installed by default (`grafana.install: true`). [Values][m-val-grafana] | Ingress `<ns>-grafana`; HTTPRoute `<ns>-grafana-http-route`; both in `<ns>` | `<spec.grafana.name>-service` (default `grafana-service`), port `3000`, created by Grafana Operator in `spec.grafana.namespace` (default `<ns>`). [Service name][m-grafana-svc], [Ingress builder][m-grafana-ing] | Owner reference to `PlatformMonitoring`; Ingress `app.kubernetes.io/component=grafana` | With `spec.grafana.namespace` set to another namespace, both routes in `<ns>` name a Service that is not in `<ns>`. The operator clears `spec.ingress` on the Grafana CR, so Grafana Operator creates no Ingress of its own. [Cleared ingress][m-grafana-cr] |
| VictoriaMetrics UI on VMSingle | Monitoring operator | `spec.victoriametrics.vmSingle.ingress.install`, unset; `spec.victoriametrics.vmSingle.httpRoute.install`, unset. VMSingle installed by default. [Values][m-val-vm-single] | Ingress `<ns>-vmsingle-k8s`; HTTPRoute `<ns>-vmsingle-k8s-http-route` | `vmsingle-k8s`, port `8429` | Owner reference; Ingress `app.kubernetes.io/component=vmsingle` | The operator does not create the Ingress, and deletes it, when VMAuth is installed (`vmAuth.install` defaults to `true`), even with `ingress.install: true`. The HTTPRoute has no such condition. [Reconciler][m-vmsingle-rec] |
| VMAgent UI | Monitoring operator | `spec.victoriametrics.vmAgent.ingress.install`, unset; `.httpRoute.install`, unset. [Values][m-val-vm-agent] | Ingress `<ns>-vmagent-k8s`; HTTPRoute `<ns>-vmagent-k8s-http-route` | `vmagent-k8s`, port `8429` | Owner reference; Ingress `app.kubernetes.io/component=vmagent` | Same VMAuth condition on the Ingress as VMSingle. [Reconciler][m-vmagent-rec] |
| VMAlert UI | Monitoring operator | `spec.victoriametrics.vmAlert.ingress.install`, unset; `.httpRoute.install`, unset. [Values][m-val-vm-alert] | Ingress `<ns>-vmalert-k8s`; HTTPRoute `<ns>-vmalert-k8s-http-route` | Ingress: `vmalert-k8s`, port `8080`. HTTPRoute: `vmauth-k8s`, port `8427`, when VMAuth is installed; otherwise `vmalert-k8s:8080` | Owner reference; Ingress `app.kubernetes.io/component=vmalert` | The two kinds target different Services when VMAuth is installed. The Ingress then gets `nginx.ingress.kubernetes.io/app-root: /vmalert`. [Reconciler][m-vmalert-rec], [annotation][m-vmalert-ann] |
| Alertmanager UI on VMAlertmanager | Monitoring operator | `spec.victoriametrics.vmAlertManager.ingress.install`, unset; `.httpRoute.install`, unset. [Values][m-val-vm-am] | Ingress `<ns>-vmalertmanager-k8s`; HTTPRoute `<ns>-vmalertmanager-k8s-http-route` | `vmalertmanager-k8s`, port `9093` | Owner reference; Ingress `app.kubernetes.io/component=vmalertmanager` | None found beyond the shared ones. [Reconciler][m-vmam-rec] |
| VMAuth, the authenticated entry to VMSingle (or VMAgent when VMSingle is off) | Monitoring operator | `spec.victoriametrics.vmAuth.ingress.install`, unset; `.httpRoute.install`, unset. VMAuth installed by default. [Values][m-val-vm-auth] | Ingress `<ns>-vmauth-k8s`; HTTPRoute `<ns>-vmauth-k8s-http-route` | `vmauth-k8s`, port `8427` | Owner reference; Ingress `app.kubernetes.io/component=vmauth` | The paths behind it come from the `VMUser` the operator builds, or from `spec.victoriametrics.vmUser.targetRefs`. [Reconciler][m-vmauth-rec], [VMUser targets][m-vmuser] |
| VMSelect UI (VMCluster) | Monitoring operator | Chart `victoriametrics.vmCluster.vmSelectIngress.install` and `.vmSelectHttpRoute`; VMCluster is off by default (`vmCluster.install: false`). [Values][m-val-vm-cluster] | Code would create Ingress `<ns>-vmselect-k8s` and HTTPRoute `<ns>-vmselect-k8s-http-route` | `vmselect-k8s`, port `8481` | Owner reference | The operator cannot read the setting: the Go field is `VmCluster VmCluster json:"-"`, and the CRD has no `vmCluster` property. Not applicable at this commit. [Field][m-types-vmcluster] |
| Prometheus UI | Monitoring operator | `spec.prometheus.ingress.install`, unset; `.httpRoute.install`, unset. Prometheus is off by default (`prometheus.install: false`). [Values][m-val-prom] | Ingress `<ns>-prometheus`; HTTPRoute `<ns>-prometheus-http-route` | Ingress: `prometheus-operated`, port `9090`. HTTPRoute: the same, or `prometheus-oauth2-proxy`, port `9092`, when `spec.auth` and `spec.oAuthProxy` are set | Owner reference; Ingress `app.kubernetes.io/component=prometheus` | No code was found that creates `prometheus-oauth2-proxy`. The fleet uses only VictoriaMetrics (T006, MON-020). [Reconciler][m-prom-rec] |
| Alertmanager UI (Prometheus stack) | Monitoring operator | `spec.alertManager.ingress.install`, unset; `.httpRoute.install`, unset. Alertmanager is off by default. [Values][m-val-am] | Ingress `<ns>-alertmanager`; HTTPRoute `<ns>-alertmanager-http-route` | Ingress: `alertmanager` (a NodePort Service the operator creates), port `9093`. HTTPRoute: `alertmanager-operated`, port `9093`, or `alertmanager-oauth2-proxy`, port `9092`, with auth | Owner reference; Ingress `app.kubernetes.io/component=alertmanager` | The two kinds target different Services. No code was found that creates `alertmanager-oauth2-proxy`. [Reconciler][m-am-rec], [Service][m-am-svc] |
| Pushgateway UI | Monitoring operator | `spec.pushgateway.ingress.install`, unset; `.httpRoute.install`, unset. Pushgateway is off by default. [Values][m-val-pg] | Ingress `<ns>-pushgateway`; HTTPRoute `<ns>-pushgateway-http-route` | `pushgateway`, port name `http` (Ingress) or `spec.pushgateway.port`, default `9091` (HTTPRoute) | Owner reference; Ingress `app.kubernetes.io/component=pushgateway` | Pushgateway receives pushed metrics; its page is a status view. [Reconciler][m-pg-rec] |
| Goldpinger UI | Monitoring chart, `goldpingerExporter` subchart | Chart `goldpingerExporter.ingress.enabled`, default `false`; the exporter is off by default (`goldpingerExporter.install: false`). No HTTPRoute template. [Values][m-val-gp], [parent values][m-val-gp-parent] | Ingress `goldpinger-exporter` (`goldpingerExporter.name`) in the release namespace | `goldpinger-exporter`, port `8081` | Labels `name=goldpinger-exporter`, `app.kubernetes.io/part-of=monitoring`, `app.kubernetes.io/managed-by=Helm`; no owner reference | The setting is a Helm value only. The default host is `chart-example.local`. [Template][m-gp-ing] |
| Graylog web UI | Logging chart | Chart `graylog.createIngress`, default `true`; Graylog is off by default (`graylog.install: false`). Chart `graylog.httpRoute.install`, default `false`. [Values][l-val-graylog], [install][l-val-graylog-install] | Ingress `graylog`; HTTPRoute `graylog`; both in the release namespace | Ingress: `graylog-service`, port `9000`, which the operator creates; port `9000` leads to Graylog, or to the auth proxy on `8888` when it is installed. HTTPRoute default rule: `graylog`, port `9000` | Ingress labels `name=graylog`, `app.kubernetes.io/component=graylog`, `app.kubernetes.io/part-of=logging-service`, `app.kubernetes.io/managed-by=Helm`. HTTPRoute labels `app.kubernetes.io/name=graylog`, `app.kubernetes.io/component=graylog`, `app.kubernetes.io/part-of=logging`. No owner reference | No Service named `graylog` was found in the chart or the operator, so the default HTTPRoute rule names a missing Service. The host comes from `graylog.host` or `https://graylog-<NAMESPACE>.<CLOUD_PUBLIC_HOST>/`; with neither, the Ingress rule has no host. `LoggingService.spec.graylog.host` records the host, not whether a route was asked for. No OpenShift Route template exists. [Ingress][l-graylog-ing], [HTTPRoute][l-graylog-route], [Service builder][l-graylog-svc], [host helper][l-graylog-host] |
| VictoriaLogs UI through VMAuth | VictoriaLogs chart | Chart `victorialogs.ingress.install`, default `false`; `victorialogs.httpRoute.install`, default `false`. VictoriaLogs is installed by default. [Values][vl-val] | Ingress and HTTPRoute `vmauth-<fullname>` (default `vmauth-victorialogs`) in the release namespace | `vmauth-<fullname>`, port name `http` (Ingress) or `victorialogs.vmauth.service.port`, default `8427` (HTTPRoute) | Labels `name` and `app.kubernetes.io/name` equal to the object name, `app.kubernetes.io/component=vmauth`, `app.kubernetes.io/part-of=logging-service`, `app.kubernetes.io/managed-by=Helm`; the Service adds `app.kubernetes.io/service-role=auth-proxy` | The VMAuth Service exists only when one of the two flags is `true`. Without hosts, rendering fails unless `CLOUD_PUBLIC_HOST` is set. [Ingress][vl-ing], [HTTPRoute][vl-route], [Service][vl-svc], [helpers][vl-helpers] |
| Jaeger query UI | Jaeger chart | Chart `query.ingress.install`, unset: the Ingress renders when a host resolves (`query.ingress.host`, or `CLOUD_PUBLIC_URL` or `CLOUD_PUBLIC_HOST`) and `GATEWAY_SYSTEM_TYPE` contains `legacy-ingress` (empty counts as `legacy-ingress`). Chart `query.httpRoute.install`, unset: the HTTPRoute renders when `GATEWAY_SYSTEM_TYPE` contains `gateway-api-default` and a host resolves. Chart `query.route.install`, default `false`, deprecated. [Values][j-val] | Ingress, HTTPRoute, and OpenShift Route, all `<jaeger.serviceName>-query` (default `jaeger-query`) | `jaeger-query`, port name `http-query`, `16686`; target port `16688` when `proxy.install` is `true` | Labels `name=jaeger-query`, `app.kubernetes.io/component=query`, `app=jaeger`, `app.kubernetes.io/part-of=jaeger`, `app.kubernetes.io/managed-by=Helm`; no owner reference | The default asks for a route implicitly whenever the cloud public host is set, so an unset `install` is not "not requested". [Ingress][j-ing], [HTTPRoute][j-route], [OpenShift Route][j-osroute], [Service][j-svc], [exposure helper][j-helpers] |
| Profiler UI | profiler-backend chart | Chart `query.ingress.enabled`, default `false`. It gates both kinds; `GATEWAY_SYSTEM_TYPE`, default `legacy-ingress`, picks Ingress, HTTPRoute, or both. [Values][p-val] | Ingress and HTTPRoute `<fullname>-query` | `<fullname>-query`, port name `external`, `8080`; the query binary serves the UI under `/ui` | Labels `app.kubernetes.io/name=profiler-backend`, `app.kubernetes.io/instance=<release>`, `app.kubernetes.io/component=query`, `app.kubernetes.io/managed-by=Helm`; no owner reference | Rendering fails without a host or `CLOUD_PUBLIC_HOST`. [Ingress][p-ing], [HTTPRoute][p-route], [Service][p-svc], [UI][p-ui] |

These charts also expose endpoints that are not UIs: the Jaeger collector and HotROD demo routes, the OTeC Sentry
receiver, the Grafana and VictoriaMetrics MCP servers, and the profiler dumps collector, whose route serves dump
downloads. They are left out of the table.

## What limits a structural check

- **Settings outside the cluster.** For the chart rows, the request lives in Helm values. The cluster holds them only
  in the Helm release Secret, which, according to the
  [autodiscovery research](../2026-11-13/autodiscovery.md#access-and-incomplete-results), discovery does not read.
  Without it, a missing Graylog, Jaeger, VictoriaLogs, Goldpinger, or profiler route cannot be told apart from a route
  that was turned off.
- **Implicit requests.** Jaeger query and Graylog render an Ingress by default once a host resolves or the component is
  installed. "Not set" in their values does not mean "not requested".
- **Conditions in the operator.** VMAuth removes the VMSingle and VMAgent Ingress even when it is requested. A missing
  Ingress or Gateway API resource type makes the operator skip the route without an error in the CR. An HTTPRoute with
  no hostname fails reconciliation. A rule that reads only `ingress.install` reports these cases as faults.
- **Backend differs by kind.** VMAlert, Alertmanager, and Prometheus route an Ingress and an HTTPRoute to different
  Services under some settings, and the Graylog HTTPRoute default names a Service that does not exist. A check must read
  the backend from the observed object, not assume it.
- **Custom rules.** A user `rules` list on a Monitoring operator Ingress, or a `rules` list on the Graylog HTTPRoute,
  can route to any Service and port.
- **Routes made elsewhere.** Several charts set `gateway-api-converter.netcracker.com/ignore: "true"` on an Ingress
  when an HTTPRoute exists. This points to a converter that creates HTTPRoutes from Ingresses outside these charts. Its
  source was not found, so the names and labels of the routes it creates are unknown. A route created by hand has no
  owner reference and none of the labels above.
- **Group and kind.** The Monitoring operator creates the HTTPRoute in the API group of its `parentRefs`, which need
  not be `gateway.networking.k8s.io`. Of the inspected charts, only Jaeger still has an OpenShift Route template.
- **What the API cannot show.** A route object, a Service, and ready endpoints do not prove that an Ingress controller
  or Gateway serves the route, that DNS resolves the host, or that TLS is valid. The Monitoring operator adds TLS only
  when a Secret name is given. An HTTPRoute's `status.parents` conditions and an Ingress's `status.loadBalancer` hint at
  acceptance; this research did not check what they hold in practice.
- **Older objects.** The Monitoring operator sets the owner reference only on creation and replaces some legacy
  Ingress names, such as `<ns>-vmsingle`. Routes created by older operator versions can lack the reference.

## Not established

- Which of these UIs production clusters run, and with which values. No cluster capture was used.
- The behavior of the Gateway API converter named by the ignore annotation.
- Whether `prometheus-oauth2-proxy` or `alertmanager-oauth2-proxy` are created by something outside the inspected code.
- UIs in Netcracker repositories other than those listed in [Sources](#sources).

## Recommendation

This section is the author's proposal, not a finding of the source.

1. **Cover first the UIs the Monitoring operator routes, in a VictoriaMetrics installation:** Grafana, VMAuth,
   VMSingle, VMAlert, and VMAlertmanager. Their request is an explicit boolean in `PlatformMonitoring`, which Fleet
   Manager already reads; unset means not requested. The objects have fixed names and a controller owner reference.
   Grafana and VMAuth are installed by default, and VMAuth is the entry to the VictoriaMetrics UI. Each check needs
   the conditions above: the VMSingle Ingress counts as not applicable when VMAuth is installed, and a missing route
   counts as `limitation` when the API does not serve its kind. The check reads the backend from the observed object,
   because VMAlert's differs by kind, and looks up the Grafana Service in `spec.grafana.namespace`. VMAgent can follow
   with the same rule, including the VMAuth condition on its Ingress.
2. **Add Jaeger query and Graylog next, with a narrower outcome.** A route that exists is checked for its Service and
   ready endpoints. A missing route is `recorded`, not `problem`, unless Fleet Manager reads the Helm release values,
   which would need a decision on reading release Secrets. The Graylog HTTPRoute default backend `graylog` is worth
   reporting upstream before a check relies on it.
3. **Leave out for now:** Prometheus, Alertmanager on the Prometheus stack, and Pushgateway, since the fleet uses
   only VictoriaMetrics and these are off by default. Also VMSelect, whose setting the operator cannot read. Goldpinger,
   VictoriaLogs, and the profiler UI are off by default and rendered by charts; add them when clusters show they are
   used.

[m-tree]: https://github.com/Netcracker/qubership-monitoring-operator/tree/693fa284a9c519111fa58dafad11d819d084b5e2
[m-types-ing]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/api/v1/platformmonitoring_types.go#L1619-L1651
[m-types-route]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/api/v1/platformmonitoring_types.go#L598-L607
[m-types-isinstall]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/api/v1/platformmonitoring_types.go#L1864-L1871
[m-types-vmcluster]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/api/v1/platformmonitoring_types.go#L535-L543
[m-chart-vmsingle]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/templates/operator/platformmonitoring.yaml#L436-L447
[m-chart-helper]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/templates/_helpers.tpl#L166-L197
[m-vmsingle-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmsingle/reconciler.go#L63-L98
[m-vmsingle-ing]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmsingle/manifest.go#L253-L452
[m-gw-reconcile]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/gateway/gateway_routes.go#L36-L93
[m-gw-build]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/gateway/gateway_routes.go#L220-L274
[m-gw-group]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/gateway/gateway_routes.go#L488-L514
[m-gw-owner]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/gateway/gateway_routes.go#L96-L111
[m-create]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/utils/common.go#L169-L188
[m-labels]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/utils/labels.go#L11-L58
[m-vars]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/utils/vars.go#L19-L74
[m-val-grafana]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/grafana/values.yaml#L19-L135
[m-grafana-svc]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/grafana/manifest.go#L142-L167
[m-grafana-ing]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/grafana/manifest.go#L1025-L1060
[m-grafana-cr]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/grafana/manifest.go#L225-L229
[m-val-vm-single]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L307-L427
[m-val-vm-agent]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L577-L703
[m-val-vm-am]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L954-L1071
[m-val-vm-alert]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L1260-L1359
[m-val-vm-auth]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L1562-L1645
[m-val-vm-cluster]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/victoriametrics/values.yaml#L1907-L2091
[m-vmagent-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmagent/reconciler.go#L73-L104
[m-vmalert-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmalert/reconciler.go#L79-L115
[m-vmalert-ann]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmalert/manifest.go#L645-L655
[m-vmam-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmalertmanager/reconciler.go#L79-L110
[m-vmauth-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmauth/reconciler.go#L72-L103
[m-vmuser]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/victoriametrics/vmuser/manifest.go#L54-L84
[m-val-prom]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/prometheus/values.yaml#L12
[m-prom-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/prometheus/reconciler.go#L62-L97
[m-val-am]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/values.yaml#L380-L532
[m-am-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/alertmanager/reconciler.go#L51-L86
[m-am-svc]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/alertmanager/manifest.go#L243-L275
[m-val-pg]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/values.yaml#L1440-L1613
[m-pg-rec]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/pushgateway/reconciler.go#L50-L80
[m-val-gp]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/goldpingerExporter/values.yaml#L59-L77
[m-val-gp-parent]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/values.yaml#L1913-L1915
[m-gp-ing]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/charts/qubership-monitoring-operator/charts/goldpingerExporter/templates/ingress.yaml#L1-L61
[l-tree]: https://github.com/Netcracker/qubership-logging-operator/tree/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9
[l-val-graylog]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-logging-operator/values.yaml#L215-L260
[l-val-graylog-install]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-logging-operator/values.yaml#L124-L129
[l-graylog-ing]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-logging-operator/templates/graylog/ingress.yaml#L1-L44
[l-graylog-route]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-logging-operator/templates/graylog/httproute.yaml#L1-L52
[l-graylog-svc]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/internal/builder/graylog/graylog.go#L16-L64
[l-graylog-host]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-logging-operator/templates/_helpers.tpl#L205-L216
[vl-val]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-victorialogs/values.yaml#L194-L221
[vl-ing]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-victorialogs/templates/ingress.yaml#L1-L50
[vl-route]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-victorialogs/templates/httproute.yaml#L1-L38
[vl-svc]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-victorialogs/templates/vmauth-service.yaml#L1-L25
[vl-helpers]: https://github.com/Netcracker/qubership-logging-operator/blob/bce73e523ffb980e0f2a71d1d4c3590bd68ec6e9/charts/qubership-victorialogs/templates/_helpers.tpl#L26-L116
[j-tree]: https://github.com/Netcracker/qubership-jaeger/tree/6527760b69739db8722e19b45bb51fadb88e6b64
[j-val]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/values.yaml#L1416-L1472
[j-ing]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/templates/query/ingress.yaml#L1-L52
[j-route]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/templates/query/httproute.yaml#L1-L43
[j-osroute]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/templates/query/route.yaml#L1-L27
[j-svc]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/templates/query/service.yaml#L1-L47
[j-helpers]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/charts/qubership-jaeger/templates/_helpers.tpl#L10-L105
[p-tree]: https://github.com/Netcracker/qubership-profiler-agent/tree/eb0ab728fad8769f8a258a82be4a4bafb0f33921
[p-val]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/deploy/charts/profiler-backend/values.yaml#L111-L146
[p-ing]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/deploy/charts/profiler-backend/templates/query-ingress.yaml#L1-L41
[p-route]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/deploy/charts/profiler-backend/templates/query-httproute.yaml#L1-L29
[p-svc]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/deploy/charts/profiler-backend/templates/query-service.yaml#L1-L18
[p-ui]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/apps/ui/README.md#L1-L4
[o-tree]: https://github.com/Netcracker/qubership-open-telemetry-collector/tree/a5ec6f9515a2c02b003285c9d750588ff71ae568
[r-tree]: https://github.com/Netcracker/qubership-grafana-reporter/tree/a90838db960294f6295b54b858e9c47f160307c0
[g-tree]: https://github.com/Netcracker/qubership-graylog-auth-proxy/tree/d0371f7e8dc5186da94252fbaa679a52de345573
