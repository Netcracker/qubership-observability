# METADATA
# description: |
#   Check generated VMAgent jobs and container ports for each PodMonitor.
# custom:
#   scope: service
#   needs:
#     - resource: monitoring.coreos.com/v1/podmonitors
#       projection:
#         fields:
#           - metadata.uid
#           - spec.selector
#           - spec.namespaceSelector
#           - spec.podMetricsEndpoints.port
#           - spec.podMetricsEndpoints.portNumber
#           - spec.podMetricsEndpoints.targetPort
#     - resource: operator.victoriametrics.com/v1beta1/vmpodscrapes
#       projection:
#         fields:
#           - metadata.ownerReferences
#           - spec.selector
#           - spec.namespaceSelector
#           - spec.podMetricsEndpoints.port
#           - spec.podMetricsEndpoints.portNumber
#           - spec.podMetricsEndpoints.targetPort
#     - resource: v1/pods
#       projection:
#         fields:
#           - metadata.labels
#           - spec.containers.name
#           - spec.containers.image
#           - spec.containers.ports.name
#           - spec.containers.ports.containerPort
#           - spec.initContainers.name
#           - spec.initContainers.image
#           - spec.initContainers.ports.name
#           - spec.initContainers.ports.containerPort
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.mon_051

import data.lib.kubernetes as k8s
import data.lib.pod_monitor_chain as chain
import data.lib.scrape_jobs as jobs
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(chain.podmonitors) if not k8s.readable(chain.podmonitors)

result := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no PodMonitor in the cluster",
	"reads": [chain.podmonitors],
} if count(k8s.items(chain.podmonitors)) == 0

result := {
	"status": worst.status,
	"value": worst.value,
	"services": entries,
	"reads": sort({resource | some e in entries; some resource in e.reads}),
} if {
	count(entries) > 0
	top := max({rank[e.status] | some e in entries})
	worst := [e | some e in entries; rank[e.status] == top][0]
}

entries := [chain.pod_entry_for(pm, jobs.selection("podScrape", pm)) |
	some pm in k8s.items(chain.podmonitors)
]

rank := {"problem": 3, "limitation": 2, "ok": 1}
