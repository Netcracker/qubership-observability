package lib.scrape_test

import data.lib.scrape
import rego.v1

agent := {"metadata": {"namespace": "monitoring"}}

local_monitor := {"metadata": {"namespace": "monitoring", "labels": {"scope": "local"}}}

remote_monitor := {"metadata": {"namespace": "apps", "labels": {"scope": "local"}}}

test_vm_default_selects_all_with_both_selectors_absent if {
	scrape.vm_rule(agent, remote_monitor, null, null, true).state == "selected" with scrape.vm_watch_namespaces as set()
	scrape.vm_rule(agent, remote_monitor, null, null, false).state == "unselected" with scrape.vm_watch_namespaces as set()
}

test_vm_namespace_default_is_agent_namespace_when_only_object_selector_is_set if {
	sel := {"matchLabels": {"scope": "local"}}
	scrape.vm_rule(agent, local_monitor, sel, null, false).state == "selected" with scrape.vm_watch_namespaces as set()
	scrape.vm_rule(agent, remote_monitor, sel, null, false).state == "unselected" with scrape.vm_watch_namespaces as set()
}

test_vm_namespace_selector_allows_omitted_object_selector if {
	scrape.vm_rule(agent, remote_monitor, null, {}, false).state == "selected" with scrape.vm_watch_namespaces as set()
}

test_prometheus_null_object_selector_excludes_a_monitor if {
	prom := {"metadata": {"namespace": "monitoring"}, "spec": {"serviceMonitorNamespaceSelector": {}}}
	scrape.prometheus_selection(prom, local_monitor).state == "unselected"
}
