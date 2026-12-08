# METADATA
# description: |
#   Whether the active metrics backend selects a ServiceMonitor, for MON-050 and the
#   backend selection checks (MON-021, MON-024). The answer is an object with
#   "state": "selected", "unselected", or "unknown", and a "reason". The backend is
#   the object the operator created for the PlatformMonitoring (lib/monitoring.rego,
#   owned). target_namespace tells which namespaces a ServiceMonitor or PodMonitor
#   scrapes, for MON-050 and MON-010.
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

unknown(reason) := {"state": "unknown", "reason": reason}

# The steps in order; the first that fails decides. The last branch keeps an undefined
# step from passing the monitor on as selected.
selection(sm) := unknown(k8s.reason(mon.platformmonitorings)) if {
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
} else := unknown(sprintf("%s %s/%s has a spec that is not an object", [backend_resource, backend_cr.metadata.namespace, backend_cr.metadata.name])) if {
	not backend_spec
} else := s if {
	backend == "prometheus"
	s := prometheus_selection(backend_cr, backend_spec, sm)
} else := s if {
	backend == "vm"
	s := vm_selection(backend_cr, backend_spec, sm)
} else := unknown("the backend's selection of the monitor could not be evaluated")

# The backend CR's spec; an absent or null spec is empty, so the operator's defaults
# decide. Undefined for a spec that is not an object.
backend_spec := {} if {
	backend == "vm"
	object.get(backend_cr, "spec", null) == null
}

backend_spec := backend_cr.spec if is_object(backend_cr.spec)

# A definite selection verdict uses the active backend and, when its namespace
# selector is set, the Namespace labels. VMAgent also uses the converted monitor.
selection_reads := array.concat([mon.platformmonitorings], array.concat(backend_reads, namespace_reads))

backend_reads := mon.observed_reads(scrape_backends) if backend == "prometheus"

backend_reads := array.concat(mon.observed_reads(scrape_backends), [vmservicescrapes]) if backend == "vm"

namespace_selector_field := {"prometheus": "serviceMonitorNamespaceSelector", "vm": "serviceScrapeNamespaceSelector"}

namespace_selector(spec, backend_kind) := object.get(spec, namespace_selector_field[backend_kind], null)

namespace_reads := [namespaces] if namespace_selector(backend_spec, backend) != null

else := []

# Prometheus ---------------------------------------------------------------------

prometheus_selection(prom, spec, sm) := s if {
	ns_state := namespace_state(prom, namespace_selector(spec, "prometheus"), sm.metadata.namespace)
	s := combine(ns_state, label_state(object.get(spec, "serviceMonitorSelector", null), sm, false))
}

# VictoriaMetrics -----------------------------------------------------------------

vm_selection(_, _, _) := unknown(k8s.reason(vmservicescrapes)) if not k8s.readable(vmservicescrapes)

vm_selection(_, _, sm) := unknown(sprintf("no VMServiceScrape %s/%s converted from the ServiceMonitor", [sm.metadata.namespace, sm.metadata.name])) if {
	k8s.readable(vmservicescrapes)
	not converted(sm)
}

vm_selection(agent, spec, sm) := s if {
	scrape := converted(sm)
	sel := object.get(spec, "serviceScrapeSelector", null)
	nsel := namespace_selector(spec, "vm")
	s := vm_rule(agent, scrape, sel, nsel, k8s.field(spec, "selectAllByDefault", false))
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

vm_rule(_, _, null, null, true) := {"state": "selected", "reason": "selectAllByDefault with no selectors"}

vm_rule(_, _, null, null, false) := {"state": "unselected", "reason": "no selectors and selectAllByDefault is false"}

vm_rule(agent, _, null, null, all_default) := unknown(sprintf("selectAllByDefault of VMAgent %s/%s is not a boolean", [agent.metadata.namespace, agent.metadata.name])) if {
	not is_boolean(all_default)
}

vm_rule(agent, scrape, sel, nsel, _) := s if {
	not all_null(sel, nsel)
	ns_state := namespace_state(agent, nsel, scrape.metadata.namespace)
	s := combine(ns_state, label_state(sel, scrape, true))
}

all_null(null, null)

# The monitor's own targets ----------------------------------------------------------

# Whether a ServiceMonitor or PodMonitor scrapes targets in namespace ns. It reads
# spec.namespaceSelector as prometheus-operator's getNamespacesFromNamespaceSelector
# (pkg/prometheus/promcfg.go) does: any selects every namespace, matchNames lists them,
# and an absent, null, or empty matchNames means the monitor's own namespace.
target_namespace(monitor, _) if all_target_namespaces(monitor)

target_namespace(monitor, ns) if ns in named_target_namespaces(monitor)

all_target_namespaces(monitor) if monitor.spec.namespaceSelector.any == true

# Test for empty values directly so boolean and numeric matchNames yield an empty
# set even when OPA treats built-in errors as fatal.
named_target_namespaces(monitor) := {monitor.metadata.namespace} if {
	not all_target_namespaces(monitor)
	match_names(monitor) in [[], {}, "", set()]
} else := {ns | some ns in match_names(monitor)} if {
	not all_target_namespaces(monitor)
}

match_names(monitor) := k8s.field(monitor.spec.namespaceSelector, "matchNames", []) if {
	is_object(monitor.spec.namespaceSelector)
} else := []

# Shared ------------------------------------------------------------------------------

# A null namespace selector searches only the backend's own namespace.
namespace_state(backend_obj, null, ns) := {"state": "selected", "reason": ""} if ns == backend_obj.metadata.namespace

namespace_state(backend_obj, null, ns) := {"state": "unselected", "reason": sprintf("namespace %s is not the backend namespace %s", [ns, backend_obj.metadata.namespace])} if {
	ns != backend_obj.metadata.namespace
}

namespace_state(_, nsel, _) := unknown("namespace selector is invalid") if {
	nsel != null
	not selectors.valid(nsel)
}

namespace_state(_, nsel, _) := unknown(k8s.reason(namespaces)) if {
	nsel != null
	selectors.valid(nsel)
	not k8s.readable(namespaces)
}

namespace_state(_, nsel, ns) := {"state": state, "reason": reason} if {
	nsel != null
	selectors.valid(nsel)
	k8s.readable(namespaces)
	selected := selectors.matches(nsel, object.get(namespace_labels, ns, {}))
	state := {true: "selected", false: "unselected"}[selected]
	reason := {true: "", false: sprintf("namespace %s is excluded by the namespace selector", [ns])}[selected]
}

# A null object selector selects nothing, unless null means "all" for this backend.
label_state(null, _, true) := {"state": "selected", "reason": ""}

label_state(null, _, false) := {"state": "unselected", "reason": "the backend's monitor selector is null"}

label_state(sel, _, _) := unknown("monitor selector is invalid") if {
	sel != null
	not selectors.valid(sel)
}

label_state(sel, obj, _) := {"state": state, "reason": reason} if {
	sel != null
	selectors.valid(sel)
	selected := selectors.matches(sel, k8s.labels(obj))
	state := {true: "selected", false: "unselected"}[selected]
	reason := {true: "", false: "the monitor's labels do not match the backend's monitor selector"}[selected]
}

combine(a, _) := a if a.state != "selected"

combine(a, b) := b if a.state == "selected"
