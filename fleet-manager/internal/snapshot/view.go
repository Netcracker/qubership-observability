package snapshot

import (
	"maps"
	"slices"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// PlannedRead describes how to list one resource. An empty Anchors slice calls for
// a cluster-wide list, with FallbackAnchors used if that list is forbidden or fails.
type PlannedRead struct {
	Anchors         []Scope
	FallbackAnchors []Scope
	projection      *fieldSelection
	environmentKeys []string
	environmentRefs map[configMapRef]map[string]bool
}

// MergeNeeds combines rules' needs by resource. One cluster-wide need
// takes precedence, with anchored needs retained for forbidden or failed lists.
// Fields and allowlists are combined unless one need requests the whole object.
// The collector checks each rule's declared scopes against discovery before merging.
func MergeNeeds(rules ...[]Need) map[string]PlannedRead {
	type mergedRead struct {
		read       PlannedRead
		projection *Projection
		whole      bool
		cluster    bool
	}
	merged := make(map[string]mergedRead)
	anchorLabels := make(map[string]bool)
	environment := make(map[string]bool)
	for _, needs := range rules {
		for _, need := range needs {
			if need.Derived != nil {
				continue
			}
			entry := merged[need.Resource]
			switch {
			case need.Scope.Anchor == "":
				entry.cluster = true
			case !slices.Contains(entry.read.Anchors, need.Scope):
				entry.read.Anchors = append(entry.read.Anchors, need.Scope)
			}
			if need.Scope.LabelSelector != "" {
				anchorLabels[need.Scope.Anchor] = true
			}
			if need.Projection == nil {
				entry.whole = true
			} else {
				if entry.projection == nil {
					entry.projection = &Projection{}
				}
				entry.projection.Fields = append(entry.projection.Fields, need.Projection.Fields...)
				entry.projection.Env = append(entry.projection.Env, need.Projection.Env...)
				entry.projection.Args = append(entry.projection.Args, need.Projection.Args...)
				if slices.Contains(environmentWorkloads, need.Resource) {
					for _, name := range need.Projection.Env {
						environment[name] = true
					}
				}
				entry.projection.Keys = append(entry.projection.Keys, need.Projection.Keys...)
			}
			merged[need.Resource] = entry
		}
	}
	plan := make(map[string]PlannedRead, len(merged))
	for resource, entry := range merged {
		if entry.cluster {
			entry.read.FallbackAnchors = entry.read.Anchors
			entry.read.Anchors = nil
		}
		if entry.whole {
			if root := configSelection(resource); len(root.children) > 0 {
				root.keep = true
				entry.read.projection = root
			}
		} else {
			entry.read.projection = compileProjection(resource, entry.projection, anchorLabels[resource])
			if resource == "v1/configmaps" {
				for _, key := range entry.projection.Keys {
					if environment[key] && !slices.Contains(entry.read.environmentKeys, key) {
						entry.read.environmentKeys = append(entry.read.environmentKeys, key)
					}
				}
			}
		}
		plan[resource] = entry.read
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
		value := map[string]any{"outcome": string(read.Outcome), "items": read.Items}
		if need.Derived != nil && read.Error != "" {
			value["error"] = read.Error
		}
		view[need.Resource] = value
	}
	return view
}

func viewRead(need Need, snap Snapshot) Read {
	if need.Derived != nil {
		return viewClusterRead(snap.Derived[need.Resource], nil)
	}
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
	case entry.Scope == Namespaces:
		return combineReads(entry.Namespaces, namespaces)
	case entry.Scope == Cluster:
		if entry.Namespaces != nil && (entry.Cluster.Outcome == Forbidden || entry.Cluster.Outcome == Failed) {
			return combineReads(entry.Namespaces, namespaces)
		}
		return viewClusterRead(entry.Cluster, namespaces)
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
