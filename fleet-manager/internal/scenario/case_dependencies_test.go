package scenario

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestRuleCaseReadDependencies(t *testing.T) {
	const (
		logging = "logging.netcracker.com/v1/loggingservices"
		nodes   = "v1/nodes"
		pm      = "monitoring.netcracker.com/v1/platformmonitorings"
		vmagent = "operator.victoriametrics.com/v1beta1/vmagents"
		storage = "operator.victoriametrics.com/v1beta1/vmsingles"
		prom    = "monitoring.coreos.com/v1/prometheuses"
		monitor = "monitoring.coreos.com/v1/servicemonitors"
		service = "v1/services"
		slice   = "discovery.k8s.io/v1/endpointslices"
		ns      = "v1/namespaces"
	)
	vmWithoutNamespaceSelector := []string{monitor, service, pm, vmagent, prom, "apps/v1/deployments", "operator.victoriametrics.com/v1beta1/vmservicescrapes"}
	vmTargets := append(slices.Clone(vmWithoutNamespaceSelector), ns)
	vmEndpoints := append(slices.Clone(vmTargets), slice)
	promTargets := []string{monitor, service, pm, vmagent, prom, ns}
	promEndpoints := append(slices.Clone(promTargets), slice)
	runner := caseEvaluator(t)

	for _, test := range []struct {
		scenario string
		file     string
		check    string
		cluster  []string
		targets  []string
	}{
		{"vm-backend", "log_001-fluentd-only.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "log_001-fluentbit-only.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "log_002-explicit-runtime-nodes-denied.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "log_002-node-runtimes.yaml", "LOG-002", []string{logging, nodes}, nil},
		{"vm-backend", "log_002-fluentbit-disabled.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "log_002-partly-configured.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "log_001-neither-collector.yaml", "LOG-002", []string{logging}, nil},
		{"vm-backend", "", "MON-020", []string{pm, vmagent, storage}, nil},
		{"vm-backend", "mon_020-vmagent-missing.yaml", "MON-020", []string{pm, vmagent}, nil},
		{"vm-backend", "mon_020-vmsingle-missing.yaml", "MON-020", []string{pm, vmagent, storage}, nil},
		{"prometheus-backend", "", "MON-020", []string{pm, prom}, nil},
		{"prometheus-backend", "mon_020-prometheus-missing.yaml", "MON-020", []string{pm, prom}, nil},
		{"vm-backend", "mon_020-no-installation.yaml", "MON-020", []string{pm}, nil},
		{"vm-backend", "", "MON-050", vmEndpoints, vmTargets},
		{"vm-backend", "mon_050-vmagent-selects-none.yaml", "MON-050", vmWithoutNamespaceSelector, vmWithoutNamespaceSelector},
		{"prometheus-backend", "mon_050-prometheus-only.yaml", "MON-050", promEndpoints, promTargets},
		{"vm-backend", "mon_050-no-monitors.yaml", "MON-050", []string{monitor, service}, nil},
	} {
		source := test.file
		if source == "" {
			source = "recording"
		}
		t.Run(test.check+"/"+test.scenario+"/"+source, func(t *testing.T) {
			result := evaluateRecordedCase(t, runner, test.scenario, test.file)[test.check]
			got, want := result.Reads(), slices.Clone(test.cluster)
			if test.check == "MON-050" {
				slices.Sort(got)
				slices.Sort(want)
			}
			if !slices.Equal(got, want) {
				t.Errorf("cluster reads = %v, want %v", got, want)
			}
			for _, entry := range result.Services {
				want := slices.Clone(test.cluster)
				if entry.Value == "named port missing" {
					want = slices.Clone(test.targets)
				}
				got := entry.Reads()
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("service %s/%s (monitor %s) reads = %v, want %v", entry.Namespace, entry.Name, entry.Monitor, got, want)
				}
			}
		})
	}
}

func TestMON050BackendLimitationWithNoService(t *testing.T) {
	runner := caseEvaluator(t)
	result := evaluateRecordedCase(t, runner, "vm-backend", "mon_050-denied-backend-without-service.yaml")["MON-050"]
	if result.Reason != "" {
		t.Errorf("MON-050 summary reason with a denied backend read = %q, want an empty reason", result.Reason)
	}
}

func TestLOG001AggregatorEvidence(t *testing.T) {
	runner := caseEvaluator(t)
	result := evaluateRecordedCase(t, runner, "vm-backend", "log_001-fluentbit-ha-only.yaml")["LOG-001"]
	want := evaluate.Evidence{
		Resource: "logging.netcracker.com/v1/loggingservices", Namespace: "logging", Name: "logging",
		Field: "spec.fluentbit.aggregator.install", Value: true,
	}
	if !slices.Contains(result.Evidence, want) {
		t.Errorf("LOG-001 evidence with Fluent Bit HA = %+v, want it to include %+v", result.Evidence, want)
	}
}

func TestLOG002ReportsTheObservedContainerLoggingFlag(t *testing.T) {
	runner := caseEvaluator(t)
	for _, tc := range []struct {
		name, file string
		want       any
	}{
		{"enabled", "", true},
		{"enabled with denied nodes", "log_002-nodes-denied.yaml", true},
		{"disabled", "log_002-fluentbit-disabled.yaml", false},
		{"omitted", "log_002-fluentbit-flag-omitted.yaml", "not set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := evaluateRecordedCase(t, runner, "vm-backend", tc.file)["LOG-002"]
			want := evaluate.Evidence{
				Resource: "logging.netcracker.com/v1/loggingservices", Namespace: "logging", Name: "logging",
				Field: "spec.fluentbit.containerLogging", Value: tc.want,
			}
			if !slices.Contains(result.Evidence, want) {
				t.Errorf("LOG-002 evidence = %+v, want it to include %+v", result.Evidence, want)
			}
		})
	}
}

func evaluateRecordedCase(t *testing.T, runner *evaluate.Evaluator, scenario, file string) map[string]evaluate.Result {
	t.Helper()
	dir := filepath.Join(scenarioRoot, scenario)
	data, err := readReplay(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	var c ruleCase
	if file != "" {
		c, err = readCase(filepath.Join(dir, "cases", file))
		if err != nil {
			t.Fatal(err)
		}
	}
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(runner.Needs()))...)
	snap, err := buildCaseSnapshot(scenario, data, c, plan)
	if err != nil {
		t.Fatal(err)
	}
	results, defects := runner.Run(t.Context(), snap)
	if len(defects) != 0 {
		t.Fatalf("evaluator defects = %+v, want none", defects)
	}
	return results
}
