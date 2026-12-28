package lib.effective_env_test

import data.lib.effective_env as env
import rego.v1

configmaps := {"kubernetes": {"v1/configmaps": {"outcome": "ok", "items": [
	{"metadata": {"namespace": "app", "name": "one"}, "data": {"FLAG": "one", "SETTING": "prefixed"}},
	{"metadata": {"namespace": "app", "name": "two"}, "data": {"FLAG": "two"}},
]}}}

read(container, name) := result if {
	result := env.value(container, "app", name) with input as configmaps
}

test_literal_and_duplicate_env if {
	container := {"env": [{"name": "FLAG", "value": "first"}, {"name": "FLAG", "value": "last"}]}
	read(container, "FLAG") == env.known("last")
}

test_env_overrides_imports if {
	container := {
		"envFrom": [{"secretRef": {"name": "private"}}],
		"env": [{"name": "FLAG", "valueFrom": {"configMapKeyRef": {"name": "one", "key": "FLAG"}}}],
	}
	read(container, "FLAG") == env.known("one")
}

test_later_imports_win if {
	container := {"envFrom": [{"configMapRef": {"name": "one"}}, {"configMapRef": {"name": "two"}}]}
	read(container, "FLAG") == env.known("two")
}

test_prepends_import_prefix if {
	container := {"envFrom": [{"prefix": "MY_", "configMapRef": {"name": "one"}}]}
	read(container, "MY_SETTING") == env.known("prefixed")
	read(container, "SETTING") == env.unset
}

test_secret_import_can_override_a_configmap if {
	container := {"envFrom": [{"configMapRef": {"name": "one"}}, {"secretRef": {"name": "private"}}]}
	read(container, "FLAG") == env.unknown
}

test_later_configmap_can_override_secret_import if {
	container := {"envFrom": [{"secretRef": {"name": "private"}}, {"configMapRef": {"name": "one"}}]}
	read(container, "FLAG") == env.known("one")
}

test_secret_key_ref_is_unknown if {
	container := {"env": [{"name": "FLAG", "valueFrom": {"secretKeyRef": {"name": "private", "key": "flag"}}}]}
	read(container, "FLAG") == env.unknown
}

fallback(ref) := read(container, "MISSING") if {
	container := {"env": [
		{"name": "MISSING", "value": "fallback"},
		{"name": "MISSING", "valueFrom": {"configMapKeyRef": ref}},
	]}
}

test_optional_missing_key_falls_back if {
	fallback({"name": "one", "key": "MISSING", "optional": true}) == env.known("fallback")
}

test_optional_missing_configmap_falls_back if {
	fallback({"name": "missing", "key": "MISSING", "optional": true}) == env.known("fallback")
}

test_required_missing_key_is_unknown if {
	fallback({"name": "one", "key": "MISSING"}) == env.unknown
}

test_required_missing_configmap_is_unknown if {
	fallback({"name": "missing", "key": "MISSING"}) == env.unknown
}

test_optional_missing_import_and_absent_key_do_not_set_value if {
	container := {"envFrom": [{"configMapRef": {"name": "missing", "optional": true}}, {"configMapRef": {"name": "one"}}]}
	read(container, "MISSING") == env.unset
}

test_unreadable_configmap_is_unknown_even_if_optional if {
	container := {"envFrom": [{"configMapRef": {"name": "missing", "optional": true}}]}
	env.value(container, "app", "FLAG") == env.unknown with input as {"kubernetes": {
		"v1/configmaps": {"outcome": "forbidden"},
	}}
}
