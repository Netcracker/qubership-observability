package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

// Input is one validated cluster result and its source file. Use [Load] to obtain inputs.
type Input struct {
	path        string
	name        string
	contextName string
	doc         clusterResult
}

// Path returns the source file of this result, including files found in a directory.
func (i Input) Path() string { return i.path }

// Load reads schema-valid cluster results from files and directories in argument order.
// It reads only regular .json files directly in each directory, in filename order.
func Load(paths ...string) ([]Input, error) {
	var inputs []Input
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			inputs, err = loadDirectory(inputs, path)
		} else if info.Mode().IsRegular() {
			inputs, err = appendFile(inputs, path)
		} else {
			err = fmt.Errorf("read cluster result %q: expected a regular file or directory", path)
		}
		if err != nil {
			return nil, err
		}
	}
	return inputs, nil
}

func loadDirectory(inputs []Input, dir string) ([]Input, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		inputs, err = appendFile(inputs, filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
	}
	return inputs, nil
}

func appendFile(inputs []Input, path string) ([]Input, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	input, err := decodeInput(path, data)
	if err != nil {
		return nil, err
	}
	return append(inputs, input), nil
}

func decodeInput(path string, data []byte) (Input, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Input{}, fmt.Errorf("read schemaVersion in %q: %w", path, err)
	}
	version := fields["schemaVersion"]
	var got string
	if err := json.Unmarshal(version, &got); err != nil || got != schema.Version {
		if len(version) == 0 {
			version = json.RawMessage("missing")
		}
		return Input{}, fmt.Errorf("cluster result %q has schemaVersion %s, expected %q", path, version, schema.Version)
	}
	if err := schema.ValidateClusterResult(data); err != nil {
		return Input{}, fmt.Errorf("validate cluster result %q: %w", path, err)
	}

	input := Input{path: path}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&input.doc); err != nil {
		return Input{}, fmt.Errorf("decode cluster result %q: %w", path, err)
	}
	var cluster struct {
		Name    string
		Context string
	}
	if err := json.Unmarshal(input.doc.Cluster, &cluster); err != nil {
		return Input{}, fmt.Errorf("decode cluster name in %q: %w", path, err)
	}
	input.name = cluster.Name
	input.contextName = cluster.Context
	return input, nil
}
