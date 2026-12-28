package lib.profiler_test

import data.lib.application_profiler_path as path
import data.lib.installations
import data.lib.profiler
import rego.v1

test_image_only_collector_belongs_to_profiling if {
	backend := {"image": "example.org/profiler-backend:1", "args": ["collect"]}
	w := {"kind": "StatefulSet", "metadata": {"name": "sample-collector"},
		"spec": {"template": {"spec": {"containers": [backend, {"image": "sidecar"}]}}}}
	installations.classified_installations("profiling", w)
	not profiler.unresolved("apps/v1/statefulsets", w)
}

test_remapped_agent_listener if {
	container := {"ports": [{"name": "agent", "containerPort": 18000}]}
	dest := {"port": 1715, "service": {"spec": {"ports": [{"port": 1715, "targetPort": "agent"}]}}}
	path.targets_collector_port(dest, container)
	not path.targets_collector_port(dest, {"ports": [{"name": "admin", "containerPort": 18000}]})
}

test_embedded_proxy_port_is_not_a_collector_host if {
	container := {"env": [{"name": "ESC_COLLECTOR_HOST", "value": "collector.apps.svc:1715"}]}
	path.proxy_target(container, "apps").state == "unknown"
}
