#!/usr/bin/env python3
"""Build a rule input (snapshot) from raw Kubernetes API responses captured by T002.

Each capture file holds the response to one request; its name is the request path with
"/" replaced by "__" (api__v1__pods.json is /api/v1/pods). The outcome of each read
follows from the body:

- a List with no continue token: "ok", with its items;
- a List with a continue token: "failed", because the read stopped before its last page;
- a Status with code 403: "forbidden";
- a Status with code 404, or the API server's plain-text "404 page not found": "unsupported";
- anything else: "failed".

ConfigMaps captured per namespace are merged into one "v1/configmaps" read, whose
outcome is the worst outcome of its parts. Discovery and version documents are skipped.

Usage:
  capture_to_snapshot.py <variant-dir> [<overlay-dir>] > snapshot.json

An overlay directory replaces the reads it contains, so the two-file no-crd capture
can be laid over a full variant.
"""
import json
import pathlib
import re
import sys

SKIP = {"api", "apis", "version"}
WORST = ["ok", "unsupported", "forbidden", "failed"]


def resource_key(stem):
    parts = stem.split("__")
    if parts[0] == "api" and len(parts) == 5 and parts[2] == "namespaces":
        return f"{parts[1]}/{parts[4]}", parts[3]
    if parts[0] == "api" and len(parts) == 3:
        return f"{parts[1]}/{parts[2]}", None
    if parts[0] == "apis" and len(parts) == 4:
        return f"{parts[1]}/{parts[2]}/{parts[3]}", None
    raise ValueError(f"unrecognized capture file name: {stem}")


def read_outcome(path):
    text = path.read_text()
    if re.fullmatch(r"\s*404 page not found\s*", text):
        return "unsupported", []
    body = json.loads(text)
    if body.get("kind") == "Status":
        return {403: "forbidden", 404: "unsupported"}.get(body.get("code"), "failed"), []
    if body.get("kind", "").endswith("List"):
        if body.get("metadata", {}).get("continue"):
            return "failed", []
        return "ok", body.get("items") or []
    return "failed", []


def load(directory):
    reads = {}
    for path in sorted(pathlib.Path(directory).glob("*.json")):
        if path.stem in SKIP:
            continue
        key, namespace = resource_key(path.stem)
        outcome, items = read_outcome(path)
        entry = reads.setdefault(key, {"outcome": "ok", "items": []})
        if WORST.index(outcome) > WORST.index(entry["outcome"]):
            entry["outcome"] = outcome
        entry["items"].extend(items)
        if namespace:
            entry.setdefault("namespaces", {})[namespace] = outcome
    for entry in reads.values():
        if entry["outcome"] != "ok":
            entry["items"] = []
    return reads


def main():
    variant = pathlib.Path(sys.argv[1])
    reads = load(variant)
    name = variant.name
    if len(sys.argv) > 2:
        overlay = pathlib.Path(sys.argv[2])
        reads.update(load(overlay))
        name = f"{name}+{overlay.name}"
    json.dump({"cluster": f"fleet-manager/{name}", "kubernetes": reads}, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
