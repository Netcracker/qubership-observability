package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/render"
	"github.com/Netcracker/qubership-observability/fleet-manager/web"
)

func newRenderCommand(logs *logOptions, version string) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "render RESULT_OR_DIRECTORY...",
		Short:   "Build an HTML report from cluster results",
		Long:    "Build a self-contained HTML report from collect results. Directories include only top-level .json files.",
		Example: "  fleet-manager render cluster.json\n  fleet-manager render first.json second.json -o comparison.html",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errors.New("provide a result file or directory (try fleet-manager render cluster.json)")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, paths []string) error {
			if output == "" {
				return errors.New("--output requires an HTML file path")
			}
			inputs, err := render.Load(paths...)
			if err != nil {
				return fmt.Errorf("%w (check the path or regenerate the result with fleet-manager collect)", err)
			}
			if len(inputs) == 0 {
				logs.active.WarnContext(cmd.Context(), "No results found. Specify a result file or a directory containing .json files")
			}
			if output != "-" {
				sources := make([]string, 0, len(inputs))
				for _, input := range inputs {
					sources = append(sources, input.Path())
				}
				if err := fileoutput.CheckPaths(sources, output); err != nil {
					return err
				}
			}
			report, err := render.Assemble(inputs, time.Now, version)
			if err != nil {
				return err
			}
			if output == "-" {
				html, err := render.HTML(web.Template(), report)
				if err != nil {
					return err
				}
				if _, err := cmd.OutOrStdout().Write(html); err != nil {
					return fmt.Errorf("write report to stdout: %w (use -o with a writable file)", err)
				}
				return nil
			}
			if err := render.Write(output, web.Template(), report); err != nil {
				return fmt.Errorf("%w (use -o with a file in a writable directory)", err)
			}
			logs.active.InfoContext(cmd.Context(), "Report saved. Open this file in a browser", "path", output)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "report.html", "HTML file to replace (- for stdout)")
	return cmd
}
