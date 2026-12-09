// Package fileoutput protects command inputs and replaces completed output files.
package fileoutput

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CheckPaths rejects an output that names the same path or existing file as an
// input or another output. The caller supplies only destinations it will write.
func CheckPaths(inputs []string, outputs ...string) error {
	for i, output := range outputs {
		for _, input := range inputs {
			if samePath(input, output) {
				return fmt.Errorf("output %q and input %q refer to the same file (choose a different output path)", output, input)
			}
		}
		for _, other := range outputs[:i] {
			if samePath(other, output) {
				return fmt.Errorf("output paths %q and %q refer to the same file (choose different output paths)", output, other)
			}
		}
	}
	return nil
}

func samePath(a, b string) bool {
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	if aErr == nil && bErr == nil {
		return os.SameFile(aInfo, bInfo)
	}
	return canonicalPath(a) == canonicalPath(b)
}

func canonicalPath(path string) string {
	dir := filepath.Dir(path)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	absolute, err := filepath.Abs(filepath.Join(dir, filepath.Base(path)))
	if err != nil {
		return filepath.Clean(path)
	}
	return absolute
}

// Replace writes data to a temporary file beside path and renames it over the
// destination only after a successful copy and close. On Unix the rename is atomic.
func Replace(path, pattern, subject string, data io.Reader) error {
	file, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return fmt.Errorf("create temporary file for %s %q: %w", subject, path, err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := io.Copy(file, data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write temporary file for %s %q: %w", subject, path, err)
	}
	return os.Rename(file.Name(), path)
}
