package collect

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

type pageReply struct {
	token string
	code  int
	body  string
}

func page(name, next string) string {
	return versionedPage(name, next, "")
}

func versionedPage(name, next, version string) string {
	return fmt.Sprintf(`{"metadata":{"continue":%q,"resourceVersion":%q},"items":[{"metadata":{"name":%q}}]}`,
		next, version, name)
}

func runPages(t *testing.T, replies ...pageReply) snapshot.Snapshot {
	t.Helper()
	calls := 0
	snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1":
			return reply(200, coreDiscovery), nil
		case "/api/v1/pods":
			if calls >= len(replies) {
				t.Fatalf("unexpected pod request with continue token %q after %d requests", req.URL.Query().Get("continue"), calls)
			}
			current := replies[calls]
			calls++
			if got := req.URL.Query().Get("limit"); got != "2" {
				t.Errorf("pod list limit = %q, want %q", got, "2")
			}
			if got := req.URL.Query().Get("continue"); got != current.token {
				t.Errorf("pod list continue = %q, want %q", got, current.token)
			}
			return reply(current.code, current.body), nil
		case "/api/v1/services":
			return reply(200, `{"items":[{"metadata":{"name":"kept"}}]}`), nil
		default:
			t.Fatalf("GET %s was unexpected", req.URL.Path)
			return nil, nil
		}
	}, need("v1/pods"), need("v1/services"))
	if calls != len(replies) {
		t.Errorf("pod list requests = %d, want %d", calls, len(replies))
	}
	requireRead(t, "v1/services", snap.Kubernetes["v1/services"].Cluster, snapshot.OK, 1, "")
	return snap
}

func TestRunCollectsAllPages(t *testing.T) {
	snap := runPages(t,
		pageReply{token: "", code: 200, body: versionedPage("first", "next+/=", "42")},
		pageReply{token: "next+/=", code: 200, body: page("second", "last")},
		pageReply{token: "last", code: 200, body: versionedPage("third", "", "42")},
	)
	read := snap.Kubernetes["v1/pods"].Cluster
	requireRead(t, "v1/pods", read, snapshot.OK, 3, "")
	requireNames(t, read, "first", "second", "third")
}

func TestRunRejectsPagesWithoutAnItemsArray(t *testing.T) {
	cases := []struct{ name, fields string }{
		{name: "null items", fields: `,"items":null`},
		{name: "missing items"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("first page", func(t *testing.T) {
				snap := runPages(t, pageReply{code: 200, body: `{"metadata":{}` + tc.fields + "}"})
				requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "valid items array")
			})
			t.Run("continuation", func(t *testing.T) {
				snap := runPages(t,
					pageReply{code: 200, body: page("first", "next")},
					pageReply{token: "next", code: 200, body: `{"metadata":{}` + tc.fields + "}"},
				)
				requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "valid items array")
			})
		})
	}
}

func TestRunRejectsPagesWithDifferentResourceVersions(t *testing.T) {
	snap := runPages(t,
		pageReply{code: 200, body: page("first", "next")},
		pageReply{token: "next", code: 200, body: versionedPage("second", "last", "42")},
		pageReply{token: "last", code: 200, body: versionedPage("third", "", "43")},
	)
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "resource versions")
}

func TestRunDiscardsPagesWhenMiddlePageFails(t *testing.T) {
	snap := runPages(t,
		pageReply{token: "", code: 200, body: page("first", "middle")},
		pageReply{token: "middle", code: 502, body: "could not get the middle page"},
	)
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "could not get the middle page")
}

func TestRunRestartsExpiredListFromFirstPage(t *testing.T) {
	snap := runPages(t,
		pageReply{token: "", code: 200, body: versionedPage("stale", "expired", "42")},
		pageReply{token: "expired", code: 410, body: page("ignored", "replacement")},
		pageReply{token: "", code: 200, body: versionedPage("fresh", "valid", "43")},
		pageReply{token: "valid", code: 200, body: versionedPage("last", "", "43")},
	)
	read := snap.Kubernetes["v1/pods"].Cluster
	requireRead(t, "v1/pods", read, snapshot.OK, 2, "")
	requireNames(t, read, "fresh", "last")
}

func TestRunStopsAfterContinueExpiresAgain(t *testing.T) {
	snap := runPages(t,
		pageReply{token: "", code: 200, body: page("stale", "expired")},
		pageReply{token: "expired", code: 410, body: "continue token expired"},
		pageReply{token: "", code: 200, body: page("also-stale", "new-token")},
		pageReply{token: "new-token", code: 410, body: "continue token expired again"},
	)
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "continue token expired again")
}

func TestRunDoesNotRestartGoneOnFirstPage(t *testing.T) {
	snap := runPages(t, pageReply{token: "", code: 410, body: "list unavailable"})
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "list unavailable")
}

func TestRunRejectsRepeatedContinueToken(t *testing.T) {
	snap := runPages(t,
		pageReply{token: "", code: 200, body: page("first", "repeated")},
		pageReply{token: "repeated", code: 200, body: page("second", "repeated")},
	)
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "repeated a continue token")
}

func TestRunCancellationDiscardsPagesWithFreshContinueTokens(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pages := 0
	snap := run(t, ctx, func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1" {
			return reply(200, coreDiscovery), nil
		}
		if pages == 3 {
			t.Fatalf("GET %s reached the transport after cancellation", req.URL)
		}
		pages++
		if pages == 3 {
			cancel()
		}
		return reply(200, page("discarded", fmt.Sprint(pages))), nil
	}, need("v1/pods"))
	if pages != 3 {
		t.Errorf("pod list requests = %d, want 3", pages)
	}
	requireRead(t, "v1/pods", snap.Kubernetes["v1/pods"].Cluster, snapshot.Failed, 0, "interrupted")
}

func requireNames(t *testing.T, read snapshot.Read, want ...string) {
	t.Helper()
	var names []string
	for _, item := range read.Items {
		object, _ := item.(map[string]any)
		metadata, _ := object["metadata"].(map[string]any)
		name, _ := metadata["name"].(string)
		names = append(names, name)
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("listed pod names = %v, want %v", names, want)
	}
}
