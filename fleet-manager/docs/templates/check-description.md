---
# Copy to rules/checks/<check_id>/check.md, next to the check's rule.rego, and fill every field.
# The format is described in docs/Design.md, section 4, "Check descriptions".
title: <Row title in the report>
node: <leaf node ID from rules/nodes.yaml>
scope: <cluster | service | workload>
# Optional: `presence: true` when the check establishes whether its component node is installed,
# `draft: true` when the check is not in the reviewed catalog.
values:
  # One entry per value the rule can return, unknown included.
  - value: <short value, the conclusion only>
    status: <ok | problem | limitation | disabled | recorded | not_applicable>
    when: <Which output of which step gives this value, for example "Step 2, line 1 is true.">
    meaning: <What this value means for the reader, in one sentence.>
  - value: unknown
    status: limitation
    when: <The general causes, once for the whole check: a step is denied, the resource type does not exist, ...>
    meaning: The check cannot tell <what>. The reason names the cause.
sources:
  - text: <repository, file, and the setting or code it shows>
    url: <https://github.com/...>
---

## What it checks

<One short paragraph: the fact this check reports, and what goes wrong for the reader without it.>

## How to check it

### 1. <What this step finds>

```bash
kubectl --context <context> get <resource>.<group> -A
```

<What the output shows, line by line. No decisions here: which output gives which value goes into `when`.>

### 2. <What this step reads>

```bash
kubectl --context <context> -n <namespace> get <resource>.<group> <name> \
  -o jsonpath='{.spec.<field>}{"\n"}{.spec.<other>}{"\n"}'
```

<Line 1 is ..., line 2 is ....>

## Limits

<What the result does not establish, such as that pods run or that data arrives.>
