package lib.service_endpoints_test

import data.lib.service_endpoints as endpoints
import rego.v1

snapshot := {"kubernetes": {
	"v1/services": {"outcome": "ok", "items": [{
		"metadata": {"name": "query", "namespace": "tracing"},
		"spec": {"ports": [{"name": "http", "port": 80}, {"name": "metrics", "port": 9090}]},
	}]},
	"discovery.k8s.io/v1/endpointslices": {"outcome": "ok", "items": [{
		"metadata": {"namespace": "tracing", "labels": {"kubernetes.io/service-name": "query"}},
		"ports": [{"name": "http", "port": 8080}],
		"endpoints": [{"conditions": {"ready": true}}],
	}]},
}}

backend_status(host, namespace) := endpoints.backend_status(endpoints.service_ref(host, namespace))

test_dns_forms[note] if {
	some note, example in {
		"short name uses caller namespace": ["query", "tracing"],
		"qualified name overrides caller namespace": ["query.tracing", "default"],
		"service suffix and named port": ["query.tracing.svc:http", "default"],
		"cluster domain and numeric port": ["query.tracing.svc.cluster.local:80", "default"],
		"absolute DNS name": ["query.tracing.svc.cluster.local.", "default"],
	}
	got := backend_status(example[0], example[1]) with input as snapshot
	got.status == "ok"
}

test_distinct_backend_errors[note] if {
	some note, example in {
		"missing service": ["missing.tracing:80", "Service tracing/missing is missing"],
		"missing port": ["query.tracing:81", "Service tracing/query has no matching TCP port (81)"],
		"port with no endpoints": ["query.tracing:9090", "Service tracing/query has no ready endpoints for port 9090"],
		"short name in wrong namespace": ["query", "Service default/query is missing"],
	}
	got := backend_status(example[0], "default") with input as snapshot
	got == {"status": "problem", "reason": example[1]}
}

test_invalid_dns_form[host] if {
	some host in ["", "https://query.tracing", "query.other.svc.example.test", "query:80/path"]
	not endpoints.service_ref(host, "tracing")
}

test_endpoint_readiness[name] if {
	some name, example in {
		"ready": [{"ready": true}, "ok"],
		"unready": [{"ready": false}, "problem"],
		"ready unspecified": [{}, "ok"],
	}
	[conditions, status] := example
	actual := json.patch(snapshot, [{
		"op": "replace",
		"path": "/kubernetes/discovery.k8s.io~1v1~1endpointslices/items/0/endpoints/0/conditions",
		"value": conditions,
	}])
	got := backend_status("query:80", "tracing") with input as actual
	got.status == status
}

test_unreadable_slices if {
	got := backend_status("query:80", "tracing") with input as snapshot
		with input.kubernetes["discovery.k8s.io/v1/endpointslices"] as {"outcome": "forbidden"}
	got == {"status": "limitation", "reason": "access denied (HTTP 403) when listing discovery.k8s.io/v1/endpointslices"}
}

test_destination_service_custom_domain_and_port if {
	ref := endpoints.service_dns_ref("query.tracing.svc.example.test:81", "default")
	got := endpoints.service_existence(ref) with input as snapshot
	got.status == "ok"
}
