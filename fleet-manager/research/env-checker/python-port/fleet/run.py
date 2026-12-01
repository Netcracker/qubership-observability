"""Evaluate every ported check over one snapshot file and print the results as JSON."""

import json
import sys

from fleet.checks import CHECKS
from fleet.lib.kubernetes import DEFAULT_RESULT, NoConclusion, Snapshot


def evaluate_check(check, snap):
    """What the Go evaluator does with a rule: an undefined result or an error is a limitation."""
    try:
        return check.result(snap)
    except NoConclusion:
        return dict(DEFAULT_RESULT)
    except Exception as e:  # noqa: BLE001 - any rule defect becomes a limitation
        print(f"rule {check.CHECK} failed: {type(e).__name__}: {e}", file=sys.stderr)
        return {"status": "limitation", "value": "unknown", "reason": "evaluation error"}


def evaluate(snapshot):
    snap = Snapshot(snapshot)
    return {name: evaluate_check(check, snap) for name, check in CHECKS.items()}


if __name__ == "__main__":
    with open(sys.argv[1]) as f:
        json.dump(evaluate(json.load(f)), sys.stdout, indent=1, sort_keys=True)
