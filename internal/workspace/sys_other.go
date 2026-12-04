//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// restrictToOwner gives a file (0600) or folder (0700) owner-only access.
// (The Windows version sets an owner-only ACL instead.)
func restrictToOwner(path string, isDir bool) error {
	mode := os.FileMode(0o600)
	if isDir {
		mode = 0o700
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("restricting access to %s: %w", path, err)
	}
	return nil
}

// realPath returns where an existing path really is, following symlinks.
func realPath(p string) (string, error) { return filepath.EvalSymlinks(p) }
