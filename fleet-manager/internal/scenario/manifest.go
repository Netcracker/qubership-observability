package scenario

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/open-policy-agent/opa/v1/ast"
	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Versions describes a scenario's source, component versions, and replay settings.
type Versions struct {
	Source     Source            `yaml:"source"`
	Kubernetes string            `yaml:"kubernetes"`
	Components map[string]string `yaml:"components"`
	CRDs       string            `yaml:"crds"`
	OmitCRDs   []string          `yaml:"omitCRDs"`
	Identity   Identity          `yaml:"identity"`
	Edits      []Edit            `yaml:"edits"`
	Uncovered  []Waiver          `yaml:"uncovered"`
}

// Source identifies the recording directories within the capture root and the archive they came from.
type Source struct {
	Capture       string `yaml:"capture"`
	CRDs          string `yaml:"crds"`
	ArchiveSHA256 string `yaml:"archiveSHA256"`
}

// Identity lists the resource keys an impersonated collector cannot read.
type Identity struct {
	Deny []string `yaml:"deny"`
}

// Edit applies an RFC 6902 patch to one object before selecting anchor namespaces.
type Edit struct {
	Object ObjectRef `yaml:"object"`
	Patch  yaml.Node `yaml:"patch"`
	Reason string    `yaml:"reason"`
}

// ObjectRef identifies an object within one captured resource.
type ObjectRef struct {
	Resource  string `yaml:"resource"`
	Namespace string `yaml:"namespace"`
	Name      string `yaml:"name"`
}

// Waiver records why a scenario cannot cover a resource that another scenario must cover.
type Waiver struct {
	Resource string `yaml:"resource"`
	Reason   string `yaml:"reason"`
}

// LoadVersions reads and validates the hand-written versions.yaml in dir.
func LoadVersions(dir string) (Versions, error) {
	file := filepath.Join(dir, "versions.yaml")
	f, err := os.Open(file)
	if err != nil {
		return Versions{}, err
	}
	defer func() { _ = f.Close() }()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	var versions Versions
	if err := decoder.Decode(&versions); err != nil {
		return Versions{}, fmt.Errorf("%s: %w", file, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return Versions{}, fmt.Errorf("%s: expected one YAML document", file)
	}
	if err := versions.validate(); err != nil {
		return Versions{}, fmt.Errorf("%s: %w", file, err)
	}
	return versions, nil
}

func (v Versions) validate() error {
	sha, err := hex.DecodeString(v.Source.ArchiveSHA256)
	if err != nil || len(sha) != 32 {
		return fmt.Errorf("source.archiveSHA256 must contain 64 hexadecimal digits")
	}
	if !segment(v.Source.Capture) || !segment(v.CRDs) || (v.Source.CRDs != "" && !segment(v.Source.CRDs)) {
		return fmt.Errorf("source.capture, crds and optional source.crds must be directory names within their respective roots")
	}
	if strings.TrimSpace(v.Kubernetes) == "" {
		return fmt.Errorf("kubernetes version is required")
	}
	for _, name := range v.OmitCRDs {
		if !segment(name) {
			return fmt.Errorf("invalid omitCRDs name %q", name)
		}
	}
	for _, waiver := range v.Uncovered {
		if waiver.Resource == "" || strings.TrimSpace(waiver.Reason) == "" {
			return fmt.Errorf("uncovered entry for %q requires a resource and a reason", waiver.Resource)
		}
	}
	for _, edit := range v.Edits {
		if edit.Object.Resource == "" || edit.Object.Name == "" || strings.TrimSpace(edit.Reason) == "" || edit.Patch.Kind != yaml.SequenceNode {
			return fmt.Errorf("edit for %v requires a resource, name, reason and JSON patch array", edit.Object)
		}
	}
	return nil
}

func segment(name string) bool {
	return len(validation.IsDNS1123Subdomain(name)) == 0
}

const (
	AbsentOmitted   = "omitted"
	AbsentNotServed = "not served by the recorded cluster"
	AbsentUncovered = "uncovered"
	AbsentAnchor    = "anchor unavailable"
)

// Needs indexes exported lists and intentional absences by resource key and rule scope.
type Needs map[string][]NeedRecord

// NeedRecord describes one declared scope and the objects it can read in the scenario.
// A zero ObjectCount is an empty list. An absent scope has no ObjectCount.
type NeedRecord struct {
	Absent       string              `json:"absent,omitempty"`
	CaptureScope snapshot.EntryScope `json:"captureScope,omitempty"`
	CRD          string              `json:"crd,omitempty"`
	ObjectCount  *int                `json:"objectCount,omitempty"`
	Scope        string              `json:"scope"`
}

// LoadNeeds reads the generated needs.json in dir.
func LoadNeeds(dir string) (Needs, error) {
	file := filepath.Join(dir, "needs.json")
	body, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var needs Needs
	if err := json.Unmarshal(body, &needs); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return needs, nil
}

// RuleNeeds reads the shipped needs annotations from a rule pack filesystem by check ID.
func RuleNeeds(pack fs.FS) (map[string][]snapshot.Need, error) {
	paths, err := fs.Glob(pack, "checks/*/rule.rego")
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("rule pack has no checks/*/rule.rego files")
	}
	out := make(map[string][]snapshot.Need, len(paths))
	for _, path := range paths {
		body, err := fs.ReadFile(pack, path)
		if err != nil {
			return nil, err
		}
		module, err := ast.ParseModuleWithOpts(path, string(body), ast.ParserOptions{ProcessAnnotation: true})
		if err != nil {
			return nil, err
		}
		id := strings.ToUpper(strings.ReplaceAll(strings.Split(path, "/")[1], "_", "-"))
		needs, err := snapshot.ParseNeeds(module)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		out[id] = needs
	}
	return out, nil
}

func scopeName(scope snapshot.Scope) string {
	switch {
	case scope.Anchor == "":
		return string(snapshot.Cluster)
	case scope.LabelSelector == "":
		return "anchor:" + scope.Anchor
	default:
		return "anchor:" + scope.Anchor + "?labelSelector=" + scope.LabelSelector
	}
}

// ObjectFile returns the list filename for a resource, using an empty group for core API resources.
func ObjectFile(resource string) string {
	name := strings.ReplaceAll(resource, "/", "_")
	if strings.Count(resource, "/") == 1 {
		name = "_" + name
	}
	return name + ".json"
}
