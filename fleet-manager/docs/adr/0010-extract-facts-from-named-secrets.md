# Extract facts from named configuration Secrets

## Status

Accepted

#### Date

2026-12-15

#### Owner

Fleet Manager project owner

#### Participants and approvers

Fleet Manager project owner

#### Related ADRs

- [ADR-0004: Test Fleet Manager with unit tests and envtest scenarios only](0004-envtest-and-unit-tests.md)

## Context

The VictoriaMetrics operator writes its generated scrape configuration to the Secret mounted by VMAgent. Inferring
selection from the operator's selectors and conversion rules duplicated behavior that changes across versions. The
[shared lab inventory](../../research/test-cluster/lab-inventory.md#vmagent-capture) records the generated Secret, its
key, and the job names observed on the lab. Those configurations can also carry credentials.

## Decision

1. A rule declares a registered derived fact. Its collector extractor issues only named, read-only Secret GETs
   after the ordinary reads establish the owning workload and namespace. Secret lists retain metadata only.
2. The extractor reads and decodes the configuration in memory with limits on the response and decompressed data.
   It returns only the facts declared for that format. Snapshots, dumps, logs, errors, and reports may carry
   identities, outcomes, and those facts. They may never carry raw Secret values or diagnostics from the server
   response body or parser.
3. VMAgent extraction retains only distinct values of `scrape_configs[].job_name`. A monitor's job establishes
   selection. A readable list without a matching job establishes non-selection. An unavailable list yields an
   unknown selection, with no selector-based fallback. Port and readiness checks still determine wiring.
4. A named GET returning HTTP 404 establishes that the configuration is absent. Forbidden, invalid, oversized,
   and other unavailable reads are limitations. Test the positive projection and all failure paths with synthetic
   values and replay only sanitized recordings.
5. FluentD and Fluent Bit configuration checks may register their own extractors using these same rules. They
   must specify the allowed Secret names, namespace source, and facts to retain.

### Justification

Generated configuration shows the operator's actual selection. A named GET limits access and an extractor keeps
credentials out of evaluation and presentation. A raw Secret snapshot would expose unrelated configuration values.

## Consequences

The collector needs `get` permission for the named Secrets in the relevant namespaces. A ClusterRole can
restrict object names. A Role grants access within its namespace. Job presence only confirms configuration,
so reports still depend on the independent wiring evidence.
