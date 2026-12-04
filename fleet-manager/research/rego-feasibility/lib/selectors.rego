# METADATA
# description: |
#   Kubernetes label selector semantics (metav1.LabelSelector) for a selector object:
#   matchLabels and matchExpressions are ANDed, and an empty selector selects
#   everything. A selector with an unknown operator, or with In/NotIn and no values, is
#   invalid: selects() is then undefined and valid() is false, so a rule reports a
#   limitation rather than guessing. Inside the object, a null matchLabels,
#   matchExpressions, or values is read as absent, as the API server does.
#
#   valid() is false for anything that is not an object, null included. What a null or
#   absent selector field means is decided by the rule that reads the field: in
#   lib/scrape.rego a null serviceMonitorSelector selects nothing, and with a null
#   serviceScrapeSelector selectAllByDefault decides.
package fleet.lib.selectors

import data.fleet.lib.kubernetes as k8s
import rego.v1

match_labels(selector) := k8s.field(selector, "matchLabels", {})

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
