# METADATA
# description: |
#   Effective scrape target for a ServiceMonitor. The Qubership installation's
#   active backend determines the observed object, its eligibility, and the reads
#   used to establish it. target_namespace also serves the operator PodMonitor check.
#
#   Prometheus selects ServiceMonitors itself. A null serviceMonitorSelector selects
#   no monitor and an empty one selects every monitor; a null
#   serviceMonitorNamespaceSelector limits the search to the Prometheus namespace and an
#   empty one allows every namespace.
#
#   VMAgent selects VMServiceScrape objects, which the VictoriaMetrics operator
#   converts from ServiceMonitors under the same namespace and name. With both
#   selectors null, selectAllByDefault decides between all and none; a selector with a
#   null namespace selector searches the VMAgent namespace only.
package lib.scrape

import data.lib.kubernetes as k8s
import data.lib.monitoring as mon
import data.lib.selectors
import rego.v1

namespaces := "v1/namespaces"

prometheuses := "monitoring.coreos.com/v1/prometheuses"

vmagents := "operator.victoriametrics.com/v1beta1/vmagents"

vmservicescrapes := "operator.victoriametrics.com/v1beta1/vmservicescrapes"

servicemonitors := "monitoring.coreos.com/v1/servicemonitors"

deployments := "apps/v1/deployments"

scrape_backends := [prometheuses, vmagents]

unavailable_backends := [resource | some resource in scrape_backends; not mon.observable(resource)]

owned_backends := [resource | some resource in scrape_backends; mon.materialized(resource)]

backend_resource := owned_backends[0] if count(owned_backends) == 1

backend := {prometheuses: "prometheus", vmagents: "vm"}[backend_resource]

# The backend CR the operator created for the PlatformMonitoring; undefined unless
# exactly one.
backend_cr := cr if {
	crs := mon.owned(backend_resource)
	count(crs) == 1
	some cr in crs
}

namespace_labels := {ns.metadata.name: k8s.labels(ns) | some ns in k8s.items(namespaces)}

decision(state, reason) := {"state": state, "reason": reason, "reads": []}

unknown(reason) := decision("unknown", reason)

selected := {"state": "selected", "reason": "", "reads": []}

with_reads(verdict, reads) := object.union(verdict, {"reads": array.concat(verdict.reads, reads)})

service_target(sm) := {
	"object": source.object,
	"resource": source.resource,
	"selector": object.get(source.object, ["spec", "selector"], null),
	"namespaces": target_namespaces(source.object),
	"endpoints": endpoints(source.object, "endpoints"),
	"selection": selection(sm, source),
} if {
	source := target_source(sm)
}

target_source(sm) := {"object": converted(sm), "resource": vmservicescrapes} if {
	backend == "vm"
	converted(sm)
} else := {"object": sm, "resource": servicemonitors}

selection(sm, source) := unknown(k8s.reason(mon.platformmonitorings)) if {
	not k8s.readable(mon.platformmonitorings)
} else := unknown("no single PlatformMonitoring") if {
	not mon.the_installation
} else := unknown(k8s.reason(unavailable_backends[0])) if {
	count(unavailable_backends) > 0
} else := unknown("no Prometheus or VMAgent owned by PlatformMonitoring") if {
	count(owned_backends) == 0
} else := unknown("PlatformMonitoring owns both Prometheus and VMAgent") if {
	count(owned_backends) > 1
} else := unknown(sprintf("no single %s owned by PlatformMonitoring %s/%s", [backend_resource, mon.namespace, mon.the_installation.metadata.name])) if {
	not backend_cr
} else := with_reads(s, backend_reads) if {
	backend == "prometheus"
	s := prometheus_selection(backend_cr, source.object)
} else := unknown(k8s.reason(vmservicescrapes)) if {
	backend == "vm"
	not k8s.readable(vmservicescrapes)
} else := unknown(sprintf("no VMServiceScrape %s/%s converted from the ServiceMonitor", [sm.metadata.namespace, sm.metadata.name])) if {
	backend == "vm"
	source.resource == servicemonitors
} else := with_reads(s, array.concat(backend_reads, [vmservicescrapes])) if {
	backend == "vm"
	s := vm_selection(backend_cr, source.object)
} else := unknown("the backend's selection of the monitor could not be evaluated")

backend_reads := array.concat([mon.platformmonitorings], mon.observed_reads(scrape_backends))

namespace_selector_field := {"prometheus": "serviceMonitorNamespaceSelector", "vm": "serviceScrapeNamespaceSelector"}

namespace_selector(backend_obj, backend_kind) := object.get(backend_obj, ["spec", namespace_selector_field[backend_kind]], null)

prometheus_selection(prom, sm) := combine(ns_state, monitor_state) if {
	ns_state := namespace_state(prom, namespace_selector(prom, "prometheus"), sm.metadata.namespace)
	monitor_state := label_state(object.get(prom.spec, "serviceMonitorSelector", null), sm, false)
}

# VictoriaMetrics -----------------------------------------------------------------

vm_selection(agent, target) := unknown(k8s.reason(deployments)) if {
	not k8s.readable(deployments)
} else := with_reads(s, [deployments]) if {
	sel := object.get(agent, ["spec", "serviceScrapeSelector"], null)
	nsel := namespace_selector(agent, "vm")
	s := vm_rule(agent, target, sel, nsel, object.get(agent, ["spec", "selectAllByDefault"], false))
}

vm_watch_namespaces := {ns |
	some deployment in k8s.items_in(deployments, mon.namespace)
	k8s.labels(deployment)["app.kubernetes.io/name"] == "victoriametrics-operator"
	mon.owned_by_installation(deployment)
	some container in deployment.spec.template.spec.containers
	container.name == "victoriametrics-operator"
	some env in container.env
	env.name == "WATCH_NAMESPACE"
	some name in split(env.value, ",")
	ns := trim_space(name)
	ns != ""
}

converted(sm) := converted_scrapes[[sm.metadata.namespace, sm.metadata.name]][_]

converted_keys := {key |
	some scrape in k8s.items(vmservicescrapes)
	key := converted_key(scrape)
}

converted_scrapes := {key: scrapes |
	some key in converted_keys
	scrapes := {scrape | some scrape in k8s.items(vmservicescrapes); key = converted_key(scrape)}
}

converted_key(scrape) := [scrape.metadata.namespace, scrape.metadata.name]

vm_rule(agent, target, sel, nsel, select_all) := decision("unselected", "no selectors and selectAllByDefault is false") if {
	sel == null
	nsel == null
	not select_all
} else := decision("unselected", sprintf("namespace %s is outside the VictoriaMetrics operator watch scope", [target.metadata.namespace])) if {
	count(vm_watch_namespaces) > 0
	not target.metadata.namespace in vm_watch_namespaces
} else := label_state(sel, target, true) if {
	count(vm_watch_namespaces) > 0
} else := decision("selected", "selectAllByDefault with no selectors") if {
	sel == null
	nsel == null
	select_all
} else := combine(ns_state, monitor_state) if {
	ns_state := namespace_state(agent, nsel, target.metadata.namespace)
	monitor_state := label_state(sel, target, true)
}

# The monitor's own targets ----------------------------------------------------------

# Whether a ServiceMonitor or PodMonitor scrapes targets in namespace ns. It reads
# spec.namespaceSelector as prometheus-operator's getNamespacesFromNamespaceSelector
# (pkg/prometheus/promcfg.go) does: any selects every namespace, matchNames lists them,
# and an absent or empty matchNames means the monitor's own namespace.
target_namespace(monitor, ns) if {
	policy := target_namespaces(monitor)
	policy.all
} else if ns in target_namespaces(monitor).names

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
	field == "podMetricsEndpoints"
} else := {"mode": mode, "port": port} if {
	field == "podMetricsEndpoints"
	port := k8s.field(e, "targetPort", 0)
	not port in {0, ""}
	mode := {true: "named", false: "number"}[is_string(port)]
} else := {"mode": "unnamed"}

# Shared ------------------------------------------------------------------------------

# A null namespace selector searches only the backend's own namespace.
namespace_state(backend_obj, null, ns) := selected if ns == backend_obj.metadata.namespace

namespace_state(backend_obj, null, ns) := decision("unselected", sprintf("namespace %s is not the backend namespace %s", [ns, backend_obj.metadata.namespace])) if {
	ns != backend_obj.metadata.namespace
}

namespace_state(_, nsel, _) := unknown("namespace selector is invalid") if {
	nsel != null
	not selectors.valid(nsel)
}

namespace_state(_, nsel, _) := selected if match_all(nsel)

namespace_state(_, nsel, _) := unknown(k8s.reason(namespaces)) if {
	selectors.valid(nsel)
	not match_all(nsel)
	not k8s.readable(namespaces)
}

namespace_state(_, nsel, ns) := with_reads(verdict, [namespaces]) if {
	selectors.valid(nsel)
	not match_all(nsel)
	k8s.readable(namespaces)
	matches := selectors.matches(nsel, object.get(namespace_labels, ns, {}))
	verdict := {true: selected, false: decision("unselected", sprintf("namespace %s is excluded by the namespace selector", [ns]))}[matches]
}

match_all(selector) if {
	selectors.valid(selector)
	count(selectors.match_labels(selector)) == 0
	count(selectors.match_expressions(selector)) == 0
}

# A null object selector selects nothing, unless null means all for this backend.
label_state(null, _, true) := selected

label_state(null, _, false) := decision("unselected", "the backend's monitor selector is null")

label_state(sel, _, _) := unknown("monitor selector is invalid") if {
	sel != null
	not selectors.valid(sel)
}

label_state(sel, obj, _) := verdict if {
	matches := selectors.matches(sel, k8s.labels(obj))
	verdict := {true: selected, false: decision("unselected", "the monitor's labels do not match the backend's monitor selector")}[matches]
}

combine(a, b) := a if a.state == "unselected"

else := b if b.state == "unselected"

else := a if a.state == "unknown"

else := b if b.state == "unknown"

else := with_reads(a, b.reads)
