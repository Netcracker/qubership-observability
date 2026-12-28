# METADATA
# description: |
#   For each selected monitor, check readiness on the named ports each selected Service
#   exposes. Report ports absent from every selected Service on each selected Service.
#   Report a monitor without any selected Service separately. The cluster result is the worst entry.
# custom:
#   scope: service
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/servicemonitors
#     - resource: v1/services
#     - resource: v1/namespaces
#     - resource: discovery.k8s.io/v1/endpointslices
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
#     - derived: vmagentScrapeJobs
package checks.mon_050

import data.lib.kubernetes as k8s
import data.lib.monitor_chain as chain
import data.lib.scrape_jobs as jobs
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(chain.servicemonitors) if {
	not k8s.readable(chain.servicemonitors)
} else := k8s.limitation_for(chain.services) if {
	not k8s.readable(chain.services)
	not "problem" in {e.status | some e in entries}
} else := {
	"status": "not_applicable",
	"value": "not applicable",
	"reason": "no ServiceMonitor in the cluster",
	"reads": [chain.servicemonitors, chain.services],
} if {
	count(k8s.items(chain.servicemonitors)) == 0
} else := {
	"status": worst.status,
	"value": worst.value,
	"services": entries,
	"reads": sort({resource | some e in entries; some resource in e.reads}),
} if {
	worst := worst_entry(entries)
}

entries := [e |
	some sm in k8s.items(chain.servicemonitors)
	some e in chain.service_entries_for(sm, jobs.selection("serviceScrape", sm))
]

rank := {"problem": 3, "limitation": 2, "ok": 1}

worst_entry(es) := first if {
	top := max({rank[x.status] | some x in es})
	candidates := [e | some e in es; rank[e.status] == top]
	first := candidates[0]

	# A duplicate of the first top-ranked entry leaves worst_entry undefined.
	# MON-050 then returns the default limitation with value "unknown".
	count([e | some e in candidates; e == first]) == 1
}
