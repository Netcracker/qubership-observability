# How Fleet Manager checks a cluster

Fleet Manager works in two stages. It first collects results from each selected cluster, one cluster at a time, and
saves them. It then builds one report from the saved results. Both stages use the same check catalog: collection uses
it to know what to check, and the report uses it to know where each result belongs and how to explain it.

## The check catalog

The catalog is a tree of checks. Its first two levels are fixed and match the report sections in the PRD:

| Signal | Areas |
| --- | --- |
| Monitoring | Operators and exporters; Infrastructure |
| Logging | Logging |
| Profiling | Qubership profiler; eBPF |
| Tracing | Tracing |

Below an area, the tree is free. An author places a check at whatever depth suits it, for example
`Monitoring / Operators and exporters / Exporters / SSL exporter`. Intermediate levels have no special names or
meaning; each is a node that groups the checks below it. A check never sits directly on a signal or an area.

Each check states:

- what it inspects in the cluster;
- the findings it can report, and the status each finding maps to;
- the rule that turns what it read into a finding, and the conditions that prevent a conclusion;
- a read-only command that lets a person verify the result by hand;
- the source it was derived from.

A node can be marked as a **component**: something a cluster either has or does not have, such as PostgreSQL or a
particular exporter. One check of a component can be marked as its **presence check**, the check that decides whether
the component is installed. A component without a presence check counts as present when any of its checks applies to
the cluster.

A check or node that has not been reviewed yet is marked as a **draft**. Drafts appear in the report with a Draft
mark and are counted separately from the reviewed catalog.

## Collecting one cluster

1. The user selects the clusters and supplies access to each of them. Collection only reads; it changes nothing in a
   cluster.
2. For each cluster, Fleet Manager identifies which observability components are installed and which versions they
   run. A rule written without version bounds applies to every version. Where a check has variants for different
   component versions, the version chooses the variant, and a version that cannot be identified makes the check a
   limitation ([ADR-0005](../../../docs/adr/0005-rule-variants-by-component-version.md)).
3. For each check in the catalog, Fleet Manager reads the resources the check names, applies the check's rule, and
   records the finding and its status. A check that covers services records one result per service.
4. Where it cannot reach a conclusion, it records a limitation with the reason: missing access, an unidentified
   version, a failed request, or inconclusive evidence. A limitation is never reported as a disabled or a healthy
   setting.
5. Separately from the check results, it records the readiness of the observability workloads.
6. It records when the cluster was observed and how collection ended, then saves the cluster's results before it moves
   on to the next cluster.

Every result carries one of these statuses:

| Status | Meaning |
| --- | --- |
| As expected | The configuration matches what the check expects. |
| Problem | The configuration is missing, broken, or inconsistent. |
| Limitation | The evidence could not be established; the reason is recorded. |
| Disabled | An explicit, readable setting turns the feature off. Absence alone never proves this. |
| Recorded | A value is shown without an expectation, for example the list of configured destinations. |
| Not applicable | The check does not apply, for example because the component is not installed. |
| Not evaluated | Collection did not reach this check. |

Collection reads configuration and workload state only. It does not read secret values, does not query the
observability backends, and does not claim that telemetry reaches its destination.

## Interrupted and resumed collection

A failure on one cluster does not affect the others: the failed cluster is recorded with its error, and collection
continues. If collection as a whole is interrupted, the results saved so far stay valid, and the report can be built
from them. It then shows which clusters were interrupted and which were never started.

Resuming continues with the unfinished clusters only. Completed results keep their original observation time. A
cluster can therefore have several runs; all of them stay available for comparison, and the report counts each
cluster once, from its newest run that collected results.

## Building the report

1. Fleet Manager takes the catalog and the saved results of every selected cluster.
2. It places each result under its node in the catalog tree.
3. For every node, it summarizes the checks below it: how many show problems, how many have limitations, and how many
   were not evaluated. A component node also shows whether the component is present. A node that contains components,
   such as Exporters, shows how many of them are present.
4. It builds the fleet view, where any node or check can be shown as a column and summarized across all clusters.
5. It builds links to the observability tools from the endpoints configured in each cluster. Where an endpoint is
   missing or ambiguous, the report says so instead of guessing a link.

The report explains every result with the check's rule, the resource and field that were read, the observation time,
and the manual command filled in with that cluster's context.

## Adding a check

1. Choose the node the check belongs to, or add the nodes that lead to it. Mark a node as a component when a cluster
   can have it or not have it.
2. List the findings the check can report and the status of each.
3. Write the rule and the conditions that prevent a conclusion.
4. Add the read-only verification command and the source.
5. Mark the check as the presence check if it decides whether its component is installed.

A new check stays a draft until it is reviewed against the source and an installed cluster.
