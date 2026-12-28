package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

type location struct {
	file string
	line int
}

func (l location) errorf(format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", l.file, l.line, fmt.Sprintf(format, args...))
}

func parseDescription(file string, data []byte) (Check, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	lines := bytes.SplitAfter(data, []byte("\n"))
	start := location{file, 1}
	if string(lines[0]) != "---\n" {
		return Check{}, start.errorf("expected YAML front matter opening delimiter")
	}
	end := 1
	for end < len(lines) && string(lines[end]) != "---\n" && string(lines[end]) != "---" {
		end++
	}
	if end == len(lines) {
		return Check{}, start.errorf("missing YAML front matter closing delimiter")
	}
	front := location{file, 2}
	check, err := readFrontMatter(front, bytes.Join(lines[1:end], nil))
	if err != nil {
		return Check{}, err
	}
	err = readBody(&check, location{file, end + 2}, bytes.Join(lines[end+1:], nil))
	return check, err
}

func readFrontMatter(loc location, data []byte) (Check, error) {
	root, err := readYAML(loc, data)
	if err != nil {
		return Check{}, err
	}
	fields, err := yamlFields(loc, root, "title node scope values sources", "presence draft")
	if err != nil {
		return Check{}, err
	}
	var raw struct {
		Title    string `yaml:"title"`
		Node     string `yaml:"node"`
		Scope    string `yaml:"scope"`
		Presence *bool  `yaml:"presence"`
		Draft    *bool  `yaml:"draft"`
	}
	if err := decodeFields(loc, root, fields, &raw, map[string]string{
		"title": "!!str", "node": "!!str", "scope": "!!str", "presence": "!!bool", "draft": "!!bool",
		"values": "!!seq", "sources": "!!seq",
	}); err != nil {
		return Check{}, err
	}
	if raw.Scope != "cluster" && raw.Scope != "service" && raw.Scope != "workload" {
		return Check{}, yamlLocation(loc, fields["scope"]).errorf("scope must be cluster, service, or workload, got %q", raw.Scope)
	}

	lines := strings.Split(string(data), "\n")
	values := make([]Value, 0, len(fields["values"].Content))
	seen := make(map[string]bool)
	for _, node := range fields["values"].Content {
		fields, err := yamlFields(loc, node, "value status when meaning", "")
		if err != nil {
			return Check{}, err
		}
		var raw struct{ Value, Status string }
		if err := decodeFields(loc, node, fields, &raw, map[string]string{
			"value": "!!str", "status": "!!str", "when": "!!str", "meaning": "!!str",
		}); err != nil {
			return Check{}, err
		}
		if seen[raw.Value] {
			return Check{}, yamlLocation(loc, fields["value"]).errorf("duplicate value %q", raw.Value)
		}
		seen[raw.Value] = true
		when, err := parseScalarText(loc, fields["when"], lines)
		if err != nil {
			return Check{}, err
		}
		meaning, err := parseScalarText(loc, fields["meaning"], lines)
		if err != nil {
			return Check{}, err
		}
		values = append(values, Value{Value: raw.Value, Status: raw.Status, When: when, Meaning: meaning})
	}
	sources := make([]Source, 0, len(fields["sources"].Content))
	for _, node := range fields["sources"].Content {
		fields, err := yamlFields(loc, node, "text url", "")
		if err != nil {
			return Check{}, err
		}
		var source Source
		if err := decodeFields(loc, node, fields, &source, map[string]string{"text": "!!str", "url": "!!str"}); err != nil {
			return Check{}, err
		}
		if !webURL(source.URL, true) {
			return Check{}, yamlLocation(loc, fields["url"]).errorf("expected an https source URL, got %q", source.URL)
		}
		sources = append(sources, source)
	}
	return Check{
		Title: raw.Title, Node: raw.Node, Scope: raw.Scope, Presence: raw.Presence, Draft: raw.Draft,
		Values: values, Sources: sources,
	}, nil
}

func parseScalarText(loc location, node *yaml.Node, lines []string) (Text, error) {
	header := yamlLocation(loc, node)
	positions := []scalarLine{{offset: 0, line: header.line}}
	if node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		positions = blockScalarLines(header.line, node.Value, lines[node.Line:])
	}
	md, root, err := parseMarkdown(header, []byte(node.Value), positions)
	if err != nil {
		return nil, err
	}
	return md.blocks(root.FirstChild(), nil, header)
}

type scalarLine struct {
	offset int
	line   int
}

// YAML block scalars preserve the text of each nonblank line. Align that text with
// the decoded value so folded spaces and stripped line breaks do not shift diagnostics.
func blockScalarLines(header int, value string, lines []string) []scalarLine {
	positions := []scalarLine{{offset: 0, line: header}}
	offset := 0
	for i, line := range lines {
		content := strings.TrimLeft(line, " \t")
		if content == "" {
			continue
		}
		remaining := strings.TrimLeft(value[offset:], " \t\n")
		if !strings.HasPrefix(remaining, content) {
			break
		}
		start := len(value) - len(remaining)
		// Include any preserved indentation on this decoded line.
		lineStart := start
		for lineStart > offset && (value[lineStart-1] == ' ' || value[lineStart-1] == '\t') {
			lineStart--
		}
		positions = append(positions, scalarLine{lineStart, header + i + 1})
		offset = start + len(content)
	}
	return positions
}

func readNodes(files fs.FS) ([]Node, error) {
	const filename = "nodes.yaml"
	data, err := fs.ReadFile(files, filename)
	if err != nil {
		return nil, err
	}
	loc := location{filename, 1}
	root, err := readYAML(loc, data)
	if err != nil {
		return nil, err
	}
	fields, err := yamlFields(loc, root, "nodes", "")
	if err != nil {
		return nil, err
	}
	list := fields["nodes"]
	if list.Kind != yaml.SequenceNode {
		return nil, yamlLocation(loc, list).errorf("nodes must be a sequence")
	}
	nodes := make([]Node, 0, len(list.Content))
	for _, item := range list.Content {
		fields, err := yamlFields(loc, item, "id parent name", "component draft")
		if err != nil {
			return nil, err
		}
		var node Node
		if err := decodeFields(loc, item, fields, &node, map[string]string{
			"id": "!!str", "parent": "!!str !!null", "name": "!!str", "component": "!!bool", "draft": "!!bool",
		}); err != nil {
			return nil, err
		}
		// The catalog leaves out a node no check names, so the catalog's validation never sees it.
		data, err := json.Marshal(node)
		if err != nil {
			return nil, fmt.Errorf("encode node %q: %w", node.ID, err)
		}
		if err := schema.ValidateNode(data); err != nil {
			return nil, yamlLocation(loc, item).errorf("node %q: %v", node.ID, err)
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func readYAML(loc location, data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, loc.errorf("decode YAML: %v", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, loc.errorf("expected one YAML document")
	}
	return doc.Content[0], nil
}

func yamlFields(loc location, mapping *yaml.Node, required, optional string) (map[string]*yaml.Node, error) {
	if mapping.Kind != yaml.MappingNode {
		return nil, yamlLocation(loc, mapping).errorf("expected a YAML mapping")
	}
	allowed := make(map[string]bool)
	for _, name := range strings.Fields(required + " " + optional) {
		allowed[name] = true
	}
	fields := make(map[string]*yaml.Node, len(mapping.Content)/2)
	for i := 0; i < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		if key.ShortTag() != "!!str" || !allowed[key.Value] {
			return nil, yamlLocation(loc, key).errorf("unknown field %q", key.Value)
		}
		if fields[key.Value] != nil {
			return nil, yamlLocation(loc, key).errorf("duplicate field %q", key.Value)
		}
		fields[key.Value] = mapping.Content[i+1]
	}
	for _, name := range strings.Fields(required) {
		if fields[name] == nil {
			return nil, yamlLocation(loc, mapping).errorf("missing field %q", name)
		}
	}
	return fields, nil
}

func decodeFields(loc location, mapping *yaml.Node, fields map[string]*yaml.Node, dst any, tags map[string]string) error {
	for i := 0; i < len(mapping.Content); i += 2 {
		name := mapping.Content[i].Value
		node := fields[name]
		if slices.Contains(strings.Fields(tags[name]), node.ShortTag()) {
			continue
		}
		return yamlLocation(loc, node).errorf("field %q must be %s, got %s",
			name, strings.TrimPrefix(tags[name], "!!"), strings.TrimPrefix(node.ShortTag(), "!!"))
	}
	if err := mapping.Decode(dst); err != nil {
		return yamlLocation(loc, mapping).errorf("decode YAML: %v", err)
	}
	return nil
}

func yamlLocation(loc location, node *yaml.Node) location {
	loc.line += node.Line - 1
	return loc
}
