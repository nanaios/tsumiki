//go:build !windows

package relay

import (
	"errors"
	"os/exec"
	"syscall"
)

// startDetached starts a command in a new session (no controlling
// terminal; a hang-up of the caller's terminal does not reach it). Its
// stdio is the null device, so it outlives the caller. newCmd builds the
// command.
func startDetached(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	cmd := newCmd()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// processAlive reports whether the process with this ID is still running.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
