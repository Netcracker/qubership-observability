package lib.scrape_jobs_test

import data.lib.scrape_jobs as jobs
import rego.v1

test_generated_job_selection[note] if {
	some note, tc in {
		"service job": {"kind": "serviceScrape", "job": "serviceScrape/apps/sample/1", "state": "selected"},
		"pod job": {"kind": "podScrape", "job": "podScrape/apps/sample/0", "state": "selected"},
		"different kind": {"kind": "podScrape", "job": "serviceScrape/apps/sample/0", "state": "unselected"},
		"different namespace": {"kind": "podScrape", "job": "podScrape/other/sample/0", "state": "unselected"},
		"different name": {"kind": "podScrape", "job": "podScrape/apps/sample-extra/0", "state": "unselected"},
		"extra segment": {"kind": "podScrape", "job": "podScrape/apps/sample/0/extra", "state": "unselected"},
		"invalid index": {"kind": "podScrape", "job": "podScrape/apps/sample/00", "state": "unselected"},
		"index alone": {"kind": "podScrape", "job": "0", "state": "unselected"},
	}
	monitor := {"metadata": {"namespace": "apps", "name": "sample"}}
	read := {"outcome": "ok", "items": [{
		"namespace": "monitoring", "secret": "vmagent-k8s", "outcome": "ok", "items": [tc.job],
	}]}
	jobs.selection(tc.kind, monitor).state == tc.state with input.kubernetes.vmagentScrapeJobs as read
}

test_unselected_reason_lists_only_missing_endpoint_jobs if {
	monitor := {"metadata": {"namespace": "apps", "name": "sample"}}
	read := {"outcome": "ok", "items": [{
		"namespace": "monitoring", "secret": "vmagent-k8s", "outcome": "ok", "items": ["podScrape/apps/sample/0"],
	}]}
	got := jobs.selection_for_endpoints("podScrape", monitor, [{}, {}]) with input.kubernetes.vmagentScrapeJobs as read
	got.state == "unselected"
	got.reason == `Configured jobs are missing for scrape endpoints: ["podScrape/apps/sample/1"]`
}

test_failed_namespace_list_has_no_object_evidence if {
	failure := {"namespace": "metrics", "outcome": "forbidden", "error": "cannot list agents"}
	read := {"outcome": "ok", "items": [failure]}
	got := jobs.selection("serviceScrape", {}) with input.kubernetes.vmagentScrapeJobs as read
	[got.state, got.reason, got.evidence] == ["unknown", failure.error, []]
}
