//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package workspace

import (
	"os"
	"time"
)

// On these systems there is no file lock: only the in-process mutex
// serialises registry updates.

func lockFile(*os.File, time.Duration) error { return nil }

func unlockFile(*os.File) error { return nil }
