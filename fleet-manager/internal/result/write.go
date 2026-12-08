package result

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Write validates the document and replaces path with its JSON. It writes a
// temporary file in the destination directory and renames it over path, so on
// Unix a reader sees either the previous file or the complete new one. On
// other platforms the rename is not guaranteed to be atomic.
func Write(path string, r ClusterResult) error {
	data, err := marshal(r)
	if err != nil {
		return fmt.Errorf("write cluster result to %q: %w", path, err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".cluster-result-*")
	if err != nil {
		return fmt.Errorf("create temporary file for cluster result %q: %w", path, err)
	}
	defer func() { _ = os.Remove(file.Name()) }()

	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write temporary file for cluster result %q: %w", path, err)
	}
	return os.Rename(file.Name(), path)
}

// WriteTo validates r and writes its JSON followed by a newline to w.
func WriteTo(w io.Writer, r ClusterResult) error {
	data, err := marshal(r)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write cluster result: %w", err)
	}
	return nil
}
