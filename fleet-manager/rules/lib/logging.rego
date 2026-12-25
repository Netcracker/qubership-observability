# METADATA
# description: |
#   Facts about the Qubership logging installation that several checks share.
#   LOG-001 reports them; LOG-002 and later logging checks evaluate only the
#   collectors they list, so they read this library rather than LOG-001's result.
package lib.logging

import data.lib.kubernetes as k8s
import rego.v1

loggingservices := "logging.netcracker.com/v1/loggingservices"

# The chart renders a collector's section only when that collector is installed,
# so the presence of spec.fluentd or spec.fluentbit is the install flag.
collectors(svc) := [name |
	some name in ["FluentD", "FluentBit", "FluentBit HA"]
	installed(svc, name)
]

installed(svc, "FluentD") if svc.spec.fluentd

installed(svc, "FluentBit") if {
	svc.spec.fluentbit
	not svc.spec.fluentbit.aggregator.install == true
}

installed(svc, "FluentBit HA") if svc.spec.fluentbit.aggregator.install == true

# The CR section that holds a collector's settings.
section := {"FluentD": "fluentd", "FluentBit": "fluentbit", "FluentBit HA": "fluentbit"}

# The one LoggingService of the cluster; undefined when there is none or several.
the_service := svc if [svc] = k8s.items(loggingservices)

configuration_installations := k8s.served_version([loggingservices])

# The workloads that run each collector: kind, name, and the path of their settings in the LoggingService.
collector_workloads := {
	"FluentD": [["DaemonSet", "logging-fluentd", ["spec", "fluentd"]]],
	"FluentBit": [["DaemonSet", "logging-fluentbit", ["spec", "fluentbit"]]],
	"FluentBit HA": [
		["DaemonSet", "logging-fluentbit-forwarder", ["spec", "fluentbit"]],
		["StatefulSet", "logging-fluentbit-aggregator", ["spec", "fluentbit", "aggregator"]],
	],
}

config_instances(include_aggregator) := {instance |
	declarations := collector_declarations(include_aggregator)
	some item in declarations
	matches := {other |
		some other in declarations
		[other.namespace, other.kind, other.name] == [item.namespace, item.kind, item.name]
	}
	instance := unique_instance(item, matches)
}

unique_instance(item, matches) := item if count(matches) == 1

# The collector emits a configuration fact only for the verified controller owner.
else := owner if {
	[owner] := [candidate | some candidate in matches; config_record(candidate)]
} else := {"namespace": item.namespace, "kind": item.kind, "name": item.name, "ambiguous": true}

collector_declarations(include_aggregator) := {instance |
	some svc in k8s.items(configuration_installations)
	some c in collectors(svc)
	some [kind, name, settings] in collector_workloads[c]
	[name, include_aggregator] != ["logging-fluentbit-aggregator", false]
	instance := {
		"namespace": svc.metadata.namespace, "installation": svc.metadata.name,
		"kind": kind, "name": name, "settings": object.get(svc, settings, {}),
		"runtime": object.get(svc, ["spec", "containerRuntimeType"], ""),
	}
}

mounted_config(instance) := fact if {
	fact := config_record(instance)
	fact.outcome == "ok"
}

config_record(instance) := fact if {
	some fact in k8s.items(config_key(instance))
	fact.namespace == instance.namespace
	fact.installation == instance.installation
	fact.workload == instance.name
}

config_row(instance, status, value, reason) := {
	"namespace": instance.namespace, "kind": instance.kind,
	"name": instance.name, "status": status, "value": value, "reason": reason, "reads": config_reads(instance),
	"evidence": config_evidence(instance),
}

with_config_reads(row, extra) := object.union(row, {"reads": array.concat(row.reads, extra)})

config_reads(instance) := [configuration_installations, config_key(instance)] if mounted_config(instance)

else := [configuration_installations]

config_key(instance) := "loggingForwarderConfig" if instance.name == "logging-fluentbit-forwarder"

else := "loggingConfig"

config_evidence(instance) := [k8s.evidence(resource, identity, "mounted configuration", "readable")] if {
	mounted_config(instance)
	resource := config_resource(config_key(instance))
	identity := {"metadata": {"namespace": instance.namespace, "name": instance.name}}
} else := []

config_resource("loggingForwarderConfig") := "v1/configmaps"
config_resource("loggingConfig") := "v1/secrets"

config_unknown(instance) := config_row(instance, "limitation", "unknown", "Multiple LoggingServices declare this collector") if {
	instance.ambiguous
} else := config_row(instance, "limitation", "unknown", reason) if {
	reason := config_record(instance).reason
} else := config_row(instance, "limitation", "unknown", "Mounted collector configuration is unavailable")

config_summary(rows) := k8s.limitation_for(configuration_installations) if {
	not k8s.readable(configuration_installations)
} else := {"status": "not_applicable", "value": "not applicable", "reads": [configuration_installations]} if {
	count(rows) == 0
} else := {"status": worst.status, "value": worst.value, "workloads": rows, "reads": []} if {
	worst := [row |
		some status in ["problem", "limitation", "recorded", "ok"]
		some row in sort(rows)
		row.status == status
	][0]
}
