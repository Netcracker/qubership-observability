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
			alias, err := outputAliases(other, output)
			if err != nil {
				return err
			}
			if alias {
				return fmt.Errorf("output paths %q and %q refer to the same file (choose different output paths)", output, other)
			}
		}
	}
	return nil
}

func outputAliases(a, b string) (bool, error) {
	if samePath(a, b) {
		return true, nil
	}
	if _, err := os.Lstat(a); !errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if _, err := os.Lstat(b); !errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	aDir, bDir := outputDirectory(a), outputDirectory(b)
	aInfo, aErr := os.Stat(aDir)
	bInfo, bErr := os.Stat(bDir)
	if aErr != nil || bErr != nil || !os.SameFile(aInfo, bInfo) {
		return false, nil
	}

	// The filesystem may equate case or Unicode spellings before either output exists.
	probe, err := os.MkdirTemp(aDir, ".fleet-path-check-*")
	if err != nil {
		return false, fmt.Errorf("check output names in %q: %w", aDir, err)
	}
	defer func() { _ = os.RemoveAll(probe) }()
	if err := os.WriteFile(filepath.Join(probe, filepath.Base(a)), nil, 0o600); err != nil {
		return false, fmt.Errorf("check output name %q: %w", a, err)
	}
	if _, err := os.Stat(filepath.Join(probe, filepath.Base(b))); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("check output name %q: %w", b, err)
	}
	return true, nil
}

func samePath(a, b string) bool {
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	if aErr == nil && bErr == nil {
		return os.SameFile(aInfo, bInfo)
	}
	aLink, aErr := os.Lstat(a)
	bLink, bErr := os.Lstat(b)
	if aErr == nil && bErr == nil {
		return os.SameFile(aLink, bLink)
	}
	return canonicalPath(a) == canonicalPath(b)
}

func canonicalPath(path string) string {
	dir := outputDirectory(path)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	absolute, err := filepath.Abs(filepath.Join(dir, filepath.Base(path)))
	if err != nil {
		return filepath.Clean(path)
	}
	return absolute
}

func outputDirectory(path string) string {
	// Splitting preserves traversal through a symlink before a parent component.
	dir, _ := filepath.Split(path)
	if dir == "" {
		return "."
	}
	return dir
}

// Replace writes data to a temporary file beside path and renames it over the
// destination only after a successful copy and close. On Unix the rename is atomic.
func Replace(path, pattern, subject string, data io.Reader) error {
	file, err := os.CreateTemp(outputDirectory(path), pattern)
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
