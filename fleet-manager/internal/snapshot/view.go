package snapshot

import (
	"maps"
	"slices"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// PlannedRead describes how to list one resource. An empty Anchors slice calls for
// one cluster-wide list. Otherwise the resource is listed once per namespace in the union.
type PlannedRead struct {
	Anchors []Scope
}

// MergeNeeds combines rules' needs by resource. One cluster-wide need
// takes precedence over any anchored needs for the same resource.
// The collector checks each rule's declared scopes against discovery before merging.
func MergeNeeds(rules ...[]Need) map[string]PlannedRead {
	plan := make(map[string]PlannedRead)
	for _, needs := range rules {
		for _, need := range needs {
			read, exists := plan[need.Resource]
			switch {
			case need.Scope.Anchor == "":
				plan[need.Resource] = PlannedRead{}
			case !exists || (len(read.Anchors) > 0 && !slices.Contains(read.Anchors, need.Scope)):
				read.Anchors = append(read.Anchors, need.Scope)
				plan[need.Resource] = read
			}
		}
	}
	return plan
}

// Namespaces returns the sorted union of namespaces selected by readable anchors.
// An unreadable anchor contributes no namespaces, so it cannot block other rules' reads.
func (p PlannedRead) Namespaces(snap Snapshot) []string {
	union := make(map[string]bool)
	for _, scope := range p.Anchors {
		namespaces, _ := anchorNamespaces(scope, snap)
		maps.Copy(union, namespaces)
	}
	return slices.Sorted(maps.Keys(union))
}

// View builds input.kubernetes for one rule from its validated needs. Items in the
// view are shared with the snapshot and must be treated as read-only.
// A read with outcome ok and nil items becomes failed with an empty array.
//
// For namespace reads, the outcome order from worst to best is failed, forbidden,
// unsupported, not_collected, ok. Failure to resolve an anchor gives not_collected.
func View(needs []Need, snap Snapshot) map[string]any {
	view := make(map[string]any, len(needs))
	for _, need := range needs {
		read := viewRead(need, snap)
		view[need.Resource] = map[string]any{"outcome": string(read.Outcome), "items": read.Items}
	}
	return view
}

func viewRead(need Need, snap Snapshot) Read {
	entry := snap.Kubernetes[need.Resource]
	if need.Scope.Anchor == "" {
		if entry.Scope == Cluster {
			return viewClusterRead(entry.Cluster, nil)
		}
		return emptyRead(NotCollected)
	}
	namespaces, readable := anchorNamespaces(need.Scope, snap)
	switch {
	case !readable:
		return emptyRead(NotCollected)
	case len(namespaces) == 0:
		return emptyRead(OK)
	case entry.Scope == Cluster:
		return viewClusterRead(entry.Cluster, namespaces)
	case entry.Scope == Namespaces:
		return combineReads(entry.Namespaces, namespaces)
	default:
		return emptyRead(NotCollected)
	}
}

func viewClusterRead(read Read, namespaces map[string]bool) Read {
	read.Outcome = readOutcome(read)
	if read.Items == nil {
		return emptyRead(read.Outcome)
	}
	if namespaces == nil {
		return read
	}
	filtered := emptyRead(read.Outcome)
	for _, item := range read.Items {
		if namespaces[itemNamespace(item)] {
			filtered.Items = append(filtered.Items, item)
		}
	}
	return filtered
}

func combineReads(reads map[string]Read, namespaces map[string]bool) Read {
	combined := emptyRead(OK)
	for _, namespace := range slices.Sorted(maps.Keys(namespaces)) {
		read := reads[namespace]
		outcome := readOutcome(read)
		if severity(outcome) > severity(combined.Outcome) {
			combined.Outcome = outcome
		}
		combined.Items = append(combined.Items, read.Items...)
	}
	if combined.Outcome != OK {
		return emptyRead(combined.Outcome)
	}
	return combined
}

func emptyRead(outcome Outcome) Read {
	return Read{Outcome: outcome, Items: []any{}}
}

func readOutcome(read Read) Outcome {
	switch read.Outcome {
	case "":
		return NotCollected
	case OK:
		if read.Items == nil {
			return Failed
		}
		return OK
	case Forbidden, Unsupported, Failed, NotCollected:
		return read.Outcome
	default:
		return Failed
	}
}

func severity(outcome Outcome) int {
	switch outcome {
	case Failed:
		return 4
	case Forbidden:
		return 3
	case Unsupported:
		return 2
	case NotCollected:
		return 1
	default:
		return 0
	}
}

func anchorNamespaces(scope Scope, snap Snapshot) (map[string]bool, bool) {
	entry := snap.Kubernetes[scope.Anchor]
	if entry.Scope != Cluster || readOutcome(entry.Cluster) != OK {
		return nil, false
	}
	selector, err := labels.Parse(scope.LabelSelector)
	if err != nil {
		return nil, false
	}
	namespaces := make(map[string]bool)
	for _, item := range entry.Cluster.Items {
		namespace := itemNamespace(item)
		if namespace == "" {
			continue
		}
		object, _ := item.(map[string]any)
		itemLabels, _, _ := unstructured.NestedStringMap(object, "metadata", "labels")
		if selector.Matches(labels.Set(itemLabels)) {
			namespaces[namespace] = true
		}
	}
	return namespaces, true
}

func itemNamespace(item any) string {
	object, _ := item.(map[string]any)
	namespace, _, _ := unstructured.NestedString(object, "metadata", "namespace")
	return namespace
}
