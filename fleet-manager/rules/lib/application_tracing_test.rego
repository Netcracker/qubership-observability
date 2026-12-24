package lib.application_tracing_test

import data.lib.application_trace_path as trace_path
import data.lib.application_tracing as app
import data.lib.applications
import rego.v1

secret := {"secretKeyRef": {"name": "app-settings", "key": "tracing"}}

# Each case holds the sampler settings of a container with tracing enabled, then the value and reason of its finding.
sampling_cases := {
	"fraction below the minimum": [
		{"TRACING_SAMPLER_PROBABILISTIC": "0.0099"},
		"invalid fraction", "Sampling fraction must be a number from 0.01 to 1",
	],
	"fraction is not a number": [
		{"TRACING_SAMPLER_PROBABILISTIC": "low"},
		"invalid fraction", "Sampling fraction must be a number from 0.01 to 1",
	],
	"fraction is empty": [
		{"TRACING_SAMPLER_PROBABILISTIC": ""},
		"invalid fraction", "Sampling fraction must be a number from 0.01 to 1",
	],
	"secret probability hides the OpenTelemetry sampler": [
		{"TRACING_SAMPLER_PROBABILISTIC": secret, "OTEL_TRACES_SAMPLER": "always_on"},
		"unknown", "TRACING_SAMPLER_PROBABILISTIC could not be resolved",
	],
	"standalone ratio sampler": [
		{"OTEL_TRACES_SAMPLER": "traceidratio", "OTEL_TRACES_SAMPLER_ARG": "0.5"},
		"fraction recorded", "Sampling fraction: 0.5",
	],
	"secret ratio argument": [
		{"OTEL_TRACES_SAMPLER": "traceidratio", "OTEL_TRACES_SAMPLER_ARG": secret},
		"unknown", "OTEL_TRACES_SAMPLER_ARG could not be resolved",
	],
	"sampler that keeps every trace": [
		{"OTEL_TRACES_SAMPLER": "always_on"},
		"fraction recorded", "Sampling fraction: 1",
	],
	"sampler that drops every trace": [
		{"OTEL_TRACES_SAMPLER": "always_off"},
		"invalid fraction", "Sampling fraction must be a number from 0.01 to 1",
	],
	"parent-based sampler without a fraction": [
		{"OTEL_TRACES_SAMPLER": "parentbased_always_on"},
		"sampler recorded", "parentbased_always_on; no fixed fraction",
	],
	"unrecognized sampler": [
		{"OTEL_TRACES_SAMPLER": "custom"},
		"unknown", "Unrecognized OTEL_TRACES_SAMPLER",
	],
	"secret OpenTelemetry sampler hides the rate limiter": [
		{"OTEL_TRACES_SAMPLER": secret, "TRACING_SAMPLER_RATELIMITING": "10"},
		"unknown", "OTEL_TRACES_SAMPLER could not be resolved",
	],
	"secret rate limiter": [
		{"TRACING_SAMPLER_RATELIMITING": secret},
		"unknown", "Sampler settings could not be resolved",
	],
	"secret ratio argument without a sampler": [
		{"OTEL_TRACES_SAMPLER_ARG": secret},
		"unknown", "Sampler settings could not be resolved",
	],
	"ratio argument without a sampler": [
		{"OTEL_TRACES_SAMPLER_ARG": "0.5"},
		"sampler recorded", "OpenTelemetry defaults to parentbased_always_on; the standalone argument is ignored",
	],
}

test_sampler_settings_decide_the_finding[name] if {
	some name, [settings, value, reason] in sampling_cases
	env := [env_entry(key, setting) | some key, setting in object.union({"TRACING_ENABLED": "true"}, settings)]
	finding := app.sampling({"env": env}, "apps")
	[finding.value, finding.reason] == [value, reason]
}

env_entry(name, setting) := {"name": name, "value": setting} if is_string(setting)
else := {"name": name, "valueFrom": setting}

test_enablement_ignores_letter_case if {
	app.enabled({"env": [{"name": "TRACING_ENABLED", "value": "True"}]}, "apps") == "enabled"
}

test_deciding_container_sets_the_workload_verdict[name] if {
	some name, [app_container, sidecar, status, value] in {
		"enabled outranks not set": [["ok", "enabled"], ["recorded", "not set"], "ok", "enabled"],
		"not set outranks disabled": [["disabled", "disabled"], ["recorded", "not set"], "recorded", "not set"],
		"invalid outranks recorded": [
			["problem", "invalid fraction"], ["recorded", "fraction recorded"],
			"problem", "invalid fraction",
		],
	}
	findings := {
		"app": app.verdict(app_container[0], app_container[1], ""),
		"sidecar": app.verdict(sidecar[0], sidecar[1], ""),
	}
	row := app.row(object.union(workload("application", "apps", {}), {"kind": "Deployment"}), findings) with input as discovery
	[row.status, row.value] == [status, value]
}

test_disabled_tracing_does_not_evaluate_downstream_settings if {
	container := {"env": [
		{"name": "TRACING_ENABLED", "value": "false"},
		{"name": "TRACING_SAMPLER_PROBABILISTIC", "value": "0"},
		{"name": "TRACING_HOST", "value": "missing-proxy"},
	]}
	app.sampling(container, "apps") == app.not_applicable
	trace_path.path(container, "apps") == app.not_applicable
}

test_malformed_enablement_is_unknown if {
	container := {"env": [{"name": "TRACING_ENABLED", "value": "auto"}]}
	app.enabled(container, "apps") == "unknown"
}

test_failed_infrastructure_read_limits_the_result if {
	kafka := "netcracker.com/v7/kafkaservices"
	inventory := object.union(discovery, {"kubernetes": {kafka: {"outcome": "failed"}}})
	result := app.result(set()) with input as inventory
	contains(result.reason, sprintf("the request for %s failed", [kafka]))
}

test_application_scope_excludes_installations_and_infrastructure if {
	actual := {obj.metadata.name |
		some obj in applications.controllers with input as discovery
	}
	actual == {"application", "stateful-application", "daemon-application"}
}

discovery := {"kubernetes": {
	"apps/v1/deployments": read([
		workload("application", "apps", {}), workload("system", "kube-public", {}),
		workload("tracing", "otel", {"app.kubernetes.io/part-of": "jaeger"}),
		workload("observability-helper", "otel", {}),
		workload("postgres-helper", "postgres", {}), workload("kafka-helper", "kafka", {}),
	]),
	"apps/v1/statefulsets": read([workload("stateful-application", "apps", {})]),
	"apps/v1/daemonsets": read([workload("daemon-application", "apps", {})]),
	"netcracker.com/v1/patronicores": read([workload("patroni", "postgres", {})]),
	"netcracker.com/v7/kafkaservices": read([workload("kafka", "kafka", {})]),
}}

read(items) := {"outcome": "ok", "items": items}

workload(name, namespace, labels) := {"metadata": {"name": name, "namespace": namespace, "labels": labels}}

test_proxy_addresses_are_sufficient_even_if_endpoint_slices_are_unreadable if {
	enabled := {"env": [{"name": "TRACING_ENABLED", "value": "true"}]}
	proxy := object.union(workload("nc-diagnostic-agent", "apps", {}), {
		"spec": {"template": {"spec": {"containers": [{"name": "proxy", "image": "example.org/diag-proxy:1"}]}}},
		"status": {"readyReplicas": 0},
	})
	proxy_service := workload("nc-diagnostic-agent", "apps", {"app.kubernetes.io/name": "nc-diagnostic-agent"})
	jaeger := workload("jaeger-collector", "jaeger", {
		"app.kubernetes.io/part-of": "jaeger", "app.kubernetes.io/component": "collector",
	})
	result := trace_path.path(enabled, "apps") with input as {"kubernetes": {
		"apps/v1/deployments": read([proxy]),
		"v1/services": read([proxy_service, jaeger]),
		"discovery.k8s.io/v1/endpointslices": {"outcome": "forbidden"},
	}}
	result.status == "ok"
	result.value == "diag proxy to Jaeger"
}

test_service_custom_resources_exclude_infrastructure_namespaces if {
	resources := [
		["netcracker.com/v2/dbaasredisadapters", "redis"],
		["netcracker.com/v2/rabbitmqservices", "rabbitmq"],
		["netcracker.com/v1alpha1/mongodbsupplservices", "mongodb"],
		["netcracker.com/v1/zookeeperservices", "zookeeper"],
		["clickhouse.altinity.com/v1/clickhouseinstallations", "clickhouse"],
		["netcracker.com/v1/opensearchservices", "opensearch"],
	]
	reads := {key: read([workload(name, name, {})]) |
		some [key, name] in resources
	}
	workloads := [workload(name, name, {}) | some [_, name] in resources]
	inventory := object.union(reads, {"apps/v1/deployments": read(array.concat(workloads, [
		workload("consul", "consul", {"app.kubernetes.io/name": "consul"}),
		workload("application", "apps", {}),
	]))})
	actual := {obj.metadata.name |
		some obj in applications.controllers with input as {"kubernetes": inventory}
	}
	actual == {"application"}
}

test_cassandra_operator_ownership_excludes_its_namespace if {
	owner := {"kind": "CassandraSupplService"}
	cassandra := {"metadata": {"name": "cassandra", "namespace": "database", "ownerReferences": [owner]}}
	inventory := {"apps/v1/statefulsets": read([cassandra, workload("helper", "database", {})]),
		"apps/v1/deployments": read([workload("application", "apps", {})])}
	actual := {obj.metadata.name |
		some obj in applications.controllers with input as {"kubernetes": inventory}
	}
	actual == {"application"}
}

test_non_string_exporter_settings_are_unknown[exporter] if {
	some exporter in [4317, {"endpoint": 4317}, {"traces_endpoint": false, "endpoint": "localhost"}]
	trace_path.exporter_target({}, {"exporters": {"otlp": exporter}}, "otlp").state == "unknown"
}

test_empty_sdk_settings_are_unset[name] if {
	some name, [settings, expected] in {
		"empty sampler": [{"OTEL_TRACES_SAMPLER": ""}, "0.01 (default)"],
		"empty argument": [{"OTEL_TRACES_SAMPLER": "traceidratio", "OTEL_TRACES_SAMPLER_ARG": ""}, "default fraction"],
		"empty standalone argument": [{"OTEL_TRACES_SAMPLER_ARG": ""}, "0.01 (default)"],
	}
	entries := [env_entry(key, value) | some key, value in object.union(settings, {"TRACING_ENABLED": "true"})]
	app.sampling({"env": entries}, "apps").value == expected
}

test_service_with_custom_cluster_suffix if {
	svc := workload("query", "tracing", {})
	target := {"state": "known", "value": "query.tracing.svc.example.test:80"}
	got := trace_path.destination(target, "apps") with input.kubernetes as {"v1/services": read([svc])}
	[got.state, got.service, got.port] == ["service", svc, 80]
}

test_uncollected_infrastructure_is_not_unsupported if {
	key := "clickhouse.altinity.com/v1/clickhouseinstallations"
	app.required_read(key) with input.kubernetes as {}
	not app.required_read(key) with input.kubernetes as {key: {"outcome": "unsupported"}}
}

test_sampling_fraction_boundaries[value] if {
	some value, expected in {
		"0.01": "fraction recorded",
		"1.0001": "invalid fraction",
		".5": "fraction recorded",
		"000.05": "fraction recorded",
		"1.": "fraction recorded",
		"1e-2": "fraction recorded",
		"1e999": "invalid fraction",
	}
	app.fraction(value).value == expected
}
