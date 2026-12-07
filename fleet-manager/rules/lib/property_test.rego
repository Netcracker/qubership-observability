# Every check, given a snapshot in which no read succeeded, must report a limitation:
# missing access, a missing API, a failed request, and a malformed read are never "ok",
# "problem", "disabled", "not_applicable", or no result at all.
package lib.property_test

import rego.v1

# Every resource the checks' test inputs read, so a new check whose inputs hold its reads
# is covered without editing this file.
fixture_resources := {r |
	some _, check in data.checks
	some _, f in check.testdata
	some r, _ in f.snapshot.kubernetes
}

# MON-050 has no fixtures: its tests build their input inline. The Go test of the rule
# pack will take the resources from the needs declarations of every rule instead.
mon_050_resources := {
	"discovery.k8s.io/v1/endpointslices",
	"monitoring.coreos.com/v1/servicemonitors",
	"operator.victoriametrics.com/v1beta1/vmservicescrapes",
	"v1/namespaces",
	"v1/services",
}

all_resources := fixture_resources | mon_050_resources

snapshot_where(outcome) := {
	"cluster": sprintf("all-%s", [outcome]),
	"kubernetes": {r: {"outcome": outcome, "items": []} | some r in all_resources},
}

# docs/Design.md, section 3: an ok read always carries items, so a snapshot where every
# read is ok and has none is a snapshot of failed reads.
snapshot_without_items := {
	"cluster": "all-ok-without-items",
	"kubernetes": {r: {"outcome": "ok"} | some r in all_resources},
}

checks := {name | some name, _ in data.checks; not endswith(name, "_test")}

# The status a check returns, or "undefined" when it returns no result.
status_of(name, snapshot) := r.status if {
	r := data.checks[name].result with input as snapshot
} else := "undefined"

# The checks that return anything but a limitation, with what they return.
not_limitations(snapshot) := {name: s |
	some name in checks
	s := status_of(name, snapshot)
	s != "limitation"
}

test_there_are_checks if count(checks) >= 5

test_all_forbidden_gives_only_limitations if not_limitations(snapshot_where("forbidden")) == {}

test_all_unsupported_gives_only_limitations if not_limitations(snapshot_where("unsupported")) == {}

test_all_failed_gives_only_limitations if not_limitations(snapshot_where("failed")) == {}

test_all_ok_without_items_gives_only_limitations if not_limitations(snapshot_without_items) == {}
