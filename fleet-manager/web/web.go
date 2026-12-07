// Package web provides the HTML template of the Fleet Manager report.
package web

import (
	"bytes"
	_ "embed"
)

//go:embed report.html
var template []byte

// Template returns the report page, which opens from disk with no network access.
// The page holds one <script id="report-data" type="application/json"> block whose
// content is null, and HTML in internal/render replaces that content with the report
// document. Each call returns a new copy, so the caller may modify it.
func Template() []byte {
	return bytes.Clone(template)
}
