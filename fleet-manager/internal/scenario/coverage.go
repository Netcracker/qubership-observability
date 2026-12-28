package scenario

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const recordCommand = "go run ./tools/scenario -capture $FLEET_MANAGER_CAPTURES -all"

// CoverageErrors reports missing and stale declared scopes in the generated scenarios.
// Only a present list satisfies the requirement for a scope to be covered in at least one scenario.
func CoverageErrors(root string, rules map[string][]snapshot.Need) []error {
	names, err := Names(root)
	if err != nil {
		return []error{err}
	}
	scopes := declaredScopes(rules)
	checks := slices.Sorted(maps.Keys(rules))
	resourceChecks := make(map[string][]string)
	for _, check := range checks {
		for _, need := range rules[check] {
			if need.Derived != nil {
				continue
			}
			if ids := resourceChecks[need.Resource]; len(ids) == 0 || ids[len(ids)-1] != check {
				resourceChecks[need.Resource] = append(ids, check)
			}
		}
	}
	type checkResource struct{ check, resource string }
	covered := make(map[checkResource]bool)
	absences := make(map[checkResource]map[string]string)
	var failures []error
	for _, name := range names {
		dir := filepath.Join(root, name)
		versions, err := LoadVersions(dir)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		index, err := LoadNeeds(dir)
		if err != nil {
			failures = append(failures, fmt.Errorf("scenario %s: %w. Run %s", name, err, recordCommand))
		}
		for _, resource := range slices.Sorted(maps.Keys(index)) {
			entries := index[resource]
			if _, exists := scopes[resource]; !exists {
				recordedScopes := make([]string, 0, len(entries))
				for _, entry := range entries {
					recordedScopes = append(recordedScopes, entry.Scope)
				}
				if len(recordedScopes) == 0 {
					recordedScopes = append(recordedScopes, "no indexed scopes")
				}
				failures = append(failures, fmt.Errorf("scenario %s: stale resource %s (%s) is declared by no check. Run %s",
					name, resource, strings.Join(recordedScopes, ", "), recordCommand))
				continue
			}
			for _, entry := range entries {
				if !slices.ContainsFunc(scopes[resource], func(scope snapshot.Scope) bool { return scopeName(scope) == entry.Scope }) {
					failures = append(failures, fmt.Errorf("scenario %s: stale scope %s for %s, which is declared by checks %s. Run %s",
						name, entry.Scope, resource, strings.Join(resourceChecks[resource], ", "), recordCommand))
				}
			}
		}
		for _, check := range checks {
			for _, need := range rules[check] {
				if need.Derived != nil {
					continue
				}
				key := checkResource{check, need.Resource}
				absence, err := coverage(root, dir, index, need, versions)
				switch {
				case err != nil:
					failures = append(failures, fmt.Errorf("scenario %s: check %s lacks coverage for %s (%s): %w. Run %s",
						name, check, need.Resource, scopeName(need.Scope), err, recordCommand))
				case absence == "":
					covered[key] = true
				default:
					if absences[key] == nil {
						absences[key] = make(map[string]string)
					}
					absences[key][name] = absence
				}
			}
		}
	}
	for _, check := range checks {
		for _, need := range rules[check] {
			if need.Derived != nil {
				continue
			}
			key := checkResource{check, need.Resource}
			if !covered[key] {
				missing := make([]string, 0, len(names))
				for _, name := range names {
					reason := absences[key][name]
					if reason == "" {
						reason = "missing or invalid"
					}
					missing = append(missing, fmt.Sprintf("scenario %s (%s)", name, reason))
				}
				failures = append(failures, fmt.Errorf("no scenario covers check %s resource %s (%s): %s. Run %s",
					check, need.Resource, scopeName(need.Scope), strings.Join(missing, ", "), recordCommand))
			}
		}
	}
	return failures
}

func coverage(root, dir string, index Needs, need snapshot.Need, versions Versions) (absence string, err error) {
	for _, entry := range index[need.Resource] {
		if entry.Scope != scopeName(need.Scope) {
			continue
		}
		switch entry.Absent {
		case AbsentUncovered:
			if waives(versions.Uncovered, need.Resource) {
				return entry.Absent, nil
			}
		case AbsentOmitted:
			if slices.Contains(versions.OmitCRDs, crdName(need.Resource)) {
				return entry.Absent, nil
			}
		case AbsentNotServed:
			return entry.Absent, nil
		case AbsentAnchor:
			if slices.ContainsFunc(index[need.Scope.Anchor], func(anchor NeedRecord) bool {
				return anchor.Scope == string(snapshot.Cluster) && (anchor.Absent == AbsentNotServed ||
					(anchor.Absent == AbsentOmitted && slices.Contains(versions.OmitCRDs, crdName(need.Scope.Anchor))))
			}) {
				return entry.Absent, nil
			}
		case "":
			return "", verifyScope(root, dir, need, entry)
		}
		return "", fmt.Errorf("needs.json records an unaccounted absence %q", entry.Absent)
	}
	if waives(versions.Uncovered, need.Resource) {
		return AbsentUncovered, nil
	}
	return "", fmt.Errorf("needs.json has no entry for the declared scope")
}

func verifyScope(root, dir string, need snapshot.Need, entry NeedRecord) error {
	if entry.CaptureScope != snapshot.Cluster && (need.Scope.Anchor == "" || entry.CaptureScope != snapshot.Namespaces) {
		return fmt.Errorf("needs.json has invalid captureScope %q", entry.CaptureScope)
	}
	if entry.ObjectCount == nil || *entry.ObjectCount < 0 {
		return fmt.Errorf("needs.json requires a non-negative objectCount")
	}
	if entry.CRD == "" {
		return fmt.Errorf("needs.json has no crd field")
	}
	if entry.CRD != "built-in" {
		info, err := fs.Stat(os.DirFS(root), entry.CRD)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular CRD file", entry.CRD)
		}
	}

	list, err := readObjectList(dir, need.Resource)
	if err != nil {
		return err
	}
	count := len(list.Cluster.Items)
	if need.Scope.Anchor != "" {
		anchor, err := readObjectList(dir, need.Scope.Anchor)
		if err != nil {
			return err
		}
		snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{need.Resource: list, need.Scope.Anchor: anchor}}
		view := snapshot.View([]snapshot.Need{need}, snap)[need.Resource].(map[string]any)
		count = len(view["items"].([]any))
	}
	if count != *entry.ObjectCount {
		return fmt.Errorf("%s has %d objects in this scope, but needs.json objectCount is %d",
			ObjectFile(need.Resource), count, *entry.ObjectCount)
	}
	return nil
}

func readObjectList(dir, resource string) (snapshot.Entry, error) {
	path := filepath.Join(dir, "objects", ObjectFile(resource))
	body, err := os.ReadFile(path)
	if err != nil {
		return snapshot.Entry{}, err
	}
	if !json.Valid(body) {
		return snapshot.Entry{}, fmt.Errorf("%s: invalid JSON", path)
	}
	read := (response{file: path, body: body}).list()
	if read.Outcome != snapshot.OK {
		return snapshot.Entry{}, fmt.Errorf("%s", read.Error)
	}
	return snapshot.Entry{Scope: snapshot.Cluster, Cluster: read}, nil
}
