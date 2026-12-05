package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// renameAttempts bounds the retries of a replacing rename on Windows, where
// another process (a reader, a virus scanner) may briefly hold the target.
const renameAttempts = 20

// writeFileAtomic replaces name with data through a temporary file in the
// same folder. private files get owner-only access (0600 or the owner-only
// ACL on Windows); others get 0644.
func writeFileAtomic(name string, data []byte, private bool) (err error) {
	f, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".tmp-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("writing %s: %w", name, werr)
	}
	if private {
		err = restrictToOwner(tmp, false)
	} else {
		err = os.Chmod(tmp, 0o644)
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	if err = renameRetry(tmp, name); err != nil {
		return fmt.Errorf("replacing %s: %w", name, err)
	}
	return nil
}

// renameRetry renames from to to, retrying for about a second on Windows.
func renameRetry(from, to string) error {
	var err error
	for attempt := 1; attempt <= renameAttempts; attempt++ {
		if err = os.Rename(from, to); err == nil || !isWindows {
			return err
		}
		time.Sleep(time.Duration(attempt) * 5 * time.Millisecond)
	}
	return err
}
