//go:build !windows

package workspace

import (
	"os"
	"testing"
)

// checkOwnerOnly verifies the Unix mode: 0700 for folders, 0600 for files.
func checkOwnerOnly(t *testing.T, path string, isDir bool) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := os.FileMode(0o600)
	if isDir {
		want = 0o700
	}
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("%s: mode %v, want %v", path, got, want)
	}
}
