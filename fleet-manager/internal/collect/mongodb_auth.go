package collect

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

const mongoMonitor = "mongodb-prometheus-exporter-service-monitor"

// MongoDBAuthFacts checks only keys referenced by the MongoDB exporter ServiceMonitor.
func MongoDBAuthFacts(snap snapshot.Snapshot, get func(namespace, name string) (int, map[string]json.RawMessage)) snapshot.Read {
	facts := result(snapshot.OK, "")
	resource := snap.Kubernetes[snapshot.ServiceMonitors].Cluster
	if resource.Outcome != snapshot.OK {
		return result(resource.Outcome, "")
	}
	installations := snap.Kubernetes[snapshot.MongoDBServices].Cluster
	if installations.Outcome != snapshot.OK {
		return result(installations.Outcome, "")
	}
	enabled := make(map[string]bool)
	for _, item := range installations.Items {
		cr := &unstructured.Unstructured{Object: item.(map[string]any)}
		install, _, _ := unstructured.NestedBool(cr.Object, "spec", "prometheusExporter", "install")
		if install {
			enabled[cr.GetNamespace()] = true
		}
	}
	for _, item := range resource.Items {
		monitor := &unstructured.Unstructured{Object: item.(map[string]any)}
		ns := monitor.GetNamespace()
		if monitor.GetName() != mongoMonitor || !enabled[ns] || len(validation.IsDNS1123Label(ns)) != 0 {
			continue
		}
		references := mongoAuthReferences(monitor.Object)
		for name, keys := range references {
			status, data := get(ns, name)
			present := []string{}
			outcome := "unavailable"
			switch {
			case status == http.StatusNotFound:
				outcome = "absent"
			case status == http.StatusOK && data != nil:
				outcome = "ok"
				for key := range keys {
					if _, exists := data[key]; exists {
						present = append(present, key)
					}
				}
			}
			slices.Sort(present)
			facts.Items = append(facts.Items, map[string]any{
				"namespace": ns, "name": name, "keys": present, "outcome": outcome,
			})
		}
	}
	slices.SortFunc(facts.Items, func(a, b any) int {
		x, y := a.(map[string]any), b.(map[string]any)
		return cmp.Or(cmp.Compare(x["namespace"].(string), y["namespace"].(string)), cmp.Compare(x["name"].(string), y["name"].(string)))
	})
	return facts
}

func mongoAuthReferences(monitor map[string]any) map[string]map[string]bool {
	references := make(map[string]map[string]bool)
	endpoints, _, _ := unstructured.NestedSlice(monitor, "spec", "endpoints")
	for _, item := range endpoints {
		endpoint, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, field := range []string{"username", "password"} {
			name, _, _ := unstructured.NestedString(endpoint, "basicAuth", field, "name")
			key, _, _ := unstructured.NestedString(endpoint, "basicAuth", field, "key")
			if len(validation.IsDNS1123Subdomain(name)) != 0 || len(validation.IsConfigMapKey(key)) != 0 {
				continue
			}
			if references[name] == nil {
				references[name] = make(map[string]bool)
			}
			references[name][key] = true
		}
	}
	return references
}
