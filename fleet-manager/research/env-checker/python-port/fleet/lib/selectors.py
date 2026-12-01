"""Kubernetes label selector semantics (port of lib/selectors.rego).

matchLabels and matchExpressions are ANDed, and an empty selector selects
everything. A selector with an unknown operator, or with In/NotIn and no values,
is invalid: matches() then returns None and valid() False, so a rule reports a
limitation rather than guessing.
"""


def _expressions(selector):
    return selector.get("matchExpressions") or []


def valid(selector):
    if not isinstance(selector, dict):
        return False
    return all(_valid_expression(e) for e in _expressions(selector))


def _valid_expression(e):
    n = len(e.get("values") or [])
    if e.get("operator") in ("In", "NotIn"):
        return n > 0
    if e.get("operator") in ("Exists", "DoesNotExist"):
        return n == 0
    return False


def selects(selector, labels):
    if not valid(selector):
        return False
    for k, v in (selector.get("matchLabels") or {}).items():
        if k not in labels or labels[k] != v:
            return False
    return all(_holds(e, labels) for e in _expressions(selector))


def _holds(e, labels):
    op, key = e["operator"], e["key"]
    if op == "In":
        return key in labels and labels[key] in e["values"]
    if op == "NotIn":
        return not (key in labels and labels[key] in e["values"])
    if op == "Exists":
        return key in labels
    return key not in labels  # DoesNotExist


def matches(selector, labels):
    """True or False for a valid selector; None for an invalid one."""
    if not valid(selector):
        return None
    return selects(selector, labels)
