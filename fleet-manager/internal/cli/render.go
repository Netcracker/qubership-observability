package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/render"
	"github.com/Netcracker/qubership-observability/fleet-manager/web"
)

func newRenderCommand(version string) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "render [result file or directory]...",
		Short: "Build an HTML report from cluster results",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, paths []string) error {
			inputs, err := render.Load(paths...)
			if err != nil {
				return err
			}
			sources := make([]string, 0, len(inputs))
			for _, input := range inputs {
				sources = append(sources, input.Path())
			}
			if err := fileoutput.CheckPaths(sources, output); err != nil {
				return err
			}
			report, err := render.Assemble(inputs, time.Now, version)
			if err != nil {
				return err
			}
			return render.Write(output, web.Template(), report)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "report.html", "Path to the HTML report")
	return cmd
}
