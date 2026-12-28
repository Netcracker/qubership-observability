# METADATA
# description: |
#   Target namespaces and endpoint ports of ServiceMonitor and PodMonitor objects.
package lib.scrape

import data.lib.kubernetes as k8s
import rego.v1

target_namespace(monitor, _) if target_namespaces(monitor).all

target_namespace(monitor, ns) if ns in target_namespaces(monitor).names

target_namespaces(monitor) := {"all": true, "names": set()} if monitor.spec.namespaceSelector.any == true

else := {"all": false, "names": {monitor.metadata.namespace}} if {
	object.get(monitor, ["spec", "namespaceSelector", "matchNames"], []) == []
} else := {"all": false, "names": {ns | some ns in names}} if {
	names := object.get(monitor, ["spec", "namespaceSelector", "matchNames"], [])
}

endpoints(monitor, field) := [endpoint(e, field) |
	some e in object.get(monitor, ["spec", field], [])
]

endpoint(e, field) := {"mode": "named", "port": port} if {
	port := k8s.field(e, "port", "")
	port != ""
} else := {"mode": "number", "port": port} if {
	port := k8s.field(e, "portNumber", 0)
	port != 0
} else := {"mode": mode, "port": port} if {
	field == "podMetricsEndpoints"
	port := k8s.field(e, "targetPort", 0)
	not port in {0, ""}
	mode := {true: "named", false: "number"}[is_string(port)]
} else := {"mode": "unnamed"}
