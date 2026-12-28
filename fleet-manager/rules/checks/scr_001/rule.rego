# METADATA
# description: Report whether the generated VMAgent scrape configuration is readable.
# custom:
#   scope: cluster
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - derived: vmagentScrapeJobs
package checks.scr_001

import data.lib.kubernetes as k8s
import data.lib.scrape_jobs as jobs
import rego.v1

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := {"status": "limitation", "value": "unknown", "reason": jobs.unavailable_reason} if {
	not k8s.readable(jobs.fact)
} else := {"status": "not_applicable", "value": "not applicable", "reads": [jobs.fact]} if {
	count(jobs.records) == 0
} else := {
	"status": "problem", "value": "configuration missing", "reason": jobs.unavailable_errors,
	"evidence": evidence, "reads": [jobs.fact],
} if {
	some record in jobs.records
	record.outcome == "absent"
} else := {
	"status": "limitation", "value": "unknown", "reason": jobs.unavailable_errors, "evidence": evidence,
} if {
	count(jobs.unavailable) > 0
} else := {
	"status": "ok", "value": "configuration readable", "evidence": evidence, "reads": [jobs.fact],
}

evidence := [jobs.status_evidence(record) | some record in jobs.records]
