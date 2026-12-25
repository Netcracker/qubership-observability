package cli

import (
	"bytes"
	"fmt"
	"io/fs"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"
	"k8s.io/apimachinery/pkg/api/validate/content"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/rbac"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func newRBACCommand(pack fs.FS) *cobra.Command {
	var name, account, namespace string
	var tokenSecret bool
	cmd := &cobra.Command{
		Use:   "rbac",
		Short: "Print Kubernetes manifests for the built-in checks' read access",
		// editorconfig-checker-disable
		Long: `Print YAML for an administrator to review. Bind the ClusterRole to the collector's identity.
With --service-account, the YAML includes the account and binding without a token Secret.
After applying the manifests, request a short-lived token with:
  kubectl create token <name> --namespace <namespace> --duration <d>
MongoDB monitoring needs a separate grant for the Secrets named by its ServiceMonitor.`,
		// editorconfig-checker-enable
		Example: "  fleet-manager rbac > reader.yaml\n  fleet-manager rbac --service-account reader --namespace default > account.yaml",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if name == "" {
				return fmt.Errorf("--name requires a ClusterRole name")
			}
			if problems := content.IsPathSegmentName(name); len(problems) > 0 {
				return fmt.Errorf("invalid --name %q: %s", name, problems[0])
			}
			if cmd.Flags().Changed("namespace") && account == "" {
				return fmt.Errorf("--namespace requires --service-account")
			}
			if tokenSecret && account == "" {
				return fmt.Errorf("--token-secret requires --service-account")
			}
			if cmd.Flags().Changed("service-account") {
				if problems := validation.IsDNS1123Subdomain(account); len(problems) > 0 {
					return fmt.Errorf("--service-account %q must be a DNS subdomain", account)
				}
				if problems := validation.IsDNS1123Label(namespace); len(problems) > 0 {
					return fmt.Errorf("--namespace %q must be a DNS label", namespace)
				}
			}
			needs, err := snapshot.RuleNeeds(pack)
			if err != nil {
				return err
			}
			var output bytes.Buffer
			encoder := yaml.NewEncoder(&output)
			encoder.SetIndent(2)
			for _, object := range rbac.Manifests(needs, name, account, namespace, tokenSecret) {
				if err := encoder.Encode(object); err != nil {
					return fmt.Errorf("encode RBAC manifest: %w", err)
				}
			}
			if err := encoder.Close(); err != nil {
				return fmt.Errorf("finish RBAC manifests: %w", err)
			}
			if _, err := output.WriteTo(cmd.OutOrStdout()); err != nil {
				return fmt.Errorf("write RBAC manifests: %w", err)
			}
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&name, "name", "fleet-manager-reader", "ClusterRole name")
	flags.StringVar(&account, "service-account", "", "Also print a ServiceAccount and ClusterRoleBinding")
	flags.StringVar(&namespace, "namespace", "fleet-manager", "Existing namespace (requires --service-account)")
	flags.BoolVar(&tokenSecret, "token-secret", false, "Also print a token Secret (requires --service-account). The token does not expire.")
	return cmd
}
