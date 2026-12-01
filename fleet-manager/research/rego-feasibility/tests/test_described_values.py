"""Every value a described check returns on the fixtures is listed in its description.

docs/Design.md, section 4: the catalog entry of a check, which tools/build_catalog.py
builds from checks/<CHECK-ID>.md, lists every value the rule returns, with its status.
This test builds the entries and evaluates each described check over every snapshot in
testdata/ with opa eval. Run it from the folder above this one:

    python3 -m unittest discover -s tests

It needs opa on PATH, or in the OPA environment variable, and PyYAML.
"""

import json
import os
import pathlib
import subprocess
import sys
import unittest

ROOT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "tools"))

import build_catalog  # noqa: E402

OPA = os.environ.get("OPA", "opa")

# Binding the snapshot to a variable before "with input as" keeps OPA 1.23 from
# evaluating the rule with an empty input inside the comprehension.
QUERY = (
    "{concat(\"/\", [group, name]): r |"
    " some group, cases in data.testdata; some name, f in cases;"
    " snap := f.snapshot; r := data.fleet.checks[%s].result with input as snap}"
)


def entries():
    return [build_catalog.parse(p) for p in sorted((ROOT / "checks").glob("*.md"))]


def results(package):
    """The check's result on every fixture, keyed by "<group>/<case>"."""
    p = subprocess.run(
        [OPA, "eval", "--format", "json", "--ignore", "api", "-d", str(ROOT), QUERY % json.dumps(package)],
        capture_output=True,
        text=True,
        check=True,
    )
    return json.loads(p.stdout)["result"][0]["expressions"][0]["value"]


class DescribedValuesTest(unittest.TestCase):
    maxDiff = None

    def test_every_returned_value_and_status_is_described(self):
        for entry in entries():
            described = {(v["value"], v["status"]) for v in entry["values"]}
            package = pathlib.Path(entry["rule"]["file"]).stem
            with self.subTest(check=entry["id"]):
                returned = {case: (r["value"], r["status"]) for case, r in results(package).items()}
                self.assertEqual({case: vs for case, vs in returned.items() if vs not in described}, {})


if __name__ == "__main__":
    unittest.main()
