package lib.mongodb_auth_test

import data.lib.mongodb_auth
import rego.v1

username := {"name": "exporter", "key": "username"}

password := {"name": "exporter", "key": "password"}

monitor(basic_auth) := {"metadata": {"namespace": "mongodb"}, "spec": {"endpoints": [{"basicAuth": basic_auth}]}}

status(basic_auth, secrets) := verdict.status if {
	verdict := mongodb_auth.verdict(monitor(basic_auth)) with input.derived.mongodbMonitorAuth.items as secrets
} else := "verified"

verdict_cases := {
	"both keys exist": {
		"auth": {"username": username, "password": password},
		"secrets": [{"namespace": "mongodb", "name": "exporter", "outcome": "ok", "keys": ["password", "username"]}],
		"want": "verified",
	},
	"no password reference": {
		"auth": {"username": username},
		"secrets": [{"namespace": "mongodb", "name": "exporter", "outcome": "ok", "keys": ["username"]}],
		"want": "problem",
	},
	"Secret deleted": {
		"auth": {"username": username, "password": password},
		"secrets": [{"namespace": "mongodb", "name": "exporter", "outcome": "absent", "keys": []}],
		"want": "problem",
	},
	"Secret unreadable": {
		"auth": {"username": username, "password": password},
		"secrets": [{"namespace": "mongodb", "name": "exporter", "outcome": "unavailable", "keys": []}],
		"want": "limitation",
	},
	"no Secret collected": {
		"auth": {"username": username, "password": password},
		"secrets": [],
		"want": "limitation",
	},
}

test_verdict_follows_the_secret_references[name] if {
	some name, tc in verdict_cases
	status(tc.auth, tc.secrets) == tc.want
}
