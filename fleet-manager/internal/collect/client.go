package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/util/flowcontrol"
)

const requestNotStarted = -1

type client struct {
	base        *url.URL
	http        *http.Client
	limiter     flowcontrol.RateLimiter
	credentials []string
}

type requestAuthorizationKey struct{}

type authorizationRecorder struct {
	http.RoundTripper
}

func (t authorizationRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if authorization, ok := req.Context().Value(requestAuthorizationKey{}).(*string); ok {
		*authorization = req.Header.Get("Authorization")
	}
	return t.RoundTripper.RoundTrip(req)
}

func newClient(config *rest.Config) (*client, error) {
	if config == nil {
		return nil, errors.New("Kubernetes client configuration is required")
	}
	base, _, err := rest.DefaultServerUrlFor(config)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, errors.New("Kubernetes API server address must be an HTTP or HTTPS URL")
	}
	credentials := connectionCredentials(config, base.User)
	clearURLCredentials(base)

	transportConfig := *config
	if config.ExecProvider != nil {
		transportConfig.ExecProvider = config.ExecProvider.DeepCopy()
		transportConfig.ExecProvider.InteractiveMode = clientcmdapi.NeverExecInteractiveMode
	}
	transportConfig.Wrap(func(transport http.RoundTripper) http.RoundTripper {
		return authorizationRecorder{transport}
	})
	httpClient, err := rest.HTTPClientFor(&transportConfig)
	if err != nil {
		return nil, errors.New("cannot configure Kubernetes HTTP transport; check the TLS and authentication settings")
	}
	httpCopy := *httpClient
	httpCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	limiter := config.RateLimiter
	if limiter == nil && config.QPS >= 0 {
		qps, burst := config.QPS, config.Burst
		if qps == 0 {
			qps = rest.DefaultQPS
		}
		if burst == 0 {
			burst = rest.DefaultBurst
		}
		limiter = flowcontrol.NewTokenBucketRateLimiter(qps, burst)
	}
	return &client{base: base, http: &httpCopy, limiter: limiter, credentials: credentials}, nil
}

func clearURLCredentials(endpoint *url.URL) {
	endpoint.User = nil
	endpoint.RawQuery = ""
	endpoint.ForceQuery = false
	endpoint.Fragment = ""
	endpoint.RawFragment = ""
}

func connectionCredentials(config *rest.Config, user *url.Userinfo) []string {
	if config == nil {
		return nil
	}
	values := []string{config.BearerToken, config.Password, string(config.CertData), string(config.KeyData)}
	if user != nil {
		password, _ := user.Password()
		values = append(values, user.String(), user.Username()+":"+password, password)
	}
	return values
}

func redactCluster(cluster string, credentials []string) string {
	if endpoint, err := url.Parse(cluster); err == nil && endpoint.Host != "" &&
		(endpoint.Scheme == "http" || endpoint.Scheme == "https") {
		clearURLCredentials(endpoint)
		cluster = endpoint.String()
	}
	return redactor(credentials...)(cluster)
}

func redactor(values ...string) func(string) string {
	var replacements []string
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			replacements = append(replacements, trimmed, "[redacted]")
		}
	}
	return strings.NewReplacer(replacements...).Replace
}

func (c *client) get(ctx context.Context, segments []string, query url.Values, accept string, target any) (int, string) {
	if ctx.Err() != nil {
		return requestNotStarted, ""
	}
	if c.limiter != nil {
		if err := c.limiter.Wait(ctx); err != nil {
			return requestNotStarted, "collection deadline reached while waiting for the request rate limit"
		}
	}
	endpoint := c.base.JoinPath(segments...)
	endpoint.RawQuery = query.Encode()
	var authorization string
	requestContext := context.WithValue(ctx, requestAuthorizationKey{}, &authorization)
	req, err := http.NewRequestWithContext(requestContext, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, "cannot build Kubernetes API request"
	}
	req.Header.Set("Accept", accept)
	resp, err := c.http.Do(req)
	if err != nil {
		var networkError net.Error
		switch {
		case errors.Is(err, context.Canceled):
			return 0, "Kubernetes API request canceled"
		case errors.As(err, &networkError) && networkError.Timeout():
			return 0, "Kubernetes API request timed out"
		default:
			return 0, "Kubernetes API request failed before receiving a response"
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, c.responseMessage(resp, authorization)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "Kubernetes API response ended before the body was read"
	}
	if err := json.Unmarshal(data, target); err != nil {
		return resp.StatusCode, "Kubernetes API response could not be decoded"
	}
	return http.StatusOK, ""
}

func (c *client) responseMessage(resp *http.Response, authorization string) string {
	const maxErrorBytes = 8192
	prefix := fmt.Sprintf("HTTP %d", resp.StatusCode)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes+1))
	if err != nil {
		return prefix
	}
	truncated := len(body) > maxErrorBytes
	if !truncated {
		var status struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &status) == nil && status.Message != "" {
			body = []byte(status.Message)
		}
	}
	_, credential, _ := strings.Cut(authorization, " ")
	values := slices.Concat([]string{authorization, credential}, c.credentials)
	message := redactor(values...)(string(body))
	if truncated {
		message, _, _ = strings.Cut(trimPartialCredential(message, values), "\n")
	}
	if len(message) > maxErrorBytes {
		message = strings.ToValidUTF8(message[:maxErrorBytes], "")
		truncated = true
	}
	message = strings.TrimSpace(message)
	if truncated {
		message = strings.TrimSpace(message + " [truncated]")
	}
	if message != "" {
		return prefix + ": " + message
	}
	return prefix
}

func trimPartialCredential(message string, values []string) string {
	longest := 0
	for _, value := range values {
		value = strings.TrimSpace(value)
		for size := min(len(message), len(value)-1); size > longest; size-- {
			if strings.HasSuffix(message, value[:size]) {
				longest = size
				break
			}
		}
	}
	return message[:len(message)-longest]
}
