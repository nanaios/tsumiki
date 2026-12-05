//go:build windows

package relay

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// startDetached starts a command without a console window, in its own
// process group, and outside the caller's job object when that is allowed
// (Claude Code may run its MCP servers in a job that is closed with the
// session; the resident process must outlive it). When the job forbids
// breaking away, it starts again without that flag. newCmd builds a fresh
// command for each attempt.
func startDetached(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	const base = windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS
	cmd := newCmd()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: base | windows.CREATE_BREAKAWAY_FROM_JOB, HideWindow: true}
	err := cmd.Start()
	if err == nil {
		return cmd, nil
	}
	cmd = newCmd()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: base, HideWindow: true}
	if err2 := cmd.Start(); err2 != nil {
		return nil, errors.Join(err, err2)
	}
	return cmd, nil
}

// processAlive reports whether the process with this ID is still running.
func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied means it exists (it is not ours to look at).
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev == uint32(windows.WAIT_TIMEOUT)
}
