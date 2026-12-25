package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/evaluate"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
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
		Use:     "collect",
		Short:   "Check one Kubernetes cluster and write its result",
		Long:    "Check one cluster and write JSON. The default is the current kubeconfig context.\nExit 0 means the result was written, even if some reads failed.\nExit 2 means discovery could not reach or authenticate to the API.",
		Example: "  fleet-manager collect -o cluster.json\n  fleet-manager collect --context demo -o demo.json",
		Args:    cobra.NoArgs,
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
	flags.StringVarP(&options.output, "output", "o", "", "Result JSON (default <cluster-name>.json, replaces existing files, - for stdout)")
	flags.DurationVar(&options.timeout, "timeout", 5*time.Minute, "Deadline for Kubernetes reads")
	flags.Float32Var(&options.qps, "qps", 20, "Maximum average Kubernetes requests per second")
	flags.IntVar(&options.burst, "burst", 40, "Maximum burst of Kubernetes requests")
	flags.StringVar(&options.dumpSnapshot, "dump-snapshot", "", "Save a sensitive snapshot (may contain credentials)")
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

	started := time.Now()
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
		logger.InfoContext(ctx, "Reading Kubernetes resources", "timeout", o.timeout.String())
		readCtx, cancel := context.WithTimeout(ctx, o.timeout)
		var deadlineReached bool
		snap, deadlineReached, err = collect.RunTargetWithStatus(readCtx, connection, runner.Needs(), 0, logger)
		cancel()
		if errors.Is(err, collect.ErrDiscoveryUnavailable) {
			return fmt.Errorf("%w (check network access, TLS settings, and credentials)", err)
		}
		if err != nil {
			return err
		}
		if deadlineReached {
			run.Outcome = "partial"
		}
	}
	if snap.ObservedAt != nil {
		run.Observed = *snap.ObservedAt
		run.Started = run.Observed
		if snap.StartedAt != nil && !snap.StartedAt.After(run.Observed) {
			run.Started = *snap.StartedAt
		}
	} else {
		run.Observed = time.Now()
	}

	output := o.output
	if output == "" {
		output = clusterFilename.Replace(snap.Cluster) + ".json"
	}
	inputs := connection.InputPaths()
	if o.fromSnapshot != "" {
		inputs = append(inputs, o.fromSnapshot)
	}
	var destinations []string
	if output != "-" {
		destinations = append(destinations, output)
	}
	if o.dumpSnapshot != "" {
		destinations = append(destinations, o.dumpSnapshot)
	}
	if err := fileoutput.CheckPaths(inputs, destinations...); err != nil {
		return err
	}

	logger.InfoContext(ctx, "Evaluating checks")
	results, _ := runner.Run(ctx, snap)
	doc, err := result.Build(result.Input{
		Cluster: snap.Cluster, Context: connection.ContextName,
		VerificationTarget: result.VerificationTarget{
			Context: connection.VerificationContext, ExplicitKubeconfig: connection.ExplicitKubeconfig,
			Connection: connection.Connection,
		},
		Catalog:  runner.Catalog(),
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
	if err := result.Write(output, doc); err != nil {
		return fmt.Errorf("%w (use -o with a file in a writable directory)", err)
	}
	logger.InfoContext(ctx, "Result saved. Run fleet-manager render with this file", "path", output,
		"outcome", run.Outcome, "elapsed", time.Since(started).Round(time.Millisecond).String())
	return nil
}

var clusterFilename = strings.NewReplacer("%", "%25", "/", "%2F", "\\", "%5C")
