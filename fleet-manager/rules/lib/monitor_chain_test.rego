package lib.monitor_chain_test

import data.lib.monitor_chain as chain
import rego.v1

service := {
	"metadata": {"namespace": "mongodb", "name": "exporter", "labels": {"app": "exporter"}},
	"spec": {"ports": [{"name": "mongos", "port": 9216, "targetPort": 9218}]},
}

resolution_cases := {
	"unnamed endpoint has Service ports": [{}, service.spec.ports, true],
	"headless Service has no ports": [{}, [], false],
	"named port exists": [{"port": "mongos"}, service.spec.ports, true],
	"named port does not exist": [{"port": "missing"}, service.spec.ports, false],
	"numeric targetPort matches": [{"targetPort": 9218}, service.spec.ports, true],
	"numeric targetPort differs": [{"targetPort": 9216}, service.spec.ports, false],
	"named targetPort matches": [{"targetPort": "metrics"}, [{"name": "mongos", "port": 9216, "targetPort": "metrics"}], true],
	"named targetPort differs": [{"targetPort": "missing"}, [{"name": "mongos", "port": 9216, "targetPort": "metrics"}], false],
}

test_resolved_service_wiring[name] if {
	some name, [endpoint, ports, wired] in resolution_cases
	monitor := {
		"metadata": {"namespace": "mongodb", "name": "exporter-monitor"},
		"spec": {"selector": {"matchLabels": {"app": "exporter"}}, "endpoints": [endpoint]},
	}
	selected := object.union(service, {"spec": {"ports": ports}})
	result := chain.resolved_service_wiring(monitor, "exporter") with input as {
		"kubernetes": {"v1/services": {"outcome": "ok", "items": [selected]}},
	}
	wired == (result == "")
}

test_denied_scrapes_name_the_denied_read if {
	scrapes := "operator.victoriametrics.com/v1beta1/vmservicescrapes"
	monitor := {
		"kind": "ServiceMonitor",
		"metadata": {"namespace": "mongodb", "name": "exporter-monitor"},
		"spec": {"selector": {"matchLabels": {"app": "exporter"}}, "endpoints": [{"port": "mongos"}]},
	}
	entries := chain.service_entries_for(monitor, {"state": "selected", "reason": "", "evidence": []}) with input as {
		"kubernetes": {
			scrapes: {"outcome": "forbidden"},
			"v1/services": {"outcome": "ok", "items": [service]},
		},
	}
	["access denied (HTTP 403) when listing operator.victoriametrics.com/v1beta1/vmservicescrapes"] == [e.reason | some e in entries]
}

test_stale_owner_preserves_service_selection[note] if {
	some note, [read, names, reason] in {
		"matching Service": [{"outcome": "ok", "items": [service]}, ["exporter"], "selector matches mongodb/exporter"],
		"no matches": [{"outcome": "ok", "items": []}, [], "match no Service"],
		"denied": [{"outcome": "forbidden"}, [], "access denied"],
	}
	monitor := {
		"kind": "ServiceMonitor",
		"metadata": {"namespace": "mongodb", "name": "exporter-monitor", "uid": "current"},
		"spec": {"selector": {"matchLabels": {"app": "exporter"}}, "endpoints": [{"port": "mongos"}]},
	}
	scrape := object.union(monitor, {"kind": "VMServiceScrape", "metadata": {"ownerReferences": [{
		"apiVersion": "monitoring.coreos.com/v1", "kind": "ServiceMonitor", "controller": true,
		"name": "exporter-monitor", "uid": "previous",
	}]}})
	entries := chain.service_entries_for(monitor, {"state": "selected", "evidence": []}) with input.kubernetes as {
		"operator.victoriametrics.com/v1beta1/vmservicescrapes": {"outcome": "ok", "items": [scrape]},
		"v1/services": read,
	}
	count(entries) == 1
	entries[0].value == "conversion owner mismatch"
	entries[0].name == ""
	contains(entries[0].reason, "controller reference")
	[e.name | some e in entries[0].evidence; e.resource == "v1/services"] == names
	contains(entries[0].reason, reason)
}
