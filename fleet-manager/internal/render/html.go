package render

import (
	"bytes"
	"fmt"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
)

const (
	dataOpen   = `<script id="report-data" type="application/json">`
	dataClose  = `</script>`
	dataMarker = dataOpen + "null" + dataClose
)

// HTML fills the single report-data marker in template with the document from [Assemble] or [FromDocument].
// It returns an error if the marker is missing or repeated, or if the JSON is unsafe in a script block.
func HTML(template []byte, report Report) ([]byte, error) {
	if count := bytes.Count(template, []byte(dataMarker)); count != 1 {
		return nil, fmt.Errorf("report template contains %d copies of %s, expected exactly one", count, dataMarker)
	}
	if len(report.data) == 0 {
		return nil, fmt.Errorf("fill report template: %w", errNoDocument)
	}
	if index := bytes.IndexAny(report.data, "<>&\u2028\u2029"); index >= 0 {
		return nil, fmt.Errorf("fill report template: unescaped character in report JSON at byte %d", index)
	}
	block := make([]byte, 0, len(dataOpen)+len(report.data)+len(dataClose))
	block = append(block, dataOpen...)
	block = append(block, report.data...)
	block = append(block, dataClose...)
	return bytes.Replace(template, []byte(dataMarker), block, 1), nil
}

// Write fills template with report and replaces path with the resulting HTML.
// It writes a temporary file in the destination directory and renames it over
// path. The rename is atomic on Unix only.
func Write(path string, template []byte, report Report) error {
	data, err := HTML(template, report)
	if err != nil {
		return fmt.Errorf("write report to %q: %w", path, err)
	}
	return fileoutput.Replace(path, ".fleet-report-*", "report", bytes.NewReader(data))
}
