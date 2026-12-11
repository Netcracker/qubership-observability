package scenario

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func readCRDs(c capture) (map[string]map[string]any, error) {
	if c.crds.file == "" {
		return nil, fmt.Errorf("capture lacks customresourcedefinitions.json")
	}
	read := c.crds.list()
	if read.Error != "" {
		return nil, fmt.Errorf("%s", read.Error)
	}
	definitions := make(map[string]map[string]any)
	for _, item := range read.Items {
		crd, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: CRD is not a JSON object", c.crds.file)
		}
		name, _, _ := unstructured.NestedString(crd, "metadata", "name")
		group, _, _ := unstructured.NestedString(crd, "spec", "group")
		plural, _, _ := unstructured.NestedString(crd, "spec", "names", "plural")
		if !segment(name) || group == "" || plural == "" || name != plural+"."+group {
			return nil, fmt.Errorf("%s: invalid CRD identity %q (%s/%s)", c.crds.file, name, group, plural)
		}
		if _, exists := definitions[name]; exists {
			return nil, fmt.Errorf("%s: duplicate CRD %s", c.crds.file, name)
		}
		definitions[name] = crd
	}
	return definitions, nil
}

func crdName(resource string) string {
	gv, plural := splitResource(resource)
	group, _, grouped := strings.Cut(gv, "/")
	if !grouped {
		return ""
	}
	return plural + "." + group
}

func trimCRD(crd map[string]any, resource string) (serves bool) {
	gv, _ := splitResource(resource)
	_, version, _ := strings.Cut(gv, "/")
	spec, _ := crd["spec"].(map[string]any)
	versions, _ := spec["versions"].([]any)
	for _, item := range versions {
		fields, _ := item.(map[string]any)
		if fields["name"] == version && fields["served"] == true {
			serves = true
		}
		validation, _ := fields["schema"].(map[string]any)
		schema, _ := validation["openAPIV3Schema"].(map[string]any)
		stripDescriptions(schema)
	}
	return serves
}

func stripDescriptions(schema map[string]any) {
	if _, ok := schema["description"].(string); ok {
		delete(schema, "description")
	}
	for _, field := range []string{"properties", "patternProperties", "definitions", "dependencies"} {
		children, _ := schema[field].(map[string]any)
		for _, child := range children {
			nested, _ := child.(map[string]any)
			stripDescriptions(nested)
		}
	}
	for _, field := range []string{"items", "additionalItems", "additionalProperties", "not", "allOf", "anyOf", "oneOf"} {
		switch child := schema[field].(type) {
		case map[string]any:
			stripDescriptions(child)
		case []any:
			for _, entry := range child {
				nested, _ := entry.(map[string]any)
				stripDescriptions(nested)
			}
		}
	}
}
