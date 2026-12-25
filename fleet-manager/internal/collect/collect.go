// Package collect reads the Kubernetes resources declared by the rule pack.
package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

const defaultPageSize = 500

// ErrDiscoveryUnavailable indicates that discovery received only HTTP 401 responses or no response at all.
var ErrDiscoveryUnavailable = errors.New("cannot reach or authenticate to the Kubernetes API server during discovery")

// Run collects a snapshot for cluster. The context must have a deadline.
// The rules map uses rule IDs as keys and needs validated by [snapshot.ParseNeeds] as values.
// A nonpositive pageSize uses 500. A nil logger disables the collector's own log events.
//
// Run returns [ErrDiscoveryUnavailable] with the snapshot when discovery receives only HTTP 401
// responses or no responses. If the context has ended, the error also wraps ctx.Err().
// Other discovery and list failures appear in the snapshot. An invalid client configuration,
// an anchored need on a served cluster-scoped resource, or a direct named get need
// returns an error with no snapshot. Registered extractors perform their own named reads.
//
// Run configures exec credential plugins to run without stdin. Client-go runs credential acquisition
// and refresh outside the request context.
func Run(ctx context.Context, config *rest.Config, cluster string, rules map[string][]snapshot.Need,
	pageSize int64, logger *slog.Logger,
) (snapshot.Snapshot, error) {
	return RunTarget(ctx, target.Target{Config: config, ClusterName: cluster}, rules, pageSize, logger)
}

// RunTarget collects a snapshot using a resolved target and masks its input credentials in diagnostics.
// The context, rule needs, and error semantics are the same as for [Run].
func RunTarget(ctx context.Context, connection target.Target, rules map[string][]snapshot.Need,
	pageSize int64, logger *slog.Logger,
) (snapshot.Snapshot, error) {
	snap, _, err := RunTargetWithStatus(ctx, connection, rules, pageSize, logger)
	return snap, err
}

// RunTargetWithStatus collects a snapshot and reports whether the collection deadline was reached
// or prevented a rate-limited request from starting. The error semantics are the same as for [Run].
func RunTargetWithStatus(ctx context.Context, connection target.Target, rules map[string][]snapshot.Need,
	pageSize int64, logger *slog.Logger,
) (snap snapshot.Snapshot, deadlineReached bool, err error) {
	if _, ok := ctx.Deadline(); !ok {
		return snapshot.Snapshot{}, false, errors.New("collection from Kubernetes requires a context with a deadline")
	}
	startedAt := time.Now().UTC()
	snap = snapshot.Snapshot{
		StartedAt:       &startedAt,
		SnapshotVersion: snapshot.Version,
		Kubernetes:      make(map[string]snapshot.Entry),
	}
	defer func() {
		if snap.Kubernetes != nil {
			observedAt := time.Now().UTC()
			snap.ObservedAt = &observedAt
		}
	}()
	for _, id := range slices.Sorted(maps.Keys(rules)) {
		for _, need := range rules[id] {
			if len(need.Names) > 0 {
				return snapshot.Snapshot{}, false, fmt.Errorf("rule %q needs a named get of %q, which this collector does not support", id, need.Resource)
			}
		}
	}
	credentials := connection.Credentials()
	if len(rules) == 0 {
		credentials = append(credentials, target.ConnectionCredentials(connection.Config, nil)...)
		snap.Cluster = target.RedactClusterName(connection.ClusterName, credentials)
		return snap, false, nil
	}
	client, err := newClient(connection.Config, credentials)
	if err != nil {
		return snapshot.Snapshot{}, false, err
	}
	snap.Cluster = target.RedactClusterName(connection.ClusterName, client.credentials)
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}

	ruleIDs := slices.Sorted(maps.Keys(rules))
	groups := make(map[string]groupDiscovery)
	wantScrapeJobs, wantLoggingConfig, wantLoggingForwarder := false, false, false
	wantMongoDBAuth := false

	wantConsulMonitorSecrets := false
	profilingKeys := map[string]bool{}
	for _, needs := range rules {
		for _, need := range needs {
			if need.Derived != nil {
				wantScrapeJobs = wantScrapeJobs || need.Resource == snapshot.ScrapeJobs
				wantMongoDBAuth = wantMongoDBAuth || need.Resource == snapshot.MongoDBAuth
				wantLoggingConfig = wantLoggingConfig || need.Resource == snapshot.LoggingConfig
				wantLoggingForwarder = wantLoggingForwarder || need.Resource == snapshot.LoggingForwarderConfig
				wantConsulMonitorSecrets = wantConsulMonitorSecrets || need.Resource == snapshot.ConsulMonitorSecrets
				if need.Resource == snapshot.ProfilingConfigs {
					for _, key := range need.Projection.Keys {
						profilingKeys[key] = true
					}
				}
				continue
			}
			group, _ := splitResource(need.Resource)
			groups[group] = groupDiscovery{}
		}
	}
	reachedAPI := false
	var authFailure string
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		discovery := client.discover(ctx, group)
		groups[group] = discovery
		if discovery.status == http.StatusUnauthorized {
			if authFailure == "" {
				authFailure = discovery.message
			}
		} else if discovery.status > 0 {
			reachedAPI = true
		}
	}

	perRule := make([][]snapshot.Need, 0, len(rules))
	for _, ruleID := range ruleIDs {
		for _, need := range rules[ruleID] {
			if need.Derived != nil {
				continue
			}
			group, resource := splitResource(need.Resource)
			api, served := groups[group].resources[resource]
			if need.Scope.Anchor != "" && served && !api.Namespaced {
				return snapshot.Snapshot{}, false, fmt.Errorf("rule %q anchors cluster-scoped resource %q to %q",
					ruleID, need.Resource, need.Scope.Anchor)
			}
		}
		perRule = append(perRule, rules[ruleID])
	}

	plan := snapshot.MergeNeeds(perRule...)
	keys := slices.Sorted(maps.Keys(plan))
	read := func(key, namespace string) snapshot.Read {
		group, resource := splitResource(key)
		discovery := groups[group]
		if discovery.outcome != snapshot.OK {
			return result(discovery.outcome, discovery.message)
		}
		if _, served := discovery.resources[resource]; !served {
			return result(snapshot.Unsupported, "")
		}
		segments := []string{group}
		if namespace != "" {
			segments = append(segments, "namespaces", namespace)
		}
		segments = append(segments, resource)
		return client.list(ctx, segments, key == "v1/secrets", pageSize, plan[key])
	}

	for _, key := range keys {
		if key != "v1/configmaps" && len(plan[key].Anchors) == 0 {
			snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: read(key, "")}
		}
	}
	if planned, found := plan["v1/configmaps"]; found {
		planned = planned.WithEnvironmentReferences(snap)
		plan["v1/configmaps"] = planned
		if len(planned.Anchors) == 0 {
			snap.Kubernetes["v1/configmaps"] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: read("v1/configmaps", "")}
		}
	}
	for _, key := range keys {
		planned := plan[key]
		entry := snap.Kubernetes[key]
		if entry.Cluster.Outcome == snapshot.Forbidden || entry.Cluster.Outcome == snapshot.Failed {
			planned.Anchors = planned.FallbackAnchors
		}
		if len(planned.Anchors) > 0 {
			reads := make(map[string]snapshot.Read)
			for _, namespace := range planned.Namespaces(snap) {
				reads[namespace] = read(key, namespace)
			}
			if entry.Scope == "" {
				entry.Scope = snapshot.Namespaces
			}
			entry.Namespaces = reads
			snap.Kubernetes[key] = entry
		}
	}
	if wantScrapeJobs {
		snap.Derived = map[string]snapshot.Read{
			snapshot.ScrapeJobs: ScrapeJobFacts(snap, func(namespace, name string) (int, []byte) {
				var secret struct {
					Data struct {
						Config []byte `json:"vmagent.yaml.gz"`
					} `json:"data"`
				}
				status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "secrets", name},
					nil, "application/json", &secret, maxSecretResponseBytes)
				if message != "" && status == http.StatusOK {
					return status, nil
				}
				return status, secret.Data.Config
			}),
		}
	}
	if wantMongoDBAuth {
		if snap.Derived == nil {
			snap.Derived = make(map[string]snapshot.Read)
		}
		snap.Derived[snapshot.MongoDBAuth] = MongoDBAuthFacts(snap, func(namespace, name string) (int, map[string]json.RawMessage) {
			var secret struct {
				Data map[string]json.RawMessage `json:"data"`
			}
			status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "secrets", name},
				nil, "application/json", &secret, maxSecretResponseBytes)
			if message != "" {
				return status, nil
			}
			if status == http.StatusOK && secret.Data == nil {
				return status, map[string]json.RawMessage{}
			}
			return status, secret.Data
		})
	}
	if wantLoggingConfig || wantLoggingForwarder {
		if snap.Derived == nil {
			snap.Derived = make(map[string]snapshot.Read)
		}
		read := func(namespace, name string, forwarder bool) (int, map[string][]byte) {
			if forwarder {
				var configMap struct {
					Data map[string]string `json:"data"`
				}
				status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "configmaps", name},
					nil, "application/json", &configMap, maxSecretResponseBytes)
				if status != http.StatusOK || message != "" {
					return status, nil
				}
				return status, loggingConfigMapFiles(configMap.Data)
			}
			var secret struct {
				Data map[string][]byte `json:"data"`
			}
			status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "secrets", name},
				nil, "application/json", &secret, maxSecretResponseBytes)
			if status != http.StatusOK || message != "" {
				return status, nil
			}
			return status, secret.Data
		}
		if wantLoggingConfig {
			snap.Derived[snapshot.LoggingConfig] = LoggingConfigFacts(snap, false, read)
		}
		if wantLoggingForwarder {
			snap.Derived[snapshot.LoggingForwarderConfig] = LoggingConfigFacts(snap, true, read)
		}
	}
	if len(profilingKeys) > 0 {
		if snap.Derived == nil {
			snap.Derived = make(map[string]snapshot.Read)
		}
		snap.Derived[snapshot.ProfilingConfigs] = ProfilingConfigFacts(snap, profilingKeys, func(namespace, name string) (int, map[string]string) {
			var config struct {
				Data map[string]string `json:"data"`
			}
			status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "configmaps", name},
				nil, "application/json", &config, maxSecretResponseBytes)
			if message != "" && status == http.StatusOK {
				return 0, nil
			}
			return status, config.Data
		})
	}
	if wantConsulMonitorSecrets {
		facts := ConsulMonitorSecretFacts(snap, func(namespace, name string) int {
			const accept = "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1"
			var metadata struct {
				APIVersion string `json:"apiVersion"`
				Kind       string `json:"kind"`
			}
			status, message := client.getJSON(ctx, []string{"api", "v1", "namespaces", namespace, "secrets", name},
				nil, accept, &metadata, maxSecretResponseBytes)
			if status == http.StatusOK && (message != "" || metadata.APIVersion != "meta.k8s.io/v1" ||
				metadata.Kind != "PartialObjectMetadata") {
				return 0
			}
			return status
		})
		if len(facts.Items) > 0 {
			if snap.Derived == nil {
				snap.Derived = make(map[string]snapshot.Read)
			}
			snap.Derived[snapshot.ConsulMonitorSecrets] = facts
		}
	}
	ctxErr := ctx.Err()
	deadlineReached = errors.Is(ctxErr, context.DeadlineExceeded) || client.rateLimitDeadline
	if logger != nil {
		if client.forbidden {
			logger.WarnContext(ctx, "Kubernetes denied reads (HTTP 403). Ask an administrator to review fleet-manager rbac and the collector's role bindings")
		}
		logger.DebugContext(ctx, "Kubernetes collection finished", "cluster", snap.Cluster,
			"resources", len(snap.Kubernetes), "interrupted", ctxErr != nil || deadlineReached)
	}
	if len(groups) > 0 && !reachedAPI {
		err := ErrDiscoveryUnavailable
		if authFailure != "" {
			err = fmt.Errorf("%w: %s", err, authFailure)
		}
		if ctxErr != nil {
			err = fmt.Errorf("%w: %w", err, ctxErr)
		}
		return snap, deadlineReached, err
	}
	return snap, deadlineReached, nil
}

type groupDiscovery struct {
	resources map[string]metav1.APIResource
	outcome   snapshot.Outcome
	message   string
	status    int
}

func (c *client) discover(ctx context.Context, group string) groupDiscovery {
	var list metav1.APIResourceList
	if ctx.Err() != nil {
		return groupDiscovery{outcome: snapshot.NotCollected}
	}
	status, message := c.get(ctx, []string{group}, nil, "application/json", &list)
	discovery := groupDiscovery{
		outcome: snapshot.Failed,
		message: message,
		status:  status,
	}
	switch status {
	case requestNotStarted:
		discovery.outcome = snapshot.NotCollected
	case http.StatusNotFound:
		discovery.outcome = snapshot.Unsupported
	case http.StatusOK:
		if message != "" {
			return discovery
		}
		_, version, _ := strings.Cut(group, "/")
		if list.GroupVersion != version {
			discovery.message = "discovery returned a different API group version"
			return discovery
		}
		discovery.resources = make(map[string]metav1.APIResource, len(list.APIResources))
		for _, resource := range list.APIResources {
			discovery.resources[resource.Name] = resource
		}
		discovery.outcome = snapshot.OK
	}
	return discovery
}

func splitResource(key string) (group, resource string) {
	split := strings.LastIndexByte(key, '/')
	group, resource = key[:split], key[split+1:]
	if group == "v1" {
		return "api/" + group, resource
	}
	return "apis/" + group, resource
}

func result(outcome snapshot.Outcome, message string) snapshot.Read {
	return snapshot.Read{Outcome: outcome, Items: []any{}, Error: message}
}
