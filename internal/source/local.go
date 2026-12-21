// local.go implements local directory sources.
package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// LocalSource reads content directly from the local filesystem.
type LocalSource struct {
	path string  // Local path.
	opts Options // Source options.
}

// NewLocalSource creates a local source.
func NewLocalSource(path string, opts Options) *LocalSource {
	return &LocalSource{
		path: path,
		opts: opts,
	}
}

// Prepare validates the local directory and returns its path.
func (s *LocalSource) Prepare() (string, error) {
	// Resolve the path to an absolute directory.
	absPath, err := filepath.Abs(s.path)
	if err != nil {
		return "", fmt.Errorf("failed to resolve path: %w", err)
	}

	// Ensure the path exists and is a directory.
	info, err := os.Stat(absPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%s does not exist", absPath)
		}
		return "", fmt.Errorf("could not open %s: %w", absPath, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("path is not a directory: %s", absPath)
	}

	// Apply an optional subdirectory.
	targetDir := absPath
	if s.opts.SubDir != "" {
		// Prevent path traversal through the subdirectory.
		cleanSubDir := filepath.Clean(s.opts.SubDir)
		if filepath.IsAbs(cleanSubDir) || strings.HasPrefix(cleanSubDir, "..") {
			return "", fmt.Errorf("unsafe subdirectory path: %q", s.opts.SubDir)
		}
		targetDir = filepath.Join(absPath, cleanSubDir)
		info, err = os.Stat(targetDir)
		if err != nil {
			return "", fmt.Errorf("subdirectory does not exist: %w", err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("subdirectory path is not a directory: %s", targetDir)
		}

		evaledTarget, errT := filepath.EvalSymlinks(targetDir)
		evaledBase, errB := filepath.EvalSymlinks(absPath)
		if errT != nil || errB != nil || (!strings.HasPrefix(evaledTarget, evaledBase+string(filepath.Separator)) && evaledTarget != evaledBase) {
			return "", fmt.Errorf("subdirectory escapes source root: %s", s.opts.SubDir)
		}
		targetDir = evaledTarget
	}

	return targetDir, nil
}

// Cleanup is a no-op for local sources.
func (s *LocalSource) Cleanup() error {
	return nil
}

// Type returns the source type.
func (s *LocalSource) Type() string {
	return "local"
}
