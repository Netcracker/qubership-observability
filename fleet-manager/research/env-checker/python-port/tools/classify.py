"""Group the differences in out/diff.json by cause; every cause names the side that is wrong."""

import json
import os
import re
import sys

CAUSES = [
    (
        "ok-without-items",
        "snapshot contract: an ok read without items. Rego is inconsistent: count() gives no "
        "conclusion, comprehensions treat it as empty and give definite problems. Python raises NoConclusion.",
    ),
    (
        r"(prometheuses|vmagents)/spec=|selectAllByDefault=null",
        "REGO fail-open: backend CR spec absent, non-object, or "
        "selectAllByDefault null; scrape.selection is undefined, verdict skips the backend gate and says ok.",
    ),
    (
        r"namespaceSelector=\{\"matchNames\": (\[\]|null)\}",
        "REGO: empty or null matchNames selects no namespace; "
        "prometheus-operator uses the monitor's own namespace. False 'no selected service'.",
    ),
    (
        r"servicemonitors/spec=|spec\.selector=DELETE",
        "REGO: monitor without spec or selector disappears from the "
        "result (OPA lifts sm.spec.selector out of `not`); Python reports 'selector is invalid'.",
    ),
    (
        r"spec\.selector=\{\"match(Expressions|Labels)\": null\}|\"values\": null",
        "REGO: null matchExpressions, "
        "matchLabels, or values make the selector invalid or select nothing; Kubernetes treats null as absent.",
    ),
    (
        r"aggregator\.install=null",
        "REGO: install null is neither true nor unset, so a rendered fluentbit section "
        "counts as no collector ('neither section', status problem).",
    ),
    (r"args-null", "REGO: object.get returns the stored null, array.concat fails, 'no --config argument'."),
    (
        r"receivers-null|connectors-null",
        "REGO: a null section makes declared() undefined and `not ref in declared` "
        "fails, so dangling references are missed (or a pipeline's evidence is dropped).",
    ),
    (r"int-(key|ref)", "REGO cosmetic: sprintf %s of a number prints %!s(int64=1)."),
]


def main():
    path = os.path.join(os.path.dirname(__file__), "..", "out", "diff.json")
    with open(path) as f:
        diffs = json.load(f)
    groups = {}
    for key in diffs:
        cause = next((c for pat, c in CAUSES if re.search(pat, key)), "UNEXPLAINED")
        groups.setdefault(cause, []).append(key)
    for cause, keys in groups.items():
        print(f"{len(keys):3d}  {cause}")
    sys.exit(1 if "UNEXPLAINED" in groups else 0)


if __name__ == "__main__":
    main()
