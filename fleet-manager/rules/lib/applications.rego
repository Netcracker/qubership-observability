package lib.applications

import data.lib.infrastructure_installations as infra
import data.lib.installations
import data.lib.kubernetes as k8s
import data.lib.workload_ownership as ownership
import rego.v1

# Built-in Kubernetes namespaces and the local infrastructure typically installed with kind.
system_namespaces := {"kube-system", "kube-public", "kube-node-lease", "local-path-storage"}

signals := {"monitoring", "logging", "tracing", "profiling"}

observability_namespaces contains namespace if {
	some signal in signals
	some obj in installations.installation_workloads(signal)
	namespace := obj.metadata.namespace
}

observability_namespaces contains namespace if {
	some signal in {"monitoring", "logging"}
	some obj in installations.installation_roots(signal)
	namespace := obj.metadata.namespace
}

infrastructure_resources := {
	k8s.served_version(["netcracker.com/v1/patronicores"]),
} | {resource | some _, resource in infra.resources} | {resource | some _, resource in infra.chart_resources}

infrastructure_namespace(namespace) if {
	some resource in infrastructure_resources
	count(k8s.items_in(resource, namespace)) > 0
} else if {
	some workload in ownership.controllers
	workload.metadata.namespace == namespace
	infrastructure_workload(workload)
}

infrastructure_workload(workload) if infrastructure_owner(workload)

infrastructure_workload(workload) if infra.cassandra_workload(workload)

# Consul is installed as chart workloads, with no cluster custom resource.
infrastructure_workload(workload) if {
	infra.consul_agent(workload)
}

# Infrastructure operators also leave ownership metadata on workloads they manage.
infrastructure_owner(obj) if {
	some owner in obj.metadata.ownerReferences
	owner.kind in {
		"PatroniCore", "PatroniServices", "KafkaService", "Kafka", "DbaasRedisAdapter",
		"RabbitmqCluster", "RabbitMQService", "Cassandra", "CassandraService", "CassandraSupplService", "MongodbSupplService",
		"ZooKeeperService", "ClickHouseInstallation", "OpenSearchCluster", "OpenSearchService",
	}
}

controllers contains obj if {
	some obj in ownership.controllers
	namespace := obj.metadata.namespace
	not namespace in system_namespaces
	not namespace in observability_namespaces
	not infrastructure_namespace(namespace)
	not infrastructure_owner(obj)
	not installations.infrastructure_agent(obj)
	not installations.exporter(obj)
	not diagnostic_proxy(obj)
}

diagnostic_proxy(obj) if {
	k8s.labels(obj)["app.kubernetes.io/name"] in {"qubership-diag-proxy", "diag-proxy", "nc-diagnostic-agent"}
}

diagnostic_proxy(obj) if {
	some container in obj.spec.template.spec.containers
	regex.match(`(^|/)diag-proxy([:@]|$)`, container.image)
}
