//go:build darwin || linux

package fileoutput_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
)

func TestReplacePreservesOutputAfterAWriteFailure(t *testing.T) {
	const previous = "previous output\n"
	const env = "FLEET_MANAGER_WRITE_FAILURE_PATH"
	if path := os.Getenv(env); path != "" {
		signal.Ignore(unix.SIGXFSZ)
		if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: 64, Max: 64}); err != nil {
			t.Fatal(err)
		}
		err := fileoutput.Replace(path, ".partial-*", "report", bytes.NewReader(make([]byte, 4096)))
		if !errors.Is(err, unix.EFBIG) {
			t.Errorf("Replace(%q) = %v, want EFBIG from the temporary file write", path, err)
		}
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "report.html")
	if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestReplacePreservesOutputAfterAWriteFailure$")
	cmd.Env = append(os.Environ(), env+"="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("isolated write failure test = %v, want success; output: %s", err, output)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != previous {
		t.Errorf("after failed replacement, %s = %q, %v; want %q", path, got, err, previous)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"report.html"}; !slices.Equal(names, want) {
		t.Errorf("output directory entries = %q, want %q", names, want)
	}
}
