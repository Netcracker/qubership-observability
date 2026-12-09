// Package rules provides the rule pack shipped with Fleet Manager.
package rules

import (
	"embed"
	"io/fs"
)

// CatalogID identifies the embedded rule pack.
const CatalogID = "qubership-fleet-manager"

// CatalogDate dates the embedded rule pack. Update it when changing a check, its description, or nodes.yaml.
const CatalogDate = "2026-12-09"

//go:embed nodes.yaml checks/*/rule.rego checks/*/check.md
//go:embed lib/kubernetes.rego lib/logging.rego lib/monitoring.rego lib/scrape.rego lib/selectors.rego
var files embed.FS

// Embedded returns the shipped rule pack, with test modules and fixtures excluded.
func Embedded() fs.FS {
	return files
}
