"""Every check, given a snapshot in which no read succeeded, must report a limitation:
missing access, a missing API, a failed request, and a malformed read are never "ok",
"problem", "disabled", or "not_applicable" (the cases of lib/property_test.rego)."""

import glob
import json
import os
import unittest

from fleet.checks import CHECKS
from tests.fixtures import TESTDATA, result


def all_resources():
    """Every resource any fixture reads, so new checks are covered without editing this file."""
    resources = set()
    for path in glob.glob(os.path.join(TESTDATA, "*", "*", "data.json")):
        with open(path) as f:
            resources |= set(json.load(f)["snapshot"]["kubernetes"])
    return resources


def snapshot_where(outcome):
    return {"cluster": f"all-{outcome}", "kubernetes": {r: {"outcome": outcome, "items": []} for r in all_resources()}}


def not_limitations(snap):
    """The checks that return anything but a limitation, with what they return."""
    return {name: r["status"] for name, check in CHECKS.items() if (r := result(check, snap))["status"] != "limitation"}


class PropertyTest(unittest.TestCase):
    def test_there_are_checks(self):
        self.assertGreaterEqual(len(CHECKS), 3)

    def test_all_forbidden_gives_only_limitations(self):
        self.assertEqual(not_limitations(snapshot_where("forbidden")), {})

    def test_all_unsupported_gives_only_limitations(self):
        self.assertEqual(not_limitations(snapshot_where("unsupported")), {})

    def test_all_failed_gives_only_limitations(self):
        self.assertEqual(not_limitations(snapshot_where("failed")), {})

    # docs/Design.md, section 3: an ok read always carries items, so a snapshot where every
    # read is ok and has none is a snapshot of failed reads.
    def test_all_ok_without_items_gives_only_limitations(self):
        snap = {"cluster": "all-ok-without-items", "kubernetes": {r: {"outcome": "ok"} for r in all_resources()}}
        self.assertEqual(not_limitations(snap), {})


if __name__ == "__main__":
    unittest.main()
