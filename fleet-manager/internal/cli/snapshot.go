package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/target"
)

func loadSnapshot(path, clusterName string) (snapshot.Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshot.Snapshot{}, fmt.Errorf("read snapshot: %w", err)
	}
	var snap snapshot.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return snapshot.Snapshot{}, fmt.Errorf("decode snapshot %q: %w", path, err)
	}
	name := cmp.Or(strings.TrimSpace(clusterName), strings.TrimSpace(snap.Cluster))
	if name == "" {
		return snapshot.Snapshot{}, fmt.Errorf("snapshot %q has no cluster name (set --cluster-name)", path)
	}
	snap.Cluster = target.RedactClusterName(name, nil)
	return snap, nil
}

func writeSnapshot(path string, snap snapshot.Snapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encode snapshot for %q: %w", path, err)
	}
	return fileoutput.Replace(path, ".fleet-snapshot-*", "snapshot", bytes.NewReader(append(data, '\n')))
}
