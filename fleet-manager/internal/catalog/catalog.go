// Package catalog builds Fleet Manager catalogs from rule packs.
package catalog

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

type Catalog struct {
	SchemaVersion string   `json:"schemaVersion"`
	Catalog       Identity `json:"catalog"`
	Nodes         []Node   `json:"nodes"`
	Checks        []Check  `json:"checks"`
}

type Identity struct {
	ID   string `json:"id"`
	Date string `json:"date"`
}

type Node struct {
	ID        string  `json:"id" yaml:"id"`
	Parent    *string `json:"parent" yaml:"parent"`
	Name      string  `json:"name" yaml:"name"`
	Component *bool   `json:"component,omitempty" yaml:"component"`
	Draft     *bool   `json:"draft,omitempty" yaml:"draft"`
}

type Check struct {
	ID       string   `json:"id"`
	Node     string   `json:"node"`
	Title    string   `json:"title"`
	Scope    string   `json:"scope"`
	Presence *bool    `json:"presence,omitempty"`
	Draft    *bool    `json:"draft,omitempty"`
	Summary  Text     `json:"summary"`
	Steps    []Step   `json:"steps"`
	Values   []Value  `json:"values"`
	Limits   Text     `json:"limits"`
	Rule     Rule     `json:"rule"`
	Sources  []Source `json:"sources"`
}

type Step struct {
	Title   string `json:"title"`
	Command string `json:"command"`
	Shows   Text   `json:"shows"`
}

type Value struct {
	Value   string `json:"value"`
	Status  string `json:"status"`
	When    Text   `json:"when"`
	Meaning Text   `json:"meaning"`
}

type Rule struct {
	File   string `json:"file"`
	Source string `json:"source"`
}

type Source struct {
	Text string `json:"text" yaml:"text"`
	URL  string `json:"url" yaml:"url"`
}

var folderID = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)+$`)

// Build loads and validates the catalog from a filesystem rooted at rules/.
// The caller supplies the rule pack identity and its date in YYYY-MM-DD form.
func Build(files fs.FS, identity Identity) (*Catalog, error) {
	c := &Catalog{SchemaVersion: schema.Version, Catalog: identity, Checks: []Check{}, Nodes: []Node{}}
	nodes, err := readNodes(files)
	if err != nil {
		return nil, err
	}

	dirs, err := fs.ReadDir(files, "checks")
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		check, err := readCheck(files, dir.Name())
		if err != nil {
			return nil, err
		}
		c.Checks = append(c.Checks, check)
	}

	c.Nodes, err = selectNodes(nodes, c.Checks)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("encode catalog: %w", err)
	}
	if err := schema.ValidateCatalog(data); err != nil {
		return nil, fmt.Errorf("validate catalog: %w", err)
	}
	return c, nil
}

func readCheck(files fs.FS, name string) (Check, error) {
	dir := path.Join("checks", name)
	if !folderID.MatchString(name) {
		return Check{}, fmt.Errorf("%s: invalid check folder name", dir)
	}
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return Check{}, err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "since_") {
			return Check{}, fmt.Errorf("%s: rule variants are not supported yet", path.Join(dir, entry.Name()))
		}
	}

	description := path.Join(dir, "check.md")
	data, err := fs.ReadFile(files, description)
	if err != nil {
		return Check{}, err
	}
	check, err := parseDescription(description, data)
	if err != nil {
		return Check{}, err
	}
	check.ID = strings.ToUpper(strings.ReplaceAll(name, "_", "-"))
	rule := path.Join(dir, "rule.rego")
	source, err := fs.ReadFile(files, rule)
	if err != nil {
		return Check{}, err
	}
	check.Rule = Rule{File: rule, Source: string(source)}
	return check, nil
}

func selectNodes(nodes []Node, checks []Check) ([]Node, error) {
	byID := make(map[string]Node, len(nodes))
	parents := make(map[string]bool)
	for _, node := range nodes {
		if _, exists := byID[node.ID]; exists {
			return nil, fmt.Errorf("nodes.yaml: duplicate node %q", node.ID)
		}
		if node.Parent != nil {
			parent := *node.Parent
			if _, exists := byID[parent]; !exists {
				return nil, fmt.Errorf("nodes.yaml: parent %q must precede node %q", parent, node.ID)
			}
			segment, found := strings.CutPrefix(node.ID, parent+".")
			if !found || segment == "" || strings.Contains(segment, ".") {
				return nil, fmt.Errorf("nodes.yaml: node %q must extend parent %q by one segment", node.ID, parent)
			}
			parents[parent] = true
		}
		byID[node.ID] = node
	}
	keep := make(map[string]bool)
	for _, check := range checks {
		node, exists := byID[check.Node]
		if !exists {
			return nil, fmt.Errorf("%s: check %s names unknown node %q", path.Join(path.Dir(check.Rule.File), "check.md"), check.ID, check.Node)
		}
		if parents[node.ID] || strings.Count(node.ID, ".") < 2 {
			return nil, fmt.Errorf("%s: check %s must name a leaf below an area, got %q", path.Join(path.Dir(check.Rule.File), "check.md"), check.ID, node.ID)
		}
		for !keep[node.ID] {
			keep[node.ID] = true
			if node.Parent == nil {
				break
			}
			node = byID[*node.Parent]
		}
	}
	selected := []Node{}
	for _, node := range nodes {
		if keep[node.ID] {
			selected = append(selected, node)
		}
	}
	return selected, nil
}
