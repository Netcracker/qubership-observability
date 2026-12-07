package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const captureFixture = "testdata/capture"

func TestReadCaptureRejectsUnknownFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unknown.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readCapture(dir)
	requireErrorText(t, err, path)
}

func TestReadCaptureKeepsSuccessfulReadsAlongsidePlainTextErrors(t *testing.T) {
	c, err := readCapture(captureFixture)
	if err != nil {
		t.Fatal(err)
	}
	for resource, file := range map[string]string{
		"v1/nodes": "api__v1__nodes.json",
		"v1/pods":  "api__v1__pods.json",
	} {
		got := c.reads[resource].cluster
		if got == nil || got.Outcome != snapshot.Failed || !strings.Contains(got.Error, file) {
			t.Errorf("readCapture(%q) %s = %+v, want failed read naming %s", captureFixture, resource, got, file)
		}
	}
	ok := c.reads["v1/services"].cluster
	if ok == nil || ok.Outcome != snapshot.OK || len(ok.Items) != 2 {
		t.Errorf("readCapture(%q) services = %+v, want two items from a successful read", captureFixture, ok)
	}
}

func requireErrorText(t *testing.T, err error, want ...string) {
	t.Helper()
	for _, part := range want {
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("error = %v, want text %q", err, part)
		}
	}
}
