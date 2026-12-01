# METADATA
# description: |
#   Facts about the Qubership logging installation that several checks share.
#   LOG-001 reports them; LOG-002 and later logging checks evaluate only the
#   collectors they list, so they read this library rather than LOG-001's result.
package fleet.lib.logging

import data.fleet.lib.kubernetes as k8s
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
	aggregator_install(svc) == false
}

installed(svc, "FluentBit HA") if aggregator_install(svc) == true

# spec.fluentbit.aggregator.install, false when it is absent or null.
aggregator_install(svc) := v if {
	v := svc.spec.fluentbit.aggregator.install
	v != null
} else := false

# The CR section that holds a collector's settings.
section := {"FluentD": "fluentd", "FluentBit": "fluentbit", "FluentBit HA": "fluentbit"}

# The one LoggingService of the cluster; undefined when there is none or several.
the_service := svc if {
	k8s.readable(loggingservices)
	count(k8s.items(loggingservices)) == 1
	some svc in k8s.items(loggingservices)
}
