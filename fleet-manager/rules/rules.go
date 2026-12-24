// Package rules provides the rule pack shipped with Fleet Manager.
package rules

import (
	"embed"
	"io/fs"
)

// CatalogID identifies the embedded rule pack.
const CatalogID = "qubership-fleet-manager"

// CatalogDate dates the embedded rule pack. Update it when changing a check, its description, or nodes.yaml.
const CatalogDate = "2026-12-24"

//go:embed nodes.yaml checks/*/rule.rego checks/*/check.md
//go:embed lib/kubernetes.rego lib/logging.rego lib/monitoring.rego lib/monitor_chain.rego lib/pod_monitor_chain.rego lib/stack_monitors.rego lib/scrape_jobs.rego lib/scrape.rego lib/selectors.rego lib/service_endpoints.rego lib/tracing.rego lib/installations.rego lib/workload_ownership.rego lib/workload_health.rego lib/exporters.rego
//go:embed lib/applications.rego lib/effective_env.rego lib/application_tracing.rego lib/application_trace_path.rego
//go:embed lib/application_profiling.rego lib/application_profiler_path.rego lib/profiler.rego
//go:embed lib/infrastructure_installations.rego lib/infrastructure_monitoring.rego lib/mongodb_auth.rego
//go:embed lib/infrastructure_chart_monitoring.rego
var files embed.FS

// Embedded returns the shipped rule pack, with test modules and fixtures excluded.
func Embedded() fs.FS {
	return files
}
