---
title: ServiceMonitor wiring
node: applications.metrics.scrape-wiring
scope: service
values:
  - value: selected and structurally wired
    status: ok
    when: >-
      The backend selects the monitor. Every endpoint on its scrape object has a named `port` that at least one selected
      Service exposes in step 7. The Service in this entry exposes at least one of those ports, and step 8
      shows a ready endpoint for every matching port.
    meaning: The backend has the objects it needs to build scrape targets for the Service.
  - value: monitor unselected
    status: problem
    when: >-
      The generated configurations were readable and none contained a job for the monitor's namespace and name.
    meaning: The active backend does not build targets from this monitor.
  - value: no selected service
    status: problem
    when: >-
      The backend selects the monitor, but the scrape object's valid Service selector matches no Service in
      step 7 in the target namespaces. The scrape object targets all namespaces if `any` is true, the listed namespaces
      if `matchNames` is nonempty, and its own namespace otherwise.
    meaning: The monitor has no Service from which to build scrape targets.
  - value: no scrape endpoints
    status: problem
    when: The backend selects the monitor and its effective endpoint list is empty.
    meaning: The selected monitor defines no scrape job.
  - value: named port missing
    status: problem
    when: >-
      The backend selects the monitor and every endpoint on its scrape object has a named `port`. Step 7 finds selected
      Services, but at least one endpoint port is absent from all of them. Each selected Service gets an entry
      naming the missing ports, even when the EndpointSlice read in step 8 is unavailable.
    meaning: The monitor and its Services disagree on the port names to scrape.
  - value: no ready endpoint
    status: problem
    when: >-
      The backend selects the monitor. Every endpoint on its scrape object has a named `port` that at least one selected
      Service exposes in step 7. The Service in this entry exposes at least one of those ports. Step 8 succeeds
      but finds no slice with a ready endpoint for at least one matching port. An unset ready condition counts as ready.
    meaning: At least one configured scrape port has no ready Service endpoint.
  - value: conversion owner mismatch
    status: problem
    when: The selected VMServiceScrape lacks a controller reference to the current ServiceMonitor.
    meaning: The scrape configuration points to an object whose ownership does not match the source monitor.
  - value: unknown
    status: limitation
    when: >-
      Step 1 or 5 is unavailable, the job list is unknown, or a selected monitor has no readable converted scrape.
      If the backend selects the monitor, an invalid Service selector also gives this value.
      If there is a selected Service, this value applies when the scrape object has an endpoint without a named `port` or
      when all named ports are present across the selected Services, this Service exposes a matching port,
      and the EndpointSlice read in step 8 is unavailable.
    meaning: The check cannot establish the scrape wiring.
  - value: not applicable
    status: not_applicable
    when: Step 1 succeeds and lists no monitors, and the Service read in step 7 succeeds.
    meaning: There is no ServiceMonitor to check.
sources:
  - text: VictoriaMetrics Operator v0.68.4, VMServiceScrape port matching
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/factory/vmagent/servicescrape.go#L81-L102
  - text: VictoriaMetrics Operator v0.68.4, conversion from ServiceMonitor to VMServiceScrape
    url: https://github.com/VictoriaMetrics/operator/blob/v0.68.4/internal/controller/operator/converter/apis.go#L104-L124
  - text: Kubernetes EndpointSlice API, port names and endpoint readiness
    url: https://kubernetes.io/docs/reference/kubernetes-api/discovery/endpoint-slice-v1/
---

## What it checks

Whether VMAgent selects the VMServiceScrape converted from a ServiceMonitor and whether ready endpoints exist for
each named port on the Services that expose it. The converted scrape has the ServiceMonitor's namespace and name.
Its endpoints can target different Services.

## How to check it

### 1. List the ServiceMonitors

```bash
kubectl --context <context> get servicemonitors.monitoring.coreos.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.selector}{"\t"}{range .spec.endpoints[*]}{"["}{.port}{","}{.targetPort}{"]"}{end}{"\n"}{end}'
```

One line per monitor with its namespace and name, labels, target namespace selector, Service selector, and
endpoint records in `[port,targetPort]` form. A blank field means the endpoint omits that field.

### 2. Check the generated scrape configuration Secret

```bash
kubectl --context <context> -n <namespace> get secrets <name> --no-headers
```

Use the Secret identity from the check evidence. The job name has the form
`serviceScrape/<monitor-namespace>/<monitor-name>/<endpoint-index>`. Run Fleet Manager to repeat the lookup.

### 3. List the VMServiceScrapes

```bash
kubectl --context <context> get vmservicescrapes.operator.victoriametrics.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.namespaceSelector}{"\t"}{.spec.selector}{"\t"}{range .spec.endpoints[*]}{"["}{.port}{","}{.targetPort}{"]"}{end}{"\n"}{end}'
```

Each line shows the scrape's identity, labels, selectors, and endpoints in `[port,targetPort]` form. A blank
`port` field means the endpoint omits a named port. Use the converted scrape to check wiring with VMAgent.

### 4. Read the ServiceMonitor UID

```bash
kubectl --context <context> -n <namespace> get servicemonitors.monitoring.coreos.com <name> \
  -o jsonpath='{.metadata.uid}{"\n"}'
```

The UID identifies the current ServiceMonitor, even if a previous object used the same name.

### 5. Read the converted scrape controller reference

```bash
kubectl --context <context> -n <namespace> get vmservicescrapes.operator.victoriametrics.com <name> \
  -o jsonpath='{.metadata.ownerReferences}{"\n"}'
```

The controller reference lists the source object's API version, kind, name, and UID. The API group for the
source is `monitoring.coreos.com`.

### 6. Read the VMAgent identity

```bash
kubectl --context <context> -n <namespace> get vmagents.operator.victoriametrics.com \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.ownerReferences}{"\n"}{end}'
```

Use the agent namespace from the Secret evidence or from step 9. Check the agent's controller reference
against the PlatformMonitoring identity.

### 7. Read Service labels and port names

```bash
kubectl --context <context> get services -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{"\t"}{.metadata.labels}{"\t"}{.spec.ports[*].name}{"\n"}{end}'
```

One line per Service with its identity, labels, and named ports.

### 8. Read EndpointSlice ports and readiness

```bash
kubectl --context <context> -n <namespace> get endpointslices.discovery.k8s.io -l kubernetes.io/service-name=<name> \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.ports[*].name}{"\t"}{range .endpoints[*]}{.addresses}{":"}{.conditions.ready}{" "}{end}{"\n"}{end}'
```

Use the selected Service's namespace and name. Each line shows a slice's name, named ports, and the ready condition
beside each endpoint's addresses.

### 9. Identify the PlatformMonitoring installation

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A \
  -o jsonpath='{range .items[*]}{.metadata.namespace}{"/"}{.metadata.name}{" "}{.metadata.uid}{"\n"}{end}'
```

Compare the backend's controller reference with the PlatformMonitoring's name and UID in the same namespace.

A stale conversion owner remains a problem even when the Service list is unavailable.

## Limits

The cluster result takes the worst entry, with problems ahead of limitations and limitations ahead of healthy
entries. A conversion owner mismatch lists the Services selected by the converted scrape. An empty Service name
identifies a monitor-only entry. Only `no selected service` confirms that a valid selector matched no Service; other
values describe the monitor, its conversion, or an unavailable read. An unavailable monitor or Service list normally
has its reason on the cluster result.

The check covers ServiceMonitors and named endpoint ports. It does not evaluate endpoints configured by
`targetPort` alone, query the backend's target list, or show that a scrape succeeds or metrics arrive.
