# METADATA
# description: |
#   Facts about the Qubership monitoring installation that several checks share:
#   the PlatformMonitoring object and which backend it requests. The predicates
#   copy PlatformMonitoring IsInstall() and its in-memory defaulting from
#   qubership-monitoring-operator api/v1/platformmonitoring_types.go; a different
#   operator version may need different predicates.
package fleet.lib.monitoring

import data.fleet.lib.kubernetes as k8s
import rego.v1

platformmonitorings := "monitoring.netcracker.com/v1/platformmonitorings"

# The one PlatformMonitoring of the cluster; undefined when there is none or several.
the_installation := pm if {
	k8s.readable(platformmonitorings)
	count(k8s.items(platformmonitorings)) == 1
	some pm in k8s.items(platformmonitorings)
}

namespace := the_installation.metadata.namespace

# Prometheus.IsInstall: install must be explicitly true.
prometheus_flag(pm) if pm.spec.prometheus.install == true

# VmOperator/VmAgent/VmSingle.IsInstall: install is unset or true, and an image is set.
# A null install or image is unset, as the operator's pointer fields read it.
vm_component(pm, name) if {
	c := pm.spec.victoriametrics[name]
	k8s.field(c, "install", true) == true
	k8s.field(c, "image", "") != ""
}

vm_requested(pm) if vm_component(pm, "vmOperator")

# When both stacks are requested, the operator turns Prometheus off in memory.
prometheus_requested(pm) if {
	prometheus_flag(pm)
	not vm_requested(pm)
}
