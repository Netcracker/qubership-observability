package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

// FromDocument validates data as a complete report document and returns it for [HTML].
// Unlike [Assemble], it keeps the document's own catalog, clusters, and report times.
// The document is encoded again, so the JSON that HTML substitutes escapes <, >, &,
// U+2028, and U+2029 even where data holds them literally. Numbers keep their precision.
func FromDocument(data []byte) (Report, error) {
	if err := schema.ValidateReport(data); err != nil {
		return Report{}, fmt.Errorf("validate report document: %w", err)
	}
	var doc any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return Report{}, fmt.Errorf("decode report document: %w", err)
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return Report{}, fmt.Errorf("encode report document: %w", err)
	}
	return Report{data: encoded}, nil
}

// MarshalJSON returns the report document. It returns an error for a Report that
// neither [Assemble] nor [FromDocument] produced.
func (r Report) MarshalJSON() ([]byte, error) {
	if len(r.data) == 0 {
		return nil, errNoDocument
	}
	return bytes.Clone(r.data), nil
}

var errNoDocument = errors.New("report must come from Assemble or FromDocument")
