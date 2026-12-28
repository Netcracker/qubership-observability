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

// Result is the schema result for one check, including any service entries.
type Result struct {
	Status   string          `json:"status"`
	Value    string          `json:"value"`
	Reason   string          `json:"reason,omitempty"`
	Evidence []Evidence      `json:"evidence,omitempty"`
	Services []ServiceResult `json:"services,omitempty"`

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
	var serviceReads [][]string
	if services, exists := fields["services"]; exists {
		list, ok := services.([]any)
		if !ok {
			return limitation("Rule result services must be an array")
		}
		serviceReads = make([][]string, len(list))
		for index, raw := range list {
			if err := ctx.Err(); err != nil {
				return limitation(contextReason(err))
			}
			label := fmt.Sprintf("services[%d]", index)
			entry, _ := raw.(map[string]any)
			reads, err := c.readVerdict(label, entry, clusterReads, outcomes)
			if err != nil {
				return limitation(err.Error())
			}
			serviceReads[index] = reads
		}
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
	result.reads = clusterReads
	clusterReadDefect := unavailableRead(result.Status, clusterReads, outcomes)
	if clusterReadDefect != "" {
		result.Status, result.Value, result.Reason = limitationStatus, unknownValue, clusterReadDefect
		result.Evidence = nil
	}
	defect := clusterReadDefect
	var worst *ServiceResult
	serviceChanged := false
	for i := range result.Services {
		if err := ctx.Err(); err != nil {
			return limitation(contextReason(err))
		}
		service := &result.Services[i]
		service.reads = serviceReads[i]
		if reason := unavailableRead(service.Status, serviceReads[i], outcomes); reason != "" {
			serviceChanged = true
			service.Status, service.Value, service.Reason = limitationStatus, unknownValue, reason
			service.Evidence = nil
			if defect == "" {
				defect = fmt.Sprintf("Rule services[%d]: %s", i, reason)
			}
		}
		if worst == nil || serviceSeverity(service.Status) > serviceSeverity(worst.Status) {
			worst = service
		}
	}
	if serviceChanged && (clusterReadDefect == "" || worst.Status == "problem") {
		value := worst.Value
		if worst.Status == limitationStatus {
			value = unknownValue
		}
		if result.Status != worst.Status || result.Value != value {
			result.Status, result.Value, result.Reason = worst.Status, value, worst.Reason
			result.Evidence = nil
		}
	}
	return result, defect
}

func serviceSeverity(status string) int {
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
