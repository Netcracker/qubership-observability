package collect

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"slices"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"go.yaml.in/yaml/v4"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	maxSecretResponseBytes = 2 << 20
	maxScrapeConfigBytes   = 16 << 20
)

// ScrapeJobFacts extracts the job names for agents controlled by a PlatformMonitoring.
// The getter receives the namespace and name of one Secret and returns its HTTP status and gzip payload.
func ScrapeJobFacts(snap snapshot.Snapshot, get func(namespace, name string) (int, []byte)) snapshot.Read {
	needs := []snapshot.Need{
		{Resource: snapshot.PlatformMonitorings},
		{Resource: snapshot.VMAgents, Scope: snapshot.Scope{Anchor: snapshot.PlatformMonitorings}},
	}
	view := snapshot.View(needs, snap)
	installations := view[snapshot.PlatformMonitorings].(map[string]any)
	if outcome := snapshot.Outcome(installations["outcome"].(string)); outcome != snapshot.OK {
		return ownershipFailure(snapshot.PlatformMonitorings, outcome)
	}
	agents := view[snapshot.VMAgents].(map[string]any)
	facts := result(snapshot.OK, "")
	items := agents["items"].([]any)
	if outcome := snapshot.Outcome(agents["outcome"].(string)); outcome != snapshot.OK {
		var hasReadableNamespace bool
		items, facts.Items, hasReadableNamespace = partialAgentReads(snap)
		if !hasReadableNamespace {
			return ownershipFailure(snapshot.VMAgents, outcome)
		}
	}
	seen := make(map[[2]string]bool)
	for _, item := range items {
		agent := &unstructured.Unstructured{Object: item.(map[string]any)}
		namespace, agentName := agent.GetNamespace(), agent.GetName()
		owner := agentOwner(agent, installations["items"].([]any))
		if len(validation.IsDNS1123Label(namespace)) != 0 || owner == "" {
			continue
		}
		name := "vmagent-" + agentName
		if agentName == "vmagent" {
			name = agentName
		}
		key := [2]string{namespace, name}
		if seen[key] || agentName == "" || len(validation.IsDNS1123Subdomain(agentName)) != 0 ||
			len(validation.IsDNS1123Subdomain(name)) != 0 {
			continue
		}
		seen[key] = true
		status, payload := get(namespace, name)
		fact := scrapeJobFact(namespace, agentName, name, status, payload)
		fact["installation"] = owner
		facts.Items = append(facts.Items, fact)
	}
	return facts
}

func ownershipFailure(resource string, outcome snapshot.Outcome) snapshot.Read {
	if outcome == snapshot.Unsupported {
		return result(outcome, fmt.Sprintf("The cluster does not serve %s", resource))
	}
	return result(outcome, fmt.Sprintf("Cannot establish VMAgent ownership from %s", resource))
}

func partialAgentReads(snap snapshot.Snapshot) (agents, failures []any, hasReadableNamespace bool) {
	entry := snap.Kubernetes[snapshot.VMAgents]
	plan := snapshot.PlannedRead{Anchors: []snapshot.Scope{{Anchor: snapshot.PlatformMonitorings}}}
	for _, namespace := range plan.Namespaces(snap) {
		read := entry.Namespaces[namespace]
		if read.Outcome == snapshot.OK && read.Items != nil {
			hasReadableNamespace = true
			agents = append(agents, read.Items...)
			continue
		}
		failures = append(failures, map[string]any{
			"namespace": namespace, "outcome": string(snapshot.Failed), "items": []any{},
			"error": fmt.Sprintf("Cannot establish VMAgent ownership in namespace %s", namespace),
		})
	}
	return agents, failures, hasReadableNamespace
}

func agentOwner(agent *unstructured.Unstructured, installations []any) string {
	for _, ref := range agent.GetOwnerReferences() {
		if ref.APIVersion != "monitoring.netcracker.com/v1" || ref.Kind != "PlatformMonitoring" ||
			ref.Controller == nil || !*ref.Controller || ref.UID == "" {
			continue
		}
		for _, item := range installations {
			pm := &unstructured.Unstructured{Object: item.(map[string]any)}
			if pm.GetNamespace() == agent.GetNamespace() && pm.GetName() == ref.Name && pm.GetUID() == ref.UID {
				return ref.Name
			}
		}
	}
	return ""
}

func scrapeJobFact(namespace, agent, name string, status int, payload []byte) map[string]any {
	fact := map[string]any{"namespace": namespace, "agent": agent, "secret": name, "items": []any{}}
	identity := "Secret " + namespace + "/" + name
	switch status {
	case http.StatusNotFound:
		fact["outcome"], fact["error"] = "absent", identity+" is missing (HTTP 404)"
	case http.StatusForbidden:
		fact["outcome"], fact["error"] = string(snapshot.Forbidden), identity+" is forbidden (HTTP 403)"
	case http.StatusOK:
		jobs, valid := decodeScrapeJobs(payload)
		if valid {
			fact["outcome"], fact["items"] = string(snapshot.OK), jobs
		} else {
			fact["outcome"], fact["error"] = string(snapshot.Failed), identity+" has invalid or oversized scrape configuration"
		}
	default:
		fact["outcome"], fact["error"] = string(snapshot.Failed), identity+" could not be read"
	}
	return fact
}

func decodeScrapeJobs(payload []byte) ([]any, bool) {
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, false
	}
	defer func() { _ = gz.Close() }()
	body, err := io.ReadAll(io.LimitReader(gz, maxScrapeConfigBytes+1))
	if err != nil || len(body) > maxScrapeConfigBytes {
		return nil, false
	}
	var config struct {
		ScrapeConfigs []struct {
			JobName any `yaml:"job_name"`
		} `yaml:"scrape_configs"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	var trailing any
	if err := decoder.Decode(&config); err != nil || config.ScrapeConfigs == nil || decoder.Decode(&trailing) != io.EOF {
		return nil, false
	}
	names := make([]string, 0, len(config.ScrapeConfigs))
	for _, entry := range config.ScrapeConfigs {
		name, ok := entry.JobName.(string)
		if !ok || name == "" {
			return nil, false
		}
		names = append(names, name)
	}
	slices.Sort(names)
	jobs := make([]any, 0, len(names))
	for _, name := range slices.Compact(names) {
		jobs = append(jobs, name)
	}
	return jobs, true
}
