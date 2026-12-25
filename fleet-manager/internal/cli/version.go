package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
	"github.com/Netcracker/qubership-observability/fleet-manager/schema"
)

func newVersionCommand(build buildversion.Info) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Print the build, schema, and catalog versions",
		Example: "  fleet-manager version",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var output strings.Builder
			fmt.Fprintln(&output, build.Version)
			for _, detail := range []struct{ label, value string }{
				{"Revision", build.Revision},
				{"Commit time", build.Time},
				{"Modified", build.Modified},
			} {
				if detail.value != "" {
					fmt.Fprintf(&output, "%s: %s\n", detail.label, detail.value)
				}
			}
			fmt.Fprintf(&output, "Schema: %s\nCatalog: %s %s\n", schema.Version, rules.CatalogID, rules.CatalogDate)
			_, err := fmt.Fprint(cmd.OutOrStdout(), output.String())
			return err
		},
	}
}
