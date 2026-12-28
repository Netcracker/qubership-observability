package target

import (
	"net/url"
	"slices"
	"strings"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// NonInteractiveConfig returns a shallow copy with a separate exec configuration that disables stdin.
func NonInteractiveConfig(config *rest.Config) *rest.Config {
	copy := *config
	if config.ExecProvider != nil {
		copy.ExecProvider = config.ExecProvider.DeepCopy()
		copy.ExecProvider.InteractiveMode = clientcmdapi.NeverExecInteractiveMode
	}
	return &copy
}

// ClearURLCredentials removes user information, the query, and the fragment from endpoint.
func ClearURLCredentials(endpoint *url.URL) {
	endpoint.User = nil
	endpoint.RawQuery = ""
	endpoint.ForceQuery = false
	endpoint.Fragment = ""
	endpoint.RawFragment = ""
}

// ConnectionCredentials returns the configured credentials to redact from diagnostics and cluster names.
// Either argument may be nil.
func ConnectionCredentials(config *rest.Config, endpoint *url.URL) []string {
	values := urlCredentials(endpoint)
	if config != nil {
		values = append(values, config.BearerToken, config.Password, string(config.CertData), string(config.KeyData))
	}
	return values
}

func urlCredentials(endpoint *url.URL) []string {
	if endpoint == nil {
		return nil
	}
	values := []string{endpoint.RawQuery, endpoint.Fragment}
	if user := endpoint.User; user != nil {
		password, _ := user.Password()
		values = append(values, user.String(), user.Username()+":"+password, password, user.Username())
	}
	for _, parameters := range endpoint.Query() {
		values = append(values, parameters...)
	}
	return values
}

// RedactClusterName clears URL credentials from names that are URLs and masks credential values in any name.
func RedactClusterName(name string, credentials []string) string {
	if endpoint, err := url.Parse(name); err == nil && endpoint.Host != "" &&
		(endpoint.Scheme == "http" || endpoint.Scheme == "https") {
		ClearURLCredentials(endpoint)
		name = endpoint.String()
	}
	return Redactor(credentials...)(name)
}

// Redactor returns a function that replaces nonblank credential values with "[redacted]".
func Redactor(values ...string) func(string) string {
	credentials := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			credentials = append(credentials, trimmed)
		}
	}
	slices.SortFunc(credentials, func(a, b string) int { return len(b) - len(a) })
	replacements := make([]string, 0, 2*len(credentials))
	for _, credential := range credentials {
		replacements = append(replacements, credential, "[redacted]")
	}
	return strings.NewReplacer(replacements...).Replace
}
