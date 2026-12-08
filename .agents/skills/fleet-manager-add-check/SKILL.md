---
name: fleet-manager-add-check
description: Add a check to Fleet Manager using its recorded scenarios and Rego rule pack.
---

# Add a Fleet Manager check

Follow [Adding a check](../../../fleet-manager/docs/Design.md#adding-a-check). Read
[API versions](../../../fleet-manager/docs/Design.md#api-versions) before declaring reads and
[Case tests](../../../fleet-manager/docs/Design.md#case-tests) before adding cases.

If a situation has no known occurrence in a real cluster, ask the project owner to approve the corner case.
Show the input, the result, and the rule branch that needs it. Wait for approval before adding the case.

For a component-version variant, show the owner how the same served API and fields have different meanings
and which releases need each interpretation. Ask for approval before splitting the rule. Record the approved
reason in the check description.
