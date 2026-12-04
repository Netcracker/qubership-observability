"""Snapshots from the Rego feasibility folder's testdata, which the tests read in place."""

import copy
import functools
import json
import os

from fleet.lib.kubernetes import Snapshot
from fleet.run import evaluate_check

TESTDATA = os.path.join(
    os.environ.get(
        "REGO_DIR", os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "rego-feasibility")
    ),
    "testdata",
)


@functools.cache
def _load(group, case):
    with open(os.path.join(TESTDATA, group, case, "data.json")) as f:
        return json.load(f)["snapshot"]


def snapshot(group, case):
    """A fresh copy, so a test may patch it."""
    return copy.deepcopy(_load(group, case))


def result(check, snap):
    return evaluate_check(check, Snapshot(snap))
