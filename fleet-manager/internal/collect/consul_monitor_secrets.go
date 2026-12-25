package collect

import (
	"net/http"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

const consulServiceMonitors = "monitoring.coreos.com/v1/servicemonitors"

// ConsulMonitorSecretFacts keeps the existence outcome for each named Secret referenced
// by a Consul agent ServiceMonitor. The reader requests only Kubernetes object metadata.
func ConsulMonitorSecretFacts(snap snapshot.Snapshot, read func(namespace, name string) int) snapshot.Read {
	monitors := snap.Kubernetes[consulServiceMonitors].Cluster
	if monitors.Outcome != snapshot.OK {
		return result(monitors.Outcome, "")
	}
	facts := result(snapshot.OK, "")
	workloads := consulMonitorWorkloads(snap)
	seen := map[[2]string]bool{}
	for _, item := range monitors.Items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		monitor := unstructured.Unstructured{Object: obj}
		name := monitor.GetName()
		namespace := monitor.GetNamespace()
		if !workloads[[2]string{namespace, name}] {
			continue
		}
		value, _, _ := unstructured.NestedFieldNoCopy(obj, "spec", "endpoints")
		endpoints, _ := value.([]any)
		for _, raw := range endpoints {
			endpoint, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			for _, path := range [][]string{{"bearerTokenSecret", "name"}, {"tlsConfig", "ca", "secret", "name"}} {
				secret, _, _ := unstructured.NestedString(endpoint, path...)
				key := [2]string{namespace, secret}
				if secret == "" || seen[key] || len(validation.IsDNS1123Subdomain(secret)) > 0 {
					continue
				}
				seen[key] = true
				outcome := "unknown"
				switch read(namespace, secret) {
				case http.StatusOK:
					outcome = "present"
				case http.StatusNotFound:
					outcome = "missing"
				}
				facts.Items = append(facts.Items, map[string]any{"namespace": namespace, "name": secret, "outcome": outcome})
			}
		}
	}
	return facts
}

// Use the matching agent workload to establish the namespace and monitor identity before issuing a GET.
func consulMonitorWorkloads(snap snapshot.Snapshot) map[[2]string]bool {
	monitors := map[[2]string]bool{}
	for _, source := range []struct{ resource, role string }{
		{"apps/v1/statefulsets", "server"},
		{"apps/v1/daemonsets", "client"},
	} {
		read := snap.Kubernetes[source.resource].Cluster
		if read.Outcome != snapshot.OK {
			continue
		}
		for _, raw := range read.Items {
			obj, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			workload := unstructured.Unstructured{Object: obj}
			labels := workload.GetLabels()
			if labels["component"] != source.role ||
				(labels["app.kubernetes.io/part-of"] != "consul-service" && labels["app.kubernetes.io/name"] != "consul") {
				continue
			}
			value, _, _ := unstructured.NestedFieldNoCopy(obj, "spec", "template", "spec", "containers")
			containers, _ := value.([]any)
			for _, rawContainer := range containers {
				container, _ := rawContainer.(map[string]any)
				if container["name"] != "consul" {
					continue
				}
				name := workload.GetName()
				if source.role == "server" {
					name = strings.TrimSuffix(name, "-server")
				}
				monitors[[2]string{workload.GetNamespace(), name + "-" + source.role + "-service-monitor"}] = true
				break
			}
		}
	}
	return monitors
}
