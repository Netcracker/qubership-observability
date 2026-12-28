---
title: ServiceMonitor wiring
node: monitoring.operators.application-scrape
scope: service
values:
  - value: selected and structurally wired
    status: ok
    when: >-
      The backend selects the monitor. Every endpoint on its scrape object has a named `port` that at least one selected
      Service exposes in step 6. The Service in this entry exposes at least one of those ports, and step 7
      shows a ready endpoint for every matching port.
    meaning: The backend has the objects it needs to build scrape targets for the Service.
  - value: monitor unselected
    status: problem
    when: >-
      The backend owned by the PlatformMonitoring excludes the monitor, regardless of its Service selector or endpoint ports.
      Compare the selectors in steps 2 and 3 with the object labels in steps 1 and 4 and the namespace labels in
      step 5. Prometheus selects no monitors with an unset monitor selector. VMAgent reads the converted
      scrape with the monitor's namespace and name. With both selectors unset, it selects that scrape only if
      `selectAllByDefault` is true. When a namespace selector applies, unset means the backend's own namespace and
      an empty selector matches all namespaces.
    meaning: The active backend does not build targets from this monitor.
  - value: no selected service
    status: problem
    when: >-
      The backend selects the monitor, but the scrape object's valid Service selector matches no Service in
      step 6 in the target namespaces. The scrape object targets all namespaces if `any` is true, the listed namespaces
      if `matchNames` is nonempty, and its own namespace otherwise.
    meaning: The monitor has no Service from which to build scrape targets.
  - value: no scrape endpoints
    status: problem
    when: The backend selects the monitor and its effective endpoint list is empty.
    meaning: The selected monitor defines no scrape job.
  - value: named port missing
    status: problem
    when: >-
      The backend selects the monitor and every endpoint on its scrape object has a named `port`. Step 6 finds selected
      Services, but at least one endpoint port is absent from all of them. Each selected Service gets an entry
      naming the missing ports, even when the EndpointSlice read in step 7 is unavailable.
    meaning: The monitor and its Services disagree on the port names to scrape.
  - value: no ready endpoint
    status: problem
    when: >-
      The backend selects the monitor. Every endpoint on its scrape object has a named `port` that at least one selected
      Service exposes in step 6. The Service in this entry exposes at least one of those ports. Step 7 succeeds
      but finds no slice with a ready endpoint for at least one matching port. An unset ready condition counts as ready.
    meaning: At least one configured scrape port has no ready Service endpoint.
  - value: unknown
    status: limitation
    when: >-
      Step 1 or 6 is unavailable, or the active backend, conversion, or monitor selection cannot be established.
      If the backend selects the monitor, an invalid Service selector also gives this value.
      If there is a selected Service, this value applies when the scrape object has an endpoint without a named `port` or
      when all named ports are present across the selected Services, this Service exposes a matching port,
      and the EndpointSlice read in step 7 is unavailable.
    meaning: The check cannot establish the scrape wiring.
  - value: not applicable
    status: not_applicable
    when: Step 1 succeeds and lists no monitors, and the Service read in step 6 succeeds.
    meaning: There is no ServiceMonitor to check.
sources:
  - text: Prometheus Operator v0.90.1, ServiceMonitor port matching
    url: https://github.com/prometheus-operator/prometheus-operator/blob/v0.90.1/pkg/prometheus/promcfg.go#L1971-L1982
  - text: Prometheus Operator v0.90.1, target namespace selection
    url: https://github.com/prometheus-operator/prometheus-operator/blob/v0.90.1/pkg/prometheus/promcfg.go#L2236-L2248
  - text: VictoriaMetrics Operator v0.68.4, VMServiceScrape port matching
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/factory/vmagent/servicescrape.go#L81-L102
  - text: VictoriaMetrics Operator v0.68.4, conversion from ServiceMonitor to VMServiceScrape
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/converter/apis.go#L104-L124
  - text: Kubernetes EndpointSlice API, port names and endpoint readiness
    url: https://kubernetes.io/docs/reference/kubernetes-api/discovery/endpoint-slice-v1/
---

## What it checks

Whether the active metrics backend selects a ServiceMonitor and whether ready endpoints exist for each named port on
the Services that expose it. The scrape object is the ServiceMonitor for Prometheus and the VMServiceScrape with the
same namespace and name for VMAgent. Its endpoints can target different Services.

## How to check it

### 1. List the ServiceMonitors

```bash
kubectl --context <context> get servicemonitors.monitoring.coreos.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.selector}{"\t"}{range .spec.endpoints[*]}{"["}{.port}{","}{.targetPort}{"]"}{end}{"\n"}{end}'
```

One line per monitor with its namespace and name, labels, target namespace selector, Service selector, and
endpoint records in `[port,targetPort]` form. A blank field means the endpoint omits that field.

### 2. Read Prometheus selection

```bash
kubectl --context <context> -n <namespace> get prometheuses.monitoring.coreos.com \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\t"}{.spec.serviceMonitorNamespaceSelector}{"\t"}{.spec.serviceMonitorSelector}{"\n"}{end}'
```

Run this in each namespace listed by the PlatformMonitoring command. Each line shows the Prometheus identity, owners,
monitor namespace selector, and monitor label selector.

### 3. Read VMAgent selection

```bash
kubectl --context <context> -n <namespace> get vmagents.operator.victoriametrics.com \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\t"}{.spec.serviceScrapeNamespaceSelector}{"\t"}{.spec.serviceScrapeSelector}{"\t"}{.spec.selectAllByDefault}{"\n"}{end}'
```

Run this in each namespace listed by the PlatformMonitoring command. Each line shows the VMAgent identity, owners,
scrape namespace selector, scrape label selector, and `selectAllByDefault`. Match the controller reference on the
Prometheus or VMAgent to the PlatformMonitoring in that namespace. The check reports a limitation if it finds neither
kind, both kinds, or several objects of the same kind for that installation.

### 4. List the VMServiceScrapes

```bash
kubectl --context <context> get vmservicescrapes.operator.victoriametrics.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.selector}{"\t"}{range .spec.endpoints[*]}{"["}{.port}{","}{.targetPort}{"]"}{end}{"\n"}{end}'
```

Each line shows the scrape's identity, labels, selectors, and endpoints in `[port,targetPort]` form. A blank
`port` field means the endpoint omits a named port. Use the converted scrape to check wiring with VMAgent.

### 5. Read the namespace labels

```bash
kubectl --context <context> get namespaces \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.labels}{"\n"}{end}'
```

One line per namespace with the labels the backend's namespace selector reads.

### 6. Read Service labels and port names

```bash
kubectl --context <context> get services -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.ports[*].name}{"\n"}{end}'
```

One line per Service with its identity, labels, and named ports.

### 7. Read EndpointSlice ports and readiness

```bash
kubectl --context <context> -n <namespace> get endpointslices.discovery.k8s.io -l kubernetes.io/service-name=<name> \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.ports[*].name}{"\t"}{range .endpoints[*]}{.addresses}{":"}{.conditions.ready}{" "}{end}{"\n"}{end}'
```

Use the selected Service's namespace and name. Each line shows a slice's name, named ports, and the ready condition
beside each endpoint's addresses.

### 8. Identify the PlatformMonitoring installation

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{" "}{.metadata.uid}{"\n"}{end}'
```

Compare the backend's controller reference with the PlatformMonitoring's name and UID in the same namespace.

### 9. Read the VictoriaMetrics operator watch scope

```bash
kubectl --context <context> -n <namespace> get deployments -l app.kubernetes.io/name=victoriametrics-operator \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\t"}{range .spec.template.spec.containers[?(@.name=="victoriametrics-operator")]}{.env[?(@.name=="WATCH_NAMESPACE")].value}{end}{"\n"}{end}'
```

Use the PlatformMonitoring namespace. Match the Deployment's controller reference to that PlatformMonitoring's name
and UID. When the `victoriametrics-operator` container sets `WATCH_NAMESPACE`, VMAgent matches monitored objects within
those namespaces without using the Namespace labels.

## Limits

The cluster result takes the worst entry, with problems ahead of limitations and limitations ahead of healthy
entries. Read the reason on the corresponding service entry. The Service name is empty when the monitor selects no
Service. An unavailable monitor or Service list has its reason on the cluster result.

The check covers ServiceMonitors and named endpoint ports. It does not evaluate endpoints configured by
`targetPort` alone, query the backend's target list, or show that a scrape succeeds or metrics arrive.
