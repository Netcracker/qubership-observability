// Package scenario records the Kubernetes objects needed to replay rule reads in envtest.
package scenario

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

type capture struct {
	reads     map[string]capturedLists
	discovery map[string]response
	crds      response
	issues    []error
}

type capturedLists struct {
	cluster    *snapshot.Read
	namespaces map[string]snapshot.Read
}

type response struct {
	file string
	body []byte
	err  error
}

type capturePath struct {
	discovery string
	resource  string
	namespace string
}

const crdResource = "apiextensions.k8s.io/v1/customresourcedefinitions"

func readCapture(dir string) (capture, error) {
	out := capture{reads: make(map[string]capturedLists), discovery: make(map[string]response)}
	files, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	for _, file := range files {
		path, err := parseCapturePath(file.Name())
		if err != nil || !file.Type().IsRegular() {
			return out, fmt.Errorf("unrecognized capture file %s", filepath.Join(dir, file.Name()))
		}
		r := response{file: filepath.Join(dir, file.Name())}
		r.body, r.err = os.ReadFile(r.file)
		if r.err != nil {
			return out, r.err
		}
		if !json.Valid(r.body) {
			r.err = fmt.Errorf("%s: response is not JSON", r.file)
			out.issues = append(out.issues, r.err)
		}
		switch {
		case path.discovery != "":
			out.discovery[path.discovery] = r
		default:
			read := r.list()
			lists := out.reads[path.resource]
			if path.namespace == "" {
				if lists.cluster != nil {
					return out, fmt.Errorf("%s: duplicate cluster-wide capture for %s", r.file, path.resource)
				}
				lists.cluster = &read
				if path.resource == crdResource {
					out.crds = r
				}
			} else {
				if lists.namespaces == nil {
					lists.namespaces = make(map[string]snapshot.Read)
				}
				lists.namespaces[path.namespace] = read
			}
			out.reads[path.resource] = lists
		}
	}
	return out, nil
}

func parseCapturePath(name string) (capturePath, error) {
	stem, ok := strings.CutSuffix(name, ".json")
	if !ok {
		return capturePath{}, fmt.Errorf("want a .json file")
	}
	switch stem {
	case "api", "apis", "version":
		return capturePath{discovery: stem}, nil
	case "customresourcedefinitions":
		return capturePath{resource: crdResource}, nil
	}

	parts := strings.Split(stem, "__")
	var groupVersion string
	switch {
	case len(parts) >= 2 && parts[0] == "api" && parts[1] == "v1":
		groupVersion, parts = parts[1], parts[2:]
	case len(parts) >= 3 && parts[0] == "apis" && len(validation.IsDNS1123Subdomain(parts[1])) == 0 &&
		len(validation.IsDNS1035Label(parts[2])) == 0:
		groupVersion, parts = strings.Join(parts[1:3], "/"), parts[3:]
	}
	switch {
	case groupVersion != "" && len(parts) == 0:
		return capturePath{discovery: groupVersion}, nil
	case groupVersion != "" && len(parts) == 1 && len(validation.IsDNS1035Label(parts[0])) == 0:
		return capturePath{resource: groupVersion + "/" + parts[0]}, nil
	case groupVersion != "" && len(parts) == 3 && parts[0] == "namespaces" &&
		len(validation.IsDNS1123Label(parts[1])) == 0 && len(validation.IsDNS1035Label(parts[2])) == 0:
		return capturePath{resource: groupVersion + "/" + parts[2], namespace: parts[1]}, nil
	default:
		return capturePath{}, fmt.Errorf("want a Kubernetes discovery or list path")
	}
}

func (r response) list() snapshot.Read {
	read := snapshot.Read{Outcome: snapshot.Failed, Items: []any{}}
	if r.err != nil {
		read.Error = r.err.Error()
		return read
	}
	var body struct {
		Kind     string          `json:"kind"`
		Code     int             `json:"code"`
		Metadata metav1.ListMeta `json:"metadata"`
		Items    []any           `json:"items"`
	}
	if err := decodeObjectJSON(r.body, &body); err != nil {
		read.Error = fmt.Sprintf("%s: decode list response: %s", r.file, err)
		return read
	}
	switch {
	case body.Kind == "Status":
		read.Error = fmt.Sprintf("%s: Kubernetes Status code %d", r.file, body.Code)
		switch body.Code {
		case 403:
			read.Outcome = snapshot.Forbidden
		case 404:
			read.Outcome = snapshot.Unsupported
		}
	case !strings.HasSuffix(body.Kind, "List") || body.Items == nil:
		read.Error = fmt.Sprintf("%s: response must be a Kubernetes list with an items array", r.file)
	case body.Metadata.Continue != "":
		read.Error = fmt.Sprintf("%s: list has a continue token", r.file)
	default:
		read.Outcome, read.Items = snapshot.OK, body.Items
	}
	return read
}

func decodeObjectJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func (c capture) resource(resource string) (metav1.APIResource, bool, error) {
	gv, name := splitResource(resource)
	if doc, ok := c.discovery[gv]; ok {
		var list metav1.APIResourceList
		if err := doc.decode(&list); err != nil {
			return metav1.APIResource{}, false, err
		}
		if list.Kind != "APIResourceList" || list.GroupVersion != gv || list.APIResources == nil {
			return metav1.APIResource{}, false, fmt.Errorf("%s: expected APIResourceList for %s", doc.file, gv)
		}
		for _, api := range list.APIResources {
			if api.Name == name {
				return api, true, nil
			}
		}
		return metav1.APIResource{}, false, nil
	}
	advertised, err := c.advertises(gv)
	if err == nil && advertised {
		err = fmt.Errorf("capture has no discovery document for %s", gv)
	}
	return metav1.APIResource{}, false, err
}

func (c capture) advertises(gv string) (bool, error) {
	if !strings.Contains(gv, "/") {
		doc := c.discovery["api"]
		var versions metav1.APIVersions
		if err := doc.decode(&versions); err != nil {
			return false, err
		}
		if versions.Kind != "APIVersions" || versions.Versions == nil {
			return false, fmt.Errorf("%s: expected APIVersions", doc.file)
		}
		for _, version := range versions.Versions {
			if version == gv {
				return true, nil
			}
		}
		return false, nil
	}
	doc := c.discovery["apis"]
	var groups metav1.APIGroupList
	if err := doc.decode(&groups); err != nil {
		return false, err
	}
	if groups.Kind != "APIGroupList" || groups.Groups == nil {
		return false, fmt.Errorf("%s: expected APIGroupList", doc.file)
	}
	for _, group := range groups.Groups {
		for _, version := range group.Versions {
			if version.GroupVersion == gv {
				return true, nil
			}
		}
	}
	return false, nil
}

func (r response) decode(target any) error {
	if r.err != nil {
		return r.err
	}
	if r.file == "" {
		return fmt.Errorf("capture lacks Kubernetes discovery")
	}
	if err := json.Unmarshal(r.body, target); err != nil {
		return fmt.Errorf("%s: decode discovery: %w", r.file, err)
	}
	return nil
}

func splitResource(resource string) (groupVersion, name string) {
	i := strings.LastIndexByte(resource, '/')
	return resource[:i], resource[i+1:]
}
