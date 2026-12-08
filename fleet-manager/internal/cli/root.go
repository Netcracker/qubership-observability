// Package cli implements the Fleet Manager commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/collect"
)

// Run executes args with the given output streams. It returns 0 on success,
// 2 if Kubernetes discovery cannot reach or authenticate to the API, or 1 for other errors.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var logs logOptions
	root := newRootCommand(&logs)
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}

	logger, logErr := logs.logger(stderr)
	if logErr != nil {
		logger = slog.New(slog.NewTextHandler(stderr, nil))
	}
	logger.ErrorContext(ctx, err.Error(), "command", cmd.CommandPath())
	if errors.Is(err, collect.ErrDiscoveryUnavailable) {
		return 2
	}
	return 1
}

func newRootCommand(logs *logOptions) *cobra.Command {
	build := buildversion.Current()
	root := &cobra.Command{
		Use:           "fleet-manager",
		Short:         "Check Kubernetes observability installations and build reports",
		Version:       build.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			logger, err := logs.logger(cmd.ErrOrStderr())
			logs.active = logger
			return err
		},
	}
	flags := root.PersistentFlags()
	flags.StringVar(&logs.level, "log-level", "info", "Minimum log level (debug, info, warn, error)")
	flags.StringVar(&logs.format, "log-format", "text", "Log format (text, json)")
	root.AddCommand(newCollectCommand(logs, build.Version), newRenderCommand(build.Version), newVersionCommand(build))
	return root
}

type logOptions struct {
	level  string
	format string
	active *slog.Logger
}

func (o *logOptions) logger(w io.Writer) (*slog.Logger, error) {
	var options slog.HandlerOptions
	switch o.level {
	case "debug":
		options.Level = slog.LevelDebug
	case "info":
		options.Level = slog.LevelInfo
	case "warn":
		options.Level = slog.LevelWarn
	case "error":
		options.Level = slog.LevelError
	default:
		return nil, fmt.Errorf("invalid --log-level %q (use debug, info, warn, or error)", o.level)
	}
	switch o.format {
	case "text":
		return slog.New(slog.NewTextHandler(w, &options)), nil
	case "json":
		return slog.New(slog.NewJSONHandler(w, &options)), nil
	default:
		return nil, fmt.Errorf("invalid --log-format %q (use text or json)", o.format)
	}
}
