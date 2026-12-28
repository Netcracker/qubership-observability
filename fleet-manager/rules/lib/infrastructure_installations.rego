package lib.infrastructure_installations

import data.lib.kubernetes as k8s
import rego.v1

resources := {
	"postgresql": k8s.served_version(["netcracker.com/v1/patroniservices"]),
	"kafka": k8s.served_version(["netcracker.com/v7/kafkaservices"]),
	"zookeeper": k8s.served_version(["netcracker.com/v1/zookeeperservices", "netcracker.com/v1alpha1/zookeeperservices"]),
	"redis": k8s.served_version(["netcracker.com/v2/dbaasredisadapters", "netcracker.com/v1/dbaasredisadapters"]),
	"mongodb": k8s.served_version(["netcracker.com/v1alpha1/mongodbsupplservices"]),
	"cassandra": k8s.served_version(["netcracker.com/v1alpha1/cassandrasupplservices"]),
}

installations(component) := k8s.items(resources[component])

# The core operator labels Cassandra StatefulSets even when the supplementary API
# is absent or unreadable.
cassandra_workload(workload) if {
	workload.kind == "StatefulSet"
	labels := k8s.labels(workload)
	labels["app.kubernetes.io/part-of"] == "CASSANDRA"
	labels["app.kubernetes.io/managed-by-operator"] == "cassandra-operator"
}

# Chart components whose monitoring intent is visible through their ServiceMonitors.
chart_resources := {
	"rabbitmq": k8s.served_version([
		"netcracker.com/v2/rabbitmqservices", "netcracker.com/v1/rabbitmqservices",
		"netcracker.com/v1alpha/rabbitmqservices",
	]),
	"clickhouse": k8s.served_version(["clickhouse.altinity.com/v1/clickhouseinstallations"]),
	"opensearch": k8s.served_version(["netcracker.com/v1/opensearchservices"]),
}

consul_agent(obj) if {
	labels := k8s.labels(obj)
	labels["app.kubernetes.io/part-of"] == "consul-service"
	labels.component in {"server", "client"}
	some c in obj.spec.template.spec.containers
	c.name == "consul"
}

consul_agent(obj) if k8s.labels(obj)["app.kubernetes.io/name"] == "consul"
