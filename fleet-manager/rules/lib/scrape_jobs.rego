# METADATA
# description: |
#   Selection from the scrape jobs in the configuration generated for the fleet's VMAgents.
package lib.scrape_jobs

import data.lib.kubernetes as k8s
import rego.v1

fact := "vmagentScrapeJobs"

records := k8s.items(fact)

record_evidence(record, value) := k8s.evidence(
	"v1/secrets", {"metadata": {"namespace": record.namespace, "name": record.secret}},
	"scrape_configs[].job_name", value,
)

status_evidence(record) := record_evidence(record, value) if {
	record.outcome == "ok"
	value := sprintf("%d jobs", [count(record.items)])
} else := record_evidence(record, record.outcome) if {
	record.secret
}

ownership_evidence(record) := [
	k8s.evidence(
		"operator.victoriametrics.com/v1beta1/vmagents", {
			"metadata": {"namespace": record.namespace, "name": record.agent},
		},
		"metadata.name", record.agent,
	),
	k8s.evidence(
		"monitoring.netcracker.com/v1/platformmonitorings", {
			"metadata": {"namespace": record.namespace, "name": record.installation},
		},
		"metadata.name", record.installation,
	),
] if {
	record.agent
	record.installation
} else := []

unavailable_reason := k8s.read(fact).error if k8s.read(fact).error != ""

else := k8s.reason(fact) if not k8s.readable(fact)

else := "no VMAgent owned by PlatformMonitoring"

# Records of the agents and namespaces whose configuration could not be read.
unavailable := [record | some record in records; record.outcome != "ok"]

unavailable_errors := concat("; ", sort({record.error | some record in unavailable}))

configured_jobs := [[record, job] |
	some record in records
	record.outcome == "ok"
	some job in record.items
]

selection(kind, monitor) := selection_for_endpoints(kind, monitor, [])

# A monitor's endpoint indexes are part of the generated job identity.
selection_for_endpoints(kind, monitor, endpoints) := {"state": "selected", "reason": "", "evidence": evidence} if {
	prefix := job_prefix(kind, monitor)
	count(missing_jobs(prefix, endpoints)) == 0
	evidence := [item |
		some [record, job] in configured_jobs
		monitor_job(prefix, job)
		some item in array.concat([record_evidence(record, job)], ownership_evidence(record))
	]
	count(evidence) > 0
} else := {"state": "unknown", "reason": unavailable_reason, "evidence": []} if {
	# An unreadable fact has no records, and neither has an installation without a VMAgent.
	not records[0]
} else := {"state": "unknown", "reason": unavailable_errors, "evidence": records_evidence(unavailable)} if {
	count(unavailable) > 0
} else := {
	"state": "unselected", "reason": unselected_reason(job_prefix(kind, monitor), endpoints),
	"evidence": records_evidence(records),
}

records_evidence(selected) := [item |
	some record in selected
	some item in array.concat([status_evidence(record)], ownership_evidence(record))
]

unselected_reason(prefix, endpoints) := sprintf("No configured job matches %s<index>", [prefix]) if {
	count(endpoints) == 0
} else := sprintf("Configured jobs are missing for scrape endpoints: %v", [sort(missing_jobs(prefix, endpoints))])

missing_jobs(prefix, endpoints) := {sprintf("%s%d", [prefix, i]) | some i, _ in endpoints} - {job |
	some [_, job] in configured_jobs
}

job_prefix(kind, monitor) := sprintf("%s/%s/%s/", [kind, monitor.metadata.namespace, monitor.metadata.name])

monitor_job(prefix, job) if {
	startswith(job, prefix)
	index := trim_prefix(job, prefix)
	regex.match("^(0|[1-9][0-9]*)$", index)
}
