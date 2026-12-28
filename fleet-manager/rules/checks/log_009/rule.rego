# METADATA
# custom:
#   scope: cluster
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: logging.netcracker.com/v1/loggingservices
#       projection:
#         fields: [spec.fluentbit.aggregator.install]
#     - resource: monitoring.coreos.com/v1/podmonitors
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#     - resource: monitoring.coreos.com/v1/servicemonitors
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#     - resource: operator.victoriametrics.com/v1beta1/vmpodscrapes
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#     - resource: v1/pods
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#       projection:
#         fields: [metadata.labels, spec.containers.name, spec.containers.image, spec.containers.ports]
#     - resource: v1/services
#       namespaces: anchor:logging.netcracker.com/v1/loggingservices
#     - derived: vmagentScrapeJobs
package checks.log_009

import data.lib.kubernetes as k8s
import data.lib.logging
import data.lib.stack_monitors as stack
import rego.v1

logging_services := k8s.served_version([logging.loggingservices])

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(logging_services) if {
	not k8s.readable(logging_services)
} else := stack.finding("not_applicable", "not applicable", "no logging installation was observed", [logging_services]) if {
	count(k8s.items(logging_services)) == 0
} else := stack.finding("not_applicable", "not applicable", "LoggingService declares no FluentD or Fluent Bit collector", [logging_services]) if {
	count(entries) == 0
} else := stack.summary(entries, logging_services)

entries := [{"name": sprintf("%s/%s %s", [ns, svc.metadata.name, name]), "verdict": collector_verdict(ns, components[name])} |
	some svc in k8s.items(logging_services)
	ns := svc.metadata.namespace
	some name in logging.collectors(svc)
]

components := {
	"FluentD": {"names": ["fluentd-pod-monitor", "fluentd-service-monitor"], "pods": {"logging-fluentd"}},
	"FluentBit": {"names": ["fluentbit-all-pods", "fluentbit-service-monitor"], "pods": {"logging-fluentbit"}},
	"FluentBit HA": {
		"names": ["fluentbit-all-pods", "fluentbit-service-monitor"],
		"pods": {"logging-fluentbit-forwarder", "logging-fluentbit-aggregator"},
	},
}

collector_verdict(ns, component) := object.union(verdict, {"value": values[verdict.value]}) if {
	ref := {"namespace": ns, "names": component.names, "resources": [stack.pod_monitors, stack.service_monitors]}
	verdict := stack.check(ref, {
		"namespace": ns, "pod_names": component.pods, "ready": false, "required_paths": set(),
	})
}

values := {"wired": "present", "missing": "missing", "unwired": "partly wired", "unknown": "unknown"}
