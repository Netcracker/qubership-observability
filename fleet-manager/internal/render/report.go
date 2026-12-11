// Package render assembles Fleet Manager reports from saved cluster results and fills HTML templates.
package render

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

// Report contains the validated report document returned by [Assemble] or [FromDocument].
type Report struct {
	data []byte
}

type document struct {
	SchemaVersion string           `json:"schemaVersion"`
	Report        reportInfo       `json:"report"`
	Catalog       *catalog.Catalog `json:"catalog"`
	Clusters      []clusterResult  `json:"clusters"`
}

type reportInfo struct {
	GeneratedAt     time.Time `json:"generatedAt"`
	RendererVersion string    `json:"rendererVersion,omitempty"`
	CollectionStart string    `json:"collectionStart"`
	CollectionEnd   string    `json:"collectionEnd"`
}

type clusterResult struct {
	SchemaVersion string           `json:"schemaVersion"`
	Catalog       catalog.Identity `json:"catalog"`
	Cluster       json.RawMessage  `json:"cluster"`
	Services      json.RawMessage  `json:"services"`
	Tools         json.RawMessage  `json:"tools"`
	Runs          []run            `json:"runs"`
}

type run struct {
	ID                 string                     `json:"id"`
	VerificationTarget *result.VerificationTarget `json:"verificationTarget,omitempty"`
	CollectorVersion   string                     `json:"collectorVersion,omitempty"`
	Outcome            string                     `json:"outcome"`
	Started            *string                    `json:"started"`
	Observed           *string                    `json:"observed"`
	Error              *string                    `json:"error,omitempty"`
	ResumedFrom        *string                    `json:"resumedFrom,omitempty"`
	KeptObservedAt     *string                    `json:"keptObservedAt,omitempty"`
	Limitations        []string                   `json:"limitations"`
	Results            map[string]any             `json:"results"`
	Workloads          json.RawMessage            `json:"workloads,omitempty"`
}

type clusterGroup struct {
	index    int
	sources  map[string]string
	observed timestamp
	started  timestamp
}

// Assemble merges runs by cluster name against the embedded catalog and validates the report.
// Each cluster takes its metadata from the input with the latest observation among completed,
// partial, or interrupted runs. If none has an observation, the latest start across all runs
// determines the source. The first input wins ties and supplies the metadata if neither time
// determines the source.
// Clusters and runs follow input order.
// A run without a verification target inherits the source context only from a single-run result.
// A repeated run ID within a cluster is an error. now must return the generation time.
// rendererVersion identifies the executable that generates the report.
func Assemble(inputs []Input, now func() time.Time, rendererVersion string) (Report, error) {
	pack, err := catalog.Build(rules.Embedded(), catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate})
	if err != nil {
		return Report{}, fmt.Errorf("build report catalog: %w", err)
	}
	checks := make(map[string]struct{}, len(pack.Checks))
	for _, check := range pack.Checks {
		checks[check.ID] = struct{}{}
	}

	doc := document{SchemaVersion: schema.Version, Catalog: pack, Clusters: []clusterResult{}}
	groups := make(map[string]clusterGroup)
	var earliest, latest timestamp
	for _, input := range inputs {
		if input.path == "" {
			return Report{}, fmt.Errorf("assemble report: input must come from Load")
		}
		group, exists := groups[input.name]
		if !exists {
			group = clusterGroup{index: len(doc.Clusters), sources: make(map[string]string)}
			cluster := input.doc
			cluster.Runs = nil
			doc.Clusters = append(doc.Clusters, cluster)
		}
		cluster := &doc.Clusters[group.index]
		var legacyContext string
		if len(input.doc.Runs) == 1 {
			legacyContext = input.contextName
		}
		for _, run := range input.doc.Runs {
			if prev, exists := group.sources[run.ID]; exists {
				return Report{}, fmt.Errorf("duplicate run %q for cluster %q in %q and %q", run.ID, input.name, prev, input.path)
			}
			group.sources[run.ID] = input.path
			started, observed, err := run.timestamps()
			if err != nil {
				return Report{}, fmt.Errorf("read collection time for run %q in %q: %w", run.ID, input.path, err)
			}
			if started.text != "" && (earliest.text == "" || started.compare(earliest) < 0) {
				earliest = started
			}
			if observed.compare(latest) > 0 {
				latest = observed
			}
			if group.updateMetadataTime(run.Outcome, started, observed) {
				runs := cluster.Runs
				*cluster = input.doc
				cluster.Runs = runs
			}
			if run.VerificationTarget == nil {
				run.VerificationTarget = &result.VerificationTarget{Context: legacyContext}
			}
			cluster.Runs = append(cluster.Runs, reconcile(run, checks, input.doc.Catalog, pack.Catalog))
		}
		groups[input.name] = group
	}

	generated := now().UTC()
	doc.Report = reportInfo{
		GeneratedAt:     generated,
		RendererVersion: rendererVersion,
		CollectionStart: cmp.Or(earliest.text, generated.Format(time.RFC3339Nano)),
		CollectionEnd:   cmp.Or(latest.text, generated.Format(time.RFC3339Nano)),
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return Report{}, fmt.Errorf("encode report: %w", err)
	}
	if err := schema.ValidateReport(data); err != nil {
		return Report{}, fmt.Errorf("validate report: %w", err)
	}
	return Report{data: data}, nil
}

func (group *clusterGroup) updateMetadataTime(outcome string, started, observed timestamp) bool {
	switch outcome {
	case "completed", "partial", "interrupted":
		if observed.compare(group.observed) > 0 {
			group.observed = observed
			return true
		}
	}
	if group.observed.text == "" && started.compare(group.started) > 0 {
		group.started = started
		return true
	}
	return false
}

func reconcile(run run, checks map[string]struct{}, source, embedded catalog.Identity) run {
	run.Results = maps.Clone(run.Results)
	var unknown []string
	for id := range run.Results {
		if _, known := checks[id]; !known {
			delete(run.Results, id)
			unknown = append(unknown, id)
		}
	}
	if len(unknown) != 0 {
		slices.Sort(unknown)
		limitation := fmt.Sprintf("Omitted results for checks absent from catalog %s (%s): %s",
			embedded.ID, embedded.Date, strings.Join(unknown, ", "))
		run.Limitations = append(slices.Clone(run.Limitations), limitation)
	}

	for id := range checks {
		if _, exists := run.Results[id]; !exists {
			run.Results[id] = evaluate.Result{
				Status: "not_evaluated",
				Value:  "not evaluated",
				Reason: fmt.Sprintf("No result for check %s in the run from catalog %q (%s)", id, source.ID, source.Date),
			}
		}
	}
	return run
}

type timestamp struct {
	text     string
	second   time.Time
	fraction string
	leap     bool
}

func parseTimestamp(text *string) (timestamp, error) {
	if text == nil {
		return timestamp{}, nil
	}
	// Schema validation accepts leap seconds and fractions longer than Go's nanosecond precision.
	value := strings.ToUpper(*text)
	leap := value[17:19] == "60"
	whole, zone := value[:19], value[19:]
	if leap {
		whole = whole[:17] + "59"
	}
	var fraction string
	if strings.HasPrefix(zone, ".") {
		offset := strings.IndexAny(zone, "Z+-")
		fraction, zone = strings.TrimRight(zone[1:offset], "0"), zone[offset:]
	}
	second, err := time.Parse(time.RFC3339, whole+zone)
	return timestamp{text: *text, second: second, fraction: fraction, leap: leap}, err
}

func (a timestamp) compare(b timestamp) int {
	if a.text == "" || b.text == "" {
		return strings.Compare(a.text, b.text)
	}
	if order := a.second.Compare(b.second); order != 0 {
		return order
	}
	if a.leap != b.leap {
		if a.leap {
			return 1
		}
		return -1
	}
	return strings.Compare(a.fraction, b.fraction)
}

func (run run) timestamps() (started, observed timestamp, err error) {
	started, err = parseTimestamp(run.Started)
	if err != nil {
		return timestamp{}, timestamp{}, err
	}
	observed, err = parseTimestamp(run.Observed)
	return started, observed, err
}
