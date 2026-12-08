package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/result"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

type collectOptions struct {
	target       target.Options
	output       string
	timeout      time.Duration
	qps          float32
	burst        int
	dumpSnapshot string
	fromSnapshot string
}

func newCollectCommand(logs *logOptions, version string) *cobra.Command {
	var options collectOptions
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "Check one Kubernetes cluster and write its result",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			flags := cmd.Flags()
			if flags.Changed("output") && options.output == "" {
				return errors.New("--output requires a path or - for stdout")
			}
			if flags.Changed("from-snapshot") && options.fromSnapshot == "" {
				return errors.New("--from-snapshot requires a path")
			}
			if flags.Changed("dump-snapshot") && options.dumpSnapshot == "" {
				return errors.New("--dump-snapshot requires a path")
			}
			return options.run(cmd.Context(), cmd.OutOrStdout(), logs.active, version)
		},
	}
	flags := cmd.Flags()
	options.target.AddFlags(flags)
	flags.StringVarP(&options.output, "output", "o", "", "Path to the result (defaults to <cluster-name>.json, - for stdout)")
	flags.DurationVar(&options.timeout, "timeout", 5*time.Minute, "Deadline for Kubernetes reads")
	flags.Float32Var(&options.qps, "qps", 20, "Maximum average Kubernetes requests per second")
	flags.IntVar(&options.burst, "burst", 40, "Maximum burst of Kubernetes requests")
	flags.StringVar(&options.dumpSnapshot, "dump-snapshot", "", "Path to save the collected snapshot")
	flags.StringVar(&options.fromSnapshot, "from-snapshot", "", "Path to a snapshot to evaluate without connecting to Kubernetes")
	cmd.MarkFlagsMutuallyExclusive("dump-snapshot", "from-snapshot")
	return cmd
}

func (o collectOptions) run(ctx context.Context, stdout io.Writer, logger *slog.Logger, version string) error {
	if o.timeout <= 0 {
		return fmt.Errorf("--timeout %s must be greater than zero", o.timeout)
	}
	if o.qps <= 0 || math.IsNaN(float64(o.qps)) || math.IsInf(float64(o.qps), 0) {
		return fmt.Errorf("--qps %v must be a positive, finite number", o.qps)
	}
	if o.burst <= 0 {
		return fmt.Errorf("--burst %d must be greater than zero", o.burst)
	}

	var connection target.Target
	var snap snapshot.Snapshot
	var err error
	if o.fromSnapshot != "" {
		snap, err = loadSnapshot(o.fromSnapshot, o.target.ClusterName)
	} else {
		connection, err = o.target.Resolve()
	}
	if err != nil {
		return err
	}
	if o.fromSnapshot == "" {
		connection.Config.QPS = o.qps
		connection.Config.Burst = o.burst
		connection.ConfigureKubernetesLogging(logger)
	}

	identity := catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate}
	runner, err := evaluate.Load(ctx, rules.Embedded(), identity, logger)
	if err != nil {
		return fmt.Errorf("load embedded checks: %w", err)
	}

	run := result.RunInfo{
		ID: rand.Text(), CollectorVersion: version, Outcome: "completed", Started: time.Now(),
	}
	if o.fromSnapshot == "" {
		readCtx, cancel := context.WithTimeout(ctx, o.timeout)
		var deadlineReached bool
		snap, deadlineReached, err = collect.RunTargetWithStatus(readCtx, connection, runner.Needs(), 0, logger)
		cancel()
		if err != nil {
			return err
		}
		if deadlineReached {
			run.Outcome = "partial"
		}
	}
	run.Observed = time.Now()

	output := o.output
	if output == "" {
		output = clusterFilename.Replace(snap.Cluster) + ".json"
	}
	if output != "-" {
		for _, path := range []string{o.dumpSnapshot, o.fromSnapshot} {
			if path != "" && samePath(output, path) {
				return fmt.Errorf("result path %q and snapshot path %q refer to the same file", output, path)
			}
		}
	}

	results, _ := runner.Run(ctx, snap)
	doc, err := result.Build(result.Input{
		Cluster: snap.Cluster, Context: connection.ContextName, Catalog: runner.Catalog(),
		Snapshot: snap, Results: results, Run: run,
	})
	if err != nil {
		return err
	}
	if o.dumpSnapshot != "" {
		if err := writeSnapshot(o.dumpSnapshot, snap); err != nil {
			return err
		}
	}
	if output == "-" {
		return result.WriteTo(stdout, doc)
	}
	return result.Write(output, doc)
}

var clusterFilename = strings.NewReplacer("%", "%25", "/", "%2F", "\\", "%5C")

func samePath(a, b string) bool {
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	if aErr == nil && bErr == nil {
		return os.SameFile(aInfo, bInfo)
	}
	aDir, aErr := filepath.EvalSymlinks(filepath.Dir(a))
	bDir, bErr := filepath.EvalSymlinks(filepath.Dir(b))
	if aErr == nil && bErr == nil {
		a = filepath.Join(aDir, filepath.Base(a))
		b = filepath.Join(bDir, filepath.Base(b))
	}
	aAbs, aErr := filepath.Abs(a)
	bAbs, bErr := filepath.Abs(b)
	return aErr == nil && bErr == nil && aAbs == bAbs
}
