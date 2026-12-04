# METADATA
# description: |
#   Facts about the Qubership monitoring installation that several checks share:
#   the PlatformMonitoring object, which backend it requests, and the objects the
#   operator created for it. The predicates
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

# The objects of a kind that the operator created for the installation: in its namespace,
# with a controller reference to the PlatformMonitoring, as CreateResource in
# controllers/utils/common.go sets it. A reference that carries a uid must carry the
# installation's. Undefined when the read is not readable.
owned(resource) := [o |
	some o in k8s.items_in(resource, namespace)
	owned_by_installation(o)
] if k8s.readable(resource)

owned_by_installation(o) if {
	some ref in k8s.field(o.metadata, "ownerReferences", [])
	ref.controller == true
	ref.kind == "PlatformMonitoring"
	ref.name == the_installation.metadata.name
	k8s.field(ref, "uid", installation_uid) == installation_uid
}

installation_uid := k8s.field(the_installation.metadata, "uid", "")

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
