# Check description format

The format worked out here is now part of the design: [docs/Design.md](../../docs/Design.md), section 4, "Check
descriptions", with the template [docs/templates/check-description.md](../../docs/templates/check-description.md).

What stays here:

- `checks/LOG-001.md`, `checks/LOG-002.md`, `checks/MON-010.md`, `checks/MON-020.md`: the first four descriptions in
  that format, next to their rules.
- `tools/build_catalog.py`: builds catalog entries from the descriptions.
- `check-card-mockup.html`: the check card rendered from those entries and from results on the test cluster.

The card went through four drafts in review. Each draft removed text that said the same thing twice: a heading naming
the cluster the card already sits in; the meaning of a value shown both under the value and in the list of values; a
section of decision rules beside a section of manual steps that repeated them; a value made of the same facts as the
evidence under it. The result is the rule in the design: each thing is said once.
