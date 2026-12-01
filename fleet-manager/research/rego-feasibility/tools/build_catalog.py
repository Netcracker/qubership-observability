#!/usr/bin/env python3
"""Build catalog entries from the check descriptions in checks/<CHECK-ID>.md.

Each description is YAML front matter followed by the sections that
docs/Design.md, section 4, "Check descriptions", defines. The text of each section stays Markdown; the
report renders it. Steps under "## How to check it" are split into a title, the one
fenced bash command, and the text that follows it: what the output shows. Which output
gives which value is in the front matter, as values[].when.

Usage:
  build_catalog.py <checks-dir> > catalog.json
"""
import json
import pathlib
import re
import sys

import yaml

SECTIONS = {
    "What it checks": "summary",
    "How to check it": "steps",
    "Limits": "limits",
}


def split_front_matter(text):
    match = re.match(r"^---\n(.*?)\n---\n(.*)$", text, re.S)
    if not match:
        raise ValueError("missing YAML front matter")
    return yaml.safe_load(match.group(1)), match.group(2)


def split_sections(body, level):
    """Return (heading, text) pairs for the headings of one level, in order."""
    marker = "#" * level + " "
    parts = re.split(rf"^{re.escape(marker)}(.+)$", body, flags=re.M)
    return [(parts[i].strip(), parts[i + 1].strip()) for i in range(1, len(parts), 2)]


def parse_step(heading, text):
    match = re.search(r"```bash\n(.*?)\n```\n?(.*)$", text, re.S)
    if not match:
        raise ValueError(f"step {heading!r} has no bash command")
    title = re.sub(r"^\d+\.\s*", "", heading)
    return {"title": title, "command": match.group(1), "shows": match.group(2).strip()}


def parse(path):
    meta, body = split_front_matter(path.read_text())
    entry = {k: meta[k] for k in ("id", "title", "node", "scope", "values", "sources")}
    for heading, text in split_sections(body, 2):
        field = SECTIONS.get(heading)
        if field is None:
            raise ValueError(f"{path.name}: unknown section {heading!r}")
        if field == "steps":
            entry["steps"] = [parse_step(h, t) for h, t in split_sections(text, 3)]
        else:
            entry[field] = text
    missing = set(SECTIONS.values()) - entry.keys()
    if missing:
        raise ValueError(f"{path.name}: missing sections {sorted(missing)}")
    rule_file = path.parent / meta["rule"]
    entry["rule"] = {"file": meta["rule"], "source": rule_file.read_text()}
    return entry


def main():
    checks = pathlib.Path(sys.argv[1])
    entries = [parse(p) for p in sorted(checks.glob("*.md"))]
    json.dump({"checks": entries}, sys.stdout, indent=1)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
