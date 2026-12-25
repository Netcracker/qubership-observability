package lib.exporters_test

import data.lib.exporters
import rego.v1

test_blackbox_installation[scenario] if {
	name := "blackbox-exporter"
	visible := {"metadata": {
		"name": name, "namespace": "monitoring", "labels": {"app.kubernetes.io/name": name},
	}}
	empty := {"outcome": "ok", "items": []}
	denied := {"outcome": "forbidden"}
	some scenario, tc in {
		"partial discovery": [empty, denied, {}],
		"visible despite denial": [{"outcome": "ok", "items": [visible]}, denied, {"installed": true}],
		"confirmed absence": [empty, empty, {"installed": false}],
	}
	result := exporters.result({"name": name, "monitor": name}) with input.kubernetes as {
		"apps/v1/deployments": tc[0],
		"apps/v1/daemonsets": tc[1],
		"monitoring.netcracker.com/v1/platformmonitorings": empty,
	}
	object.filter(result, {"installed"}) == tc[2]
}
