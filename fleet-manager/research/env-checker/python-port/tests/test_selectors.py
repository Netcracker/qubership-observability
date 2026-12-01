import unittest

from fleet.lib import selectors

APP = {"app.kubernetes.io/name": "billing", "tier": "backend"}


def expr(key, operator, *values):
    e = {"key": key, "operator": operator}
    if values:
        e["values"] = list(values)
    return {"matchExpressions": [e]}


class SelectorsTest(unittest.TestCase):
    def test_empty_selector_selects_everything(self):
        self.assertTrue(selectors.selects({}, APP))

    def test_match_labels(self):
        self.assertTrue(selectors.selects({"matchLabels": {"tier": "backend"}}, APP))

    def test_match_labels_mismatch(self):
        self.assertFalse(selectors.selects({"matchLabels": {"tier": "frontend"}}, APP))

    def test_in(self):
        self.assertTrue(selectors.selects(expr("tier", "In", "backend", "db"), APP))

    def test_in_missing_key(self):
        self.assertFalse(selectors.selects(expr("zone", "In", "a"), APP))

    # NotIn selects an object that lacks the key, as Kubernetes does.
    def test_not_in_missing_key(self):
        self.assertTrue(selectors.selects(expr("zone", "NotIn", "a"), APP))

    def test_not_in_excluded(self):
        self.assertFalse(selectors.selects(expr("tier", "NotIn", "backend"), APP))

    def test_exists(self):
        self.assertTrue(selectors.selects(expr("tier", "Exists"), APP))

    def test_does_not_exist(self):
        self.assertTrue(selectors.selects(expr("zone", "DoesNotExist"), APP))

    def test_labels_and_expressions_are_anded(self):
        s = {"matchLabels": {"tier": "backend"}, **expr("app.kubernetes.io/name", "In", "orders")}
        self.assertFalse(selectors.selects(s, APP))

    def test_unknown_operator_is_invalid(self):
        s = expr("tier", "Gt", "1")
        self.assertFalse(selectors.valid(s))
        self.assertFalse(selectors.selects(s, APP))
        self.assertIsNone(selectors.matches(s, APP))

    def test_in_without_values_is_invalid(self):
        self.assertFalse(selectors.valid({"matchExpressions": [{"key": "tier", "operator": "In", "values": []}]}))

    def test_exists_with_values_is_invalid(self):
        self.assertFalse(selectors.valid(expr("tier", "Exists", "x")))


if __name__ == "__main__":
    unittest.main()
