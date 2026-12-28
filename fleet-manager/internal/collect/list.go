package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const metadataListAccept = "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1"

type listPage struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Continue        string `json:"continue"`
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
	Items json.RawMessage `json:"items"`
}

func (c *client) list(ctx context.Context, segments []string, metadataOnly bool, pageSize int64) snapshot.Read {
	read := result(snapshot.OK, "")
	query := url.Values{"limit": {strconv.FormatInt(pageSize, 10)}}
	accept := "application/json"
	if metadataOnly {
		accept = metadataListAccept
	}
	restarted := false
	var resourceVersion string
	seenTokens := make(map[string]bool)
	for {
		var page listPage
		status, message := c.get(ctx, segments, query, accept, &page)
		continued := query.Has("continue")
		if status == http.StatusGone && continued && !restarted {
			restarted = true
			query.Del("continue")
			clear(seenTokens)
			resourceVersion = ""
			read = result(snapshot.OK, "")
			continue
		}
		if status != http.StatusOK || message != "" {
			outcome := snapshot.Failed
			if !continued && !restarted {
				switch status {
				case requestNotStarted:
					outcome = snapshot.NotCollected
				case http.StatusForbidden:
					outcome = snapshot.Forbidden
				case http.StatusNotFound:
					outcome = snapshot.Unsupported
				}
			}
			if message == "" && outcome == snapshot.Failed {
				message = "Kubernetes list interrupted before the remaining pages could be read"
			}
			return result(outcome, message)
		}

		if metadataOnly && (page.APIVersion != "meta.k8s.io/v1" || page.Kind != "PartialObjectMetadataList") {
			return result(snapshot.Failed, "Kubernetes API did not return a metadata-only list for Secrets")
		}
		if version := page.Metadata.ResourceVersion; version != "" {
			if resourceVersion != "" && version != resourceVersion {
				return result(snapshot.Failed, "Kubernetes list pages reported different resource versions")
			}
			resourceVersion = version
		}
		items, ok := page.decodeItems(metadataOnly)
		if !ok {
			return result(snapshot.Failed, "Kubernetes list response does not contain a valid items array")
		}
		read.Items = append(read.Items, items...)
		token := page.Metadata.Continue
		if token == "" {
			return read
		}
		if seenTokens[token] {
			return result(snapshot.Failed, "Kubernetes list repeated a continue token")
		}
		seenTokens[token] = true
		query.Set("continue", token)
	}
}

func (p listPage) decodeItems(metadataOnly bool) ([]any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(p.Items))
	decoder.UseNumber()
	var items []map[string]any
	if err := decoder.Decode(&items); err != nil || items == nil {
		return nil, false
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		if item == nil {
			return nil, false
		}
		if metadataOnly {
			item = map[string]any{
				"apiVersion": "meta.k8s.io/v1",
				"kind":       "PartialObjectMetadata",
				"metadata":   item["metadata"],
			}
		}
		stripMetadata(item)
		objects = append(objects, item)
	}
	return objects, true
}

func stripMetadata(object map[string]any) {
	unstructured.RemoveNestedField(object, "metadata", "managedFields")
	metadata, _ := object["metadata"].(map[string]any)
	annotations, _ := metadata["annotations"].(map[string]any)
	for key := range annotations {
		if strings.Contains(key, "last-applied") {
			delete(annotations, key)
		}
	}
	if len(annotations) == 0 {
		delete(metadata, "annotations")
	}
}
