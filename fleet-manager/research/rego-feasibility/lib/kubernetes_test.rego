package fleet.lib.kubernetes_test

import data.fleet.lib.kubernetes as k8s
import rego.v1

services := "v1/services"

# docs/Design.md, section 3: an ok read always carries items, so one without them is a failed read.
test_an_ok_read_without_items_is_a_failed_read if {
	snapshot := {"kubernetes": {services: {"outcome": "ok"}}}
	not k8s.readable(services) with input as snapshot
	k8s.limitation_for(services).reason == "the request for v1/services failed" with input as snapshot
}

test_an_ok_read_with_null_items_is_a_failed_read if {
	snapshot := {"kubernetes": {services: {"outcome": "ok", "items": null}}}
	not k8s.readable(services) with input as snapshot
	k8s.limitation_for(services).reason == "the request for v1/services failed" with input as snapshot
}

test_an_ok_read_with_empty_items_is_readable if {
	k8s.readable(services) with input as {"kubernetes": {services: {"outcome": "ok", "items": []}}}
}

# A comprehension over undefined items is an empty list, so items_in must be undefined too.
test_items_in_is_undefined_for_a_read_without_items if {
	not k8s.items_in(services, "default") with input as {"kubernetes": {services: {"outcome": "ok"}}}
}
