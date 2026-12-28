---
title: UI routes match installation settings
node: monitoring.operators.ui-routes
scope: cluster
values:
  - value: routes ready
    status: ok
    when: >-
      Discovery is complete, every requested or observed UI route has a matching Service port and ready endpoints,
      and every Jaeger query Service has an observed route.
    meaning: The Kubernetes route objects have ready Service backends.
  - value: route broken
    status: problem
    when: A requested route is missing, or a checked route has no usable Service backend.
    meaning: The reason names the affected UI and the missing route, Service, port, or ready endpoints.
  - value: exposure unconfirmed
    status: recorded
    when: No break or limitation was found, and a Jaeger query Service has no observed route.
    meaning: The Helm value that requests a Jaeger query route is unavailable in the objects read.
  - value: unknown
    status: limitation
    when: >-
      No break was found, but discovery is incomplete, a requested route API is unsupported,
      or a required backend read failed.
    meaning: The check lacks the information required to determine whether the UI route has a ready backend.
  - value: not applicable
    status: not_applicable
    when: Discovery is complete, no monitored UI requests a route, and no Jaeger query Service or route was found.
    meaning: There is no UI exposure to check in this installation.
sources:
  - text: Monitoring Operator chart route configuration
    url: https://github.com/Netcracker/qubership-monitoring-operator/tree/v0.88.1
  - text: Jaeger query route templates
    url: https://github.com/Netcracker/qubership-jaeger/tree/0ecd4656c7859ac58fdf03d804d045308b1b0f9e/charts/qubership-jaeger/templates/query
---

## What it checks

The check lists one line per requested UI or observed Jaeger query installation. It covers Grafana, VMAuth, VMSingle,
VMAlert, and VMAlertmanager. If both an Ingress and an HTTPRoute are requested, it checks both on the same line.
A confirmed problem takes precedence over an unreadable resource, then unconfirmed Jaeger exposure, then ready routes.

## How to check it

### 1. Read the installation settings

```bash
kubectl --context <context> get platformmonitorings.monitoring.netcracker.com -A -o yaml
```

Look at `spec.grafana` and `spec.victoriametrics.{vmAuth,vmSingle,vmAlert,vmAlertManager}`. An
`ingress.install` or `httpRoute.install` set to true requests that route kind. Both flags default to false. The operator
suppresses the VMSingle Ingress when VMAuth is installed. VMAuth defaults to installed if its install flag is absent.
If the VMSingle Ingress is requested and VMAuth is installed, check the VMAuth route for access to VMSingle.

### 2. Find the routes and inspect their backends

```bash
kubectl --context <context> get ingresses.networking.k8s.io -A -o yaml
kubectl --context <context> get httproutes.gateway.networking.k8s.io -A -o yaml
kubectl --context <context> get routes.route.openshift.io -A -o yaml
```

Run the commands for the route APIs the cluster serves. Use `kubectl api-resources --context <context>` to list them.

For each PlatformMonitoring UI, find the operator-owned Ingress named `<namespace>-<suffix>` or HTTPRoute
named `<namespace>-<suffix>-http-route`. The suffix is `grafana` or the lowercase VictoriaMetrics component
name followed by `-k8s`. For Jaeger, look for a route ending in `-query` with
`app.kubernetes.io/component=query` and `app.kubernetes.io/part-of=jaeger`.

### 3. Verify Service ports and ready endpoints

```bash
kubectl --context <context> -n <namespace> get service <name> -o yaml
kubectl --context <context> -n <namespace> get endpointslices.discovery.k8s.io \
  -l kubernetes.io/service-name=<name> -o yaml
```

Use the route backend's name and port. The Service defaults to the route namespace. HTTPRoute can specify another
namespace. An Ingress or HTTPRoute selects a Service port. An OpenShift Route selects an endpoint port.
The check requires a TCP port and at least one endpoint whose ready condition is true or unset.

Discovery requires a successful list for each served route kind (Ingress, HTTPRoute and OpenShift Route).
A failed or uncollected list gives `unknown` even if all visible routes are ready or no UI was found.
An unsupported route API only causes `unknown` when an installation requests that route kind.
A confirmed problem takes precedence over `unknown`.

## Limits

The snapshot shows how a route points to a backend. Controller admission, cross-namespace authorization, DNS, TLS,
authentication, and application responses require separate verification. The check cannot read Jaeger Helm values.
