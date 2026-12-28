# Check analyses

One file per check that was taken apart to test the design: what made it hard, what the real cluster showed, and what
it means for the architecture and the code. These files are the basis for design decisions; a decision that comes out
of them is recorded in [docs/Design.md](../../../docs/Design.md) or as an ADR, and the analysis stays as its evidence.

| Analysis | Why it was chosen | Verdict |
| --- | --- | --- |
| [MVP-checks.md](MVP-checks.md): LOG-001, LOG-002, MON-010, MON-020 | The first, simple checks | Fit Rego; shaped the rule libraries, the result format, and version handling |
| [MON-050.md](MON-050.md) | Full label selectors, backend selection, a chain of four object kinds, one result per monitor and Service | Fits; result entries need a `monitor` field |
| [TRC-009.md](TRC-009.md) | A chain from a Deployment argument to YAML inside a ConfigMap; the mode is not written anywhere | Fits; reads need label-scoped anchors, and configuration text must stay out of results |
| [LOG-008.md](LOG-008.md) | Configuration held in Secrets, which are not read | Fits; Secret metadata gives names, not keys |
| [LOG-006.md](LOG-006.md) | Custom rules in collector-specific formats inside Secrets | Fits; the rules are fields of the LoggingService, no parser needed |

## What the analyses mean for the code

**The architecture holds.** Every check so far fits the snapshot, the evaluator, and Rego rules over the snapshot. Rego
covered label selectors, YAML parsing (`yaml.unmarshal`), object chains, and owner references without a custom Go
built-in.

**The design needs these changes before the code is written:**

| Change | From | Where it goes |
| --- | --- | --- |
| A read can be scoped to the namespaces of objects selected by kind and label, not only by kind | TRC-009 | Design, section 3 (collector) and the `needs` syntax in section 4 |
| Evidence carries field paths and derived values, never the raw text of a configuration; a dumped snapshot is handled as sensitive, because ConfigMaps and custom resources can hold credentials | TRC-009, LOG-006 | Architecture, section 4.6; Design, section 3 |
| Secrets are read as metadata only: a check can name a Secret and see that it exists, not its keys | LOG-008 | Design, section 3 |
| A service-scoped result entry carries the monitor it comes from | MON-050 | Schema `0.3.0` (T003) |
| The collector accepts a plain-text error body, such as `404 page not found` | MVP checks | Design, section 3 |
| Rule libraries hold shared facts, use total functions that return `false` rather than nothing, and order decision chains with `else` | MVP checks, MON-050 | Design, section 4 |

**Not supported, by design:** anything that needs the data of a Secret (the keys or the rendered configuration of the
log collectors), interpreting what a custom filter or Lua script does, and telling apart states that differ only in a
Helm value (a PodMonitor turned off on purpose, a custom OpenTelemetry configuration that keeps the default
components). Each check that meets one of these says so in its limits.

**Open catalog questions, not architecture questions:** values for results that are lists (LOG-001, LOG-002); whether
an API the installation requires but the cluster does not serve is a problem rather than a limitation (MON-020); a
backend left running after a switch (MON-020); whether a dangling pipeline reference is a problem (TRC-009); catalog
text that the real cluster contradicts (`sslExporter` is `certExporter`, MON-050's "named port missing"). They are
settled when each check is written for real.
