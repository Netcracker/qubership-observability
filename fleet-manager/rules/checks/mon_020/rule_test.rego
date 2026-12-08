package checks.mon_020_test

import data.checks.mon_020
import rego.v1

fixture(name) := data.checks.mon_020.testdata[name].snapshot

result_of(name) := r if {
	r := mon_020.result with input as fixture(name)
}

test_vm_materialized if {
	r := result_of("vm-materialized")
	r.status == "ok"
	r.value == "VictoriaMetrics"
}

test_vm_vmagent_missing if result_of("vm-vmagent-missing").value == "VMAgent missing"

# The original catalog has no value for this case; see the feasibility notes.
test_vm_vmsingle_missing if result_of("vm-vmsingle-missing").value == "VMSingle missing"

# The VictoriaMetrics CRDs are not served: unsupported, so a limitation, not "missing".
test_vm_crd_missing if {
	r := result_of("vm-crd-missing")
	r.status == "limitation"
	contains(r.reason, "does not serve operator.victoriametrics.com/v1beta1/vmagents")
}

test_prometheus_materialized if result_of("prometheus-materialized").value == "Prometheus"

test_prometheus_missing if result_of("prometheus-missing").status == "problem"

test_no_platformmonitoring if result_of("no-platformmonitoring").status == "not_applicable"

test_denied if {
	r := result_of("denied")
	r.status == "limitation"
	r.reason == "access denied (HTTP 403) when listing monitoring.netcracker.com/v1/platformmonitorings"
}

test_vmagent_denied if {
	r := result_of("vmagent-denied")
	r.status == "limitation"
	contains(r.reason, "HTTP 403")
}

# A null install flag is unset, and the operator installs a VictoriaMetrics component
# whose install flag is unset; test_vm_materialized is the control with install: true.
test_a_null_vmoperator_install_flag_requests_victoriametrics if {
	pms := "monitoring.netcracker.com/v1/platformmonitorings"
	patched := json.patch(fixture("vm-materialized"), [{
		"op": "replace",
		"path": sprintf("/kubernetes/%s/items/0/spec/victoriametrics/vmOperator/install", [replace(pms, "/", "~1")]),
		"value": null,
	}])
	r := mon_020.result with input as patched
	[r.status, r.value] == ["ok", "VictoriaMetrics"]
}

pm_spec := sprintf("/kubernetes/%s/items/0/spec", [replace("monitoring.netcracker.com/v1/platformmonitorings", "/", "~1")])

vmagent_owners := sprintf("/kubernetes/%s/items/0/metadata/ownerReferences", [replace("operator.victoriametrics.com/v1beta1/vmagents", "/", "~1")])

# D20: the operator sets a controller reference to the PlatformMonitoring on the VMAgent
# it creates (controllers/utils/common.go, CreateResource), so a VMAgent owned by another
# object is not this installation's; test_vm_materialized is the control.
test_a_vmagent_of_another_owner_is_missing if {
	patched := json.patch(fixture("vm-materialized"), [{
		"op": "replace",
		"path": vmagent_owners,
		"value": [{"controller": true, "kind": "PlatformMonitoring", "name": "other"}],
	}])
	r := mon_020.result with input as patched
	[r.status, r.value] == ["problem", "VMAgent missing"]
}

test_a_vmagent_without_owner_is_missing if {
	patched := json.patch(fixture("vm-materialized"), [{"op": "remove", "path": vmagent_owners}])
	r := mon_020.result with input as patched
	[r.status, r.value] == ["problem", "VMAgent missing"]
}

# VmOperator.IsInstall needs an image, and a null image is unset, so the installation
# requests no VictoriaMetrics; the fixture does not request Prometheus either.
test_a_null_vmoperator_image_requests_no_backend if {
	patched := json.patch(fixture("vm-materialized"), [{
		"op": "replace",
		"path": sprintf("%s/victoriametrics/vmOperator/image", [pm_spec]),
		"value": null,
	}])
	r := mon_020.result with input as patched
	[r.status, r.value] == ["problem", "no backend requested"]
}

test_reads_only_the_requested_backend_objects_needed_for_the_verdict if {
	pms := "monitoring.netcracker.com/v1/platformmonitorings"
	vmagents := "operator.victoriametrics.com/v1beta1/vmagents"
	vmsingles := "operator.victoriametrics.com/v1beta1/vmsingles"
	prometheuses := "monitoring.coreos.com/v1/prometheuses"
	every name, reads in {
		"vm-materialized": [pms, vmagents, vmsingles],
		"vm-vmagent-missing": [pms, vmagents],
		"vm-vmsingle-missing": [pms, vmagents, vmsingles],
		"prometheus-materialized": [pms, prometheuses],
		"prometheus-missing": [pms, prometheuses],
		"no-platformmonitoring": [pms],
	} {
		result_of(name).reads == reads
	}
}

test_vmagent_controller_uid_must_match_the_installation if {
	uid_path := sprintf("%s/0/uid", [vmagent_owners])
	matching := json.patch(fixture("vm-materialized"), [{
		"op": "add", "path": uid_path, "value": "uid-platformmonitoring",
	}])
	stale := json.patch(matching, [{"op": "replace", "path": uid_path, "value": "uid-previous-installation"}])

	current := mon_020.result with input as matching
	[current.status, current.value] == ["ok", "VictoriaMetrics"]
	previous := mon_020.result with input as stale
	[previous.status, previous.value] == ["problem", "VMAgent missing"]
}
