package evaluate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

// Result is the schema result for one check, including the service entries of a service-scoped check or the
// workload entries of a workload-scoped one.
type Result struct {
	Installed *bool            `json:"installed,omitempty"`
	Status    string           `json:"status"`
	Value     string           `json:"value"`
	Reason    string           `json:"reason,omitempty"`
	Evidence  []Evidence       `json:"evidence,omitempty"`
	Services  []ServiceResult  `json:"services,omitempty"`
	Workloads []WorkloadResult `json:"workloads,omitempty"`

	reads []string
}

// Reads returns a copy of the Kubernetes reads declared by the rule for the cluster
// result, with the default applied when the rule omitted reads. They are excluded from JSON.
func (r Result) Reads() []string {
	return slices.Clone(r.reads)
}

// ServiceResult identifies a Service and monitor and records their verdict.
type ServiceResult struct {
	Namespace string     `json:"namespace"`
	Name      string     `json:"name"`
	Monitor   string     `json:"monitor"`
	Status    string     `json:"status"`
	Value     string     `json:"value"`
	Reason    string     `json:"reason,omitempty"`
	Evidence  []Evidence `json:"evidence,omitempty"`

	reads []string
}

// Reads returns a copy of the Kubernetes reads declared by the rule for the service.
// They are excluded from JSON.
func (r ServiceResult) Reads() []string {
	return slices.Clone(r.reads)
}

// WorkloadResult records a verdict for a workload identified by namespace, kind, and name.
// Health checks give a Pod its own row only if no Deployment, StatefulSet, or DaemonSet in its
// namespace selects it and its phase is not Succeeded. A result has at most one row per workload.
type WorkloadResult struct {
	Namespace string     `json:"namespace"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Value     string     `json:"value"`
	Reason    string     `json:"reason,omitempty"`
	Evidence  []Evidence `json:"evidence,omitempty"`

	reads []string
}

// Reads returns a copy of the Kubernetes reads declared by the rule for the workload.
// They are excluded from JSON.
func (r WorkloadResult) Reads() []string {
	return slices.Clone(r.reads)
}

// Evidence records the resource, object, field and value a rule observed.
type Evidence struct {
	Resource  string `json:"resource"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Field     string `json:"field"`
	Value     any    `json:"value"`
}

const (
	limitationStatus = "limitation"
	unknownValue     = "unknown"
)

// entryFields maps a check's scope to the result field that holds its entries. A cluster-scoped check has none.
var entryFields = map[string]string{"service": "services", "workload": "workloads"}

// entryVerdict points at the verdict of one service or workload entry, so read enforcement treats both alike.
type entryVerdict struct {
	field                 string
	index                 int
	status, value, reason *string
	evidence              *[]Evidence
	reads                 []string
}

func limitation(reason string) (Result, string) {
	return Result{Status: limitationStatus, Value: unknownValue, Reason: reason}, reason
}

func (c check) enforce(ctx context.Context, raw any, outcomes map[string]snapshot.Outcome) (Result, string) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return limitation("Rule result must be an object")
	}
	clusterReads, err := c.readVerdict("cluster result", fields, c.defaultReads(), outcomes)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return limitation(contextReason(ctxErr))
	}
	if err != nil {
		return limitation(err.Error())
	}
	entryReads := make(map[string][][]string, len(entryFields))
	for _, field := range []string{"services", "workloads"} {
		entries, exists := fields[field]
		if !exists {
			continue
		}
		if entryFields[c.scope] != field {
			return limitation(fmt.Sprintf("Rule result has %s, which a check with scope %s does not return", field, c.scope))
		}
		list, ok := entries.([]any)
		if !ok {
			return limitation(fmt.Sprintf("Rule result %s must be an array", field))
		}
		reads := make([][]string, len(list))
		for index, raw := range list {
			if err := ctx.Err(); err != nil {
				return limitation(contextReason(err))
			}
			entry, _ := raw.(map[string]any)
			verdictReads, err := c.readVerdict(fmt.Sprintf("%s[%d]", field, index), entry, clusterReads, outcomes)
			if err != nil {
				return limitation(err.Error())
			}
			reads[index] = verdictReads
		}
		entryReads[field] = reads
	}

	if err := ctx.Err(); err != nil {
		return limitation(contextReason(err))
	}
	data, err := json.Marshal(fields)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return limitation(contextReason(ctxErr))
	}
	if err != nil {
		return limitation("Rule result cannot be encoded as JSON")
	}
	err = schema.ValidateResult(data)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return limitation(contextReason(ctxErr))
	}
	if err != nil {
		return limitation("Rule result does not match the result schema")
	}
	var result Result
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	err = decoder.Decode(&result)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return limitation(contextReason(ctxErr))
	}
	if err != nil {
		return limitation("Rule result cannot be decoded")
	}
	if reason := repeatedWorkload(result.Workloads); reason != "" {
		return limitation(reason)
	}
	result.reads = clusterReads
	clusterReadDefect := unavailableRead(result.Status, clusterReads, outcomes)
	if clusterReadDefect != "" {
		result.Status, result.Value, result.Reason = limitationStatus, unknownValue, clusterReadDefect
		result.Evidence = nil
		result.Installed = nil
	}

	var entries []entryVerdict
	for i := range result.Services {
		service := &result.Services[i]
		service.reads = entryReads["services"][i]
		entries = append(entries, entryVerdict{"services", i,
			&service.Status, &service.Value, &service.Reason, &service.Evidence, service.reads})
	}
	for i := range result.Workloads {
		workload := &result.Workloads[i]
		workload.reads = entryReads["workloads"][i]
		entries = append(entries, entryVerdict{"workloads", i,
			&workload.Status, &workload.Value, &workload.Reason, &workload.Evidence, workload.reads})
	}
	defect := clusterReadDefect
	var worst *entryVerdict
	entryChanged := false
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return limitation(contextReason(err))
		}
		entry := &entries[i]
		if reason := unavailableRead(*entry.status, entry.reads, outcomes); reason != "" {
			entryChanged = true
			*entry.status, *entry.value, *entry.reason = limitationStatus, unknownValue, reason
			*entry.evidence = nil
			if defect == "" {
				defect = fmt.Sprintf("Rule %s[%d]: %s", entry.field, entry.index, reason)
			}
		}
		if worst == nil || entrySeverity(*entry.status) > entrySeverity(*worst.status) {
			worst = entry
		}
	}
	if entryChanged && (clusterReadDefect == "" || *worst.status == "problem") {
		value := *worst.value
		if *worst.status == limitationStatus {
			value = unknownValue
		}
		if result.Status != *worst.status || result.Value != value {
			result.Status, result.Value, result.Reason = *worst.status, value, *worst.reason
			result.Evidence = nil
		}
	}
	return result, defect
}

// repeatedWorkload returns the reason a rule's workload entries are malformed when two of them name the same
// workload, or an empty string when each names a different one.
func repeatedWorkload(workloads []WorkloadResult) string {
	seen := make(map[[3]string]int, len(workloads))
	for i, w := range workloads {
		key := [3]string{w.Namespace, w.Kind, w.Name}
		if first, found := seen[key]; found {
			return fmt.Sprintf("rule workloads[%d] repeats %s %s/%s of workloads[%d]", i, w.Kind, w.Namespace, w.Name, first)
		}
		seen[key] = i
	}
	return ""
}

func entrySeverity(status string) int {
	switch status {
	case "problem":
		return 3
	case limitationStatus:
		return 2
	case "ok":
		return 1
	default:
		return 0
	}
}

func unavailableRead(status string, reads []string, outcomes map[string]snapshot.Outcome) string {
	if status != limitationStatus {
		for _, resource := range reads {
			if outcome := outcomes[resource]; outcome != snapshot.OK {
				return readReason(resource, outcome)
			}
		}
	}
	return ""
}

func (c check) defaultReads() []string {
	reads := make([]string, 0, len(c.needs))
	for _, need := range c.needs {
		reads = append(reads, need.Resource)
	}
	return reads
}

func (c check) readVerdict(label string, fields map[string]any, fallback []string, outcomes map[string]snapshot.Outcome) ([]string, error) {
	status, statusOK := fields["status"].(string)
	value, valueOK := fields["value"].(string)
	if !statusOK || !valueOK {
		return nil, fmt.Errorf("rule %s must have string status and value fields", label)
	}
	wantStatus, known := c.statuses[value]
	if !known {
		return nil, fmt.Errorf("rule %s returned a value absent from the catalog", label)
	}
	if status != wantStatus {
		return nil, fmt.Errorf("rule %s used a status that does not match the catalog value", label)
	}

	reads := fallback
	if raw, explicit := fields["reads"]; explicit {
		list, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("rule %s reads must be an array of declared needs", label)
		}
		reads = make([]string, 0, len(list))
		for _, item := range list {
			resource, ok := item.(string)
			if _, declared := outcomes[resource]; !ok || !declared {
				return nil, fmt.Errorf("rule %s reads contains a key outside its declared needs", label)
			}
			reads = append(reads, resource)
		}
		delete(fields, "reads")
	}
	return reads, nil
}

func readReason(resource string, outcome snapshot.Outcome) string {
	switch outcome {
	case snapshot.Forbidden:
		return fmt.Sprintf("access denied (HTTP 403) when listing %s", resource)
	case snapshot.Unsupported:
		return fmt.Sprintf("the cluster does not serve %s", resource)
	case snapshot.Failed:
		return fmt.Sprintf("the request for %s failed", resource)
	default:
		return fmt.Sprintf("%s was not collected", resource)
	}
}
