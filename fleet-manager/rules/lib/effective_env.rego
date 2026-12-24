package lib.effective_env

import data.lib.kubernetes as k8s
import rego.v1

configmaps := k8s.served_version(["v1/configmaps"])
unset := {"state": "unset"}
unknown := {"state": "unknown"}

known(value) := {"state": "known", "value": value}

# Resolve one allowlisted name from the projected environment and its ConfigMap keys.
value(container, namespace, name) := candidates[max(object.keys(candidates))] if {
	sources := object.get(container, "envFrom", [])
	entries := object.get(container, "env", [])
	imports := {i: candidate |
		some i, source in sources
		candidate := imported(source, namespace, name)
		candidate != unset
	}
	explicit := {count(sources) + i: candidate |
		some i, entry in entries
		entry.name == name
		candidate := entry_value(entry, namespace)
		candidate != unset
	}
	candidates := object.union_n([{-1: unset}, imports, explicit])
}

entry_value(entry, namespace) := config_value(namespace, ref, ref.key, false) if {
	ref := entry.valueFrom.configMapKeyRef
} else := unknown if {
	object.get(entry, "valueFrom", null) != null
} else := unknown if {
	# Expansion can depend on env entries excluded by projection or on the Pod's services.
	regex.match(`\$\(`, object.get(entry, "value", ""))
} else := known(object.get(entry, "value", ""))

imported(source, namespace, name) := config_value(namespace, source.configMapRef, key, true) if {
	prefix := object.get(source, "prefix", "")
	startswith(name, prefix)
	key := trim_prefix(name, prefix)
	key != ""
	source.configMapRef
} else := unknown if {
	startswith(name, object.get(source, "prefix", ""))
	source.secretRef
} else := unset

config_value(namespace, ref, key, from_all) := known(cm.data[key]) if {
	cm := configmap(namespace, ref.name)
	is_string(cm.data[key])
} else := unknown if {
	not k8s.readable(configmaps)
} else := unset if {
	object.get(ref, "optional", false)
} else := unset if {
	from_all
	configmap(namespace, ref.name)
} else := unknown

configmap(namespace, name) := cm if {
	some cm in k8s.items_in(configmaps, namespace)
	cm.metadata.name == name
}
