package scenario

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

// Names lists the scenario directories under root, which also holds the shared crds directory.
func Names(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "crds" {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s: no scenario directories", root)
	}
	return names, nil
}

// Regenerate reads and validates the requested scenarios before replacing their generated files.
// An empty name regenerates every scenario and prunes unused files from the shared CRD sets.
// Regenerating one scenario requires its CRDs to agree with the existing definitions in the shared set.
// The returned diagnostics report malformed capture bodies, including bodies for unused reads.
func Regenerate(root, captureRoot, name string, rules map[string][]snapshot.Need) ([]error, error) {
	var names []string
	if name == "" {
		var err error
		names, err = Names(root)
		if err != nil {
			return nil, err
		}
	} else {
		if !segment(name) || name == "crds" {
			return nil, fmt.Errorf("invalid scenario directory name %q", name)
		}
		names = []string{name}
	}
	objectSets := make(map[string]map[string][]byte)
	sharedSets := make(map[string]map[string][]byte)
	manifests := make(map[string][]byte)
	var issues []error
	var failures []error
	for _, dir := range names {
		scenarioDir := filepath.Join(root, dir)
		versions, err := LoadVersions(scenarioDir)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		c, err := loadSource(captureRoot, versions.Source)
		issues = append(issues, c.issues...)
		if err == nil {
			err = prepare(scenarioDir, c, versions, rules, objectSets, sharedSets, manifests)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("scenario %s: %w", dir, err))
		}
	}
	if len(failures) != 0 {
		return issues, errors.Join(failures...)
	}
	if name != "" {
		if err := verifySharedCRDs(root, sharedSets); err != nil {
			return issues, fmt.Errorf("scenario %s: %w", name, err)
		}
	}

	for _, set := range slices.Sorted(maps.Keys(sharedSets)) {
		path := filepath.Join(root, "crds", set)
		if err := writeSet(path, sharedSets[set], name == ""); err != nil {
			return issues, err
		}
	}
	if name == "" {
		if err := pruneUnusedCRDSets(filepath.Join(root, "crds"), sharedSets); err != nil {
			return issues, err
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(objectSets)) {
		if err := writeSet(filepath.Join(dir, "objects"), objectSets[dir], true); err != nil {
			return issues, err
		}
		if err := replaceFile(filepath.Join(dir, "needs.json"), manifests[dir]); err != nil {
			return issues, err
		}
	}
	return issues, nil
}

func loadSource(root string, source Source) (capture, error) {
	c, err := readCapture(filepath.Join(root, source.Capture))
	if err != nil || source.CRDs == "" || source.CRDs == source.Capture {
		return c, err
	}
	shared, err := readCapture(filepath.Join(root, source.CRDs))
	c.issues = append(c.issues, shared.issues...)
	if err != nil {
		return c, err
	}
	for key, doc := range shared.discovery {
		if _, exists := c.discovery[key]; !exists {
			c.discovery[key] = doc
		}
	}
	c.crds = shared.crds
	return c, nil
}

func prepare(dir string, c capture, versions Versions, rules map[string][]snapshot.Need, objectSets, sharedSets map[string]map[string][]byte, manifests map[string][]byte) error {
	out, err := record(c, versions, rules)
	if err != nil {
		return err
	}
	manifest, err := json.MarshalIndent(out.needs, "", "  ")
	if err != nil {
		return fmt.Errorf("encode needs.json: %w", err)
	}
	manifests[dir] = append(manifest, '\n')
	objects := make(map[string][]byte)
	for resource, items := range out.objects {
		list := map[string]any{"apiVersion": "v1", "items": items, "kind": "List"}
		body, err := json.MarshalIndent(list, "", "  ")
		if err != nil {
			return fmt.Errorf("encode list for %s: %w", resource, err)
		}
		objects[ObjectFile(resource)] = append(body, '\n')
	}
	objectSets[dir] = objects
	shared := sharedSets[versions.CRDs]
	if shared == nil {
		shared = make(map[string][]byte)
		sharedSets[versions.CRDs] = shared
	}
	for name, crd := range out.crds {
		body, err := json.Marshal(crd)
		if err != nil {
			return fmt.Errorf("encode %s: %w", name, err)
		}
		body = append(body, '\n')
		if earlier, exists := shared[name]; exists && !bytes.Equal(earlier, body) {
			return fmt.Errorf("CRD %s differs between sources using set %s", name, versions.CRDs)
		}
		shared[name] = body
	}
	return nil
}

func verifySharedCRDs(root string, sets map[string]map[string][]byte) error {
	for _, set := range slices.Sorted(maps.Keys(sets)) {
		for _, file := range slices.Sorted(maps.Keys(sets[set])) {
			path := filepath.Join(root, "crds", set, file)
			old, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if bytes.Equal(old, sets[set][file]) {
				continue
			}
			if err := compareSharedCRD(path, old, sets[set][file]); err != nil {
				return err
			}
		}
	}
	return nil
}

func compareSharedCRD(path string, old, next []byte) error {
	var definition map[string]any
	if !json.Valid(old) || decodeObjectJSON(old, &definition) != nil || definition == nil {
		return fmt.Errorf("invalid shared CRD %s. Run %s", path, recordCommand)
	}
	cleaned, err := json.Marshal(stripObject(definition))
	if err != nil {
		return fmt.Errorf("encode shared CRD %s: %w", path, err)
	}
	if !bytes.Equal(cleaned, bytes.TrimSpace(next)) {
		return fmt.Errorf("recorded CRD differs from shared CRD %s. Run %s", path, recordCommand)
	}
	return nil
}

func writeSet(dir string, data map[string][]byte, prune bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(data)) {
		if err := replaceFile(filepath.Join(dir, file), data[file]); err != nil {
			return err
		}
	}
	if !prune {
		return nil
	}
	existing, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range existing {
		if _, keep := data[entry.Name()]; !keep && strings.HasSuffix(entry.Name(), ".json") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func pruneUnusedCRDSets(root string, sets map[string]map[string][]byte) error {
	dirs, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range dirs {
		if _, current := sets[entry.Name()]; entry.IsDir() && !current {
			if err := writeSet(filepath.Join(root, entry.Name()), nil, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func replaceFile(path string, body []byte) error {
	old, err := os.ReadFile(path)
	if err == nil && bytes.Equal(old, body) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".scenario-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.Write(body)
	chmodErr := file.Chmod(0o644)
	if err := errors.Join(writeErr, chmodErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
