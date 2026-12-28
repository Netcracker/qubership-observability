# Writing a rule

## Package and metadata

The Rego package of a rule is its path under `rules/`: `rules/checks/log_001/rule.rego` is `package checks.log_001`.
The `# METADATA` block lists in `needs` every resource the rule reads, by its snapshot key, `<group>/<version>/<plural>`
or `<version>/<plural>` for the core group:

```rego
# METADATA
# custom:
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: apps/v1/deployments
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
package checks.mon_010

import data.lib.kubernetes as k8s
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for("monitoring.netcracker.com/v1/platformmonitorings") if {
    not k8s.readable("monitoring.netcracker.com/v1/platformmonitorings")
}
```

- A need with only `resource` is read in the whole cluster.
- `namespaces: anchor:<resource>` reads a namespaced resource only in the namespaces where the anchor's objects are,
  optionally narrowed with `?labelSelector=<selector>`. The anchor must be a cluster-wide need of the same rule, and a
  resource appears once in a rule's needs.
- Use `derived: vmagentScrapeJobs` alongside the PlatformMonitoring and anchored VMAgent list needs for VMAgent
  scrape jobs. The registered extractor supplies the Secret resource and its standard names to `fleet-manager rbac`.
- A direct named need uses `names`, a non-empty list of distinct DNS subdomain object names, and
  `namespaces: anchor:<resource>`. Omit `names` for a list. RBAC grants `get` with `resourceNames` for named
  reads and emits separate list grants. The collector rejects direct named needs and reads registered extractors.
- The collector reads these declarations, and the rule's input holds only the resources it declares.
- Keep `default result` exactly as above. Rule coverage leaves out only this line.

Add `projection` to a need to keep only the fields the check uses. For example, a pod need can request container
images, selected environment variables, and phases.

```rego
#     - resource: v1/pods
#       projection:
#         fields: [spec.containers.image, status.phase]
#         env: [TRACING_HOST, OTEL_EXPORTER_OTLP_ENDPOINT]
```

Use dotted paths in `fields`. A path through an array selects fields from every element. Use exact names in `env`
and exact ConfigMap `data` keys in `keys`. An environment reference stays a reference, and URL user information is
stripped from allowlisted literals. The collector and scenario recorder use the union of declared projections.
A need without a projection keeps the whole resource. Projection retains object identity and any labels
needed for namespace selection. Include fields required to replay the object through envtest.
See [collector design](../../../../fleet-manager/docs/Design.md#3-collector).

## The result

A rule defines `result` with `status`, `value`, an optional `reason`, and an optional `evidence` list.
Exporter results also set `installed` from observed workloads when discovery is conclusive. A
service-scoped check may add `services`, a list of service entries; each entry has `namespace`, `name`, `monitor` (the
`<namespace>/<name>` of the monitor it comes from), `status`, and `value`, and may have `reason`, `evidence`, and
`reads`. A service-scoped check can also return a cluster result alone, such as a limitation.

A workload-scoped check may add `workloads`, one entry per workload. Each entry has `namespace`, `kind`, and `name`,
all non-empty, then `status` and `value`, and may have `reason`, `evidence`, and `reads`, as a service entry does.
`kind` is the workload's controller, `Deployment`, `StatefulSet`, or `DaemonSet`, or `Pod` for a pod that no
controller owns: find the controller through the pod's `ownerReferences`, and a ReplicaSet's own owner for a
Deployment. The schema accepts no other kind, so a pod whose controller is of another kind, such as a Job or a
ReplicaSet that no Deployment owns, is an entry of kind `Pod` under the pod's own name. Return the worst entry's
`status` and `value` as the cluster result, picked as MON-050's `worst_entry` picks it. The report counts the affected
workloads from the entries, so a value is the conclusion for one workload, such as `CrashLoopBackOff`, and a detail
such as the restart count goes into the entry's `reason` or `evidence`. When the rule finds no workload, it returns a
cluster result alone, such as `not_applicable`, as a service-scoped check does.

```rego
result := {"status": worst.status, "value": worst.value, "workloads": entries} if {
    count(entries) > 0
    worst := worst_entry(entries)
}

entries := [{
    "namespace": d.metadata.namespace,
    "kind": "Deployment",
    "name": d.metadata.name,
    "status": "ok",
    "value": "ready",
    "evidence": [k8s.evidence("apps/v1/deployments", d, "status.readyReplicas", d.status.readyReplicas)],
    "reads": ["apps/v1/deployments"],
} | some d in ready_deployments]
```

The evaluator turns the result into `limitation` / `unknown` with a rule defect when a check returns a `services` or
`workloads` field its scope does not return, even an empty one, such as `services` from a workload-scoped check, or
two entries for one workload.

- `status` is one of `ok`, `problem`, `limitation`, `disabled`, `recorded`, `not_applicable`. Use `recorded` for a
  fact the check reports without grading it, such as which backend is observed; it is a regular outcome.
- `value` is one of the values in `check.md`, with the status `check.md` gives it. A value missing from `check.md` or
  a status that conflicts with it turns the result into `limitation` / `unknown` and records a rule defect.
- `reads` lists the keys from `needs` the conclusion depends on. Without `reads`, the result depends on every need,
  and any unreadable need turns it into a limitation. A service or workload entry without `reads` takes the cluster
  result's. When a read an entry depends on is unreadable, that entry becomes a limitation and the cluster result is
  recomputed as the worst remaining entry, in the order `problem`, `limitation`, `ok`.
- `evidence` lists what the rule read, built with the helpers of `data.lib.kubernetes`: `k8s.evidence(resource, obj,
  field, value)` for a field, `k8s.absent(resource, namespace)` for a complete read that found no object.

What a rule may conclude depends on the read's outcome. `k8s.readable(resource)` holds only for `ok`. Absence of an
object is a finding only on a readable resource. When a read the conclusion needs is not readable, return
`k8s.limitation_for(resource)`, which names the outcome in the reason. A conclusion that does not need a read, such as
a `recorded` value taken from other objects, can stand while that read is unreadable; leave the read out of its
`reads`.

## How to write the logic

- **Read what the operator did, not how it decides.** Read what the installation's object explicitly sets and which
  objects the operator created for it. Do not copy an operator's defaulting: when a field is left out, read the
  objects the operator created instead of assuming the default.
- **Compute a shared fact once.** A fact several checks need, such as the installed log collectors or the active
  metrics backend, goes into a library under `rules/lib/` (`package lib.<name>`), and the checks read it. A check
  does not read another check's result. A new library file goes into the `//go:embed` list of `rules/rules.go`, which
  names each library file; its tests, `<name>_test.rego` in `package lib.<name>_test`, stay out of that list.
- **A yes-or-no function returns `false`, not no value** (`else := false`). A call with no value makes the branch
  that uses it fail silently, while `not` on that call succeeds.
- **A check that decides in steps is one function with `else` branches in step order**, so the first step that fails
  decides the result.
- **Tie a workload to its installation through `ownerReferences`** where the operator sets them, not through names an
  installation can change.
- **Do not guard against values the CRD forbids.** The API server rejects them, and a case cannot produce them, so
  the branch stays uncovered. Handle a field the CRD lets an object leave out.
- **Use deterministic built-ins only.** The evaluator removes the nondeterministic ones, such as `http.send` and
  `time.now_ns`, and an error in a built-in fails the evaluation.

## API versions

A rule decides how to read from what the cluster serves, not from a component version.

1. Declare in `needs` every API version the rule knows of each resource it reads, one entry per resource key.
2. Pick the key with `k8s.served_version([<keys>])`, listed newest first. If the rule prefers another order, give the
   reason in `check.md`, in the step that reads the resource.
3. Read only the key `served_version` returns. In `reads` of every definite result, list that key for this resource,
   next to the keys of the other resources the result depends on, and no other version of it. A result that leaves
   `reads` out depends on the unserved version too and becomes a limitation.

`served_version` returns the first key that the cluster serves. When the cluster serves none, it returns the first
key, and the rule returns `k8s.limitation_for` that key. A served version that is `forbidden`, `failed`, or
`not_collected` stays the chosen one, and the rule returns its limitation; an older version is read only when the newer
one is not served.

Every declared version needs a recorded scenario that serves it. A rule cannot anchor on a resource it declares in
several versions; the first rule that needs it extends the `needs` syntax and the collector.

## Component versions

Split a check by component version only when the cluster's contents do not show the difference: the same API version,
the same fields, and the same objects created, with a different meaning. The split needs the project owner's approval
first. No check has variants yet. The rule pack test accepts `since_<release>/rule.rego`, but the catalog builder
rejects the folder; the first approved split builds the support for it.
