package main

import (
	"path/filepath"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/scenario"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func TestScenarioNeedsCoverage(t *testing.T) {
	needs, err := snapshot.RuleNeeds(rules.Embedded())
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range scenario.CoverageErrors(filepath.Join("..", "..", "testdata", "scenarios"), needs) {
		t.Error(err)
	}
}
