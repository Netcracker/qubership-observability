"""Text formatting that matches OPA's sprintf."""

import json


def rego_set(s):
    """Format a set of strings the way OPA's sprintf %v does: sorted, quoted, braced."""
    if not s:
        return "set()"
    return "{" + ", ".join(json.dumps(x, ensure_ascii=False) for x in sorted(s)) + "}"
