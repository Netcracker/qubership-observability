package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/rbac"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

type listedCheck struct {
	ID                         string   `json:"id"`
	Row                        string   `json:"row"`
	Reads                      []string `json:"reads"`
	InstallationDependentReads []string `json:"installationDependentReads"`
}

func newChecksCommand() *cobra.Command {
	checks := &cobra.Command{
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		Use:     "checks",
		Short:   "Inspect the built-in checks",
		Example: "  fleet-manager checks list",
	}
	var output string
	list := &cobra.Command{
		Use:   "list",
		Short: "List check IDs, report rows, and Kubernetes reads",
		Long: `List the built-in checks without a kubeconfig or a cluster connection.
Brackets show object names. Reads marked (installation-specific names)
can use other object names. A change of namespace alone does not count.
JSON lists these reads in installationDependentReads.
rbac grants only the default Secret names. For separate grants, see docs/Design.md#rbac.`,
		Example: "  fleet-manager checks list\n  fleet-manager checks list -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if output != "table" && output != "json" {
				return fmt.Errorf("invalid --output %q (use table or json)", output)
			}
			rows, err := embeddedChecks()
			if err != nil {
				return fmt.Errorf("load embedded checks: %w", err)
			}
			if output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(rows)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			if _, err := fmt.Fprintln(w, "ID\tREPORT ROW\tREADS"); err != nil {
				return err
			}
			for _, row := range rows {
				reads := slices.Clone(row.Reads)
				for i, read := range reads {
					if slices.Contains(row.InstallationDependentReads, read) {
						reads[i] += " (installation-specific names)"
					}
				}
				if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", row.ID, row.Row, strings.Join(reads, ", ")); err != nil {
					return err
				}
			}
			return w.Flush()
		},
	}
	list.Flags().StringVarP(&output, "output", "o", "table", "Output format (table, json)")
	checks.AddCommand(list)
	return checks
}

func embeddedChecks() ([]listedCheck, error) {
	pack := rules.Embedded()
	c, err := catalog.Build(pack, catalog.Identity{ID: rules.CatalogID, Date: rules.CatalogDate})
	if err != nil {
		return nil, err
	}
	needs, err := snapshot.RuleNeeds(pack)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(c.Nodes))
	for _, node := range c.Nodes {
		names[node.ID] = node.Name
	}
	rows := make([]listedCheck, 0, len(c.Checks))
	for _, check := range c.Checks {
		// Catalog node IDs start with root.area, followed by the report's groups.
		root, rest, _ := strings.Cut(check.Node, ".")
		area, _, _ := strings.Cut(rest, ".")
		row := names[root] + " / " + names[root+"."+area] + " / " + check.Title
		reads := make([]string, 0, len(needs[check.ID]))
		dependent := []string{}
		for _, need := range needs[check.ID] {
			read := checkRead(need)
			reads = append(reads, read)
			if need.Derived != nil && need.Derived.NameScope == snapshot.InstallationSpecificNames {
				dependent = append(dependent, read)
			}
		}
		slices.Sort(reads)
		slices.Sort(dependent)
		rows = append(rows, listedCheck{
			ID: check.ID, Row: row, Reads: slices.Compact(reads),
			InstallationDependentReads: slices.Compact(dependent),
		})
	}
	slices.SortFunc(rows, func(a, b listedCheck) int { return strings.Compare(a.ID, b.ID) })
	return rows, nil
}

func checkRead(need snapshot.Need) string {
	group, resource, names := rbac.ResourceRead(need)
	if group == "" {
		group = "core"
	}
	read := group + "/" + resource
	if len(names) > 0 {
		names = slices.Clone(names)
		slices.Sort(names)
		read += "[" + strings.Join(names, ",") + "]"
	}
	return read
}
