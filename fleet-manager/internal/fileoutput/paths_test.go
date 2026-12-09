package fileoutput_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
)

func TestCheckPathsUsesFilesystemIdentityForNewOutputs(t *testing.T) {
	dir := t.TempDir()
	for _, names := range [][2]string{{"Report.json", "report.json"}, {"caf\u00e9.json", "cafe\u0301.json"}} {
		t.Run(names[0]+" and "+names[1], func(t *testing.T) {
			first, other := filepath.Join(dir, names[0]), filepath.Join(dir, names[1])
			if err := os.WriteFile(first, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			_, statErr := os.Stat(other)
			if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				t.Fatal(statErr)
			}
			if err := os.Remove(first); err != nil {
				t.Fatal(err)
			}
			err := fileoutput.CheckPaths(nil, first, other)
			if statErr == nil {
				if err == nil || !strings.Contains(err.Error(), "refer to the same file") {
					t.Errorf("CheckPaths(%q, %q) = %v, want a collision on this filesystem", first, other, err)
				}
			} else if err != nil {
				t.Errorf("CheckPaths(%q, %q) = %v for distinct names on this filesystem", first, other, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Errorf("directory entries after CheckPaths = %v, %v; want an empty directory", entries, err)
			}
		})
	}
}
