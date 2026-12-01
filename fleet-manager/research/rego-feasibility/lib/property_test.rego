# Every check, given a snapshot in which no read succeeded, must not report a
# definite state: missing access is a limitation, never "ok", "problem", or "disabled".
package fleet.lib.property_test

import rego.v1

definite := {"ok", "problem", "disabled"}

# Every resource any fixture reads, so new checks are covered without editing this file.
all_resources := {r |
	some _, cases in data.testdata
	some _, f in cases
	some r, _ in f.snapshot.kubernetes
}

snapshot_where(outcome) := {
	"cluster": sprintf("all-%s", [outcome]),
	"kubernetes": {r: {"outcome": outcome, "items": []} | some r in all_resources},
}

checks := {name | some name, _ in data.fleet.checks; not endswith(name, "_test")}

definite_results(outcome) := {name: r.status |
	some name in checks
	r := data.fleet.checks[name].result with input as snapshot_where(outcome)
	definite[r.status]
}

test_there_are_checks if count(checks) >= 4

test_all_forbidden_gives_no_definite_state if count(definite_results("forbidden")) == 0

test_all_unsupported_gives_no_definite_state if count(definite_results("unsupported")) == 0

test_all_failed_gives_no_definite_state if count(definite_results("failed")) == 0

test_every_check_answers_when_all_forbidden if {
	every name in checks {
		data.fleet.checks[name].result.status with input as snapshot_where("forbidden")
	}
}

# docs/Design.md, section 3: an ok read always carries items, so a snapshot where every
# read is ok and has none is a snapshot of failed reads, and every check gives a limitation.
snapshot_without_items := {
	"cluster": "all-ok-without-items",
	"kubernetes": {r: {"outcome": "ok"} | some r in all_resources},
}

not_limitations_without_items := {name: r.status |
	some name in checks
	r := data.fleet.checks[name].result with input as snapshot_without_items
	r.status != "limitation"
}

test_all_ok_without_items_gives_only_limitations if count(not_limitations_without_items) == 0
