// Package target resolves Kubernetes connection flags for collection.
package target

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/spf13/pflag"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// ErrInvalidTarget indicates a connection setup error that prevents collection from starting.
var ErrInvalidTarget = errors.New("invalid Kubernetes target")

// Options holds the connection and cluster name flags for one target.
type Options struct {
	// ClusterName overrides the name of the cluster in the result.
	ClusterName     string
	kubeconfig      string
	tokenFile       string
	overrides       clientcmd.ConfigOverrides
	connectionFlags *pflag.FlagSet
}

// AddFlags registers the connection and cluster name flags on flags.
func (o *Options) AddFlags(flags *pflag.FlagSet) {
	names := clientcmd.RecommendedConfigOverrideFlags("")
	names.AuthOverrideFlags.Username = clientcmd.FlagInfo{}
	names.AuthOverrideFlags.Password = clientcmd.FlagInfo{}
	names.ContextOverrideFlags.Namespace = clientcmd.FlagInfo{}
	names.ClusterOverrideFlags.APIServer.ShortName = "s"
	o.connectionFlags = pflag.NewFlagSet("", pflag.ContinueOnError)
	clientcmd.BindOverrideFlags(&o.overrides, o.connectionFlags, names)
	o.connectionFlags.StringVar(&o.tokenFile, "token-file", "", "Path to the file containing the bearer token")
	flags.AddFlagSet(o.connectionFlags)
	flags.StringVar(&o.kubeconfig, "kubeconfig", "", "Path to the kubeconfig file")
	flags.StringVar(&o.ClusterName, "cluster-name", "", "Result name (defaults to the context name, required without a matching context)")
}

// Target holds the connection configuration and the redacted target identity for collection.
type Target struct {
	Config              *rest.Config
	ClusterName         string
	ContextName         string
	VerificationContext string
	ExplicitKubeconfig  bool
	Connection          *ConnectionPrerequisites
	credentials         []string
	inputPaths          []string
}

// ConnectionPrerequisites records how to restore a live collection's connection.
// Flags contains option names without their values.
type ConnectionPrerequisites struct {
	KubeconfigFromEnv bool     `json:"kubeconfigFromEnv,omitempty"`
	InCluster         bool     `json:"inCluster,omitempty"`
	NoContext         bool     `json:"noContext,omitempty"`
	ProxyEnvironment  []string `json:"proxyEnvironment,omitempty"`
	Flags             []string `json:"flags,omitempty"`
}

// Credentials returns a copy of the input credential values to mask in diagnostics.
func (t Target) Credentials() []string {
	return slices.Clone(t.credentials)
}

// InputPaths returns the kubeconfig and credential files used for this target.
func (t Target) InputPaths() []string {
	return slices.Clone(t.inputPaths)
}

// Resolve reads the Kubernetes connection settings for one target.
// The configuration is for a non-interactive client. Setup errors wrap [ErrInvalidTarget].
func (o *Options) Resolve() (Target, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = o.kubeconfig
	connection := &ConnectionPrerequisites{
		KubeconfigFromEnv: rules.ExplicitPath == "" && os.Getenv(clientcmd.RecommendedConfigPathEnvVar) != "",
	}
	if o.connectionFlags != nil {
		o.connectionFlags.VisitAll(func(flag *pflag.Flag) {
			if flag.Changed && flag.Name != clientcmd.FlagContext {
				connection.Flags = append(connection.Flags, flag.Name)
			}
		})
	}
	rules.WarnIfAllMissing = false
	rules.MigrationRules = nil

	overrides := o.overrides
	if o.tokenFile != "" {
		if overrides.AuthInfo.Token != "" {
			return Target{}, invalid("use either --token or --token-file")
		}
		token, err := os.ReadFile(o.tokenFile)
		if err != nil {
			return Target{}, invalid("cannot read --token-file")
		}
		overrides.AuthInfo.Token = strings.TrimSpace(string(token))
		if overrides.AuthInfo.Token == "" {
			return Target{}, invalid("--token-file must contain a bearer token")
		}
	}

	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &overrides)
	raw, err := loader.RawConfig()
	if err != nil {
		return Target{}, invalid("cannot load kubeconfig (check --kubeconfig, KUBECONFIG, or ~/.kube/config)")
	}
	contextName := overrides.CurrentContext
	if contextName == "" {
		contextName = raw.CurrentContext
	}
	kubeconfigContext := contextName
	selected := raw.Contexts[contextName]
	if contextName != "" && selected == nil {
		return Target{}, invalid("kubeconfig context does not exist (run kubectl config get-contexts with the same --kubeconfig if supplied, then select --context)")
	}

	config, err := loader.ClientConfig()
	if err != nil {
		return Target{}, invalid("cannot configure Kubernetes connection from the kubeconfig and connection flags (check --kubeconfig and the current context)")
	}
	if config.Username != "" || config.Password != "" {
		return Target{}, invalid("Kubernetes basic authentication is unsupported")
	}
	o.applyImpersonation(config)
	endpoint, _, err := rest.DefaultServerUrlFor(config)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return Target{}, invalid("Kubernetes API server address must be an HTTP or HTTPS URL")
	}

	if overrides.AuthInfo.Token != "" {
		if endpoint.Scheme == "http" {
			return Target{}, invalid("--token and --token-file require HTTPS to protect bearer tokens in transit")
		}
		config.BearerTokenFile = o.tokenFile
	}

	clusterName := overrides.Context.Cluster
	if clusterName == "" && selected != nil {
		clusterName = selected.Cluster
	}
	cluster := raw.Clusters[clusterName]
	// client-go falls back to in-cluster access when the loaded settings supply no API server.
	connection.InCluster = overrides.ClusterInfo.Server == "" && (cluster == nil || cluster.Server == "")
	connection.NoContext = !connection.InCluster && kubeconfigContext == ""
	connection.ProxyEnvironment = proxyEnvironment(config, endpoint)
	credentials := append(ConnectionCredentials(config, endpoint), overrides.AuthInfo.Token)
	if cluster != nil {
		credentials = append(credentials, urlCredentials(parseURL(cluster.Server))...)
	}
	if selected != nil {
		user := overrides.Context.AuthInfo
		if user == "" {
			user = selected.AuthInfo
		}
		if auth := raw.AuthInfos[user]; auth != nil {
			credentials = append(credentials, auth.Token, auth.Password, string(auth.ClientCertificateData),
				string(auth.ClientKeyData))
		}
	}
	credentials = append(credentials, urlCredentials(parseURL(overrides.ClusterInfo.Server))...)

	if selected != nil {
		cluster := raw.Clusters[selected.Cluster]
		if cluster == nil ||
			(overrides.Context.Cluster != "" && overrides.Context.Cluster != selected.Cluster) ||
			(overrides.ClusterInfo.Server != "" && !contextMatchesServer(cluster, raw.AuthInfos[selected.AuthInfo], endpoint)) {
			contextName = ""
		}
	}

	if connection.InCluster {
		contextName = ""
	}
	verificationContext := ""
	if !connection.InCluster && RedactClusterName(kubeconfigContext, credentials) == kubeconfigContext {
		verificationContext = kubeconfigContext
	}

	name := strings.TrimSpace(o.ClusterName)
	if name == "" {
		name = contextName
	}
	if strings.TrimSpace(name) == "" {
		return Target{}, invalid("--cluster-name is required when no kubeconfig context points to the selected cluster")
	}
	name = RedactClusterName(name, credentials)
	ClearURLCredentials(endpoint)
	config.Host = endpoint.String()
	var inputPaths []string
	for _, path := range rules.GetLoadingPrecedence() {
		if _, err := os.Stat(path); err == nil {
			inputPaths = append(inputPaths, path)
		}
	}
	for _, path := range []string{o.tokenFile, config.BearerTokenFile, config.CAFile, config.CertFile, config.KeyFile} {
		if path != "" {
			inputPaths = append(inputPaths, path)
		}
	}
	return Target{
		Config:              NonInteractiveConfig(config),
		ClusterName:         name,
		ContextName:         RedactClusterName(contextName, credentials),
		VerificationContext: verificationContext,
		ExplicitKubeconfig:  rules.ExplicitPath != "",
		Connection:          connection,
		credentials:         credentials,
		inputPaths:          inputPaths,
	}, nil
}

func proxyEnvironment(config *rest.Config, endpoint *url.URL) []string {
	if config.Proxy != nil || endpoint.Hostname() == "localhost" || net.ParseIP(endpoint.Hostname()).IsLoopback() {
		return nil
	}
	key := strings.ToUpper(endpoint.Scheme) + "_PROXY"
	if name := firstSetEnv(key); name != "" {
		names := []string{name}
		if noProxy := firstSetEnv("NO_PROXY"); noProxy != "" {
			names = append(names, noProxy)
		}
		return names
	}
	return nil
}

func firstSetEnv(name string) string {
	for _, key := range []string{name, strings.ToLower(name)} {
		if os.Getenv(key) != "" {
			return key
		}
	}
	return ""
}

func contextMatchesServer(cluster *clientcmdapi.Cluster, auth *clientcmdapi.AuthInfo, resolved *url.URL) bool {
	settings := &rest.Config{
		Host: cluster.Server,
		TLSClientConfig: rest.TLSClientConfig{
			Insecure: cluster.InsecureSkipTLSVerify,
			CAFile:   cluster.CertificateAuthority,
			CAData:   cluster.CertificateAuthorityData,
		},
	}
	if auth != nil {
		settings.CertFile, settings.CertData = auth.ClientCertificate, auth.ClientCertificateData
	}
	base, _, err := rest.DefaultServerUrlFor(settings)
	if err != nil {
		return false
	}
	return base.Scheme == resolved.Scheme && strings.EqualFold(base.Host, resolved.Host) &&
		strings.TrimSuffix(base.EscapedPath(), "/") == strings.TrimSuffix(resolved.EscapedPath(), "/")
}

func (o *Options) applyImpersonation(config *rest.Config) {
	auth := o.overrides.AuthInfo
	if config.Impersonate.UserName == "" && auth.Impersonate != "" {
		config.Impersonate = rest.ImpersonationConfig{
			UserName: auth.Impersonate,
			UID:      auth.ImpersonateUID,
			Groups:   auth.ImpersonateGroups,
		}
	}
}

func invalid(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidTarget, message)
}

func parseURL(value string) *url.URL {
	endpoint, _ := url.Parse(value)
	return endpoint
}
