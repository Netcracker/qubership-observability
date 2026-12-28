package lib.scrape_test

import data.lib.scrape
import rego.v1

test_target_namespaces[note] if {
	some note, tc in {
		"own namespace by default": {"selector": {}, "selected": {"monitoring"}},
		"named namespaces": {"selector": {"matchNames": ["apps", "logging"]}, "selected": {"apps", "logging"}},
		"any namespace": {"selector": {"any": true}, "selected": {"monitoring", "apps", "logging"}},
	}
	monitor := {"metadata": {"namespace": "monitoring"}, "spec": {"namespaceSelector": tc.selector}}
	selected := {ns | some ns in ["monitoring", "apps", "logging"]; scrape.target_namespace(monitor, ns)}
	selected == tc.selected
}

test_target_port_applies_only_to_pod_endpoints if {
	monitor := {"spec": {
		"endpoints": [{"targetPort": 8080}],
		"podMetricsEndpoints": [{"targetPort": 8080}],
	}}
	scrape.endpoints(monitor, "endpoints") == [{"mode": "unnamed"}]
	scrape.endpoints(monitor, "podMetricsEndpoints") == [{"mode": "number", "port": 8080}]
}
