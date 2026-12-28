# METADATA
# description: |
#   Kubernetes label selector semantics (metav1.LabelSelector) for a selector object:
#   matchLabels and matchExpressions are ANDed, and an empty selector selects
#   everything. A selector with an unknown operator, or with In/NotIn and no values, is
#   invalid. Both selects() and valid() are undefined for an invalid selector. Use
#   not valid(selector) to detect invalid inputs, including non-objects and null.
#   A null matchExpressions or values field is treated as absent.
#
#   The backend decides what an unset selector means. A null serviceMonitorSelector
#   selects nothing. VMAgent uses selectAllByDefault only when both the scrape and
#   namespace selectors are null.
package lib.selectors

import data.lib.kubernetes as k8s
import rego.v1

match_labels(selector) := object.get(selector, "matchLabels", {})

match_expressions(selector) := k8s.field(selector, "matchExpressions", [])

values(e) := k8s.field(e, "values", [])

valid(selector) if {
	is_object(selector)
	every e in match_expressions(selector) {
		valid_expression(e)
	}
}

valid_expression(e) if {
	e.operator in {"In", "NotIn"}
	count(values(e)) > 0
}

valid_expression(e) if {
	e.operator in {"Exists", "DoesNotExist"}
	count(values(e)) == 0
}

# true or false for a valid selector; undefined for an invalid one.
matches(selector, labels) if {
	selects(selector, labels)
} else := false if valid(selector)

# True when selector selects an object with these labels.
selects(selector, labels) if {
	valid(selector)
	every k, v in match_labels(selector) {
		labels[k] == v
	}
	every e in match_expressions(selector) {
		expression_holds(e, labels)
	}
}

expression_holds(e, labels) if {
	e.operator == "In"
	labels[e.key] in values(e)
}

# NotIn also selects an object that lacks the key. Written as a separate rule:
# `not labels[e.key] in values(e)` does not negate the membership test as intended.
expression_holds(e, labels) if {
	e.operator == "NotIn"
	not value_in(labels, e)
}

value_in(labels, e) if labels[e.key] in values(e)

expression_holds(e, labels) if {
	e.operator == "Exists"
	labels[e.key]
}

expression_holds(e, labels) if {
	e.operator == "DoesNotExist"
	not labels[e.key]
}
