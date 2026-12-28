package lib.mongodb_auth

import rego.v1

fact := "mongodbMonitorAuth"

verdict(sm) := {
	"status": "problem", "value": "monitor not wired",
	"reason": "a ServiceMonitor endpoint lacks a basicAuth username or password Secret name or key",
	"reads": [],
} if {
	some ep in sm.spec.endpoints
	some field in {"username", "password"}
	not reference(ep, field)
} else := {
	"status": "problem", "value": "monitor not wired",
	"reason": sprintf("basicAuth Secret references are missing: %v", [sort(missing)]),
	"reads": [fact],
} if {
	missing := {sprintf("%s/%s key %s", [sm.metadata.namespace, ref.name, ref.key]) |
		some ref in references(sm)
		missing_key(secret_for(sm, ref), ref.key)
	}
	count(missing) > 0
} else := {
	"status": "limitation", "value": "unknown",
	"reason": "could not verify the ServiceMonitor basicAuth Secret references",
	"reads": [fact],
} if {
	some ref in references(sm)
	not readable(sm, ref)
}

references(sm) := {ref |
	some ep in sm.spec.endpoints
	some field in {"username", "password"}
	ref := reference(ep, field)
}

reference(ep, field) := ref if {
	ref := ep.basicAuth[field]
	ref.name != ""
	ref.key != ""
}

secret_for(sm, ref) := secret if {
	some secret in input.derived[fact].items
	secret.namespace == sm.metadata.namespace
	secret.name == ref.name
}

readable(sm, ref) if secret_for(sm, ref).outcome == "ok"

missing_key(secret, _) if secret.outcome == "absent"

missing_key(secret, key) if {
	secret.outcome == "ok"
	not key in secret.keys
}

evidence(sm) := [{
	"resource": "v1/secrets", "namespace": sm.metadata.namespace, "name": ref.name,
	"field": "data key present", "value": ref.key,
} |
	some ref in sort(references(sm))
]
