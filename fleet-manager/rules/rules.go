// Package rules provides the rule pack shipped with Fleet Manager.
package rules

import (
	"embed"
	"io/fs"
)

//go:embed nodes.yaml checks/*/rule.rego checks/*/check.md
//go:embed lib/kubernetes.rego lib/logging.rego lib/monitoring.rego lib/scrape.rego lib/selectors.rego
var files embed.FS

// Embedded returns the shipped rule pack, with test modules and fixtures excluded.
func Embedded() fs.FS {
	return files
}
