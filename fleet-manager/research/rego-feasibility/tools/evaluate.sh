#!/usr/bin/env bash
# Evaluate every check over one snapshot and print one line per check:
# check, status, value, reason.
#
#   tools/evaluate.sh snapshot.json
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
opa eval --format json -d "${here}/lib" -d "${here}/checks" --input "$1" \
    '{name: r | some name, pkg in data.fleet.checks; not endswith(name, "_test"); r := pkg.result}' |
    python3 -c '
import json, sys
results = json.load(sys.stdin)["result"][0]["expressions"][0]["value"]
for name in sorted(results):
    r = results[name]
    print("%-8s %-15s %-55s %s" % (name, r["status"], r["value"], r.get("reason", "")))
'
