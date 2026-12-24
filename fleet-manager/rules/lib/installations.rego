package lib.installations

import data.lib.kubernetes as k8s
import data.lib.profiler
import data.lib.workload_ownership as ownership
import rego.v1

roots := {
	"monitoring": k8s.served_version(["monitoring.netcracker.com/v1/platformmonitorings"]),
	"logging": k8s.served_version(["logging.netcracker.com/v1/loggingservices"]),
}

monitoring_components := {
	"VMAgent": k8s.served_version(["operator.victoriametrics.com/v1beta1/vmagents"]),
	"VMSingle": k8s.served_version(["operator.victoriametrics.com/v1beta1/vmsingles"]),
	"VMAlert": k8s.served_version(["operator.victoriametrics.com/v1beta1/vmalerts"]),
	"VMAlertmanager": k8s.served_version(["operator.victoriametrics.com/v1beta1/vmalertmanagers"]),
	"VMAuth": k8s.served_version(["operator.victoriametrics.com/v1beta1/vmauths"]),
	"Grafana": k8s.served_version(["integreatly.org/v1alpha1/grafanas"]),
}

# resources identifies the reads that can establish membership for a signal.
resources(signal) := {resource | some resource in ownership.resources} | discovery_resources(signal)

discovery_resources(signal) := {resource | resource := roots[signal]} | {resource |
	signal == "monitoring"
	some resource in monitoring_components
}

exporter_kinds := {
	"kube-state-metrics": {"Deployment"},
	"node-exporter": {"DaemonSet"},
	"blackbox-exporter": {"Deployment", "DaemonSet"},
	"json-exporter": {"Deployment"},
	"network-latency-exporter": {"DaemonSet"},
	"version-exporter": {"Deployment"},
	"cloud-events-exporter": {"Deployment"},
	"goldpinger-exporter": {"DaemonSet"},
	"ssl-exporter": {"DaemonSet"},
	"cert-exporter": {"Deployment", "DaemonSet"},
}

dedicated_exporter(obj, name) if {
	obj.metadata.name == name
	obj.kind in exporter_kinds[name]
	some label in ["platform.monitoring.app", "app.kubernetes.io/name"]
	k8s.labels(obj)[label] in {name, sprintf("%s-%s", [obj.metadata.namespace, name])}
}

# Application discovery also excludes exporter labels on nonstandard workloads.
exporter(obj) if {
	name := k8s.labels(obj)["app.kubernetes.io/name"]
	name in (object.keys(exporter_kinds) | {"monitoring-cloud-events-exporter"})
}

infrastructure_names := {
	"query-exporter", "pgbackrest-exporter", "postgres-exporter",
	"kafka-monitoring", "redis-monitoring-agent", "rabbitmq-monitoring",
	"cassandra-exporter", "mongodb-prometheus-exporter", "zookeeper-monitoring",
	"opensearch-monitoring",
}

infrastructure_agent(obj) if {
	some label in ["app", "component", "app.kubernetes.io/name"]
	k8s.labels(obj)[label] in infrastructure_names
} else if {
	k8s.labels(obj)["app.kubernetes.io/component"] == "infrastructure-monitoring-agent"
}

# classified_installations identifies workloads through component and chart labels.
classified_installations(signal, obj) if k8s.labels(obj)["app.kubernetes.io/part-of"] == chart_part[signal]

chart_part := {"monitoring": "monitoring", "logging": "logging-service", "tracing": "jaeger"}

classified_installations("tracing", obj) if {
	k8s.labels(obj)["app.kubernetes.io/name"] == "qubership-open-telemetry-collector"
}

classified_installations("tracing", obj) if {
	obj.kind == "StatefulSet"
	obj.spec.template.metadata.labels.app == "jaeger-cassandra"
}

classified_installations("profiling", obj) if profiler.confirmed(ownership.resources[obj.kind], obj)

classified_installations("profiling", obj) if {
	k8s.labels(obj)["app.kubernetes.io/name"] in {"profiler-backend", "alloy", "beyla"}
}

classified_installations("profiling", obj) if {
	k8s.labels(obj)["app.kubernetes.io/name"] == "seaweedfs"
	k8s.labels(obj)["app.kubernetes.io/instance"] == "profiler-backend"
}

classified_installations("logging", obj) if {
	startswith(k8s.labels(obj)["helm.sh/chart"], "qubership-victorialogs-")
}

component_objects := {obj |
	some kind, resource in monitoring_components
	some obj in ownership.typed_objects(resource, kind)
}

owned_uids(signal) := {uid |
	some root in installation_roots(signal)
	some uid in ownership.descendants(root, component_objects | ownership.workloads)
}

installation_workloads(signal) := {obj |
	some obj in ownership.workloads
	classified_installations(signal, obj)
} | {obj |
	some obj in ownership.workloads
	obj.metadata.uid in owned_uids(signal)
}

# Keep standalone exporter Pods out of health when their controller disappears.
exporter_workload(obj) if {
	obj.kind == "Pod"
	exporter(obj)
}

exporter_workload(obj) if dedicated_exporter(obj, obj.metadata.name)

# health_workloads excludes components evaluated by dedicated checks.
health_workloads(signal) := {obj |
	some obj in installation_workloads(signal)
	not exporter_workload(obj)
	not infrastructure_agent(obj)
}

# expected_backends lists each backend requested by a PlatformMonitoring and its expected workload name.
expected_backends contains [root, kind, name] if {
	some root in installation_roots("monitoring")
	some kind, [setting, install_default] in {"VMAgent": ["vmAgent", false], "VMSingle": ["vmSingle", true]}
	object.get(root, ["spec", "victoriametrics", setting, "install"], install_default) == true
	name := sprintf("%s-k8s", [lower(kind)])
}

backend_found(root, kind) if {
	some obj in ownership.controllers
	obj.metadata.namespace == root.metadata.namespace
	some component in ownership.typed_objects(monitoring_components[kind], kind)
	ownership.controller_ref(component, root)
	ownership.controller_ref(obj, component)
}

root_kinds := {"monitoring": "PlatformMonitoring", "logging": "LoggingService"}

installation_roots(signal) := ownership.typed_objects(roots[signal], root_kinds[signal])
