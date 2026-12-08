# METADATA
# description: |
#   Facts about the Qubership monitoring installation that several checks share:
#   the PlatformMonitoring object, which backend it requests, and the objects the
#   operator created for it.
package lib.monitoring

import data.lib.kubernetes as k8s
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

prometheuses := "monitoring.coreos.com/v1/prometheuses"

vmagents := "operator.victoriametrics.com/v1beta1/vmagents"

vmsingles := "operator.victoriametrics.com/v1beta1/vmsingles"

prometheus_requested(pm) if pm.spec.prometheus.install == true

vm_install_fields(pm) := sort({sprintf("spec.victoriametrics.%s.install", [name]) |
	some name, component in pm.spec.victoriametrics
	component.install == true
})

vm_requested(pm) if count(vm_install_fields(pm)) > 0

materialized(resource) if count(owned(resource)) > 0

# An unsupported resource cannot have objects. A failed or forbidden list does
# not establish their absence.
observable(resource) if k8s.readable(resource)

observable(resource) if k8s.outcome(resource) == "unsupported"

observed_reads(resources) := [resource | some resource in resources; k8s.readable(resource)]
