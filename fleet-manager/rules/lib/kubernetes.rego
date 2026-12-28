# METADATA
# description: |
#   Access to the Kubernetes part of the snapshot. Every read has an outcome; a rule
#   may use the items of a read only when readable() holds: the outcome is "ok" and
#   the read carries an items array. It reports anything else as a limitation
#   through limitation_for.
package lib.kubernetes

import rego.v1

# The snapshot entry for one resource, such as "apps/v1/deployments" or "v1/nodes".
read(resource) := input.kubernetes[resource]

# A read with outcome "ok" always carries items as an array (docs/Design.md, section 3).
# One without an array is treated as a failed read: it is not readable, and its
# outcome is "failed".
readable(resource) if {
	input.kubernetes[resource].outcome == "ok"
	is_array(input.kubernetes[resource].items)
}

# Items of a readable read; undefined otherwise. A comprehension over undefined items
# is an empty list, not an undefined value, so a rule checks readable() before it
# concludes anything from the absence of an object.
items(resource) := input.kubernetes[resource].items if readable(resource)

items_in(resource, namespace) := [o | some o in items(resource); o.metadata.namespace == namespace] if readable(resource)

outcome(resource) := "failed" if {
	input.kubernetes[resource].outcome == "ok"
	not readable(resource)
} else := input.kubernetes[resource].outcome

outcome(resource) := "not_collected" if not input.kubernetes[resource]

reason_text := {
	"forbidden": "access denied (HTTP 403) when listing %s",
	"unsupported": "the cluster does not serve %s",
	"failed": "the request for %s failed",
	"not_collected": "%s was not collected",
}

reason(resource) := sprintf(reason_text[outcome(resource)], [resource])

limitation_for(resource) := {
	"status": "limitation",
	"value": "unknown",
	"reason": reason(resource),
}

# Evidence entry for one field of one object.
evidence(resource, obj, field, value) := {
	"resource": resource,
	"namespace": object.get(obj.metadata, "namespace", ""),
	"name": obj.metadata.name,
	"field": field,
	"value": value,
}

# Evidence that a complete read found no object of a kind in a namespace.
absent(resource, namespace) := {
	"resource": resource,
	"namespace": namespace,
	"name": "",
	"field": "",
	"value": "none",
}

# obj[key], or fallback when the key is absent or null. The API server drops null from
# a field whose schema is not nullable, so a rule reads null as absent.
field(obj, key, fallback) := v if {
	v := object.get(obj, key, null)
	v != null
} else := fallback

labels(obj) := field(obj.metadata, "labels", {})

# A label selector with matchLabels only. Undefined when the selector also has
# matchExpressions. A null or empty matchExpressions is read as absent.
match_labels_selects(selector, obj_labels) if {
	match_labels_only(selector)
	every k, v in object.get(selector, "matchLabels", {}) {
		obj_labels[k] == v
	}
}

match_labels_only(selector) if count(field(selector, "matchExpressions", [])) == 0

# Choose the first served resource key in preference order. An unavailable read
# of a served version keeps its position so limitation_for can report the failure.
# When every version is unsupported, return the first requested key.
served_version(keys) := served[0] if {
	served := [key | some key in keys; outcome(key) != "unsupported"]
	count(served) > 0
} else := keys[0]
