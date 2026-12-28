package collect

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/util/flowcontrol"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func configFor(transport roundTripFunc) *rest.Config {
	return &rest.Config{Host: "https://cluster.example", Transport: transport, QPS: -1}
}

func wrappedConfigFor(transport roundTripFunc) *rest.Config {
	cfg := &rest.Config{Host: "https://cluster.example", QPS: -1}
	cfg.Wrap(func(http.RoundTripper) http.RoundTripper { return transport })
	return cfg
}

func run(t *testing.T, ctx context.Context, transport roundTripFunc, needs ...snapshot.Need) snapshot.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	snap, err := Run(ctx, configFor(transport), "test-cluster", map[string][]snapshot.Need{"check": needs}, 2, nil)
	if err != nil {
		t.Fatalf("Run(%v) returned error %v", needs, err)
	}
	return snap
}

func need(key string) snapshot.Need {
	return snapshot.Need{Resource: key}
}

func requireRead(t *testing.T, location string, got snapshot.Read, outcome snapshot.Outcome, count int, message string) {
	t.Helper()
	if got.Outcome != outcome || got.Items == nil || len(got.Items) != count || !strings.Contains(got.Error, message) {
		t.Errorf("read %s = %+v (items nil = %t), want outcome %q, non-nil items with length %d and error containing %q",
			location, got, got.Items == nil, outcome, count, message)
	}
}

const (
	coreDiscovery = `{"groupVersion":"v1","resources":[
		{"name":"pods","namespaced":true},{"name":"services","namespaced":true},
		{"name":"secrets","namespaced":true},{"name":"nodes","namespaced":false}]}`
	deploymentDiscovery = `{"groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true}]}`
	emptyList           = `{"items":[]}`
	forbiddenStatus     = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden",
		"message":"test-user cannot list this resource","code":403}`
)

func TestRunListFailuresKeepOtherReads(t *testing.T) {
	notFound, err := os.ReadFile("testdata/not-found.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		response *http.Response
		err      error
		outcome  snapshot.Outcome
		message  string
	}{
		{name: "internal server error", response: reply(500, "server error"), outcome: snapshot.Failed, message: "server error"},
		{name: "timeout", err: context.DeadlineExceeded, outcome: snapshot.Failed, message: "timed out"},
		{name: "dropped connection", err: io.ErrUnexpectedEOF, outcome: snapshot.Failed, message: "before receiving a response"},
		{name: "cut off response", response: reply(200, `{"items":[`), outcome: snapshot.Failed, message: "could not be decoded"},
		{name: "forbidden status", response: reply(403, forbiddenStatus), outcome: snapshot.Forbidden, message: "test-user cannot list"},
		{name: "plain text not found", response: reply(404, string(notFound)), outcome: snapshot.Unsupported, message: "404 page not found"},
		{name: "HTML bad gateway", response: reply(502, "<html>proxy unavailable</html>"), outcome: snapshot.Failed, message: "<html>proxy unavailable</html>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/api/v1":
					return reply(200, coreDiscovery), nil
				case "/api/v1/pods":
					return tc.response, tc.err
				case "/api/v1/services":
					return reply(200, `{"items":[{"metadata":{"name":"kept"}}]}`), nil
				default:
					t.Fatalf("GET %s was unexpected", req.URL.Path)
					return nil, nil
				}
			}, need("v1/pods"), need("v1/services"))
			requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, tc.outcome, 0, tc.message)
			requireRead(t, "v1/services", snap.Kubernetes["v1/services"].Cluster, snapshot.OK, 1, "")
		})
	}
}

func TestRunDiscoveryDistinguishesUnavailableAndFailedGroups(t *testing.T) {
	var paths []string
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/apis/apps/v1":
			return reply(500, "discovery error"), nil
		case "/apis/example.org/v1":
			return reply(404, "404 page not found"), nil
		case "/api/v1/services":
			return reply(200, emptyList), nil
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	}, need("v1/services"), need("v1/configmaps"), need("apps/v1/deployments"), need("apps/v1/statefulsets"),
		need("example.org/v1/examples"))
	want := []string{"/api/v1", "/apis/apps/v1", "/apis/example.org/v1", "/api/v1/services"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("request paths = %v, want %v", paths, want)
	}
	requireRead(t, "v1/services", snap.Kubernetes["v1/services"].Cluster, snapshot.OK, 0, "")
	requireRead(t, "v1/configmaps", snap.Kubernetes["v1/configmaps"].Cluster, snapshot.Unsupported, 0, "")
	requireRead(t, "apps/v1/deployments", snap.Kubernetes["apps/v1/deployments"].Cluster, snapshot.Failed, 0, "discovery error")
	requireRead(t, "apps/v1/statefulsets", snap.Kubernetes["apps/v1/statefulsets"].Cluster, snapshot.Failed, 0, "discovery error")
	requireRead(t, "example.org/v1/examples", snap.Kubernetes["example.org/v1/examples"].Cluster, snapshot.Unsupported, 0, "404 page not found")
}

func TestRunReturnsErrorWithoutAnAuthenticatedDiscoveryResponse(t *testing.T) {
	cases := []struct {
		name        string
		discovery   roundTripFunc
		wantMessage string
	}{
		{
			name: "authentication refused",
			discovery: func(*http.Request) (*http.Response, error) {
				return reply(401, "credentials rejected"), nil
			},
			wantMessage: "HTTP 401",
		},
		{
			name: "unreachable",
			discovery: func(*http.Request) (*http.Response, error) {
				return nil, io.ErrUnexpectedEOF
			},
			wantMessage: "before receiving a response",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			needs := []snapshot.Need{need("v1/pods"), need("apps/v1/deployments")}
			var paths []string
			cfg := configFor(func(req *http.Request) (*http.Response, error) {
				paths = append(paths, req.URL.Path)
				return tc.discovery(req)
			})
			snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": needs}, 2, nil)
			if !errors.Is(err, ErrDiscoveryUnavailable) {
				t.Errorf("Run without authenticated discovery returned %v, want %v", err, ErrDiscoveryUnavailable)
			}
			want := []string{"/api/v1", "/apis/apps/v1"}
			if !reflect.DeepEqual(paths, want) {
				t.Errorf("request paths = %v, want %v", paths, want)
			}
			for _, need := range needs {
				requireRead(t, need.Resource, snap.Kubernetes[need.Resource].Cluster, snapshot.Failed, 0, tc.wantMessage)
			}
		})
	}
}

func TestRunKeepsReadsWhenOneDiscoveryRequestIsUnauthorized(t *testing.T) {
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(401, "credentials rejected"), nil
		case "/apis/apps/v1":
			return reply(200, deploymentDiscovery), nil
		case "/apis/apps/v1/deployments":
			return reply(200, emptyList), nil
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	}, need("v1/pods"), need("apps/v1/deployments"))
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "HTTP 401")
	requireRead(t, "apps/v1/deployments", snap.Kubernetes["apps/v1/deployments"].Cluster, snapshot.OK, 0, "")
}

func TestRunTreatsDiscoveryResponseErrorsAsReadLimitations(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		outcome     snapshot.Outcome
		wantMessage string
	}{
		{name: "forbidden", status: 403, body: forbiddenStatus, outcome: snapshot.Failed, wantMessage: "HTTP 403"},
		{name: "absent", status: 404, body: "absent", outcome: snapshot.Unsupported, wantMessage: "HTTP 404"},
		{name: "malformed body", status: 200, body: "{", outcome: snapshot.Failed, wantMessage: "could not be decoded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/api/v1" {
					t.Fatalf("GET %s was unexpected", req.URL.Path)
				}
				return reply(tc.status, tc.body), nil
			}, need("v1/pods"))
			requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, tc.outcome, 0, tc.wantMessage)
		})
	}
}

func TestRunEmptyListEncodesAnArray(t *testing.T) {
	started := time.Now()
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		return reply(200, emptyList), nil
	}, need("v1/pods"))
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.OK, 0, "")
	finished := time.Now()
	if snap.ObservedAt == nil || snap.ObservedAt.Before(started) || snap.ObservedAt.After(finished) {
		t.Errorf("collect.Run() observedAt = %v, want a timestamp in [%s, %s]", snap.ObservedAt, started, finished)
	}
	if snap.StartedAt == nil || snap.StartedAt.Before(started) ||
		snap.ObservedAt == nil || snap.StartedAt.After(*snap.ObservedAt) {
		t.Errorf("collection start = %v, want between %v and %v", snap.StartedAt, started, snap.ObservedAt)
	}
	snap.StartedAt = nil
	snap.ObservedAt = nil
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"snapshotVersion":1,"cluster":"test-cluster","kubernetes":{"v1/pods":{"scope":"cluster","outcome":"ok","items":[]}}}`
	if string(data) != want {
		t.Errorf("snapshot JSON = %s, want %s", data, want)
	}
}

func TestRunUsesMetadataOnlyAndStripsServerFields(t *testing.T) {
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/api/v1/secrets":
			const accept = "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1"
			if got := req.Header.Get("Accept"); got != accept {
				t.Errorf("Secret Accept = %q, want %q", got, accept)
			}
			return reply(200, `{"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1","items":[{
				"metadata":{"name":"secret","namespace":"test","managedFields":[{}],
				"annotations":{"example.org/last-applied-spec":"old"}},"data":{"password":"secret-value"}}]}`), nil
		case "/api/v1/pods":
			return reply(200, `{"items":[{"metadata":{"name":"pod","managedFields":[{}],
				"annotations":{"example.org/last-applied-spec":"old","keep":"value"}},"spec":{"replicas":9007199254740993}}]}`), nil
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	}, need("v1/secrets"), need("v1/pods"))
	for resource, want := range map[string]string{
		"v1/secrets": `[{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"secret","namespace":"test"}}]`,
		"v1/pods":    `[{"metadata":{"annotations":{"keep":"value"},"name":"pod"},"spec":{"replicas":9007199254740993}}]`,
	} {
		read := snap.Kubernetes[resource].Cluster
		requireRead(t, resource, read, snapshot.OK, 1, "")
		got, err := json.Marshal(read.Items)
		if string(got) != want || err != nil {
			t.Errorf("%s items JSON = %s, %v, want %s, nil", resource, got, err, want)
		}
	}
}

func TestRunRejectsFullSecretList(t *testing.T) {
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		return reply(200, `{"kind":"SecretList","apiVersion":"v1","items":[{"data":{"token":"value"}}]}`), nil
	}, need("v1/secrets"))
	requireRead(t, "v1/secrets", snap.Kubernetes["v1/secrets"].Cluster, snapshot.Failed, 0, "metadata-only list")
}

func TestRunKeepsNamespaceOutcomesForSelectedAnchors(t *testing.T) {
	var lists []string
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/apis/apps/v1":
			return reply(200, deploymentDiscovery), nil
		case "/api/v1/pods":
			return reply(200, `{"items":[{"metadata":{"namespace":"allowed","labels":{"app":"logs"}}},
				{"metadata":{"namespace":"denied","labels":{"app":"metrics"}}},
				{"metadata":{"namespace":"excluded","labels":{"app":"other"}}}]}`), nil
		case "/apis/apps/v1/namespaces/allowed/deployments":
			lists = append(lists, req.URL.Path)
			return reply(200, `{"items":[{"metadata":{"namespace":"allowed","name":"kept"}}]}`), nil
		case "/apis/apps/v1/namespaces/denied/deployments":
			lists = append(lists, req.URL.Path)
			return reply(403, forbiddenStatus), nil
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	}, need("v1/pods"), snapshot.Need{Resource: "apps/v1/deployments", Scope: snapshot.Scope{
		Anchor: "v1/pods", LabelSelector: "app in (logs,metrics)",
	}})
	want := []string{"/apis/apps/v1/namespaces/allowed/deployments", "/apis/apps/v1/namespaces/denied/deployments"}
	if !reflect.DeepEqual(lists, want) {
		t.Errorf("namespace lists = %v, want %v", lists, want)
	}
	entry := snap.Kubernetes["apps/v1/deployments"]
	if entry.Scope != snapshot.Namespaces || len(entry.Namespaces) != 2 {
		t.Errorf("deployments entry = %+v, want two namespace reads", entry)
	}
	requireRead(t, "deployments in allowed", entry.Namespaces["allowed"], snapshot.OK, 1, "")
	requireRead(t, "deployments in denied", entry.Namespaces["denied"], snapshot.Forbidden, 0, "test-user cannot list")
}

func TestRunFallsBackToNamespaceReadsWhenClusterListsAreUnreadable(t *testing.T) {
	const (
		deployments   = "apps/v1/deployments"
		podMonitors   = "monitoring.coreos.com/v1/podmonitors"
		serviceAnchor = "v1/services"
	)
	config := configFor(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/apis/apps/v1":
			return reply(200, deploymentDiscovery), nil
		case "/apis/monitoring.coreos.com/v1":
			return reply(200, `{"groupVersion":"monitoring.coreos.com/v1","resources":[{"name":"podmonitors","namespaced":true}]}`), nil
		case "/api/v1/services":
			return reply(200, `{"items":[{"metadata":{"namespace":"monitoring","name":"operator"}}]}`), nil
		case "/apis/apps/v1/deployments":
			return reply(500, ""), nil
		case "/apis/monitoring.coreos.com/v1/podmonitors":
			return reply(403, forbiddenStatus), nil
		case "/apis/apps/v1/namespaces/monitoring/deployments", "/apis/monitoring.coreos.com/v1/namespaces/monitoring/podmonitors":
			return reply(200, `{"items":[{"metadata":{"namespace":"monitoring","name":"operator"}}]}`), nil
		default:
			t.Errorf("unexpected list request %s", req.URL.Path)
			return reply(500, ""), nil
		}
	})
	anchor := snapshot.Scope{Anchor: serviceAnchor}
	anchored := []snapshot.Need{need(serviceAnchor), {Resource: deployments, Scope: anchor}, {Resource: podMonitors, Scope: anchor}}
	cluster := []snapshot.Need{need(deployments), need(podMonitors)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	snap, err := Run(ctx, config, "test-cluster", map[string][]snapshot.Need{"anchored": anchored, "cluster": cluster}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var replay snapshot.Snapshot
	if err := json.Unmarshal(body, &replay); err != nil {
		t.Fatal(err)
	}
	for _, captured := range []snapshot.Snapshot{snap, replay} {
		clusterView, anchoredView := snapshot.View(cluster, captured), snapshot.View(anchored, captured)
		for resource, outcome := range map[string]snapshot.Outcome{deployments: snapshot.Failed, podMonitors: snapshot.Forbidden} {
			if got := clusterView[resource].(map[string]any)["outcome"]; got != string(outcome) {
				t.Errorf("cluster-wide view for %s = %v, want %s", resource, clusterView[resource], outcome)
			}
			got := anchoredView[resource].(map[string]any)
			if got["outcome"] != string(snapshot.OK) || len(got["items"].([]any)) != 1 {
				t.Errorf("anchored view for %s = %v, want one readable item", resource, got)
			}
		}
	}
}

func TestRunUnreadableAnchorLeavesDependentReadNotCollected(t *testing.T) {
	needs := []snapshot.Need{need("v1/pods"), {Resource: "apps/v1/deployments", Scope: snapshot.Scope{Anchor: "v1/pods"}}}
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/apis/apps/v1":
			return reply(200, deploymentDiscovery), nil
		case "/api/v1/pods":
			return reply(403, forbiddenStatus), nil
		default:
			t.Fatalf("GET %s was unexpected for an unreadable anchor", req.URL.Path)
			return nil, nil
		}
	}, needs...)
	entry := snap.Kubernetes["apps/v1/deployments"]
	if entry.Scope != snapshot.Namespaces || len(entry.Namespaces) != 0 {
		t.Errorf("deployments entry = %+v, want an empty namespace entry", entry)
	}
	got := snapshot.View(needs, snap)["apps/v1/deployments"]
	want := map[string]any{"outcome": "not_collected", "items": []any{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deployment view = %#v, want %#v", got, want)
	}
}

func TestRunDeadlineBeforeDiscovery(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	cfg := configFor(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("GET %s started after the collection deadline", req.URL.Path)
		return nil, nil
	})
	snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
	if !errors.Is(err, ErrDiscoveryUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run with an expired deadline returned %v, want %v and %v",
			err, ErrDiscoveryUnavailable, context.DeadlineExceeded)
	}
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.NotCollected, 0, "")
}

func TestRunRequiresADeadline(t *testing.T) {
	cfg := configFor(func(req *http.Request) (*http.Response, error) {
		t.Errorf("GET %s reached the transport with no deadline", req.URL.Path)
		return reply(200, coreDiscovery), nil
	})
	_, err := Run(context.Background(), cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
	if err == nil || !strings.Contains(err.Error(), "context with a deadline") {
		t.Errorf("Run with a context without a deadline = %v, want an error requiring a context with a deadline", err)
	}
}

func TestRunCancellationDuringList(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	snap := run(t, ctx, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/api/v1/pods":
			cancel()
			return nil, req.Context().Err()
		default:
			t.Fatalf("GET %s started after cancellation", req.URL.Path)
			return nil, nil
		}
	}, need("v1/pods"), need("v1/services"))
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "canceled")
	requireRead(t, "v1/services", snap.Kubernetes["v1/services"].Cluster, snapshot.NotCollected, 0, "")
}

func TestRunRejectsAnchoredClusterScopeEvenWithClusterWideNeed(t *testing.T) {
	cfg := configFor(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v1" {
			t.Fatalf("GET %s was sent before scope validation", req.URL.Path)
		}
		return reply(200, coreDiscovery), nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{
		"cluster-wide": {need("v1/nodes")},
		"anchored":     {need("v1/pods"), {Resource: "v1/nodes", Scope: snapshot.Scope{Anchor: "v1/pods"}}},
	}, 2, nil)
	if want := `rule "anchored" anchors cluster-scoped resource "v1/nodes" to "v1/pods"`; err == nil || err.Error() != want {
		t.Errorf("Run with anchored nodes = %v, want %q", err, want)
	}
}

func TestRunKeepsConnectionCredentialsOutOfSnapshotAndLogs(t *testing.T) {
	const token = "planted-bearer-token"
	const userinfo = "planted-user:planted-password"
	const host = "https://" + userinfo + "@cluster.example"
	const query = "planted-url-query"
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1)}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	key := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := wrappedConfigFor(func(req *http.Request) (*http.Response, error) {
		if req.URL.User != nil {
			t.Error("request URL carries user information")
		}
		if req.Header.Get("Authorization") != "Bearer "+token {
			t.Error("request did not carry the configured bearer token")
		}
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/api/v1/pods":
			return reply(403, "denied: "+token+" "+string(cert)+" "+string(key)+" "+host), nil
		case "/api/v1/services":
			return nil, errors.New("connection broke: " + token + " " + string(cert) + " " + host)
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	})
	cfg.Host = host
	cfg.BearerToken = token
	cfg.CertData = cert
	cfg.KeyData = key
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	snap, err := Run(ctx, cfg, host+"?token="+query,
		map[string][]snapshot.Need{"check": {need("v1/pods"), need("v1/services")}}, 2, logger)
	if err != nil {
		t.Fatal(err)
	}
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Forbidden, 0, "denied")
	requireRead(t, "v1/services", snap.Kubernetes["v1/services"].Cluster, snapshot.Failed, 0, "before receiving a response")
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "Kubernetes collection finished") {
		t.Error("injected debug log did not contain the collection event")
	}
	for name, planted := range map[string]string{
		"bearer token": token, "client certificate": string(cert), "client key": string(key), "URL user information": userinfo,
		"URL username": "planted-user", "URL password": "planted-password",
		"URL query": query,
	} {
		quoted, err := json.Marshal(strings.TrimSpace(planted))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, quoted[1:len(quoted)-1]) {
			t.Errorf("snapshot contains the planted %s", name)
		}
		if strings.Contains(log.String(), strings.TrimSpace(planted)) ||
			strings.Contains(log.String(), string(quoted[1:len(quoted)-1])) {
			t.Errorf("log contains the planted %s", name)
		}
	}
}

func TestRunRedactsBearerTokenReadFromFile(t *testing.T) {
	const token = "planted-file-bearer-token"
	tokenFile := t.TempDir() + "/token"
	if err := os.WriteFile(tokenFile, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := configFor(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		auth := req.Header.Get("Authorization")
		if auth != "Bearer "+token {
			t.Error("request did not carry the bearer token from the file")
		}
		return reply(403, "denied: "+auth), nil
	})
	cfg.BearerTokenFile = tokenFile
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	read := snap.Kubernetes["v1/pods"].Cluster
	requireRead(t, "v1/pods", read, snapshot.Forbidden, 0, "denied")
	if strings.Contains(read.Error, token) {
		t.Error("snapshot contains the planted bearer token from the file")
	}
}

func TestRunCallsExecPluginWithoutStdin(t *testing.T) {
	const env = "FLEET_MANAGER_TEST_EXEC_PLUGIN"
	const token = "test-exec-bearer-token"
	if os.Getenv(env) != "" {
		var request struct {
			Spec struct {
				Interactive bool
			}
		}
		if err := json.Unmarshal([]byte(os.Getenv("KUBERNETES_EXEC_INFO")), &request); err != nil {
			t.Fatalf("decode KUBERNETES_EXEC_INFO: %v", err)
		}
		if request.Spec.Interactive {
			t.Fatal("KUBERNETES_EXEC_INFO spec.interactive = true, want false")
		}
		if n, err := os.Stdin.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("plugin stdin read = (%d, %v), want (0, EOF)", n, err)
		}
		_, err := io.WriteString(os.Stdout,
			`{"apiVersion":"client.authentication.k8s.io/v1","kind":"ExecCredential","status":{"token":"`+token+`"}}`)
		if err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := wrappedConfigFor(func(req *http.Request) (*http.Response, error) {
		if got := req.Header.Get("Authorization"); got != "Bearer "+token {
			t.Error("request did not carry the exec plugin's bearer token")
		}
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		return reply(200, emptyList), nil
	})
	cfg.ExecProvider = &clientcmdapi.ExecConfig{
		Command:          executable,
		Args:             []string{"-test.run=^TestRunCallsExecPluginWithoutStdin$"},
		Env:              []clientcmdapi.ExecEnvVar{{Name: env, Value: t.TempDir()}},
		APIVersion:       "client.authentication.k8s.io/v1",
		InteractiveMode:  clientcmdapi.AlwaysExecInteractiveMode,
		StdinUnavailable: true,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
	if err != nil {
		t.Fatalf("Run with exec plugin returned %v, want nil", err)
	}
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.OK, 0, "")
	if got := cfg.ExecProvider.InteractiveMode; got != clientcmdapi.AlwaysExecInteractiveMode {
		t.Errorf("caller exec interactive mode = %q, want %q", got, clientcmdapi.AlwaysExecInteractiveMode)
	}
}

func TestRunListPageSize(t *testing.T) {
	cases := []struct {
		pageSize int64
		limit    string
	}{
		{pageSize: -1, limit: "500"},
		{pageSize: 0, limit: "500"},
		{pageSize: 1, limit: "1"},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cfg := configFor(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/api/v1" {
				return reply(200, coreDiscovery), nil
			}
			if got := req.URL.Query().Get("limit"); got != tc.limit {
				t.Errorf("list limit for pageSize %d = %q, want %q", tc.pageSize, got, tc.limit)
			}
			return reply(200, emptyList), nil
		})
		snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, tc.pageSize, nil)
		cancel()
		if err != nil {
			t.Fatalf("Run with pageSize %d returned %v, want nil", tc.pageSize, err)
		}
		requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.OK, 0, "")
	}
}

type waitLimiter struct {
	flowcontrol.RateLimiter
	wait func(context.Context) error
}

func (l waitLimiter) Wait(ctx context.Context) error {
	return l.wait(ctx)
}

func TestRunRateLimitRefusalStopsListRequests(t *testing.T) {
	cases := []struct {
		name       string
		admissions int
		outcome    snapshot.Outcome
	}{
		{name: "first page", admissions: 1, outcome: snapshot.NotCollected},
		{name: "continuation", admissions: 2, outcome: snapshot.Failed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			cfg := configFor(func(req *http.Request) (*http.Response, error) {
				requests++
				if requests > tc.admissions {
					t.Errorf("GET %s reached the transport after the rate limiter refused it", req.URL)
					return reply(200, emptyList), nil
				}
				if req.URL.Path == "/api/v1" {
					return reply(200, coreDiscovery), nil
				}
				return reply(200, page("discarded", "next")), nil
			})
			admissions := 0
			cfg.RateLimiter = waitLimiter{wait: func(context.Context) error {
				if admissions == tc.admissions {
					return context.DeadlineExceeded
				}
				admissions++
				return nil
			}}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
			if err != nil {
				t.Fatalf("Run with rate limit refusal returned %v, want nil", err)
			}
			if requests != tc.admissions {
				t.Errorf("transport requests = %d, want %d", requests, tc.admissions)
			}
			requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, tc.outcome, 0, "request rate limit")
		})
	}
}

func TestRunKeepsBoundedRedactedPlainTextDiagnostics(t *testing.T) {
	const (
		limit    = 8192
		token    = "test-echoed-bearer-token"
		first    = "test proxy denies " + token
		redacted = "HTTP 403: test proxy denies [redacted]"
	)
	cases := []struct{ name, body, message string }{
		{
			name:    "at the limit",
			body:    first + strings.Repeat(".", limit-len(first)),
			message: redacted + strings.Repeat(".", limit-len(first)),
		},
		{
			name:    "above the limit",
			body:    first + "\n" + strings.Repeat(".", limit-len(first)),
			message: redacted + " [truncated]",
		},
		{
			name:    "credential crosses the read limit",
			body:    strings.Repeat(".", limit-4) + token,
			message: "HTTP 403: " + strings.Repeat(".", limit-4) + " [truncated]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := configFor(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/api/v1" {
					return reply(200, coreDiscovery), nil
				}
				return reply(403, tc.body), nil
			})
			cfg.BearerToken = token
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			snap, err := Run(ctx, cfg, "test", map[string][]snapshot.Need{"check": {need("v1/pods")}}, 2, nil)
			if err != nil {
				t.Fatalf("Run with a %d-byte 403 response returned %v, want nil", len(tc.body), err)
			}
			read := snap.Kubernetes["v1/pods"].Cluster
			requireRead(t, "v1/pods", read, snapshot.Forbidden, 0, "")
			if read.Error != tc.message {
				t.Errorf("diagnostic length = %d, want %d, diagnostic starts with %q, want %q",
					len(read.Error), len(tc.message), read.Error[:min(50, len(read.Error))], tc.message[:min(50, len(tc.message))])
			}
		})
	}
}

func TestRunProjectsPodsBeforeSnapshot(t *testing.T) {
	pods := need("v1/pods")
	pods.Projection = &snapshot.Projection{
		Fields: []string{"spec.containers.image"},
		Env:    []string{"ENDPOINT", "FROM_SECRET"},
	}
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		return reply(200, `{"items":[{
			"kind":"Pod","apiVersion":"v1","metadata":{"name":"app","namespace":"default","annotations":{"drop":"value"}},
			"spec":{"containers":[{"name":"app","image":"image","args":["drop"],"env":[
				{"name":"ENDPOINT","value":"https://user:password@example.test/path"},
				{"name":"ENDPOINT_HEADERS","value":"token"},
				{"name":"FROM_SECRET","valueFrom":{"secretKeyRef":{"name":"config","key":"endpoint"}}}
			],"envFrom":[{"configMapRef":{"name":"app"}}]}]}
		}]}`), nil
	}, pods)
	items := snap.Kubernetes[pods.Resource].Cluster.Items
	got, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"apiVersion":"v1","kind":"Pod","metadata":{"name":"app","namespace":"default"},"spec":{"containers":[{"env":[{"name":"ENDPOINT","value":"https://example.test/path"},{"name":"FROM_SECRET","valueFrom":{"secretKeyRef":{"key":"endpoint","name":"config"}}}],"envFrom":[{"configMapRef":{"name":"app"}}],"image":"image","name":"app"}]}}]`
	if string(got) != want {
		t.Errorf("collect.Run() pod items = %s, want %s", got, want)
	}
}

func TestRunRejectsNamedNeedsBeforeContactingKubernetes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	config := configFor(func(req *http.Request) (*http.Response, error) {
		t.Errorf("collector sent %s %s, want no Kubernetes request for an unsupported named get", req.Method, req.URL.Path)
		return reply(http.StatusInternalServerError, ""), nil
	})
	needs := map[string][]snapshot.Need{"check": {
		{Resource: "apps/v1/deployments"},
		{Resource: "v1/secrets", Scope: snapshot.Scope{Anchor: "apps/v1/deployments"}, Names: []string{"vmagent"}},
	}}
	got, err := Run(ctx, config, "test-cluster", needs, 0, nil)
	if got.Kubernetes != nil || err == nil || !strings.Contains(err.Error(), `needs a named get of "v1/secrets"`) {
		t.Errorf("Run with a named Secret returned snapshot %+v and error %v, want no snapshot and a named-get error",
			got, err)
	}
}

func TestDecodeScrapeJobsLimitsDecompressedBytes(t *testing.T) {
	const document = "scrape_configs: [{job_name: serviceScrape/apps/sample/0}]"
	for _, tc := range []struct {
		name string
		size int
		want bool
	}{
		{"at the limit", maxScrapeConfigBytes, true},
		{"over the limit", maxScrapeConfigBytes + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var compressed bytes.Buffer
			writer := gzip.NewWriter(&compressed)
			if _, err := io.WriteString(writer, strings.Repeat(" ", tc.size-len(document)-1)+"\n"+document); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			jobs, valid := decodeScrapeJobs(compressed.Bytes())
			if valid != tc.want {
				t.Fatalf("decodeScrapeJobs at %d bytes accepted=%t, want %t", tc.size, valid, tc.want)
			}
			if valid && !reflect.DeepEqual(jobs, []any{"serviceScrape/apps/sample/0"}) {
				t.Errorf("decoded job names = %v, want the sample job", jobs)
			}
		})
	}
}

func TestRunReadsNamedSecretOnlyForSelectedDerivedNeed(t *testing.T) {
	pm := need(snapshot.PlatformMonitorings)
	agents := snapshot.Need{Resource: snapshot.VMAgents, Scope: snapshot.Scope{Anchor: pm.Resource}}
	derived := snapshot.Need{Resource: snapshot.ScrapeJobs, Derived: &snapshot.NamedConfigurationNeed{}}
	for _, tc := range []struct {
		name  string
		needs []snapshot.Need
		want  int
	}{
		{"ordinary reads only", []snapshot.Need{pm, agents}, 0},
		{"derived fact", []snapshot.Need{pm, agents, derived}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets := 0
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/monitoring.netcracker.com/v1":
					return reply(200, `{"groupVersion":"monitoring.netcracker.com/v1","resources":[{"name":"platformmonitorings","namespaced":true}]}`), nil
				case "/apis/monitoring.netcracker.com/v1/platformmonitorings":
					return reply(200, `{"items":[{"metadata":{"namespace":"monitoring","name":"platform","uid":"installation-id"}}]}`), nil
				case "/apis/operator.victoriametrics.com/v1beta1":
					return reply(200, `{"groupVersion":"operator.victoriametrics.com/v1beta1","resources":[{"name":"vmagents","namespaced":true}]}`), nil
				case "/apis/operator.victoriametrics.com/v1beta1/namespaces/monitoring/vmagents":
					return reply(200, `{"items":[{"metadata":{"namespace":"monitoring","name":"other"}},{"metadata":{"namespace":"monitoring","name":"k8s","ownerReferences":[{"apiVersion":"monitoring.netcracker.com/v1","kind":"PlatformMonitoring","name":"platform","uid":"installation-id","controller":true}]}}]}`), nil
				case "/api/v1/namespaces/monitoring/secrets/vmagent-k8s":
					gets++
					return reply(404, "missing"), nil
				default:
					t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					return reply(404, ""), nil
				}
			}, tc.needs...)
			if gets != tc.want {
				t.Errorf("named Secret GETs = %d, want %d", gets, tc.want)
			}
			if _, found := snap.Derived[snapshot.ScrapeJobs]; found != (tc.want > 0) {
				t.Errorf("scrape job fact present = %t with %d expected GETs", found, tc.want)
			}
		})
	}
}

func TestScrapeJobFactsKeepsKnownAgentsWhenAnotherNamespaceIsForbidden(t *testing.T) {
	platform := func(namespace string) any {
		return map[string]any{"metadata": map[string]any{
			"name": "platform", "namespace": namespace, "uid": namespace + "-uid",
		}}
	}
	agent := map[string]any{"metadata": map[string]any{
		"name": "k8s", "namespace": "readable",
		"ownerReferences": []any{map[string]any{
			"apiVersion": "monitoring.netcracker.com/v1", "kind": "PlatformMonitoring",
			"name": "platform", "uid": "readable-uid", "controller": true,
		}},
	}}
	snap := snapshot.Snapshot{Kubernetes: map[string]snapshot.Entry{
		snapshot.PlatformMonitorings: {Scope: snapshot.Cluster, Cluster: snapshot.Read{
			Outcome: snapshot.OK, Items: []any{platform("readable"), platform("denied")},
		}},
		snapshot.VMAgents: {Scope: snapshot.Namespaces, Namespaces: map[string]snapshot.Read{
			"readable": {Outcome: snapshot.OK, Items: []any{agent}},
			"denied":   {Outcome: snapshot.Forbidden},
		}},
	}}
	var requested [][2]string
	read := ScrapeJobFacts(snap, func(namespace, name string) (int, []byte) {
		requested = append(requested, [2]string{namespace, name})
		return http.StatusNotFound, nil
	})
	if want := [][2]string{{"readable", "vmagent-k8s"}}; !reflect.DeepEqual(requested, want) {
		t.Errorf("named GETs = %v, want %v", requested, want)
	}
	if read.Outcome != snapshot.OK || len(read.Items) != 2 {
		t.Fatalf("scrape job read outcome=%s, count=%d, want ok and two records", read.Outcome, len(read.Items))
	}
	for i, want := range []string{"failed", "absent"} {
		if got := read.Items[i].(map[string]any)["outcome"]; got != want {
			t.Errorf("record %v outcome = %v, want %s", read.Items[i], got, want)
		}
	}
}

func TestProfilingSignals(t *testing.T) {
	tests := []struct {
		name, tool, config string
		want               []any
		valid              bool
	}{
		{
			name: "alloy signals from component declarations and trace output",
			tool: "alloy",
			config: `
pyroscope.ebpf "profiles" { forward_to = [] }
prometheus.scrape "metrics" { forward_to = [] }
beyla.ebpf "requests" { output { traces = [otelcol.processor.batch.requests.input] } }
otelcol.processor.batch "requests" { output {} }
`,
			want: []any{"metrics", "profiles", "traces"}, valid: true,
		},
		{
			name: "alloy has no trace route and ignores commented components",
			tool: "alloy",
			config: `
// pyroscope.ebpf "ignored" {}
/* prometheus.scrape "ignored" {} */
beyla.ebpf "requests" { output { traces = [] } }
otelcol.receiver.otlp "network" { output {} }
`,
			want: []any{}, valid: true,
		},
		{
			name: "alloy config is malformed",
			tool: "alloy", config: `prometheus.scrape "unfinished" {`, valid: false,
		},
		{
			name: "beyla OTLP traces and metrics",
			tool: "beyla",
			// editorconfig-checker-disable
			config: `
otel_traces_export:
  endpoint: http://otel-collector:4318
otel_metrics_export:
  endpoint: http://otel-collector:4318
`,
			// editorconfig-checker-enable
			want: []any{"metrics", "traces"}, valid: true,
		},
		{
			name: "beyla prometheus metrics only",
			tool: "beyla", config: "prometheus_export:\n  port: 9090", want: []any{"metrics"}, valid: true,
		},
		{
			name: "beyla has no enabled exporters",
			tool: "beyla", config: "prometheus_export:\n  port: 0", want: []any{}, valid: true,
		},
		{
			name: "beyla config is malformed",
			tool: "beyla", config: "prometheus_export: [", valid: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, valid := profilingSignals(tc.tool, tc.config)
			if valid != tc.valid || !slices.Equal(got, tc.want) {
				t.Errorf("profilingSignals() = %v, %t; want %v, %t", got, valid, tc.want, tc.valid)
			}
		})
	}
}

func TestRunReadsOnlyMountedProfilingConfigMap(t *testing.T) {
	deployments := snapshot.Need{
		Resource: "apps/v1/deployments",
		Projection: &snapshot.Projection{
			Args: []string{"run"},
			Fields: []string{
				"spec.template.spec.containers.name", "spec.template.spec.containers.image",
				"spec.template.spec.containers.volumeMounts", "spec.template.spec.volumes",
			},
		},
	}
	profiling := snapshot.Need{
		Resource: snapshot.ProfilingConfigs, Projection: &snapshot.Projection{Keys: []string{"config.alloy"}},
		Derived: &snapshot.NamedConfigurationNeed{Resource: "v1/configmaps", Get: true},
	}
	var gets int
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/apis/apps/v1":
			return reply(200, `{"groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true}]}`), nil
		case "/apis/apps/v1/deployments":
			return reply(200, `{"items":[
				{"metadata":{"namespace":"profiling","name":"mounted"},
				"spec":{"template":{"spec":{
					"containers":[{"name":"alloy","image":"mirror.example.org:5000/grafana/alloy:v1",
					"args":["run","/etc/alloy/custom.alloy","--credential=synthetic-argument-marker"],
					"volumeMounts":[{"name":"config","mountPath":"/etc/alloy/custom.alloy","subPath":"custom.alloy"}]}],
					"volumes":[{"name":"config","configMap":{"name":"mounted-alloy"}}]
				}}}},
				{"metadata":{"namespace":"profiling","name":"private"},
				"spec":{"template":{"spec":{
					"containers":[{"name":"alloy","image":"grafana/alloy:v1",
					"args":["run","/etc/alloy/config.alloy"],
					"volumeMounts":[{"name":"config","mountPath":"/etc/alloy"}]}],
					"volumes":[{"name":"config","secret":{"secretName":"private-alloy"}}]
				}}}}
			]}`), nil
		case "/api/v1/namespaces/profiling/configmaps/mounted-alloy":
			gets++
			return reply(200, `{"data":{"custom.alloy":"prometheus.scrape \"test\" {}","other":"synthetic-config-marker"}}`), nil
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			return reply(404, ""), nil
		}
	}, deployments, profiling)
	if gets != 1 {
		t.Errorf("named ConfigMap reads = %d, want 1", gets)
	}
	body, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"synthetic-argument-marker", "synthetic-config-marker", "prometheus.scrape"} {
		if bytes.Contains(body, []byte(marker)) {
			t.Errorf("snapshot retained %q", marker)
		}
	}
	facts := snap.Derived[snapshot.ProfilingConfigs].Items
	expected := []any{
		map[string]any{"resource": deployments.Resource, "namespace": "profiling", "workload": "mounted",
			"container": "alloy", "tool": "alloy", "signals": []any{"metrics"}},
		map[string]any{"resource": deployments.Resource, "namespace": "profiling", "workload": "private",
			"container": "alloy", "tool": "alloy"},
	}
	if !reflect.DeepEqual(facts, expected) {
		t.Errorf("profiling config facts = %v, want %v", facts, expected)
	}
	for status, want := range map[int]string{http.StatusBadGateway: "failed", http.StatusNotFound: ""} {
		read := ProfilingConfigFacts(snap, map[string]bool{"config.alloy": true}, func(string, string) (int, map[string]string) {
			return status, nil
		})
		if got, _ := read.Items[0].(map[string]any)["outcome"].(string); got != want {
			t.Errorf("mounted ConfigMap HTTP %d outcome = %q, want %q", status, got, want)
		}
	}
}

func TestRunProjectsOnlyMongoDBMonitorSecretKeyPresence(t *testing.T) {
	const canary = "synthetic-private-marker"
	tests := []struct {
		name, body, outcome string
		status              int
		keys                []string
	}{
		{"referenced keys", `{"data":{"username":"` + canary + `","password":"` + canary + `","unreferenced":"` + canary + `"}}`,
			"ok", http.StatusOK, []string{"password", "username"}},
		{"successful response without data", `{}`, "ok", http.StatusOK, []string{}},
		{"absent", canary, "absent", http.StatusNotFound, []string{}},
		{"forbidden", canary, "unavailable", http.StatusForbidden, []string{}},
		{"malformed", `{"data":{"username":"` + canary, "unavailable", http.StatusOK, []string{}},
		{"oversized", `{"data":{"username":"` + strings.Repeat(canary, maxSecretResponseBytes/len(canary)+1) + `"}}`,
			"unavailable", http.StatusOK, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gets := 0
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/netcracker.com/v1alpha1":
					return reply(200, `{"groupVersion":"netcracker.com/v1alpha1","resources":[{"name":"mongodbsupplservices","namespaced":true}]}`), nil
				case "/apis/netcracker.com/v1alpha1/mongodbsupplservices":
					return reply(200, `{"items":[{"metadata":{"namespace":"mongo","name":"mongo"},"spec":{"prometheusExporter":{"install":true}}}]}`), nil
				case "/apis/monitoring.coreos.com/v1":
					return reply(200, `{"groupVersion":"monitoring.coreos.com/v1","resources":[{"name":"servicemonitors","namespaced":true}]}`), nil
				case "/apis/monitoring.coreos.com/v1/servicemonitors":
					return reply(200, `{"items":[{"metadata":{"namespace":"mongo","name":"mongodb-prometheus-exporter-service-monitor"},"spec":{"endpoints":[{"basicAuth":{"username":{"name":"credentials","key":"username"},"password":{"name":"credentials","key":"password"}}}]}},{"metadata":{"namespace":"other","name":"mongodb-prometheus-exporter-service-monitor"},"spec":{"endpoints":[{"basicAuth":{"username":{"name":"unrelated","key":"username"}}}]}}]}`), nil
				case "/api/v1/namespaces/mongo/secrets/credentials":
					gets++
					return reply(tc.status, tc.body), nil
				default:
					t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					return reply(404, ""), nil
				}
			}, need(snapshot.MongoDBServices), need(snapshot.ServiceMonitors),
				snapshot.Need{Resource: snapshot.MongoDBAuth, Derived: &snapshot.NamedConfigurationNeed{}})
			if gets != 1 {
				t.Errorf("MongoDB credential Secret GET count = %d, want 1", gets)
			}
			facts := snap.Derived[snapshot.MongoDBAuth]
			want := []any{map[string]any{
				"namespace": "mongo", "name": "credentials", "keys": tc.keys, "outcome": tc.outcome,
			}}
			if !reflect.DeepEqual(facts.Items, want) {
				t.Errorf("MongoDB key facts = %v, want %v", facts.Items, want)
			}
			body, err := json.Marshal(snap)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(body, []byte(canary)) {
				t.Error("snapshot contains the private response marker")
			}
		})
	}
}
