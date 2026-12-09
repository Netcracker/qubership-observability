# The four MVP checks: LOG-001, LOG-002, MON-010, MON-020

| Field | Value |
| --- | --- |
| Rules | `log_001`, `log_002`, `mon_010`, and `mon_020` in [rules/checks](../../../rules/checks/), with the shared [rule libraries](../../../rules/lib/) |
| Tests | Unit tests and chart fixtures next to each rule. The captured-snapshot tests preceded the [envtest scenarios](../../../testdata/scenarios/). |
| Data | Fixtures from `helm template` of the Qubership charts; the T002 captures `vm-backend`, `prometheus-backend`, `denied`, `no-crd` |
| Verdict | Simple checks fit Rego; the findings below shaped the design's rule libraries, result format, and version handling |

## Results on the real cluster

| Variant | LOG-001 | LOG-002 | MON-010 | MON-020 |
| --- | --- | --- | --- | --- |
| `vm-backend` | `FluentD; FluentBit` | `Configured` | `present` | `VictoriaMetrics` |
| `prometheus-backend` | `FluentD; FluentBit` | `Configured` | `present` | `Prometheus` |
| `denied` | limitation: HTTP 403 | limitation: HTTP 403 | `present` | `Prometheus` |
| `no-crd` | limitation: API not served | limitation: API not served | `present` | limitation: `vmagents` not served |

The `denied` variant denies only pods, servicemonitors, and loggingservices, so MON-010 and MON-020 still read what
they need. `no-crd` lays the two responses of a cluster without the CRDs over `vm-backend`.

## Findings

Findings 1 to 10 come from fixtures rendered from the charts; 11 to 15 from the real responses.

1. **Simple checks fit Rego well.** Each rule is a few dozen lines, reads like the catalog's rule text, and runs in
   milliseconds. The pattern "default result is a limitation, the library turns an unreadable read into a limitation,
   the rule states only the readable cases" worked for all four.
2. **The property test is cheap and catches the main risk.** One test file covers every check, including future ones,
   by running each over all-forbidden, all-unsupported, and all-failed snapshots.
3. **Shared facts belong in libraries, not in dependencies between checks.** LOG-002 needs the collectors LOG-001
   reports; both read `lib/logging.rego` instead of LOG-002 reading LOG-001's result. The same holds for the
   `PlatformMonitoring` and its backend in MON-010 and MON-020.
4. **The catalog's value lists do not cover what the rules produce.** Cases a real cluster can have, with no value in
   the catalog:
   - LOG-001: `FluentD; FluentBit HA`;
   - LOG-002: one collector configured and another not; no collector installed;
   - MON-020: `VM requested; VMSingle CR missing`, `Prometheus requested; Prometheus CR missing`, no backend requested,
    no `PlatformMonitoring`;
   - MON-010: no `PlatformMonitoring`.

   The design's rule that the evaluator rejects a value the catalog does not list would turn each into a limitation.
   Either the catalog lists value patterns, or a value becomes structured (a list of collectors, a per-collector state)
   and the catalog lists its parts.

   The [rule pack descriptions](../../../rules/checks/) list fixed values. LOG-002 reports `Partly configured` when
   only one collector is configured. `TestRulePackValues` in [rule_pack_test.go](../../../rules/rule_pack_test.go)
   checks fixture results against the descriptions ([T001](../../../docs/tasks/T001-rego-feasibility.md), D23).
5. **Some catalog values cannot be reached from the cluster.** MON-010's `intentionally absent` depends on the Helm
   value `monitoringOperator.podMonitor.install`. The objects the probe reads do not carry that value, so it reports
   an absent PodMonitor as `missing`. An operator with access to the Helm release can inspect its values.
6. **Rules copy operator logic, so they depend on the operator version.** MON-020 reproduces `IsInstall()` and the
   in-memory defaulting of `PlatformMonitoring` ("both stacks requested means VictoriaMetrics"). A different operator
   version may need a different rule, so the rules need the component version as an input.
7. **A cluster can have more than one installation.** Two `LoggingService` objects give no single answer; the rules
   report a limitation. A result per installation needs a place in the result format.
8. **Full label selector semantics fit in Rego in about 35 lines** (`lib/selectors.rego`, 13 tests), so MON-050 does
   not need a Go built-in for them. MON-010 still uses the `matchLabels`-only form and reports a limitation for
   `matchExpressions`; it can switch to the full helper.
9. **Rego pitfalls met so far:** a `with` clause is not allowed in a rule head, so test helpers need a body; a complete
   rule defined by several bodies fails at runtime with a conflict when two bodies match, which only a test on that
   case reveals; `opa check --strict` catches unused arguments; `not labels[k] in values` is undefined for a missing
   key instead of true, so a negated membership test goes into a helper rule (`not value_in(...)`).
10. **Fixtures from `helm template` are not API responses.** They lack `status`, server-set metadata, and every object
    an operator creates at runtime (VMAgent, VMSingle, DaemonSets), which are written by hand here. The tests switch
    to the captures from T002 when they arrive.
11. **The rules ran on the real responses unchanged.** For these four checks, objects rendered from the charts had the
    shape the cluster returns. The differences did not matter to the rules: list items of custom resources carry `kind`
    and `apiVersion` while core lists do not, and real objects have `status` and server-set metadata.
12. **A backend left behind after a switch is invisible to MON-020.** After the switch to Prometheus, the operator kept
    the VMAgent and VMSingle running. MON-020 reports the requested backend only; a leftover backend needs its own value
    or its own check.
13. **"Not served" can be evidence, not only a gap.** In `no-crd`, `PlatformMonitoring` requests VictoriaMetrics and the
    cluster does not serve the VMAgent API at all. By the rule "unsupported is a limitation" MON-020 says unknown, while
    a reader would call it a problem: the requested operator is not installed. The design needs a rule for a missing API
    that the installation itself requires.
14. **The collector must accept a non-JSON error.** A request for an API group the cluster does not serve returns the
    plain text `404 page not found`, not a JSON `Status`; `kubectl get --raw` 1.36 drops the body of such a response and
    of a 403, so the capture used `kubectl proxy`.
15. **Size.** The 91 reads of this small cluster (3 nodes, 53 pods) make a 2.2 MB snapshot; the four checks need 8
    of them. Reading only what the rules declare keeps snapshots small.
