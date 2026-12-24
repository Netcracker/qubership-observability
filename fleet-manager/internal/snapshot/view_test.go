package snapshot_test

import (
	"reflect"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const (
	deployments = "apps/v1/deployments"
	services    = "v1/services"
	pods        = "v1/pods"
)

func TestMergeNeeds(t *testing.T) {
	deploymentScope := snapshot.Scope{Anchor: deployments}
	serviceScope := snapshot.Scope{Anchor: services}
	selectedDeployments := snapshot.Scope{Anchor: deployments, LabelSelector: "team=one"}
	for _, test := range []struct {
		name  string
		rules [][]snapshot.Need
		want  map[string]snapshot.PlannedRead
	}{
		{
			name:  "repeated cluster-wide need produces one list",
			rules: [][]snapshot.Need{{{Resource: pods}}, {{Resource: pods}}},
			want:  map[string]snapshot.PlannedRead{pods: {}},
		},
		{
			name: "cluster-wide need after an anchored need",
			rules: [][]snapshot.Need{
				{{Resource: deployments}, {Resource: pods, Scope: deploymentScope}},
				{{Resource: pods}},
			},
			want: map[string]snapshot.PlannedRead{deployments: {}, pods: {FallbackAnchors: []snapshot.Scope{deploymentScope}}},
		},
		{
			name: "cluster-wide need before an anchored need",
			rules: [][]snapshot.Need{
				{{Resource: pods}},
				{{Resource: deployments}, {Resource: pods, Scope: deploymentScope}},
			},
			want: map[string]snapshot.PlannedRead{deployments: {}, pods: {FallbackAnchors: []snapshot.Scope{deploymentScope}}},
		},
		{
			name: "distinct anchor scopes each contribute once",
			rules: [][]snapshot.Need{
				{{Resource: deployments}, {Resource: pods, Scope: deploymentScope}},
				{{Resource: services}, {Resource: pods, Scope: serviceScope}},
				{{Resource: deployments}, {Resource: pods, Scope: selectedDeployments}},
				{{Resource: deployments}, {Resource: pods, Scope: deploymentScope}},
			},
			want: map[string]snapshot.PlannedRead{
				deployments: {},
				services:    {},
				pods:        {Anchors: []snapshot.Scope{deploymentScope, serviceScope, selectedDeployments}},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := snapshot.MergeNeeds(test.rules...)
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("MergeNeeds(%+v) = %+v, want %+v", test.rules, got, test.want)
			}
		})
	}
}

func TestPlannedReadNamespaces(t *testing.T) {
	deploymentsRead := clusterRead(snapshot.OK,
		object("monitoring", "operator", "observability"),
		object("logging", "collector", "observability"),
		object("app", "application", "product"),
	)
	scope := snapshot.Scope{Anchor: deployments, LabelSelector: "team=observability"}
	plan := snapshot.PlannedRead{Anchors: []snapshot.Scope{scope, {Anchor: services}}}
	for _, test := range []struct {
		name string
		read snapshot.Entry
		want []string
	}{
		{"overlap and disjoint namespaces", clusterRead(snapshot.OK, object("monitoring", "api", ""), object("ops", "api", "")),
			[]string{"logging", "monitoring", "ops"}},
		{"one anchor denied", clusterRead(snapshot.Forbidden), []string{"logging", "monitoring"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{deployments: deploymentsRead, services: test.read}}
			if got := plan.Namespaces(snap); !reflect.DeepEqual(got, test.want) {
				t.Errorf("%+v.Namespaces(%+v) = %v, want %v", plan, snap.Kubernetes, got, test.want)
			}
		})
	}
}

func TestView(t *testing.T) {
	monitor := object("monitoring", "operator", "observability")
	logger := object("logging", "collector", "observability")
	otherAnchor := object("app", "application", "product")
	monitorPod := object("monitoring", "monitor", "")
	logPod := object("logging", "logger", "")
	otherPod := object("app", "app", "")
	unscopedPod := object("", "unscoped", "")
	all := clusterRead(snapshot.OK, monitorPod, logPod, otherPod, unscopedPod)
	anchor := clusterRead(snapshot.OK, monitor, logger)
	anchored := snapshot.Scope{Anchor: deployments}
	selected := snapshot.Scope{Anchor: deployments, LabelSelector: "team=observability"}

	for _, test := range []struct {
		name    string
		scope   snapshot.Scope
		anchor  snapshot.Entry
		target  snapshot.Entry
		outcome string
		items   []any
	}{
		{"cluster-wide view keeps all items", snapshot.Scope{}, anchor, all, "ok", []any{monitorPod, logPod, otherPod, unscopedPod}},
		{"cluster-wide error outcome is preserved", snapshot.Scope{}, anchor, clusterRead(snapshot.Forbidden), "forbidden", []any{}},
		{"cluster-wide empty list", snapshot.Scope{}, anchor, clusterRead(snapshot.OK), "ok", []any{}},
		{"cluster-wide successful read without items", snapshot.Scope{}, anchor,
			snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}}, "failed", []any{}},
		{"cluster-wide view requires a cluster entry", snapshot.Scope{}, anchor,
			namespaceReads(map[string]snapshot.Read{"monitoring": {Outcome: snapshot.OK}}), "not_collected", []any{}},
		{"anchored cluster entry filters namespaces", anchored, anchor, all, "ok", []any{monitorPod, logPod}},
		{"anchored cluster entry preserves outcome", anchored, anchor, clusterRead(snapshot.Unsupported), "unsupported", []any{}},
		{"anchored cluster entry without items", anchored, anchor,
			snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}}, "failed", []any{}},
		{"selector filters anchor objects", selected, clusterRead(snapshot.OK, monitor, otherAnchor), all, "ok", []any{monitorPod}},
		{"empty anchor needs no target entry", anchored, clusterRead(snapshot.OK), snapshot.Entry{}, "ok", []any{}},
		{"empty anchor overrides unavailable target", anchored, clusterRead(snapshot.OK), clusterRead(snapshot.Failed), "ok", []any{}},
		{"anchor objects with no namespace add no scope", anchored, clusterRead(snapshot.OK, unscopedPod), all, "ok", []any{}},
		{"unreadable anchor masks readable target", anchored, clusterRead(snapshot.Forbidden, monitor), all, "not_collected", []any{}},
		{"missing anchor masks readable target", anchored, snapshot.Entry{}, all, "not_collected", []any{}},
		{"namespaced anchor is unreadable", anchored, namespaceReads(map[string]snapshot.Read{
			"monitoring": {Outcome: snapshot.OK, Items: []any{monitor}},
		}), all, "not_collected", []any{}},
		{"invalid in-memory selector is unreadable", snapshot.Scope{Anchor: deployments, LabelSelector: "team in ("},
			anchor, all, "not_collected", []any{}},
		{"missing anchored target", anchored, anchor, snapshot.Entry{}, "not_collected", []any{}},
		{"unknown read outcome fails", anchored, anchor, clusterRead(snapshot.Outcome("incomplete")), "failed", []any{}},
		{"all scoped namespaces are readable", anchored, clusterRead(snapshot.OK, monitor, monitor, logger),
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{monitorPod}},
				"logging":    {Outcome: snapshot.OK, Items: []any{logPod}},
			}), "ok", []any{logPod, monitorPod}},
		{"denied namespace outside this rule's scope", anchored, clusterRead(snapshot.OK, monitor),
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{monitorPod}},
				"logging":    {Outcome: snapshot.Forbidden, Error: "forbidden to list Pods in logging"},
			}), "ok", []any{monitorPod}},
		{"denied namespace in this rule's scope", anchored, anchor,
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{monitorPod}},
				"logging":    {Outcome: snapshot.Forbidden, Error: "forbidden to list Pods in logging"},
			}), "forbidden", []any{}},
		{"missing namespace read discards successful items", anchored, anchor,
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{monitorPod}},
			}), "not_collected", []any{}},
		{"namespace read without items discards successful items", anchored, anchor,
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{monitorPod}},
				"logging":    {Outcome: snapshot.OK},
			}), "failed", []any{}},
		{"namespace reads with empty arrays are successful", anchored, anchor,
			namespaceReads(map[string]snapshot.Read{
				"monitoring": {Outcome: snapshot.OK, Items: []any{}},
				"logging":    {Outcome: snapshot.OK, Items: []any{}},
			}), "ok", []any{}},
		{"failed outranks forbidden", anchored, anchor, namespaceOutcomes(snapshot.Forbidden, snapshot.Failed), "failed", []any{}},
		{"forbidden outranks unsupported", anchored, anchor, namespaceOutcomes(snapshot.Forbidden, snapshot.Unsupported), "forbidden", []any{}},
		{"unsupported outranks not collected", anchored, anchor, namespaceOutcomes(snapshot.NotCollected, snapshot.Unsupported), "unsupported", []any{}},
		{"not collected outranks ok", anchored, anchor, namespaceOutcomes(snapshot.NotCollected, snapshot.OK), "not_collected", []any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := map[string]snapshot.Entry{services: all}
			if test.anchor.Scope != "" {
				data[deployments] = test.anchor
			}
			if test.target.Scope != "" {
				test.target.Cluster.Error = "collector diagnostics"
				data[pods] = test.target
			}
			needs := []snapshot.Need{{Resource: pods, Scope: test.scope}}
			want := map[string]any{pods: map[string]any{"outcome": test.outcome, "items": test.items}}
			if test.scope.Anchor != "" {
				needs = append(needs, snapshot.Need{Resource: deployments})
				anchorItems := test.anchor.Cluster.Items
				if anchorItems == nil {
					anchorItems = []any{}
				}
				anchorOutcome := string(test.anchor.Cluster.Outcome)
				if anchorOutcome == "" {
					anchorOutcome = "not_collected"
				}
				want[deployments] = map[string]any{"outcome": anchorOutcome, "items": anchorItems}
			}
			got := snapshot.View(needs, snapshot.Snapshot{Kubernetes: data})
			if !reflect.DeepEqual(got, want) {
				t.Errorf("View(%+v, %+v) = %v, want %v", needs, data, got, want)
			}
		})
	}
}

func TestViewWithIncompleteAnchor(t *testing.T) {
	needs := []snapshot.Need{{Resource: deployments}, {Resource: pods, Scope: snapshot.Scope{Anchor: deployments}}}
	snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		deployments: {Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: snapshot.OK}},
		pods:        clusterRead(snapshot.OK, object("monitoring", "operator", "")),
	}}
	want := map[string]any{
		deployments: map[string]any{"outcome": "failed", "items": []any{}},
		pods:        map[string]any{"outcome": "not_collected", "items": []any{}},
	}
	if got := snapshot.View(needs, snap); !reflect.DeepEqual(got, want) {
		t.Errorf("View(%+v, %+v) = %v, want %v", needs, snap.Kubernetes, got, want)
	}
}

func clusterRead(outcome snapshot.Outcome, items ...any) snapshot.Entry {
	if items == nil {
		items = []any{}
	}
	return snapshot.Entry{Scope: snapshot.Cluster, Cluster: snapshot.Read{Outcome: outcome, Items: items}}
}

func namespaceReads(reads map[string]snapshot.Read) snapshot.Entry {
	return snapshot.Entry{Scope: snapshot.Namespaces, Namespaces: reads}
}

func namespaceOutcomes(logging, monitoring snapshot.Outcome) snapshot.Entry {
	return namespaceReads(map[string]snapshot.Read{
		"logging":    {Outcome: logging, Items: []any{}},
		"monitoring": {Outcome: monitoring, Items: []any{}},
	})
}

func object(namespace, name, team string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{
			"namespace": namespace,
			"name":      name,
			"labels":    map[string]any{"team": team},
		},
	}
}
