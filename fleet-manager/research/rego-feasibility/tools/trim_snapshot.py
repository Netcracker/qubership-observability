#!/usr/bin/env python3
"""Keep in a snapshot only the reads that some rule declares in its `needs`.

The collector reads only what the rules declare, so a trimmed snapshot holds what the
collector would have read. A resource that every rule scopes to anchor namespaces keeps
only the items in those namespaces; an anchor is a resource, optionally with a
`labelSelector` of `key=value` pairs. A rule that reads a resource or a namespace it does
not declare finds it missing in a trimmed snapshot, and its tests fail.

Usage:
  trim_snapshot.py <rules-dir> <data.json>...

Every item also loses the annotations whose key contains `last-applied`, such as
`kubectl.kubernetes.io/last-applied-configuration`: they copy a whole earlier version of
the object, which may hold values no rule reads, credentials included.

Each data.json is rewritten in place. It is either a snapshot or a test fixture that
holds one under the "snapshot" key. The declared resources are read with
`opa inspect -a`, so OPA must be on the PATH.
"""
import json
import subprocess
import sys


def declared_needs(rules_dir):
    """Map each declared resource to its anchors, or to None when a rule reads it whole."""
    out = subprocess.run(
        ["opa", "inspect", "-a", "--format", "json", rules_dir],
        check=True,
        capture_output=True,
        text=True,
    ).stdout
    needs = {}
    for entry in json.loads(out).get("annotations", []):
        for need in entry["annotations"].get("custom", {}).get("needs", []):
            resource, scope = need["resource"], need.get("namespaces")
            if scope is None or needs.get(resource, set()) is None:
                needs[resource] = None
            else:
                needs.setdefault(resource, set()).add(scope.removeprefix("anchor:"))
    return needs


def anchor_namespaces(reads, anchor):
    resource, _, query = anchor.partition("?labelSelector=")
    selector = dict(pair.split("=", 1) for pair in query.split(",") if pair)
    items = reads.get(resource, {}).get("items", [])
    return {
        item["metadata"].get("namespace")
        for item in items
        if all(item["metadata"].get("labels", {}).get(k) == v for k, v in selector.items())
    }


def strip_last_applied(entry):
    """Drop every annotation whose key contains `last-applied` from the items of one read."""
    for item in entry.get("items") or []:
        annotations = (item.get("metadata") or {}).get("annotations")
        if isinstance(annotations, dict):
            for key in [k for k in annotations if "last-applied" in k]:
                del annotations[key]


def trim(reads, needs):
    trimmed = {}
    for resource, anchors in needs.items():
        if resource not in reads:
            continue
        entry = dict(reads[resource])
        if anchors is not None:
            namespaces = set().union(*(anchor_namespaces(reads, a) for a in anchors))
            entry["items"] = [i for i in entry["items"] if i["metadata"].get("namespace") in namespaces]
            if "namespaces" in entry:
                entry["namespaces"] = {n: o for n, o in entry["namespaces"].items() if n in namespaces}
        strip_last_applied(entry)
        trimmed[resource] = entry
    return trimmed


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    needs = declared_needs(sys.argv[1])
    for path in sys.argv[2:]:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        snapshot = data.get("snapshot", data)
        reads = snapshot["kubernetes"]
        snapshot["kubernetes"] = trim(reads, needs)
        with open(path, "w", encoding="utf-8") as f:
            json.dump(data, f, sort_keys=True, separators=(",", ":"))
            f.write("\n")
        print(f"{path}: kept {len(snapshot['kubernetes'])} of {len(reads)} reads", file=sys.stderr)


if __name__ == "__main__":
    main()
