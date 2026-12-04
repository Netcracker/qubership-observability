package fleet.lib.selectors_test

import data.fleet.lib.selectors
import rego.v1

app := {"app.kubernetes.io/name": "billing", "tier": "backend"}

test_empty_selector_selects_everything if selectors.selects({}, app)

test_match_labels if selectors.selects({"matchLabels": {"tier": "backend"}}, app)

test_match_labels_mismatch if not selectors.selects({"matchLabels": {"tier": "frontend"}}, app)

test_in if selectors.selects({"matchExpressions": [{"key": "tier", "operator": "In", "values": ["backend", "db"]}]}, app)

test_in_missing_key if not selectors.selects({"matchExpressions": [{"key": "zone", "operator": "In", "values": ["a"]}]}, app)

# NotIn selects an object that lacks the key, as Kubernetes does.
test_not_in_missing_key if selectors.selects({"matchExpressions": [{"key": "zone", "operator": "NotIn", "values": ["a"]}]}, app)

test_not_in_excluded if not selectors.selects({"matchExpressions": [{"key": "tier", "operator": "NotIn", "values": ["backend"]}]}, app)

test_exists if selectors.selects({"matchExpressions": [{"key": "tier", "operator": "Exists"}]}, app)

test_does_not_exist if selectors.selects({"matchExpressions": [{"key": "zone", "operator": "DoesNotExist"}]}, app)

test_labels_and_expressions_are_anded if not selectors.selects(
	{
		"matchLabels": {"tier": "backend"},
		"matchExpressions": [{"key": "app.kubernetes.io/name", "operator": "In", "values": ["orders"]}],
	},
	app,
)

test_unknown_operator_is_invalid if {
	s := {"matchExpressions": [{"key": "tier", "operator": "Gt", "values": ["1"]}]}
	not selectors.valid(s)
	not selectors.selects(s, app)
}

test_in_without_values_is_invalid if not selectors.valid({"matchExpressions": [{"key": "tier", "operator": "In", "values": []}]})

test_exists_with_values_is_invalid if not selectors.valid({"matchExpressions": [{"key": "tier", "operator": "Exists", "values": ["x"]}]})

# The API server drops null from a selector field, so the selector reads it as absent.
test_null_match_labels_is_read_as_absent if selectors.selects({"matchLabels": null}, app)

test_null_match_expressions_is_read_as_absent if selectors.selects({"matchExpressions": null}, app)

test_null_values_of_exists_is_read_as_absent if {
	selectors.selects({"matchExpressions": [{"key": "tier", "operator": "Exists", "values": null}]}, app)
}

test_null_values_of_in_is_invalid if not selectors.valid({"matchExpressions": [{"key": "tier", "operator": "In", "values": null}]})
