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
		monitor = "monitoring.coreos.com/v1/servicemonitors"
		service = "v1/services"
		slice   = "discovery.k8s.io/v1/endpointslices"
	)
	vmTargets := []string{monitor, service, snapshot.ScrapeJobs, "operator.victoriametrics.com/v1beta1/vmservicescrapes"}
	vmEndpoints := append(slices.Clone(vmTargets), slice)
	runner := caseEvaluator(t)

	t.Run("MON-050 declared reads", func(t *testing.T) {
		var got []string
		for _, need := range runner.Needs()["MON-050"] {
			got = append(got, need.Resource)
		}
		slices.Sort(got)
		want := append(slices.Clone(vmEndpoints), pm, vmagent, "v1/namespaces")
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("MON-050 declares reads %v, want %v", got, want)
		}
	})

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
		{"vm-backend", "", "MON-050", vmEndpoints, vmTargets},
		{"vm-backend", "mon_050-vmagent-selects-none.yaml", "MON-050", vmEndpoints, vmTargets},
		{"vm-backend", "mon_050-no-monitors.yaml", "MON-050", []string{monitor, service}, nil},
		{"vm-backend", "", "MON-030",
			append(slices.Clone(vmTargets), pm, "apps/v1/deployments", "v1/pods"), nil},
		{"vm-backend", "mon_030-monitor-disabled.yaml", "MON-030", []string{pm, "apps/v1/deployments", "v1/pods"}, nil},
		{"vm-backend", "mon_050-services-denied.yaml", "MON-030", []string{pm, monitor, "apps/v1/deployments"}, nil},
		{"vm-backend", "mon_050-conversion-missing.yaml", "MON-032",
			append(slices.Clone(vmTargets), pm, "apps/v1/daemonsets"), nil},
		{"shared-lab", "mon_051-pods-denied.yaml", "MON-030", []string{pm, "apps/v1/deployments"}, nil},
	} {
		source := test.file
		if source == "" {
			source = "recording"
		}
		t.Run(test.check+"/"+test.scenario+"/"+source, func(t *testing.T) {
			result := evaluateRecordedCase(t, runner, test.scenario, test.file)[test.check]
			got, want := result.Reads(), slices.Clone(test.cluster)
			if test.check != "LOG-002" {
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
	snap := snapshotForRecordedCase(t, runner, scenario, file)
	results, defects := runner.Run(t.Context(), snap)
	if len(defects) != 0 {
		t.Fatalf("evaluator defects = %+v, want none", defects)
	}
	return results
}

func snapshotForRecordedCase(t *testing.T, runner *evaluate.Evaluator, scenario, file string) snapshot.Snapshot {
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
	needs := runner.Needs()
	plan := snapshot.MergeNeeds(slices.Collect(maps.Values(needs))...)
	snap, err := buildCaseSnapshot(scenario, data, c, plan, needs["PRF-EBPF-001"]...)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestMON010DeploymentEvidenceWithMissingPodMonitor(t *testing.T) {
	runner := caseEvaluator(t)
	result := evaluateRecordedCase(t, runner, "vm-backend", "mon_010-no-podmonitor.yaml")["MON-010"]
	want := []evaluate.Evidence{
		{
			Resource: "monitoring.netcracker.com/v1/platformmonitorings", Namespace: "monitoring",
			Name: "platformmonitoring", Field: "metadata.name", Value: "platformmonitoring",
		},
		{
			Resource: "apps/v1/deployments", Namespace: "monitoring",
			Name: "monitoring-operator", Field: "metadata.name", Value: "monitoring-operator",
		},
	}
	for _, entry := range want {
		if !slices.Contains(result.Evidence, entry) {
			t.Errorf("MON-010 evidence with a missing PodMonitor = %+v, want it to include %+v", result.Evidence, entry)
		}
	}
}
