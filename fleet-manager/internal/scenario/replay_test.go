package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

const scenarioRoot = "../../testdata/scenarios"
const envtestVersion = "1.35.0"

var updateExpected = flag.Bool("update", false, "rewrite scenario result.json and expected/ after successful replays")
var replayConfig *rest.Config
var replayServerVersion string

func TestMain(m *testing.M) {
	flag.Parse()
	os.Exit(runScenarioTests(m))
}

func runScenarioTests(m *testing.M) int {
	if testing.Short() {
		return m.Run()
	}
	assets, err := envtestAssets()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// Always start isolated local processes, including when USE_EXISTING_CLUSTER is set.
	useExisting := false
	env := &envtest.Environment{
		BinaryAssetsDirectory: assets,
		UseExistingCluster:    &useExisting,
		ControlPlane: envtest.ControlPlane{
			APIServer: &envtest.APIServer{Path: envtestBinary(assets, "kube-apiserver")},
			Etcd:      &envtest.Etcd{Path: envtestBinary(assets, "etcd")},
		},
	}
	start := time.Now()
	replayConfig, err = env.Start()
	if err != nil {
		fmt.Fprintln(os.Stderr, "start scenario envtest:", err)
		return 1
	}
	fmt.Printf("Scenario envtest startup: %s\n", time.Since(start).Round(time.Millisecond))
	code := 1
	replayServerVersion, err = readServerVersion(replayConfig)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read scenario envtest Kubernetes version:", err)
	} else {
		code = m.Run()
	}
	if err := env.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, "stop scenario envtest:", err)
		return 1
	}
	fmt.Printf("Scenario envtest total: %s\n", time.Since(start).Round(time.Millisecond))
	return code
}

func readServerVersion(config *rest.Config) (string, error) {
	client, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		return "", err
	}
	version, err := client.ServerVersion()
	if err != nil {
		return "", err
	}
	return version.GitVersion, nil
}

func TestScenarios(t *testing.T) {
	if testing.Short() {
		t.Skip("scenario replay requires envtest and is skipped in short mode")
	}
	runner, err := evaluate.Load(t.Context(), rules.Embedded(), scenarioCatalogIdentity, nil)
	if err != nil {
		t.Fatal(err)
	}
	needs := runner.Needs()
	for _, err := range CoverageErrors(scenarioRoot, needs) {
		t.Error(err)
	}
	if t.Failed() {
		t.FailNow()
	}
	names, err := Names(scenarioRoot)
	if err != nil {
		t.Fatal(err)
	}
	cluster := newReplayTestCluster(t)
	pending := make(map[string][]byte)
	checkFixture := func(t *testing.T, file string, body []byte, validate func([]byte) error) {
		t.Helper()
		if *updateExpected {
			pending[file] = body
			return
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%v. Run %s", err, updateCommand)
			return
		}
		if err := validate(want); err != nil {
			t.Errorf("%s fails schema validation: %v", file, err)
			return
		}
		var expected, actual any
		if err := jsondiff.Decode(want, &expected); err != nil {
			t.Fatalf("decode %s: %v", file, err)
		}
		if err := jsondiff.Decode(body, &actual); err != nil {
			t.Fatalf("decode replay output for %s: %v", file, err)
		}
		for _, difference := range jsondiff.Compare(expected, actual) {
			t.Errorf("%s: %s", file, difference)
		}
	}
	replayedAt := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			dir := filepath.Join(scenarioRoot, name)
			data, err := readReplay(dir, replayServerVersion)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			api, err := cluster.reset(ctx, data, needs)
			if err != nil {
				t.Fatal(err)
			}
			resetAt := time.Now()
			uids, err := cluster.load(ctx, data, api)
			if err != nil {
				t.Fatal(err)
			}
			config := cluster.collectorConfig(t, ctx, name, needs, data.versions.Identity.Deny)
			loadAt := time.Now()
			config, continued := traceReplayPages(config)
			snap, err := collect.Run(ctx, config, name, needs, replayPageSize, nil)
			if err != nil {
				t.Fatalf("collect.Run(%s): %v", name, err)
			}
			collectAt := time.Now()
			verifyReplayPages(t, snap, data, continued)
			cluster.verify(t, ctx, snap, data, api, needs, uids)
			// Case edits are sent after collection, because an added object with a
			// status is created for a moment.
			cluster.dryRunCases(t, ctx, dir, data, api, uids)
			if t.Failed() {
				t.FailNow()
			}
			evaluateAt := time.Now()
			results, defects := runner.Run(ctx, snap)
			t.Logf("reset %s, load %s, collect %s, fidelity %s, evaluate %s",
				resetAt.Sub(start).Round(time.Millisecond), loadAt.Sub(resetAt).Round(time.Millisecond),
				collectAt.Sub(loadAt).Round(time.Millisecond), evaluateAt.Sub(collectAt).Round(time.Millisecond),
				time.Since(evaluateAt).Round(time.Millisecond))
			if len(defects) != 0 {
				t.Fatalf("Evaluator.Run(%s) defects = %+v, want none", name, defects)
			}
			doc, err := result.Build(result.Input{
				Cluster:  name,
				Catalog:  runner.Catalog(),
				Snapshot: snap,
				Results:  results,
				Run: result.RunInfo{
					ID: name, CollectorVersion: "v0.0.0-scenario", Outcome: "completed",
					Started: replayedAt, Observed: replayedAt,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			var body bytes.Buffer
			if err := result.WriteTo(&body, doc); err != nil {
				t.Fatal(err)
			}
			checkFixture(t, filepath.Join(dir, "result.json"), body.Bytes(), schema.ValidateClusterResult)

			unexpected := maps.Clone(results)
			for _, check := range runner.Catalog().Checks {
				id := check.ID
				result, found := results[id]
				if !found {
					t.Errorf("Evaluator.Run(%s) lacks a result for catalog check %s", name, id)
					continue
				}
				delete(unexpected, id)
				file := filepath.Join(dir, "expected", id+".json")
				body, err := json.MarshalIndent(result, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := schema.ValidateResult(body); err != nil {
					t.Fatalf("%s result fails schema validation: %v", id, err)
				}
				checkFixture(t, file, append(body, '\n'), schema.ValidateResult)
			}
			if len(unexpected) != 0 {
				t.Errorf("Evaluator.Run(%s) returned results outside the catalog: %v", name, slices.Sorted(maps.Keys(unexpected)))
			}
			if result := results["MON-020"]; !*updateExpected && (name == "vm-backend" || name == "prometheus-backend") {
				t.Run("namespaced backend access", func(t *testing.T) {
					verifyBackendAccess(t, ctx, config, runner, name, result.Value)
				})
			}
			if name == "vm-backend" && !*updateExpected {
				t.Run("collect command", func(t *testing.T) {
					verifyCollectCommand(t, ctx, dir, config)
				})
			}
		})
	}
	if t.Failed() {
		return
	}
	for _, file := range slices.Sorted(maps.Keys(pending)) {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, pending[file], 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var scenarioCatalogIdentity = catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate}

func TestScenarioExpectedCoverage(t *testing.T) {
	if *updateExpected {
		t.Skip("expected results are being regenerated")
	}
	pack, err := catalog.Build(rules.Embedded(), scenarioCatalogIdentity)
	if err != nil {
		t.Fatal(err)
	}
	names, err := Names(scenarioRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			scenario := filepath.Join(scenarioRoot, name)
			dir := filepath.Join(scenario, "expected")
			entries, err := os.ReadDir(dir)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			files := make(map[string]bool)
			for _, entry := range entries {
				files[entry.Name()] = entry.Type().IsRegular()
			}
			expected := make(map[string]any, len(pack.Checks))
			for _, check := range pack.Checks {
				filename := check.ID + ".json"
				regular := files[filename]
				delete(files, filename)
				if !regular {
					t.Errorf("%s requires a regular result file for catalog check %s. Run %s", dir, check.ID, updateCommand)
					continue
				}
				path := filepath.Join(dir, filename)
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := schema.ValidateResult(data); err != nil {
					t.Fatalf("%s fails schema validation: %v", path, err)
				}
				var value any
				if err := jsondiff.Decode(data, &value); err != nil {
					t.Fatalf("decode %s: %v", path, err)
				}
				expected[check.ID] = value
			}
			for _, name := range slices.Sorted(maps.Keys(files)) {
				t.Errorf("%s has unexpected entry %s with no matching catalog check", dir, name)
			}
			path := filepath.Join(scenario, "result.json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v. Run %s", err, updateCommand)
			}
			if err := schema.ValidateClusterResult(data); err != nil {
				t.Fatalf("%s fails schema validation: %v", path, err)
			}
			var doc struct {
				Runs []struct{ Results map[string]any }
			}
			if err := jsondiff.Decode(data, &doc); err != nil {
				t.Fatalf("decode %s: %v", path, err)
			}
			if got := len(doc.Runs); got != 1 {
				t.Fatalf("%s run count = %d, want 1", path, got)
			}
			if !t.Failed() {
				for _, difference := range jsondiff.Compare(expected, doc.Runs[0].Results) {
					t.Errorf("%s results differ from %s at %s. Run %s", path, dir, difference, updateCommand)
				}
			}
		})
	}
}

const updateCommand = "go test ./internal/scenario -run TestScenarios -update"

func envtestAssets() (string, error) {
	dir := os.Getenv("KUBEBUILDER_ASSETS")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate envtest assets: %w. Set KUBEBUILDER_ASSETS from setup-envtest use %s -p path", err, envtestVersion)
		}
		dir = filepath.Join(home, ".local", "share", "kubebuilder-envtest", "k8s",
			envtestVersion+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	}
	for _, binary := range []string{"kube-apiserver", "etcd"} {
		path := envtestBinary(dir, binary)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("scenario envtest needs %s. Run setup-envtest use %s and set KUBEBUILDER_ASSETS to its path", path, envtestVersion)
		}
	}
	return dir, nil
}

func envtestBinary(dir, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(dir, name)
}

const replayPageSize = 10

type replayTransportFunc func(*http.Request) (*http.Response, error)

func (f replayTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func verifyBackendAccess(t *testing.T, ctx context.Context, config *rest.Config, runner *evaluate.Evaluator, name, want string) {
	t.Helper()
	restricted := rest.CopyConfig(config)
	restricted.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return replayTransportFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/apis/monitoring.coreos.com/v1/prometheuses", "/apis/operator.victoriametrics.com/v1beta1/vmagents":
				return &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}, nil
			default:
				return next.RoundTrip(req)
			}
		})
	})
	snap, err := collect.Run(ctx, restricted, name, runner.Needs(), replayPageSize, nil)
	if err != nil {
		t.Fatal(err)
	}
	results, defects := runner.Run(ctx, snap)
	got := results["MON-020"]
	if got.Status != "ok" || got.Value != want || len(defects) != 0 {
		t.Errorf("MON-020 with namespace-only backend access = %q/%q (%s), defects %v; want ok/%q without defects",
			got.Status, got.Value, got.Reason, defects, want)
	}
}

func traceReplayPages(config *rest.Config) (*rest.Config, map[string]bool) {
	continued := make(map[string]bool)
	config = rest.CopyConfig(config)
	config.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return replayTransportFunc(func(req *http.Request) (*http.Response, error) {
			query := req.URL.Query()
			if query.Get("continue") != "" && query.Get("limit") == strconv.Itoa(replayPageSize) {
				continued[req.URL.Path] = true
			}
			return next.RoundTrip(req)
		})
	})
	return config, continued
}

func verifyReplayPages(t *testing.T, snap snapshot.Snapshot, data replayData, continued map[string]bool) {
	t.Helper()
	for key, path := range map[string]string{
		"v1/services":                        "/api/v1/services",
		"discovery.k8s.io/v1/endpointslices": "/apis/discovery.k8s.io/v1/endpointslices",
	} {
		read := snap.Kubernetes[key].Cluster
		if read.Outcome == snapshot.OK && len(data.objects.Kubernetes[key].Cluster.Items) > replayPageSize && !continued[path] {
			t.Errorf("collect.Run(%s) fetched no continuation page with limit %d", key, replayPageSize)
		}
	}
}
