# METADATA
# description: |
#   The Qubership monitoring installation: the PlatformMonitoring object.
package lib.monitoring

import data.lib.kubernetes as k8s
import rego.v1

platformmonitorings := "monitoring.netcracker.com/v1/platformmonitorings"

# The one PlatformMonitoring of the cluster; undefined when there is none or several.
the_installation := k8s.items(platformmonitorings)[0] if count(k8s.items(platformmonitorings)) == 1

namespace := the_installation.metadata.namespace
