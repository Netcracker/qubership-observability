package snapshot_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

func TestSnapshotJSONRoundTrip(t *testing.T) {
	data := snapshot.Snapshot{
		SnapshotVersion: snapshot.Version,
		Cluster:         "test",
		Kubernetes: map[string]snapshot.Entry{
			"apps/v1/deployments": namespaceReads(map[string]snapshot.Read{
				"logging":    {Outcome: snapshot.Forbidden, Error: "HTTP 403"},
				"monitoring": {Outcome: snapshot.OK, Items: []any{map[string]any{"generation": int64(9007199254740993)}}},
				"ops":        {Outcome: snapshot.OK},
			}),
			"v1/configmaps": namespaceReads(nil),
			"v1/nodes":      clusterRead(snapshot.OK, map[string]any{"generation": int64(9007199254740993)}),
			"v1/services":   clusterRead(snapshot.OK),
		},
	}
	want := strings.Join([]string{
		`{"snapshotVersion":1,"cluster":"test","kubernetes":{`,
		`"apps/v1/deployments":{"scope":"namespaces","namespaces":{`,
		`"logging":{"outcome":"forbidden","items":[],"error":"HTTP 403"},`,
		`"monitoring":{"outcome":"ok","items":[{"generation":9007199254740993}]},`,
		`"ops":{"outcome":"ok","items":[]}}},`,
		`"v1/configmaps":{"scope":"namespaces","namespaces":{}},`,
		`"v1/nodes":{"scope":"cluster","outcome":"ok","items":[{"generation":9007199254740993}]},`,
		`"v1/services":{"scope":"cluster","outcome":"ok","items":[]}}}`,
	}, "")

	got := marshalSnapshot(t, data)
	if !equalJSON(t, got, want) {
		t.Errorf("marshal snapshot = %s, want %s", got, want)
	}
	var decoded snapshot.Snapshot
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatalf("unmarshal snapshot %s: %v", want, err)
	}
	if got := marshalSnapshot(t, decoded); !equalJSON(t, got, want) {
		t.Errorf("marshal decoded snapshot = %s, want %s", got, want)
	}
}

func TestSnapshotJSONRoundTripsObservationTimeAndDerivedFacts(t *testing.T) {
	const body = `{
		"snapshotVersion":1,"cluster":"fixture","kubernetes":{},
		"observedAt":"2026-12-07T08:30:04.25Z",
		"derived":{
			"jobs":{"outcome":"ok","items":[{"number":9007199254740993}]},
			"targets":{"outcome":"forbidden","items":[],"error":"HTTP 403"}
		}
	}`
	var decoded snapshot.Snapshot
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	wantTime := time.Date(2026, 12, 7, 8, 30, 4, 250000000, time.UTC)
	if got := decoded.ObservedAt; got == nil || !got.Equal(wantTime) {
		t.Errorf("decoded observedAt = %v, want %s", got, wantTime)
	}
	if got := marshalSnapshot(t, decoded); !equalJSON(t, got, body) {
		t.Errorf("marshal decoded snapshot = %s, want %s", got, body)
	}
}

func TestSnapshotJSONRejectsInvalidVersion(t *testing.T) {
	for _, test := range []struct {
		name, body, found string
	}{
		{"missing version", `{"cluster":"test","kubernetes":{}}`, "snapshotVersion is missing"},
		{"null version", `{"snapshotVersion":null,"cluster":"test","kubernetes":{}}`, "snapshotVersion is missing or null"},
		{"zero version", `{"snapshotVersion":0,"cluster":"test","kubernetes":{}}`, "snapshotVersion 0"},
		{"unsupported version", `{"snapshotVersion":2,"cluster":"test","kubernetes":{}}`, "snapshotVersion 2"},
		{"unsupported version with different entry format",
			`{"snapshotVersion":2,"cluster":"test","kubernetes":{"v1/services":{"scope":"future"}}}`, "snapshotVersion 2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var snap snapshot.Snapshot
			err := json.Unmarshal([]byte(test.body), &snap)
			const supported = "supported version is 1"
			if err == nil || !strings.Contains(err.Error(), test.found) || !strings.Contains(err.Error(), supported) {
				t.Errorf("unmarshal %s returned %v, want an error containing %q and %q", test.body, err, test.found, supported)
			}
		})
	}
}

func TestEntryJSONRejectsUnknownScope(t *testing.T) {
	entry := snapshot.Entry{Scope: "namespace"}
	if _, err := json.Marshal(entry); err == nil {
		t.Errorf("marshal entry with scope %q returned no error, want unknown scope rejected", entry.Scope)
	}
	body := `{"scope":"namespace","namespaces":{}}`
	if err := json.Unmarshal([]byte(body), &entry); err == nil {
		t.Errorf("unmarshal entry %s returned no error, want unknown scope rejected", body)
	}
}

func TestSnapshotJSONRejectsIncompleteOKReads(t *testing.T) {
	for _, test := range []struct {
		name, body string
	}{
		{"cluster items missing", `{"scope":"cluster","outcome":"ok"}`},
		{"cluster items null", `{"scope":"cluster","outcome":"ok","items":null}`},
		{"namespace items missing", `{"scope":"namespaces","namespaces":{"monitoring":{"outcome":"ok"}}}`},
		{"namespace items null", `{"scope":"namespaces","namespaces":{"monitoring":{"outcome":"ok","items":null}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var entry snapshot.Entry
			err := json.Unmarshal([]byte(test.body), &entry)
			const want = `outcome "ok" requires an items array`
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("unmarshal %s returned %v, want an error containing %q", test.body, err, want)
			}
		})
	}
}

func marshalSnapshot(t *testing.T, data snapshot.Snapshot) string {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal snapshot %+v: %v", data, err)
	}
	return string(encoded)
}

func equalJSON(t *testing.T, got, want string) bool {
	t.Helper()
	decode := func(data string) any {
		t.Helper()
		var value any
		decoder := json.NewDecoder(strings.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("decode JSON %s: %v", data, err)
		}
		return value
	}
	return reflect.DeepEqual(decode(got), decode(want))
}
