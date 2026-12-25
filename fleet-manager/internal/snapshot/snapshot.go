package snapshot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// Version is the snapshot format version.
const Version = 1

// Outcome describes whether a read completed and why it may be unavailable.
type Outcome string

const (
	OK           Outcome = "ok"
	Forbidden    Outcome = "forbidden"
	Unsupported  Outcome = "unsupported"
	Failed       Outcome = "failed"
	NotCollected Outcome = "not_collected"
)

// Read records a Kubernetes list or a derived fact. Items hold the collected values.
type Read struct {
	Outcome Outcome `json:"outcome"`
	Items   []any   `json:"items"`
	Error   string  `json:"error,omitempty"`
}

type readJSON Read

// MarshalJSON encodes an empty list as an array.
func (r Read) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.jsonFields())
}

// UnmarshalJSON decodes a read without rounding numbers in its items.
// A successful read must include an items array.
func (r *Read) UnmarshalJSON(data []byte) error {
	var fields readJSON
	if err := decode(data, &fields); err != nil {
		return err
	}
	if err := fields.validateItems(); err != nil {
		return err
	}
	*r = Read(fields)
	return nil
}

func (r readJSON) validateItems() error {
	if r.Outcome == OK && r.Items == nil {
		return fmt.Errorf("decode snapshot read: outcome %q requires an items array", r.Outcome)
	}
	return nil
}

func (r Read) jsonFields() readJSON {
	if r.Items == nil {
		r.Items = []any{}
	}
	return readJSON(r)
}

// SecretMetadata keeps only the metadata of a Secret in the Kubernetes partial-object format.
func SecretMetadata(object map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": "meta.k8s.io/v1",
		"kind":       "PartialObjectMetadata",
		"metadata":   object["metadata"],
	}
}

// EntryScope identifies how a resource was listed.
type EntryScope string

const (
	Cluster    EntryScope = "cluster"
	Namespaces EntryScope = "namespaces"
)

// Entry stores a cluster-wide read, individual namespace reads, or both when
// the cluster-wide read is forbidden or fails. The cluster-wide read is written inline.
type Entry struct {
	Scope      EntryScope
	Cluster    Read
	Namespaces map[string]Read
}

type entryJSON struct {
	Scope EntryScope `json:"scope"`
	*readJSON
	Namespaces *map[string]Read `json:"namespaces,omitempty"`
}

// MarshalJSON writes the fields for the entry's scope.
func (e Entry) MarshalJSON() ([]byte, error) {
	fields := entryJSON{Scope: e.Scope}
	switch e.Scope {
	case Cluster:
		read := e.Cluster.jsonFields()
		fields.readJSON = &read
		if e.Namespaces != nil {
			fields.Namespaces = &e.Namespaces
		}
	case Namespaces:
		reads := e.Namespaces
		if reads == nil {
			reads = map[string]Read{}
		}
		fields.Namespaces = &reads
	default:
		return nil, fmt.Errorf("encode snapshot entry with unknown scope %q", e.Scope)
	}
	return json.Marshal(fields)
}

// UnmarshalJSON decodes a resource entry without rounding numbers in its objects.
func (e *Entry) UnmarshalJSON(data []byte) error {
	read := readJSON{}
	fields := entryJSON{readJSON: &read}
	if err := decode(data, &fields); err != nil {
		return err
	}
	switch fields.Scope {
	case Cluster:
		if err := read.validateItems(); err != nil {
			return err
		}
		*e = Entry{Scope: Cluster, Cluster: Read(read)}
	case Namespaces:
		*e = Entry{Scope: Namespaces}
	default:
		return fmt.Errorf("decode snapshot entry with unknown scope %q", fields.Scope)
	}
	if fields.Namespaces != nil {
		e.Namespaces = *fields.Namespaces
	}
	return nil
}

func decode(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

// Snapshot records the Kubernetes reads, derived facts, and observation time for one cluster.
type Snapshot struct {
	SnapshotVersion int              `json:"snapshotVersion"`
	Cluster         string           `json:"cluster"`
	Kubernetes      map[string]Entry `json:"kubernetes"`
	StartedAt       *time.Time       `json:"startedAt,omitempty"`
	ObservedAt      *time.Time       `json:"observedAt,omitempty"`
	Derived         map[string]Read  `json:"derived,omitempty"`
}

// UnmarshalJSON decodes a snapshot after checking that snapshotVersion is [Version].
func (s *Snapshot) UnmarshalJSON(data []byte) error {
	var header struct {
		Version *int `json:"snapshotVersion"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	if header.Version == nil {
		return fmt.Errorf("decode snapshot: snapshotVersion is missing or null, supported version is %d", Version)
	}
	if *header.Version != Version {
		return fmt.Errorf("decode snapshot: found snapshotVersion %d, supported version is %d", *header.Version, Version)
	}

	type snapshotJSON Snapshot
	var fields snapshotJSON
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*s = Snapshot(fields)
	return nil
}
