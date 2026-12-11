// Package collect reads the Kubernetes resources declared by the rule pack.
package collect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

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
// Other discovery and list failures appear in the snapshot. An invalid client configuration
// or an anchored need on a served cluster-scoped resource returns an error with no snapshot.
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
	snap = snapshot.Snapshot{
		SnapshotVersion: snapshot.Version,
		Kubernetes:      make(map[string]snapshot.Entry),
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
	for _, needs := range rules {
		for _, need := range needs {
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
		return client.list(ctx, segments, key == "v1/secrets", pageSize)
	}

	for _, key := range keys {
		if len(plan[key].Anchors) == 0 {
			snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Cluster, Cluster: read(key, "")}
		}
	}
	for _, key := range keys {
		planned := plan[key]
		if len(planned.Anchors) > 0 {
			reads := make(map[string]snapshot.Read)
			for _, namespace := range planned.Namespaces(snap) {
				reads[namespace] = read(key, namespace)
			}
			snap.Kubernetes[key] = snapshot.Entry{Scope: snapshot.Namespaces, Namespaces: reads}
		}
	}
	ctxErr := ctx.Err()
	deadlineReached = errors.Is(ctxErr, context.DeadlineExceeded) || client.rateLimitDeadline
	if logger != nil {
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
