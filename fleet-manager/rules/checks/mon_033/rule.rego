# METADATA
# custom:
#   scope: cluster
#   needs:
#     - resource: monitoring.netcracker.com/v1/platformmonitorings
#     - resource: operator.victoriametrics.com/v1beta1/vmagents
#       namespaces: anchor:monitoring.netcracker.com/v1/platformmonitorings
#     - resource: monitoring.coreos.com/v1/podmonitors
#     - resource: monitoring.coreos.com/v1/servicemonitors
#     - resource: operator.victoriametrics.com/v1beta1/vmpodscrapes
#     - resource: operator.victoriametrics.com/v1beta1/vmservicescrapes
#     - resource: v1/pods
#       projection:
#         fields: [metadata.labels, spec.containers.name, spec.containers.image, spec.containers.ports, status.conditions]
#     - resource: v1/services
#     - resource: discovery.k8s.io/v1/endpointslices
#     - resource: route.openshift.io/v1/routes
#     - derived: vmagentScrapeJobs
package checks.mon_033

import data.lib.kubernetes as k8s
import data.lib.monitoring as monitoring
import data.lib.stack_monitors as stack
import rego.v1

pms := k8s.served_version([monitoring.platformmonitorings])

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(pms) if {
	not k8s.readable(pms)
} else := stack.finding("not_applicable", "not applicable", "no PlatformMonitoring installation was observed", [pms]) if {
	count(k8s.items(pms)) == 0
} else := stack.summary(entries, pms)

# The monitors are ServiceMonitors with no required paths unless the component says otherwise.
components := [
	{"name": "Kubernetes API server", "key": "apiserverServiceMonitor", "suffix": "kube-apiserver-service-monitor"},
	{
		"name": "Kubelet and cAdvisor", "key": "kubeletServiceMonitor", "suffix": "kubelet-service-monitor",
		"required_paths": {"/metrics", "/metrics/cadvisor"},
	},
	{"name": "CoreDNS", "key": "coreDnsServiceMonitor", "suffix": "core-dns-service-monitor"},
	{
		"name": "NGINX Ingress", "key": "nginxIngressPodMonitor", "suffix": "nginx-ingress-pod-monitor",
		"resource": stack.pod_monitors, "routes_exclude": true,
	},
	{"name": "etcd", "key": "etcdServiceMonitor", "suffix": "etcd-service-monitor", "aliases": ["etcd"]},
]

entries := [{
	"name": sprintf("%s/%s %s", [pm.metadata.namespace, pm.metadata.name, component.name]),
	"verdict": object.union(verdict, {"value": object.get(values, verdict.value, verdict.value)}),
} |
	some pm in k8s.items(pms)
	some component in components
	verdict := component_verdict(pm, component)
]

component_verdict(pm, component) := exclusion(pm, "spec.publicCloudName", cloud, sprintf("excluded on %s", [cloud])) if {
	cloud := pm.spec.publicCloudName
	cloud in {"aws", "azure", "google"}
	component.key in {"coreDnsServiceMonitor", "etcdServiceMonitor"}
} else := stack.component_check(ref, target) if {
	pm.spec.kubernetesMonitors[component.key].install == true
	ns := pm.metadata.namespace
	ref := {
		"namespace": ns,
		"names": array.concat([sprintf("%s-%s", [ns, component.suffix])], object.get(component, "aliases", [])),
		"resources": [object.get(component, "resource", stack.service_monitors)],
	}
	target := {
		"ready": true,
		"required_paths": object.get(component, "required_paths", set()),
		"routes_exclude": object.get(component, "routes_exclude", false),
	}
} else := verdict if {
	component.key == "etcdServiceMonitor"
	object.get(pm, ["spec", "publicCloudName"], "") == ""
	verdict := stack.chart_etcd(pm.metadata.namespace)
} else := exclusion(pm, sprintf("spec.kubernetesMonitors.%s.install", [component.key]), false, "monitor installation is off")

exclusion(pm, field, value, reason) := object.union(
	stack.finding("recorded", "excluded by the platform", reason, [pms]),
	{"evidence": [k8s.evidence(pms, pm, field, value)]},
)

values := {"unwired": "not wired"}
