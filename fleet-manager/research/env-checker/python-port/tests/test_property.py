"""Every check, given a snapshot in which no read succeeded, must not report a definite
state: missing access is a limitation, never "ok", "problem", or "disabled"."""

import glob
import json
import os
import unittest

from fleet.checks import CHECKS
from tests.fixtures import TESTDATA, result

DEFINITE = {"ok", "problem", "disabled"}


def all_resources():
    """Every resource any fixture reads, so new checks are covered without editing this file."""
    resources = set()
    for path in glob.glob(os.path.join(TESTDATA, "*", "*", "data.json")):
        with open(path) as f:
            resources |= set(json.load(f)["snapshot"]["kubernetes"])
    return resources


def snapshot_where(outcome):
    return {"cluster": f"all-{outcome}", "kubernetes": {r: {"outcome": outcome, "items": []} for r in all_resources()}}


def definite_results(outcome):
    snap = snapshot_where(outcome)
    return {name: r["status"] for name, check in CHECKS.items() if (r := result(check, snap))["status"] in DEFINITE}


class PropertyTest(unittest.TestCase):
    def test_there_are_checks(self):
        self.assertGreaterEqual(len(CHECKS), 3)

    def test_all_forbidden_gives_no_definite_state(self):
        self.assertEqual(definite_results("forbidden"), {})

    def test_all_unsupported_gives_no_definite_state(self):
        self.assertEqual(definite_results("unsupported"), {})

    def test_all_failed_gives_no_definite_state(self):
        self.assertEqual(definite_results("failed"), {})

    # docs/Design.md, section 3: an ok read always carries items, so a snapshot where every
    # read is ok and has none is a snapshot of failed reads.
    def test_all_ok_without_items_gives_only_limitations(self):
        snap = {"cluster": "all-ok-without-items", "kubernetes": {r: {"outcome": "ok"} for r in all_resources()}}
        statuses = {name: result(check, snap)["status"] for name, check in CHECKS.items()}
        self.assertEqual({name: s for name, s in statuses.items() if s != "limitation"}, {})

    def test_every_check_answers_when_all_forbidden(self):
        snap = snapshot_where("forbidden")
        for name, check in CHECKS.items():
            with self.subTest(check=name):
                self.assertTrue(result(check, snap).get("status"))


if __name__ == "__main__":
    unittest.main()
