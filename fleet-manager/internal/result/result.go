// Package result assembles and writes Fleet Manager cluster results.
package result

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

// RunInfo holds the run outcome, collector version, and collection times.
type RunInfo struct {
	ID               string
	CollectorVersion string
	Outcome          string
	Started          time.Time
	Observed         time.Time
}

// Input holds a snapshot and the results evaluated against it with Catalog.
// Cluster defaults to Context. Context is empty when no kubeconfig context identifies the cluster.
type Input struct {
	Cluster            string
	Context            string
	VerificationTarget VerificationTarget
	Catalog            *catalog.Catalog
	Snapshot           snapshot.Snapshot
	Results            map[string]evaluate.Result
	Run                RunInfo
}

// ClusterResult is the per-cluster document produced by [Build].
type ClusterResult struct {
	SchemaVersion string           `json:"schemaVersion"`
	Catalog       catalog.Identity `json:"catalog"`
	Cluster       Cluster          `json:"cluster"`
	Services      []Service        `json:"services"`
	Tools         []Tool           `json:"tools"`
	Runs          []Run            `json:"runs"`
}

// Cluster identifies the target and carries counts from successful cluster-wide lists.
type Cluster struct {
	Name           string `json:"name"`
	Context        string `json:"context"`
	NodeCount      *int   `json:"nodeCount,omitempty"`
	NamespaceCount *int   `json:"namespaceCount,omitempty"`
}

// Service identifies a named Service reported by a service-scoped check.
type Service struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// Tool describes an observability tool's endpoint or why the endpoint is unavailable.
type Tool struct {
	Tool       string `json:"tool"`
	Signal     string `json:"signal"`
	URL        string `json:"url,omitempty"`
	Limitation string `json:"limitation,omitempty"`
}

// VerificationTarget records the context and connection prerequisites used for a run.
// An empty context leaves the context for the reader to select unless Connection
// records a context-free run. A nil Connection means the prerequisites are unknown.
type VerificationTarget struct {
	Context            string                          `json:"context"`
	ExplicitKubeconfig bool                            `json:"explicitKubeconfig,omitempty"`
	Connection         *target.ConnectionPrerequisites `json:"connection,omitempty"`
}

// Run records the outcome and observations of one collection.
type Run struct {
	ID                 string                     `json:"id"`
	VerificationTarget VerificationTarget         `json:"verificationTarget"`
	CollectorVersion   string                     `json:"collectorVersion,omitempty"`
	Outcome            string                     `json:"outcome"`
	Started            time.Time                  `json:"started"`
	Observed           time.Time                  `json:"observed"`
	Limitations        []string                   `json:"limitations"`
	Results            map[string]evaluate.Result `json:"results"`
}

// Build assembles a single-run document and validates it against the cluster result schema.
// The document retains in.Results. Schema violations include the JSON Pointer to the invalid value.
func Build(in Input) (ClusterResult, error) {
	if in.Catalog == nil {
		return ClusterResult{}, fmt.Errorf("build cluster result: catalog is required")
	}
	doc := ClusterResult{
		SchemaVersion: schema.Version,
		Catalog:       in.Catalog.Catalog,
		Cluster: Cluster{
			Name:           cmp.Or(in.Cluster, in.Context),
			Context:        in.Context,
			NodeCount:      clusterCount(in.Snapshot.Kubernetes["v1/nodes"]),
			NamespaceCount: clusterCount(in.Snapshot.Kubernetes["v1/namespaces"]),
		},
		Services: reportedServices(in.Catalog.Checks, in.Results),
		Tools:    []Tool{},
		Runs: []Run{{
			ID:                 in.Run.ID,
			CollectorVersion:   in.Run.CollectorVersion,
			VerificationTarget: in.VerificationTarget,
			Outcome:            in.Run.Outcome,
			Started:            in.Run.Started.UTC(),
			Observed:           in.Run.Observed.UTC(),
			Limitations:        readLimitations(in.Snapshot),
			Results:            in.Results,
		}},
	}
	if _, err := marshal(doc); err != nil {
		return ClusterResult{}, err
	}
	return doc, nil
}

func clusterCount(entry snapshot.Entry) *int {
	if entry.Scope != snapshot.Cluster || entry.Cluster.Outcome != snapshot.OK {
		return nil
	}
	count := len(entry.Cluster.Items)
	return &count
}

func reportedServices(checks []catalog.Check, results map[string]evaluate.Result) []Service {
	seen := make(map[Service]struct{})
	services := []Service{}
	for _, check := range checks {
		// Infrastructure rows identify installations even when the check has service scope.
		if check.Scope != "service" || strings.HasPrefix(check.Node, "applications.infrastructure.") {
			continue
		}
		for _, entry := range results[check.ID].Services {
			if entry.Name == "" {
				continue
			}
			service := Service{Namespace: entry.Namespace, Name: entry.Name}
			if _, exists := seen[service]; !exists {
				seen[service] = struct{}{}
				services = append(services, service)
			}
		}
	}
	slices.SortFunc(services, func(a, b Service) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return services
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func readLimitations(snap snapshot.Snapshot) []string {
	lines := make(map[string]struct{})
	for resource, entry := range snap.Kubernetes {
		if entry.Scope == snapshot.Cluster {
			addLimitation(lines, resource, entry.Cluster)
		}
		for namespace, read := range entry.Namespaces {
			addLimitation(lines, fmt.Sprintf("%s in namespace %q", resource, namespace), read)
		}
	}
	for resource, read := range snap.Derived {
		namedReadLimitations(lines, resource, read)
	}
	limitations := make([]string, 0, len(lines))
	for line := range lines {
		limitations = append(limitations, line)
	}
	slices.Sort(limitations)
	return limitations
}

// Named GETs can fail independently of the list that identified their targets.
// Use only the identity and outcome retained by each extractor.
func namedReadLimitations(lines map[string]struct{}, resource string, read snapshot.Read) {
	for _, raw := range read.Items {
		fact, _ := raw.(map[string]any)
		namespace, _ := fact["namespace"].(string)
		outcome, _ := fact["outcome"].(string)
		var kind, key string
		switch resource {
		case snapshot.ScrapeJobs:
			kind, key = "Secret", "secret"
		case snapshot.MongoDBAuth, snapshot.ConsulMonitorSecrets:
			kind, key = "Secret", "name"
		case snapshot.LoggingConfig:
			kind, key = "Secret for", "workload"
		case snapshot.LoggingForwarderConfig, snapshot.ProfilingConfigs:
			kind, key = "ConfigMap for", "workload"
			if fact["forbidden"] == true {
				outcome = "forbidden"
			}
		default:
			continue
		}
		name, _ := fact[key].(string)
		if namespace == "" || name == "" {
			continue
		}
		switch outcome {
		case "forbidden", "failed", "unknown", "unavailable":
			scope := lineBreaks.Replace(kind + " " + namespace + "/" + name)
			addLimitation(lines, scope, snapshot.Read{Outcome: snapshot.Outcome(outcome)})
		}
	}
}

func addLimitation(lines map[string]struct{}, scope string, read snapshot.Read) {
	if read.Outcome == snapshot.OK {
		return
	}
	line := fmt.Sprintf("%s (%s)", scope, read.Outcome)
	if read.Error != "" {
		line += ": " + lineBreaks.Replace(read.Error)
	}
	lines[line] = struct{}{}
}

func marshal(doc ClusterResult) ([]byte, error) {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode cluster result: %w", err)
	}
	if err := schema.ValidateClusterResult(data); err != nil {
		return nil, fmt.Errorf("validate cluster result: %w", err)
	}
	return append(data, '\n'), nil
}
