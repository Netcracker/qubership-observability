---
title: eBPF tools inventory
node: profiling.ebpf.inventory
scope: cluster
values:
  - value: inventory recorded
    status: recorded
    when: Step 1 finds Alloy or Beyla and steps 2 and 3 determine the configured signals for every match.
    meaning: The evidence lists each optional tool, its namespace, scale and configured signals.
  - value: not installed
    status: not_applicable
    when: All workload lists in step 1 are readable and no matching container is found.
    meaning: No Alloy or Beyla workload was found.
  - value: unknown
    status: limitation
    when: A required list is unavailable or a matching container's configuration cannot be read or interpreted.
    meaning: The inventory is incomplete. Any available workload evidence is shown.
sources:
  - text: Alloy Helm chart, config key and mounted file
    url: https://github.com/grafana/alloy/tree/3e1d273630813f778e360861019193863ab91b2e/operations/helm/charts/alloy
  - text: Beyla Helm chart, mounted configuration and default Prometheus export
    url: https://github.com/grafana/beyla/tree/1e490365e62020d9a03c39f7d6f67c96304dab68/charts/beyla
---

## What it checks

Alloy and Beyla are optional. The inventory identifies their workloads and summarizes their mounted configuration.
It reports DaemonSet desired nodes and Deployment and StatefulSet replica counts.
An empty signal list means the configuration declares none of the signals below.

## How to check it

### 1. Find workloads and their scale

```bash
kubectl --context <context> get daemonsets.apps,deployments.apps,statefulsets.apps -A \
  -o custom-columns=\
'NS:.metadata.namespace,'\
'KIND:.kind,'\
'NAME:.metadata.name,'\
'APP:.metadata.labels.app\.kubernetes\.io/name,'\
'POD_APP:.spec.template.metadata.labels.app\.kubernetes\.io/name,'\
'LEGACY_APP:.metadata.labels.app,'\
'LEGACY_POD_APP:.spec.template.metadata.labels.app,'\
'CONTAINERS:.spec.template.spec.containers[*].name,'\
'IMAGES:.spec.template.spec.containers[*].image,'\
'DESIRED_NODES:.status.desiredNumberScheduled,'\
'REPLICAS:.spec.replicas'
```

The image repository identifies `grafana/alloy` or `grafana/beyla` under any registry. As a fallback, the workload
or Pod template app label and container name must agree on Alloy or Beyla.

### 2. Find the mounted file

```bash
kubectl --context <context> -n <namespace> get <kind> <workload> \
  -o go-template='{{range .spec.template.spec.containers}}{{if eq .name "<container>"}}'\
'{{with .args}}{{if ge (len .) 2}}{{if eq (index . 0) "run"}}{{index . 1}}{{"\n"}}{{end}}{{end}}{{end}}'\
'{{range .env}}{{if eq .name "BEYLA_CONFIG_PATH"}}{{.value}}{{"\n"}}{{end}}{{end}}'\
'{{range .volumeMounts}}{{.name}}{{" "}}{{.mountPath}}{{" "}}{{.subPath}}{{"\n"}}{{end}}{{end}}{{end}}'\
'{{range .spec.template.spec.volumes}}{{if .configMap}}{{.name}}{{" "}}{{.configMap.name}}{{"\n"}}'\
'{{range .configMap.items}}{{.path}}{{" "}}{{.key}}{{"\n"}}{{end}}{{end}}{{end}}'
```

The output gives the file path, mount names and paths, and ConfigMap references with any item mappings.

### 3. Read the selected ConfigMap key

```bash
kubectl --context <context> -n <namespace> get configmap <configmap> \
  -o "go-template={{index .data \"<allowlisted-key>\"}}"
```

Use Alloy's `run` argument or Beyla's `BEYLA_CONFIG_PATH` to find the file. Match the file path to the
container mount and follow its volume reference, including an explicit ConfigMap item mapping.

The keys projection covers `config.alloy` and `beyla-config.yml`. Alloy can select a custom key through its
command and mount, in which case that exact key is read instead. Fleet Manager gets the named ConfigMap and retains
only parsed signal names. Kubernetes RBAC grants named ConfigMap requests at the resource level.

- Alloy records profiles when a `pyroscope.*` component is declared and metrics when a `prometheus.*` component
  is declared. Traces require a `beyla.ebpf` or `otelcol.*` component and a trace output to an `otelcol.*` receiver.
  Comments and string contents are ignored.
- Beyla records traces for a configured `otel_traces_export.endpoint` and metrics for a configured
  `otel_metrics_export.endpoint` or a positive `prometheus_export.port`.

## Limits

The inventory describes configuration. HLT-004 covers profiling workload health. Dynamic Alloy imports,
runtime overrides, and telemetry delivery require separate evidence. Secret-backed files, files baked into images,
and Beyla files outside the allowlist produce a limitation.
