package lib.pod_monitor_chain_test

import data.lib.pod_monitor_chain as chain
import data.lib.scrape
import rego.v1

test_endpoints_match_ports_across_containers_and_pods if {
	regular := {"spec": {"containers": [{"ports": [{"name": "http", "containerPort": 8080}]}]}}
	init := {"spec": {"initContainers": [{"ports": [{"name": "admin", "containerPort": 9090}]}]}}
	ports := chain.pod_container_ports(regular) | chain.pod_container_ports(init)
	scrape_object := {"spec": {"podMetricsEndpoints": [{"port": "http", "portNumber": 1}, {"portNumber": 9090}]}}
	endpoints := scrape.endpoints(scrape_object, "podMetricsEndpoints")

	chain.pod_port_verdict(endpoints, ports).status == "ok"
	chain.pod_port_verdict(endpoints, chain.pod_container_ports(regular)).value == "numbered port missing"
}

test_named_endpoint_requires_the_port_name if {
	endpoints := [{"mode": "named", "port": "metrics"}]
	ports := {{"name": "http", "containerPort": 8080}}
	chain.pod_port_verdict(endpoints, ports).value == "named port missing"
}

test_implicit_port_is_unknown if {
	chain.pod_port_verdict([{"mode": "unnamed"}], set()).value == "unknown"
	chain.pod_port_verdict([], set()).value == "unknown"
}

test_pod_selection_combines_namespaces_and_labels if {
	target := {
		"metadata": {"namespace": "monitoring"},
		"spec": {
			"namespaceSelector": {"matchNames": ["app"]},
			"selector": {"matchExpressions": [{"key": "metrics", "operator": "In", "values": ["on"]}]},
		},
	}
	selected := {"metadata": {"namespace": "app", "name": "selected", "labels": {"metrics": "on"}}}
	other_namespace := {"metadata": {"namespace": "monitoring", "name": "elsewhere", "labels": {"metrics": "on"}}}
	other_label := {"metadata": {"namespace": "app", "name": "disabled", "labels": {"metrics": "off"}}}
	snapshot := {"kubernetes": {"v1/pods": {"outcome": "ok", "items": [selected, other_namespace, other_label]}}}
	got := chain.selected_monitor_pods(target) with input as snapshot
	got == [selected]
}

test_unready_pod_can_be_structurally_wired if {
	target := {
		"metadata": {"namespace": "app", "name": "sample"},
		"spec": {"selector": {}, "podMetricsEndpoints": [{"port": "http"}]},
	}
	pod := {
		"metadata": {"namespace": "app", "name": "sample-0"},
		"spec": {"containers": [{"ports": [{"name": "http", "containerPort": 8080}]}]},
		"status": {"conditions": [{"type": "Ready", "status": "False"}]},
	}
	chain.pod_target_verdict(target, [pod], chain.vmpodscrapes).value == "selected and structurally wired"
}

test_invalid_pod_selector_gives_unknown if {
	target := {"spec": {"selector": {"matchExpressions": [{"key": "app", "operator": "In"}]}}}
	chain.pod_target_verdict(target, [], chain.vmpodscrapes).value == "unknown"
}

test_target_port_accepts_names_and_numbers_with_port_number_precedence if {
	target := {"spec": {"podMetricsEndpoints": [
		{"targetPort": "metrics"},
		{"targetPort": 8080},
		{"portNumber": 8080, "targetPort": "retired"},
	]}}
	ports := {{"name": "metrics", "containerPort": 8080}}
	endpoints := scrape.endpoints(target, "podMetricsEndpoints")
	chain.pod_port_verdict(endpoints, ports).status == "ok"
}

test_selected_monitor_with_missing_conversion_is_unknown if {
	monitor := {"metadata": {"namespace": "app", "name": "sample"}}
	selection := {"state": "selected", "evidence": []}
	snapshot := {"kubernetes": {
		"operator.victoriametrics.com/v1beta1/vmpodscrapes": {"outcome": "ok", "items": []},
		"v1/pods": {"outcome": "ok", "items": []},
	}}
	got := chain.pod_entry_for(monitor, selection) with input as snapshot
	got.value == "unknown"
	got.reason == "no VMPodScrape app/sample"
}

test_selected_monitor_with_unreadable_conversion_is_unknown if {
	monitor := {"metadata": {"namespace": "app", "name": "sample"}}
	selection := {"state": "selected", "evidence": []}
	snapshot := {"kubernetes": {
		"operator.victoriametrics.com/v1beta1/vmpodscrapes": {"outcome": "forbidden"},
	}}
	got := chain.pod_entry_for(monitor, selection) with input as snapshot
	got.value == "unknown"
	startswith(got.reason, "access denied (HTTP 403)")
}

test_workload_verdict_ignores_ports_of_other_pods if {
	labels := {"app": "sample"}
	spec := {"selector": {"matchLabels": labels}, "podMetricsEndpoints": [{"port": "metrics"}]}
	monitor := {"kind": "PodMonitor", "metadata": {"namespace": "app", "name": "sample"}, "spec": spec}
	workload := {
		"metadata": {"namespace": "app", "name": "sample"},
		"spec": {"selector": {"matchLabels": {"app": "sample", "role": "operator"}}},
	}
	own := {
		"metadata": {"namespace": "app", "name": "own", "labels": {"app": "sample", "role": "operator"}},
		"spec": {"containers": [{"ports": [{"name": "http", "containerPort": 8080}]}]},
	}
	other := {
		"metadata": {"namespace": "app", "name": "other", "labels": labels},
		"spec": {"containers": [{"ports": [{"name": "metrics", "containerPort": 9090}]}]},
	}
	snapshot := {"kubernetes": {"v1/pods": {"outcome": "ok", "items": [own, other]}}}
	selected := chain.selected_monitor_pods(monitor) with input as snapshot
	selected == [own, other]
	got := chain.workload_target_verdict(monitor, workload, chain.podmonitors) with input as snapshot
	got.value == "named port missing"
	startswith(got.reason, "PodMonitor app/sample: ")
}
