# Tracing and profiling defaults for checks 20 to 22, 28, and 29

Checks 20 to 22, 28, and 29 of [T006](../../../docs/tasks/T006-check-selection.md) read environment variables of
application containers, and their result for a container that leaves a variable unset depends on where the default
comes from. This report answers open questions 3, 4, and 5 of T006 and collects the facts behind question 6. It extends
[the tracing report](../2026-11-13/tracing.md) and [the profiling report](../2026-11-13/profiling.md) of
November 13, 2026, and corrects one finding of the profiling report: the Qubership Java profiler images set
`NC_DIAGNOSTIC_MODE=off` in the image, so an unset value in the Pod spec does not turn profiling on for them.

Research date: December 15, 2026. The source was read at the commits below. No Helm render, image inspection, or
cluster capture was made. One test was run: a YAML parse of an unquoted `off` with `sigs.k8s.io/yaml` v1.6.0, the
library Helm 3 reads values files with. The findings describe source and defaults; they do not establish which
revisions, images, or values run in production clusters.

## Sources

| Repository | Inspected commit | What was read |
| --- | --- | --- |
| [Netcracker/qubership-diag-proxy][dp-tree] | `7662e0d8f07c1300094b9948eca76e19c0e2bdc9`, `main`, 2026-12-15 | `README`, `docs/examples.md`, the chart (`values.yaml`, Deployment, Service, helpers), the nginx render script, and the history of `values.yaml`. |
| [Netcracker/qubership-profiler-agent][pa-tree] | `eb0ab728fad8769f8a258a82be4a4bafb0f33921`, `main`, 2026-12-15; release `v4.0.11` at `8b6b0de2f2e19658efccf9c86b27fcb921af4399` | `diag-bootstrap.sh` and `diag-lib.sh` on `main` and at `v4.0.11`, the fix commit `679a9c68b981efd22b549d511cf2bd264e7bbd2e`, diagtools constants, `docs/add-cdt-agent.md`, `docs/installation_collector.md`, the `gateway` chart values, and the plan `docs/plans/2026-11-30-otel-gateway.md`. |
| [Netcracker/qubership-core-base-images][bi-tree] | `fe311f4c6a3c9975faffe7308f2ca91ee61ec002`, `main`, 2026-12-09; tags `v2.2.2` (`c42a6208ce2a746b027f715425f3c538e601834d`) and `v2.2.3` (`cd57c0919d13f8a05b27a088478b9ee27d88632b`) | Every image Dockerfile, `images/entrypoint.sh`, `README`, and the history of the Java profiler Dockerfiles. |
| [Netcracker/qubership-jaeger][j-tree] | `6527760b69739db8722e19b45bb51fadb88e6b64`, `main`, 2026-12-15 | `docs/installation.md`; the platform tracing contract and the Java migration recipe under `agent-packages/otel_sdk_migration`. |
| [Netcracker/qubership-open-telemetry-collector][o-tree] | `a5ec6f9515a2c02b003285c9d750588ff71ae568`, `main`, 2026-12-15 | Chart `values.yaml` and the generated collector configuration. |
| Qubership core services: [config-server][cs-tree], [control-plane][cp-tree], [core-operator][co-tree], [dbaas-agent][da-tree], [maas-agent][ma-tree], [paas-mediation][pm-tree], [site-management][sm-tree], [facade-operator][fo-tree], [ingress-gateway][ig-tree] | `3d9ebfa0…`, `0a1cf11c…`, `f8b8dd43…`, `a54f913b…`, `bd555df9…`, `fe603c7e…`, `1efa70f1…`, `1ab7eb1c…`, `3f1e5172…` (full SHAs in the links) | Chart values and Deployment templates; config-server `application.yml`; control-plane tracing properties and listener builder; ingress-gateway `deployments/run.sh`. |
| Go libraries: [qubership-core-lib-go-actuator-common][ac-tree], [qubership-core-lib-go-fiber-server-utils][fs-tree] | `7d17c1a5ae390c972745b31018f4db85229b272a`, `71be529aba3e6d253bf4975b1cc547e3dc28464c` | The Zipkin tracer setup and the tracing parameter tables in the `README` files. |
| Other Qubership sources: [qubership-integration-platform][ip-tree], [qubership-core-test-apps][ta-tree], [qubership-envgene][eg-tree], [qubership-zookeeper][zk-tree], [qubership-monitoring-operator][mo-tree], [qubership-mini-core][mc-tree], [qubership-istio][is-tree], [qubership-trino][tr-tree] | `513bca01…`, `24056a92…`, `4fd6d5a4…`, `758ab974…`, `693fa284…`, `4152b457…`, `e53605a6…`, `f7c643cf…` (full SHAs in the links) | Tracing settings in application configuration; an EnvGene cloud passport sample; the ZooKeeper diagnostics wiring; label helpers and documents that name the technology label. |
| Upstream: [open-telemetry/opentelemetry-specification][os-tree], [open-telemetry/opentelemetry-java][oj-tree], [spring-projects/spring-boot][sb-tree], [envoyproxy/envoy][en-tree] | `e06d0d093240f12822c7fe8b54eabc515c206809`, `707d6177b9f09d434e23d580bee000974dec2980`, `1f2816dd439d58c2ddaf6ee3e8d9cbfc8b75af23`, `1821ac4ef36c0c009eebb7e10901c7e99dd21a52` | SDK environment variables and samplers; the Java ratio sampler; Spring Boot sampling properties; the Envoy `overall_sampling` field. Upstream `main` can be newer than the versions applications use. |

GitHub code search over the `Netcracker` organization returns at most 100 hits per query. Searches for
`nc-diagnostic-agent`, `TRACING_HOST`, `TRACING_SAMPLER_PROBABILISTIC`, and `app.kubernetes.io/technology` were used to
find the files above; the technology label search hit the cap, so its list of values is a sample.

## Unset `TRACING_HOST` and `NC_DIAGNOSTIC_AGENT_SERVICE` (question 3)

### Answer about the host

`nc-diagnostic-agent` is the documented default host for both variables, but no single library or image supplies it.
The profiler start script supplies it for `NC_DIAGNOSTIC_AGENT_SERVICE`. For `TRACING_HOST`, each application supplies
its own default, and the Qubership Go tracing library has none. The name is meant to be a Service in each application
namespace, reached by its short name. The `qubership-diag-proxy` chart creates that Service, but its default Service
name is `diag-proxy`, so an installation gets `nc-diagnostic-agent` only by overriding `SERVICE_NAME`. The proxy
forwards both signals: profiler traffic to the profiler collector and every trace protocol to the Jaeger collector.
With its defaults, traces go to `jaeger-collector.jaeger.svc` and do not pass through the OpenTelemetry Collector.

### Where the default comes from

| Component | Variable | Default when unset | Source |
| --- | --- | --- | --- |
| Profiler start script, in every image that sources it | `NC_DIAGNOSTIC_AGENT_SERVICE` | `REMOTE_DUMP_HOST` if set, otherwise `nc-diagnostic-agent`. Applied only when `NC_DIAGNOSTIC_MODE` resolves to `dev` or `prod`. | [diag-bootstrap.sh:146-161][pa-bootstrap-host] |
| Profiler diagtools binary | `NC_DIAGNOSTIC_AGENT_SERVICE` | `nc-diagnostic-agent` | [constants.go:28][pa-diag-const] |
| Spring Boot core services (config-server, integration-platform engine) | `TRACING_HOST` | `nc-diagnostic-agent`, written as `${TRACING_HOST:nc-diagnostic-agent}` in each service's own `application.yml` | [config-server application.yml:47-50][cs-app], [engine application.yml:131-133][ip-app] |
| Quarkus test application | `TRACING_HOST` | `nc-diagnostic-agent`, in `application.properties` | [application.properties:22][ta-props] |
| Envoy ingress gateway (C++) | `TRACING_HOST` | `nc-diagnostic-agent`, in the start script | [run.sh:51-52][ig-run] |
| Go tracing library `actuator-common` | `TRACING_HOST` (read as `tracing.host`) | No default. With tracing enabled and an empty host, the tracer is not registered and an error is returned. | [zipkin.go:47-66,114-124][ac-zipkin], [README.md:182][ac-readme], [fiber-server-utils README.md:221-229][fs-readme] |
| Platform tracing contract | `TRACING_HOST` | `nc-diagnostic-agent` "in the same namespace"; `open-telemetry-collector` is named as an alternative in some clusters | [platform-tracing-guide.md:17-45][j-contract] |

The core service charts set the variables in `values.yaml` and always render them into the container: config-server,
control-plane, core-operator, dbaas-agent, maas-agent, paas-mediation, site-management, and facade-operator all have
`TRACING_HOST: 'nc-diagnostic-agent'`, and the Java charts also have `NC_DIAGNOSTIC_AGENT_SERVICE: nc-diagnostic-agent`
([config-server values.yaml:11-16][cs-values], [config-server deployment.yaml:179-184,211-214][cs-deploy],
[control-plane values.yaml:14-17][cp-values], [core-operator values.yaml:11-16][co-values],
[dbaas-agent values.yaml:11-13][da-values]). For these services the variable is present in the Pod spec, and the
unset case does not arise. The EnvGene cloud passport sample sets `TRACING_HOST: tracing-agent` for the whole cloud
([passport.yml:63-66][eg-passport]), so an installation can use a different hostname everywhere.

### What creates the Service, and where it runs

- The profiler installation guide recommends the proxy, says the default of `NC_DIAGNOSTIC_AGENT_SERVICE` points at it,
  and says it is deployed in each namespace with applications, not in the profiler namespace
  ([installation_collector.md:41-57,861-888][pa-install]). The diag-proxy `README` says the same for its chart
  ([README.md:13-27,48-58][dp-readme]).
- The Service is created by the `diag-proxy` chart of `qubership-diag-proxy`. Its name is `.Values.SERVICE_NAME`, whose
  default is `diag-proxy`, and has been since the first chart commit ([values.yaml:1-2][dp-values],
  [service.yaml:1-40][dp-service]). No public `Netcracker` chart was found that sets `SERVICE_NAME` to
  `nc-diagnostic-agent`; that value has to come from installation values. The Jaeger installation guide looks for the
  proxy by the label `app.kubernetes.io/name=qubership-diag-proxy` ([installation.md:2028-2056][j-install]), and the
  profiler guide by `app.kubernetes.io/name=nc-diagnostic-agent`. The proxy's name differs between documents.
- A short hostname resolves through the Pod's DNS search path, so `nc-diagnostic-agent` names a Service in the Pod's
  own namespace. The bootstrap also accepts a qualified name such as `nc-diagnostic-agent.<namespace>`
  ([diag-bootstrap.sh:126-144][pa-bootstrap-host]).
- The chart's default image is `ghcr.io/netcracker/diag-proxy:main`, and its workload labels include
  `app.kubernetes.io/part-of: esc` and `app.kubernetes.io/component: backend` ([_helpers.tpl:7-12][dp-helpers],
  [deployment.yaml:1-27][dp-deploy]).

### What the Service forwards to

The proxy is nginx. Its render script forwards each port as follows
([100-render-agent-config.sh:11-26,170-266][dp-render], [values.yaml:53-102][dp-values]):

| Ports | Traffic | Upstream when only the chart defaults are set |
| --- | --- | --- |
| 1715 (TCP), 8080 (HTTP) | Profiler agent calls and dump uploads | `esc-collector-service.<ESC_COLLECTOR_NS>.svc` and `esc-static-service.<ESC_COLLECTOR_NS>.svc`; chart default `ESC_COLLECTOR_NS: profiler`. `ESC_COLLECTOR_HOST` and `ESC_STATIC_HOST` override them. |
| 4317, 4318 (OTLP), 14250, 14267, 14268 (Jaeger), 9411 (Zipkin) | Traces | `jaeger-collector.<JAEGER_NS>.svc`; chart default `JAEGER_NS: jaeger`. `JAEGER_COLLECTOR_HOST` overrides it, and `ZIPKIN_COLLECTOR_HOST` overrides 9411. |
| 8888 | Probes | Answered by the proxy itself. |

The proxy sends traces to the OpenTelemetry Collector only where `JAEGER_COLLECTOR_HOST` names it. The collector's own
chart is a separate release: its Service is `qubership-open-telemetry-collector`, and its OTLP exporter goes to
`JAEGER_COLLECTOR_HOST`, then `TRACING_HOST`, then `jaeger-app-collector.jaeger` ([values.yaml:5][o-values],
[metrics_collector_config.yaml:34,155][o-config]). The proxy's upstreams are Pod environment variables, which the
Kubernetes API returns, so the path from the proxy onward can be read without the proxy's rendered nginx configuration.

A replacement is in progress. The `gateway` chart in `qubership-profiler-agent` runs the Qubership OpenTelemetry
Collector image with profiler extensions, per application namespace, and is meant to take over the
`nc-diagnostic-agent` Service name. Its default trace upstream is `jaeger-collector.jaeger.svc:4317`. The plan states
that none of its pull requests takes over the Service or changes an installation; a later stage does
([gateway values.yaml:22-35][pa-gateway], [otel-gateway plan:104-105,155,1420-1432][pa-plan]).

### Observations from the same sources

- The diag-proxy Service selects Pods by the label `name: <SERVICE_NAME>`, while the Deployment's Pod template carries
  `app.kubernetes.io/name` and no `name` label ([service.yaml:39-40][dp-service], [deployment.yaml:21-27][dp-deploy]).
  Read from the templates alone, a release of this chart gets a Service that selects no Pod. A deployer that adds a
  `name` label would hide this. No render or cluster was checked.
- The proxy's default profiler upstream is `esc-collector-service`, while the current `profiler-backend` chart names
  its agent Service `<fullname>-collector-agent` ([profiling report, PRF-QUB-010][prf-report]). With the current
  backend chart, the proxy reaches the collector only through an explicit `ESC_COLLECTOR_HOST`.

### Limits of the findings about the host

Installation values, including the real `SERVICE_NAME`, `JAEGER_COLLECTOR_HOST`, and global `TRACING_HOST`, are not in
public repositories. Whether a fleet names the proxy `nc-diagnostic-agent`, `diag-proxy`, or something else was not
established. An application that builds its tracing setup in code can use a default not listed here.

## Unset `NC_DIAGNOSTIC_MODE` (question 4)

### Answer about the profiler mode

The start script still treats an unset `NC_DIAGNOSTIC_MODE` as `prod`, both on `main`
([diag-bootstrap.sh:109-124][pa-bootstrap-mode]) and in release `v4.0.11`
([diag-bootstrap.sh:109-120][pa-bootstrap-4011]). The earlier research is
right about the script and wrong about the images in use. Since `qubership-core-base-images` `v2.2.3` (February 20,
2026), every Qubership Java profiler image sets `ENV NC_DIAGNOSTIC_MODE=off`, so the script never sees the variable
unset in those images. A container from these images with no `NC_DIAGNOSTIC_MODE` in its Pod spec runs with profiling
off. The Kubernetes API does not show image `ENV` values, so Fleet Manager cannot tell an image default of `off` from an
image that has no default.

### Evidence about the profiler mode

- `images/java-21-alpine-prof`, `java-21-ubi-prof`, `java-25-alpine-prof`, and `java-25-ubi-prof` set
  `NC_DIAGNOSTIC_MODE=off` ([java-21-alpine-prof Dockerfile:23-31][bi-21], [java-25-alpine-prof Dockerfile:15][bi-25]).
  The `README` says these images have the profiler off by default ([README.md:560-573][bi-readme]).
- The default was added by commit `cd57c09`, titled "bugfix: restore BWC, set NC_DIAGNOSTIC_MODE=off as default
  value", which is tag `v2.2.3`. Tag `v2.2.2` ships the `java-21-prof` image with `/app/diag` and
  without this `ENV` ([v2.2.3 commit][bi-fix]). An application built on such an older image gets `prod` when its Pod
  spec leaves the variable unset. Releases before `v2.2.2` were not checked one by one.
- The entrypoint sources `/app/diag/diag-bootstrap.sh` only when the file exists, and copies `X_JAVA_ARGS` into
  `JAVA_TOOL_OPTIONS` ([entrypoint.sh:170-174,215-217][bi-entry]). Only the four profiler images contain `/app/diag`.
  The core, Node.js, Python, nginx, and plain Java 25 images do not, so `NC_DIAGNOSTIC_MODE` has no effect there.
- Infrastructure components follow their own rules. The ZooKeeper operator adds `NC_DIAGNOSTIC_MODE` to the Pod only
  for `dev` or `prod` (chart default `mode: "disable"`), and the ZooKeeper image defaults it to `off` with the
  bootstrap call commented out ([zookeeper_provider.go:254-262][zk-provider], [values.yaml:168-170][zk-values],
  [docker-entrypoint.sh:154-156][zk-entry]). This Java Pod has no `NC_DIAGNOSTIC_MODE` and runs without the profiler.
- The Java core charts render the variable with `'off'` as the chart default ([config-server values.yaml:15][cs-values],
  [core-operator values.yaml:15][co-values]).

### Values other than unset

| Pod spec value | Result in the start script | Source |
| --- | --- | --- |
| `prod` | Agent attached, diagtools scheduler started | [diag-bootstrap.sh:194-199][pa-bootstrap-mode] |
| `dev` | Downloads an agent update from the profiler static service, then runs as `prod`; falls back to `prod` if the download fails | [diag-bootstrap.sh:174-192][pa-bootstrap-mode] |
| Any other value, such as `off`, `false`, or `disable` | Initialization skipped | [diag-bootstrap.sh:194-199][pa-bootstrap-mode] |
| Empty string (`value: ""`) | `v4.0.11` and earlier: `prod`, which overrides the image's `off`. `main` since commit `679a9c6` of December 14, 2026: `off`. No release contains the fix yet; `v4.0.12` is a draft, and the base images use `4.0.11`. | [v4.0.11:109-120][pa-bootstrap-4011], [fix commit][pa-fix] |
| Unset, with legacy `PROFILER_ENABLED=true` | `dev`; any other nonempty `PROFILER_ENABLED` gives `off`. In the base images the `ENV` value takes precedence, so `PROFILER_ENABLED` alone has no effect there. | [diag-bootstrap.sh:109-115][pa-bootstrap-mode], [README.md:569-571][bi-readme] |

A Helm template such as `value: '{{ .Values.NC_DIAGNOSTIC_MODE }}'` renders the empty string when the value is missing,
which is the case the fix addresses. The profiler integration guide shows `NC_DIAGNOSTIC_MODE: off` unquoted in
`values.yaml` ([add-cdt-agent.md:20-53][pa-guide]). `sigs.k8s.io/yaml` v1.6.0 parses an unquoted `off` as the boolean
`false`, and a quoted `'off'` as the string `off`, so a chart that follows the guide puts `false` into the Pod. The
start script treats `false` like `off`.

### `NC_DIAGNOSTIC_ESC_ENABLED=false`

The setting matters only when the mode is `dev` or `prod`, because only then does the script build the JVM options
([diag-bootstrap.sh:163-172][pa-bootstrap-mode]). `diag-lib.sh` then reads it as follows
([diag-lib.sh:3-67][pa-lib]):

- Only the exact lowercase string `false` turns attachment off. `False`, `0`, and `no` leave it on.
- An empty or unset variable is read from a properties file that diagtools fills from Consul, the config server, or
  ZooKeeper when one of them is configured ([diag-bootstrap.sh:84-107][pa-bootstrap-mode]). That value cannot be seen
  through the Kubernetes API.
- `false` removes only the `-javaagent` option. The diagtools scheduler still starts, and heap dump and GC log options
  are still added, unless `DIAGNOSTIC_CENTER_DUMPS_ENABLED` and `NC_DIAGNOSTIC_DUMPS_ENABLED` are also `false`.
- The integration guide calls the switch `NC_DIAGNOSTIC_CDT_ENABLED` ([add-cdt-agent.md:189-195][pa-guide]). The script
  reads only `NC_DIAGNOSTIC_ESC_ENABLED`, as the earlier report found.

### Limits of the findings about the profiler mode

The source shows what the public base images and the released profiler do. Images built from older or internal base
images, and images that source the bootstrap from their own entrypoint, can behave differently, and nothing in the Pod
spec says which base image an application uses. An image tag or the `Base image version` log line would; Fleet Manager
reads neither.

## Technology label (question 5)

### Answer about the label

The label is `app.kubernetes.io/technology`. No document in the public `Netcracker` repositories defines it, its
allowed values, or which objects must carry it. It appears as a convention that charts and operators follow, and one
chart document says deployment validators require it. The values found are `go`, `java-springboot`, `java-quarkus`,
`java-others`, `python`, `node-js`, `nginx`, `cpp`, and `csharp`.

### Evidence about the label

- The core service charts set it on the Deployment and on the Pod template: `java-springboot` for config-server,
  `java-quarkus` for core-operator, `go` for control-plane and dbaas-agent, `cpp` for ingress-gateway
  ([config-server deployment.yaml:14,55][cs-deploy], [core-operator deployment.yaml:14,55][co-deploy],
  [dbaas-agent deployment.yaml:14,55][da-deploy]).
- Infrastructure operators set it on the workloads they create: ZooKeeper sets `java-others`
  ([zookeeper_provider.go:134][zk-labels]); the monitoring and logging operators have a shared label helper with a
  `Technology` field ([labels.go:88-128][mo-labels]).
- The Istio chart documents the label on istiod "for deployment validators that require them"
  ([installation.md:304][is-doc]). The mini-core migration guide lists it among labels that change
  ([06-replacing-config-server.md:45][mc-doc]). The Trino `README` shows `java-others` ([README.md:295-298][tr-readme]).
- The observability charts read for this report do not set it on the proxy or the collector: the `diag-proxy` chart
  has no such label ([deployment.yaml:1-27][dp-deploy]).
- Fleet Manager's own test fixtures carry the label on eight objects: Kafka Services and EndpointSlices with
  `java-others`, and the monitoring operator and cert-exporter Deployments with `go`. These are fixtures, not a fleet
  sample.

### Limits of the findings about the label

How many services in a real fleet carry the label was not established: this needs a cluster capture. The values above
come from a code search capped at 100 hits. A `java-*` value says the service runs on the JVM, not that its image
contains the profiler: ZooKeeper is `java-others` and does not use it, and the plain Java 25 base images have no
profiler.

## Sampling defaults and the value `0` (context for question 6)

This section states facts only; the decision belongs to the owner.

### `TRACING_SAMPLER_PROBABILISTIC`

- The platform contract gives the default `0.01` and the allowed range `0.01`–`1.0`, so `0` is outside the contract
  range. `TRACING_SAMPLER_CONST` allows `0` or `1`, default `1`; `TRACING_SAMPLER_RATELIMITING` allows `>= 0`, default
  `10` ([platform-tracing-guide.md:27-35][j-contract]).
- Spring Boot core services map it to `management.tracing.sampling.probability` with the default `0.01`
  ([config-server application.yml:29-36][cs-app], [engine application.yml:125-130][ip-app]). Spring Boot's own default,
  where an application does not map the variable, is `0.10` ([TracingProperties.java:73-76][sb-props]). Current Spring
  Boot builds the sampler as `ParentBased(TraceIdRatioBased(probability))` by default
  ([OpenTelemetryTracingProperties.java:31-34][sb-otel-props],
  [OpenTelemetryTracingAutoConfiguration.java:127-138][sb-auto]).
- The control plane multiplies the value by 100 and sets it as the Envoy `overall_sampling` percent of the gateways it
  configures; its own default is `0.01`, which gives 1% ([props.go:47-54][cp-props], [listener.go:245][cp-listener]).
  Envoy applies `overall_sampling` as an upper limit after all other sampling decisions, including client-requested
  tracing ([http_connection_manager.proto:189-197][en-hcm]).
- The Go library `actuator-common` does not read this variable. It samples by rate only, default 10 traces per second,
  and refuses a rate of `0` or less: the tracer is not registered and an error is returned
  ([zipkin.go:47-66,107-124][ac-zipkin]).

### `OTEL_TRACES_SAMPLER` and `OTEL_TRACES_SAMPLER_ARG`

- `OTEL_TRACES_SAMPLER` defaults to `parentbased_always_on`. `OTEL_TRACES_SAMPLER_ARG` is used only when
  `OTEL_TRACES_SAMPLER` is set; for `traceidratio` and `parentbased_traceidratio` it is a probability in `[0..1]`,
  default `1.0`. An invalid argument is logged and ignored, as if unset
  ([sdk-environment-variables.md:120-121,134-148][os-env]).
- The Qubership Java migration recipe maps `TRACING_SAMPLER_PROBABILISTIC` to
  `OTEL_TRACES_SAMPLER=parentbased_traceidratio` with `OTEL_TRACES_SAMPLER_ARG=${TRACING_SAMPLER_PROBABILISTIC}`
  ([config-migration.md:23-24,128-129][j-recipe]).

### What `0` does

| Setting | Effect of `0` | Source |
| --- | --- | --- |
| `traceidratio` with argument `0` | No trace is sampled. The Java SDK uses `Long.MIN_VALUE` as the bound so that no trace ID passes. | [TraceIdRatioBasedSampler.java:37-51][oj-ratio] |
| `parentbased_traceidratio` with argument `0`, and Spring Boot's default sampler with probability `0` | Root spans are never sampled. A span whose parent arrives sampled from another service is still sampled, because `ParentBased` uses `AlwaysOn` for a sampled parent by default. The service records spans only inside traces that an upstream service started and sampled. | [sdk.md:605-634][os-parent], [OpenTelemetryTracingAutoConfiguration.java:127-138][sb-auto] |
| Control-plane gateways (Envoy) | `overall_sampling` of 0%: the gateway traces no request, including requests that ask for tracing. | [props.go:47-54][cp-props], [http_connection_manager.proto:189-197][en-hcm] |
| `TRACING_SAMPLER_CONST=0` | The contract defines `0` as the constant "sample nothing" choice. | [platform-tracing-guide.md:27-35][j-contract] |
| Go `actuator-common`, `TRACING_SAMPLER_RATELIMITING=0` | Configuration error; tracing is not set up. | [zipkin.go:114-124][ac-zipkin] |

The tail sampling in the OpenTelemetry Collector and Jaeger remote sampling are separate controls, covered by TRC-012
and TRC-015 in [the tracing report](../2026-11-13/tracing.md#collector-and-jaeger-configuration).

## Notes for the analysis

These follow from the findings above and are not decisions.

- Checks 22 and 29 cannot treat `nc-diagnostic-agent` as the OpenTelemetry Collector. With chart defaults it is the
  nginx proxy, it sends traces to the Jaeger collector, and the proxy's Pod environment names the next hop.
- The unset case of `TRACING_HOST` is rare for core services, whose charts always render the variable. Applications
  outside the core charts are where an unset value appears, and their default depends on the framework.
- For check 28, an unset `NC_DIAGNOSTIC_MODE` means `off` on base images `v2.2.3` and later and `prod` on older ones,
  and the Pod spec does not show which. An empty string currently means `prod` on released profiler versions.

[dp-tree]: https://github.com/Netcracker/qubership-diag-proxy/tree/7662e0d8f07c1300094b9948eca76e19c0e2bdc9
[dp-readme]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/README.md#L13-L58
[dp-values]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/charts/diag-proxy/values.yaml#L1-L102
[dp-service]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/charts/diag-proxy/templates/service.yaml#L1-L40
[dp-deploy]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/charts/diag-proxy/templates/deployment.yaml#L1-L27
[dp-helpers]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/charts/diag-proxy/templates/_helpers.tpl#L7-L12
[dp-render]: https://github.com/Netcracker/qubership-diag-proxy/blob/7662e0d8f07c1300094b9948eca76e19c0e2bdc9/src/nginx/100-render-agent-config.sh#L11-L266
[pa-tree]: https://github.com/Netcracker/qubership-profiler-agent/tree/eb0ab728fad8769f8a258a82be4a4bafb0f33921
[pa-bootstrap-mode]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/apps/agent/diagtools/scripts/diag-bootstrap.sh#L84-L199
[pa-bootstrap-host]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/apps/agent/diagtools/scripts/diag-bootstrap.sh#L126-L161
[pa-bootstrap-4011]: https://github.com/Netcracker/qubership-profiler-agent/blob/8b6b0de2f2e19658efccf9c86b27fcb921af4399/apps/agent/diagtools/scripts/diag-bootstrap.sh#L109-L120
[pa-fix]: https://github.com/Netcracker/qubership-profiler-agent/commit/679a9c68b981efd22b549d511cf2bd264e7bbd2e
[pa-lib]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/apps/agent/diagtools/scripts/diag-lib.sh#L3-L67
[pa-diag-const]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/apps/agent/diagtools/constants/constants.go#L28
[pa-guide]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/docs/add-cdt-agent.md#L20-L195
[pa-install]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/docs/installation_collector.md#L41-L888
[pa-gateway]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/deploy/charts/gateway/values.yaml#L22-L35
[pa-plan]: https://github.com/Netcracker/qubership-profiler-agent/blob/eb0ab728fad8769f8a258a82be4a4bafb0f33921/docs/plans/2026-11-30-otel-gateway.md#L104-L155
[prf-report]: ../2026-11-13/profiling.md#qubership-profiler
[bi-tree]: https://github.com/Netcracker/qubership-core-base-images/tree/fe311f4c6a3c9975faffe7308f2ca91ee61ec002
[bi-21]: https://github.com/Netcracker/qubership-core-base-images/blob/fe311f4c6a3c9975faffe7308f2ca91ee61ec002/images/java-21-alpine-prof/Dockerfile#L23-L31
[bi-25]: https://github.com/Netcracker/qubership-core-base-images/blob/fe311f4c6a3c9975faffe7308f2ca91ee61ec002/images/java-25-alpine-prof/Dockerfile#L15
[bi-entry]: https://github.com/Netcracker/qubership-core-base-images/blob/fe311f4c6a3c9975faffe7308f2ca91ee61ec002/images/entrypoint.sh#L170-L217
[bi-readme]: https://github.com/Netcracker/qubership-core-base-images/blob/fe311f4c6a3c9975faffe7308f2ca91ee61ec002/README.md#L560-L573
[bi-fix]: https://github.com/Netcracker/qubership-core-base-images/commit/cd57c0919d13f8a05b27a088478b9ee27d88632b
[j-tree]: https://github.com/Netcracker/qubership-jaeger/tree/6527760b69739db8722e19b45bb51fadb88e6b64
[j-contract]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/agent-packages/otel_sdk_migration/opentelemetry-tracing-common/.apm/skills/opentelemetry-tracing-common/reference/platform-tracing-guide.md#L17-L45
[j-recipe]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/agent-packages/otel_sdk_migration/opentelemetry-tracing-java/.apm/skills/opentelemetry-tracing-java/recipes/config-migration.md#L23-L129
[j-install]: https://github.com/Netcracker/qubership-jaeger/blob/6527760b69739db8722e19b45bb51fadb88e6b64/docs/installation.md#L2028-L2056
[o-tree]: https://github.com/Netcracker/qubership-open-telemetry-collector/tree/a5ec6f9515a2c02b003285c9d750588ff71ae568
[o-values]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/a5ec6f9515a2c02b003285c9d750588ff71ae568/charts/open-telemetry-collector/values.yaml#L5
[o-config]: https://github.com/Netcracker/qubership-open-telemetry-collector/blob/a5ec6f9515a2c02b003285c9d750588ff71ae568/charts/open-telemetry-collector/templates/metrics_collector_config.yaml#L34-L155
[cs-tree]: https://github.com/Netcracker/qubership-core-config-server/tree/3d9ebfa090f5bc7bb18f3c06dbecf70ed2223fb9
[cs-app]: https://github.com/Netcracker/qubership-core-config-server/blob/3d9ebfa090f5bc7bb18f3c06dbecf70ed2223fb9/config-server-core/src/main/resources/application.yml#L29-L50
[cs-values]: https://github.com/Netcracker/qubership-core-config-server/blob/3d9ebfa090f5bc7bb18f3c06dbecf70ed2223fb9/helm-templates/config-server/values.yaml#L11-L16
[cs-deploy]: https://github.com/Netcracker/qubership-core-config-server/blob/3d9ebfa090f5bc7bb18f3c06dbecf70ed2223fb9/helm-templates/config-server/templates/deployment.yaml#L14-L214
[cp-tree]: https://github.com/Netcracker/qubership-core-control-plane/tree/0a1cf11c56cd9fb40da5e50243300c9e3ee6b02b
[cp-values]: https://github.com/Netcracker/qubership-core-control-plane/blob/0a1cf11c56cd9fb40da5e50243300c9e3ee6b02b/helm-templates/control-plane/values.yaml#L14-L17
[cp-props]: https://github.com/Netcracker/qubership-core-control-plane/blob/0a1cf11c56cd9fb40da5e50243300c9e3ee6b02b/control-plane/envoy/cache/builder/common/props.go#L47-L54
[cp-listener]: https://github.com/Netcracker/qubership-core-control-plane/blob/0a1cf11c56cd9fb40da5e50243300c9e3ee6b02b/control-plane/envoy/cache/builder/listener/listener.go#L245
[co-tree]: https://github.com/Netcracker/qubership-core-core-operator/tree/f8b8dd43e7edbccccc2997baf293aeaeb8148338
[co-values]: https://github.com/Netcracker/qubership-core-core-operator/blob/f8b8dd43e7edbccccc2997baf293aeaeb8148338/helm-templates/core-operator/values.yaml#L11-L16
[co-deploy]: https://github.com/Netcracker/qubership-core-core-operator/blob/f8b8dd43e7edbccccc2997baf293aeaeb8148338/helm-templates/core-operator/templates/deployment.yaml#L14-L139
[da-tree]: https://github.com/Netcracker/qubership-core-dbaas-agent/tree/a54f913b92c7155b39e2d923052f1cefee5c3b9e
[da-values]: https://github.com/Netcracker/qubership-core-dbaas-agent/blob/a54f913b92c7155b39e2d923052f1cefee5c3b9e/helm-templates/dbaas-agent/values.yaml#L11-L13
[da-deploy]: https://github.com/Netcracker/qubership-core-dbaas-agent/blob/a54f913b92c7155b39e2d923052f1cefee5c3b9e/helm-templates/dbaas-agent/templates/deployment.yaml#L14-L55
[ma-tree]: https://github.com/Netcracker/qubership-core-maas-agent/tree/bd555df9a0e54bb4d854115d16df8f0ebcd4f6c1
[pm-tree]: https://github.com/Netcracker/qubership-core-paas-mediation/tree/fe603c7e3db2b68a7cb2adf778f4dac1a0b2171f
[sm-tree]: https://github.com/Netcracker/qubership-core-site-management/tree/1efa70f10c3d8879ec22b594290ac72afabf97a1
[fo-tree]: https://github.com/Netcracker/qubership-core-facade-operator/tree/1ab7eb1c82cc34e21ffb2f042b220324a9af0571
[ig-tree]: https://github.com/Netcracker/qubership-core-ingress-gateway/tree/3f1e51728e123681b39bbc4d2447495aef0ef31f
[ig-run]: https://github.com/Netcracker/qubership-core-ingress-gateway/blob/3f1e51728e123681b39bbc4d2447495aef0ef31f/deployments/run.sh#L51-L52
[ac-tree]: https://github.com/Netcracker/qubership-core-lib-go-actuator-common/tree/7d17c1a5ae390c972745b31018f4db85229b272a
[ac-zipkin]: https://github.com/Netcracker/qubership-core-lib-go-actuator-common/blob/7d17c1a5ae390c972745b31018f4db85229b272a/tracing/zipkin.go#L47-L124
[ac-readme]: https://github.com/Netcracker/qubership-core-lib-go-actuator-common/blob/7d17c1a5ae390c972745b31018f4db85229b272a/README.md#L182
[fs-tree]: https://github.com/Netcracker/qubership-core-lib-go-fiber-server-utils/tree/71be529aba3e6d253bf4975b1cc547e3dc28464c
[fs-readme]: https://github.com/Netcracker/qubership-core-lib-go-fiber-server-utils/blob/71be529aba3e6d253bf4975b1cc547e3dc28464c/README.md#L221-L229
[ip-tree]: https://github.com/Netcracker/qubership-integration-platform/tree/513bca011366bead1e874fc3453e179acfe7d5a8
[ip-app]: https://github.com/Netcracker/qubership-integration-platform/blob/513bca011366bead1e874fc3453e179acfe7d5a8/engine/src/main/resources/application.yml#L125-L133
[ta-tree]: https://github.com/Netcracker/qubership-core-test-apps/tree/24056a9299ef6530771c3baa5fc9e336e4b64400
[ta-props]: https://github.com/Netcracker/qubership-core-test-apps/blob/24056a9299ef6530771c3baa5fc9e336e4b64400/mesh-test-service-quarkus/src/main/resources/application.properties#L22
[eg-tree]: https://github.com/Netcracker/qubership-envgene/tree/4fd6d5a4554aaec00a3182520c4806f4b6743c29
[eg-passport]: https://github.com/Netcracker/qubership-envgene/blob/4fd6d5a4554aaec00a3182520c4806f4b6743c29/docs/samples/instance-repository/environments/cluster-01/cloud-passport/passport.yml#L63-L66
[zk-tree]: https://github.com/Netcracker/qubership-zookeeper/tree/758ab974c3e1083ec4b7a13d1deeb4e0147efd7a
[zk-provider]: https://github.com/Netcracker/qubership-zookeeper/blob/758ab974c3e1083ec4b7a13d1deeb4e0147efd7a/operator/controllers/provider/zookeeper_provider.go#L254-L262
[zk-labels]: https://github.com/Netcracker/qubership-zookeeper/blob/758ab974c3e1083ec4b7a13d1deeb4e0147efd7a/operator/controllers/provider/zookeeper_provider.go#L134
[zk-values]: https://github.com/Netcracker/qubership-zookeeper/blob/758ab974c3e1083ec4b7a13d1deeb4e0147efd7a/operator/charts/helm/zookeeper-service/values.yaml#L168-L170
[zk-entry]: https://github.com/Netcracker/qubership-zookeeper/blob/758ab974c3e1083ec4b7a13d1deeb4e0147efd7a/docker-zookeeper/docker/docker-entrypoint.sh#L154-L156
[mo-tree]: https://github.com/Netcracker/qubership-monitoring-operator/tree/693fa284a9c519111fa58dafad11d819d084b5e2
[mo-labels]: https://github.com/Netcracker/qubership-monitoring-operator/blob/693fa284a9c519111fa58dafad11d819d084b5e2/controllers/utils/labels.go#L88-L128
[mc-tree]: https://github.com/Netcracker/qubership-mini-core/tree/4152b457a150110dbbb1fb9920a04bf409bb5950
[mc-doc]: https://github.com/Netcracker/qubership-mini-core/blob/4152b457a150110dbbb1fb9920a04bf409bb5950/core-legacy-api/docs/06-replacing-config-server.md#L45
[is-tree]: https://github.com/Netcracker/qubership-istio/tree/e53605a694d7b37894025191caba3f8cb8430f67
[is-doc]: https://github.com/Netcracker/qubership-istio/blob/e53605a694d7b37894025191caba3f8cb8430f67/docs/public/installation.md#L304
[tr-tree]: https://github.com/Netcracker/qubership-trino/tree/f7c643cf47df8adc6f184eeb67318495c454724c
[tr-readme]: https://github.com/Netcracker/qubership-trino/blob/f7c643cf47df8adc6f184eeb67318495c454724c/README.md#L295-L298
[os-tree]: https://github.com/open-telemetry/opentelemetry-specification/tree/e06d0d093240f12822c7fe8b54eabc515c206809
[os-env]: https://github.com/open-telemetry/opentelemetry-specification/blob/e06d0d093240f12822c7fe8b54eabc515c206809/specification/configuration/sdk-environment-variables.md#L120-L148
[os-parent]: https://github.com/open-telemetry/opentelemetry-specification/blob/e06d0d093240f12822c7fe8b54eabc515c206809/specification/trace/sdk.md#L605-L634
[oj-tree]: https://github.com/open-telemetry/opentelemetry-java/tree/707d6177b9f09d434e23d580bee000974dec2980
[oj-ratio]: https://github.com/open-telemetry/opentelemetry-java/blob/707d6177b9f09d434e23d580bee000974dec2980/sdk/trace/src/main/java/io/opentelemetry/sdk/trace/samplers/TraceIdRatioBasedSampler.java#L37-L51
[sb-tree]: https://github.com/spring-projects/spring-boot/tree/1f2816dd439d58c2ddaf6ee3e8d9cbfc8b75af23
[sb-props]: https://github.com/spring-projects/spring-boot/blob/1f2816dd439d58c2ddaf6ee3e8d9cbfc8b75af23/module/spring-boot-micrometer-tracing/src/main/java/org/springframework/boot/micrometer/tracing/autoconfigure/TracingProperties.java#L73-L76
[sb-otel-props]: https://github.com/spring-projects/spring-boot/blob/1f2816dd439d58c2ddaf6ee3e8d9cbfc8b75af23/module/spring-boot-micrometer-tracing-opentelemetry/src/main/java/org/springframework/boot/micrometer/tracing/opentelemetry/autoconfigure/OpenTelemetryTracingProperties.java#L31-L34
[sb-auto]: https://github.com/spring-projects/spring-boot/blob/1f2816dd439d58c2ddaf6ee3e8d9cbfc8b75af23/module/spring-boot-micrometer-tracing-opentelemetry/src/main/java/org/springframework/boot/micrometer/tracing/opentelemetry/autoconfigure/OpenTelemetryTracingAutoConfiguration.java#L127-L138
[en-tree]: https://github.com/envoyproxy/envoy/tree/1821ac4ef36c0c009eebb7e10901c7e99dd21a52
[en-hcm]: https://github.com/envoyproxy/envoy/blob/1821ac4ef36c0c009eebb7e10901c7e99dd21a52/api/envoy/extensions/filters/network/http_connection_manager/v3/http_connection_manager.proto#L189-L197
