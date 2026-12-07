---
title: ServiceMonitor wiring
node: monitoring.operators.application-scrape
scope: service
values:
  - value: selected and structurally wired
    status: ok
    when: >-
      The backend selects the monitor. Every endpoint in step 1 has a named `port`, the selected Service in
      step 6 has each of those ports, and step 7 shows a ready endpoint for each.
    meaning: The backend has the objects it needs to build scrape targets for the Service.
  - value: monitor unselected
    status: problem
    when: >-
      The active backend from MON-020 excludes the monitor, regardless of its Service selector or endpoint ports.
      Compare the selectors in steps 2 and 3 with the object labels in steps 1 and 4 and the namespace labels in
      step 5. Prometheus selects no monitors with an unset monitor selector. VMAgent reads the converted
      scrape with the monitor's namespace and name. With both selectors unset, it selects that scrape only if
      `selectAllByDefault` is true. When a namespace selector applies, unset means the backend's own namespace and
      an empty selector matches all namespaces.
    meaning: The active backend does not build targets from this monitor.
  - value: no selected service
    status: problem
    when: >-
      The backend selects the monitor and step 1 shows a valid Service selector, but it matches no Service in
      step 6 in the target namespaces. The monitor targets all namespaces if `any` is true, the listed namespaces
      if `matchNames` is nonempty, and its own namespace otherwise.
    meaning: The monitor has no Service from which to build scrape targets.
  - value: named port missing
    status: problem
    when: >-
      The backend selects the monitor and every endpoint in step 1 has a named `port`. Step 6 finds selected
      Services, but none has all those ports. This verdict comes before the EndpointSlice read in step 7.
    meaning: The monitor and its Services disagree on the port names to scrape.
  - value: no ready endpoint
    status: problem
    when: >-
      The backend selects the monitor, every endpoint in step 1 has a named `port`, and the selected Service in
      step 6 has each of those ports. Step 7 succeeds but, for at least one of the ports, finds no slice with
      both that port and a ready endpoint. An unset ready condition counts as ready.
    meaning: At least one configured scrape port has no ready Service endpoint.
  - value: unknown
    status: limitation
    when: >-
      Step 1 or 6 is unavailable, or the active backend, conversion, or monitor selection in steps 2–5 cannot
      be established. If the backend selects the monitor, an invalid Service selector also gives this value.
      If there is a selected Service, this value applies when an endpoint in step 1 has no named `port` or
      when the Service has all named ports but the EndpointSlice read in step 7 is unavailable.
    meaning: The check cannot establish the scrape wiring.
  - value: not applicable
    status: not_applicable
    when: Step 1 succeeds and lists no monitors, and the Service read in step 6 succeeds.
    meaning: There is no ServiceMonitor to check.
sources:
  - text: Prometheus Operator, ServiceMonitor namespace selection and scrape configuration
    url: https://github.com/prometheus-operator/prometheus-operator/blob/main/pkg/prometheus/promcfg.go
  - text: VictoriaMetrics Operator, conversion from ServiceMonitor to VMServiceScrape
    url: https://docs.victoriametrics.com/operator/integrations/prometheus/
  - text: Kubernetes EndpointSlice API, port names and endpoint readiness
    url: https://kubernetes.io/docs/reference/kubernetes-api/discovery/endpoint-slice-v1/
---

## What it checks

Whether the active metrics backend selects a ServiceMonitor and the monitor points to a Service with the named ports
and ready endpoints. A broken link leaves the backend without a target for application metrics.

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
kubectl --context <context> get prometheuses.monitoring.coreos.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\t"}{.spec.serviceMonitorNamespaceSelector}{"\t"}{.spec.serviceMonitorSelector}{"\n"}{end}'
```

One line per Prometheus with its identity, owners, monitor namespace selector, and monitor label selector.

### 3. Read VMAgent selection

```bash
kubectl --context <context> get vmagents.operator.victoriametrics.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\t"}{.spec.serviceScrapeNamespaceSelector}{"\t"}{.spec.serviceScrapeSelector}{"\t"}{.spec.selectAllByDefault}{"\n"}{end}'
```

One line per VMAgent with its identity, owners, scrape namespace selector, scrape label selector, and
`selectAllByDefault`.

### 4. List the VMServiceScrapes

```bash
kubectl --context <context> get vmservicescrapes.operator.victoriametrics.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\n"}{end}'
```

One line per scrape with its namespace, name, and labels.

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

## Limits

The cluster result takes the worst entry, with problems ahead of limitations and limitations ahead of healthy
entries. Read the reason on the corresponding service entry, which can have an empty Service name. An unavailable
monitor or Service list has its reason on the cluster result.

The check covers ServiceMonitors and named endpoint ports. It does not evaluate endpoints configured by
`targetPort` alone, query the backend's target list, or show that a scrape succeeds or metrics arrive.
