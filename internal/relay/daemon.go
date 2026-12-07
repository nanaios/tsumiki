package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nanaios/tsumiki/internal/workspace"
)

// Timing of starting and stopping the resident process (variables so that
// tests can shorten them).
var (
	// startTimeout bounds the wait for a started process to answer /api/health.
	startTimeout = 15 * time.Second
	// exitGrace is how long the wait goes on after the started process
	// exited (another relay may have started one at the same moment).
	exitGrace = 2 * time.Second
	// stopTimeout bounds the wait for a process to save and exit after
	// POST /api/shutdown.
	stopTimeout = 30 * time.Second
	// pollInterval is the interval of the health and exit checks.
	pollInterval = 100 * time.Millisecond
)

// probeClient makes the health and shutdown requests: no proxy, no reused
// connections, short timeouts.
var probeClient = &http.Client{
	Transport: &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext:       (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
	},
	Timeout: 3 * time.Second,
}

// health is the JSON body of GET /api/health (server.Health).
type health struct {
	App       string `json:"app"`
	Version   string `json:"version"`
	Workspace string `json:"workspace"`
	PID       int    `json:"pid"`
}

// probeState is what answers on a workspace's port.
type probeState int

const (
	// probeDown: nothing listens on the port.
	probeDown probeState = iota
	// probeOK: the resident process of this workspace answers.
	probeOK
	// probeOther: something else answers (another program, the process of
	// another workspace, or one with another token).
	probeOther
)

// EnsureDaemon makes sure the resident process of the workspace at root is
// running with this version and returns its registry entry. It starts
// `exe serve --workspace root` detached when needed and waits until
// /api/health answers.
func EnsureDaemon(ctx context.Context, root, exe, version string) (workspace.Entry, error) {
	e, _, err := ensureDaemon(ctx, root, exe, version, slog.New(slog.DiscardHandler))
	return e, err
}

// StopDaemon asks the resident process of a workspace to shut down
// (POST /api/shutdown) and waits for it to exit. It returns false when no
// process was running.
func StopDaemon(ctx context.Context, root string) (bool, error) {
	entry, found, err := workspace.Lookup(root)
	if err != nil || !found {
		return false, err
	}
	h, st, _ := probe(ctx, root, entry)
	if st != probeOK {
		return false, ctx.Err()
	}
	if err := shutdown(ctx, root, entry, h.PID); err != nil {
		return true, err
	}
	return true, nil
}

// Status reports whether the resident process of a workspace is running.
func Status(ctx context.Context, root string) (running bool, entry workspace.Entry, version string, err error) {
	entry, found, err := workspace.Lookup(root)
	if err != nil || !found {
		return false, entry, "", err
	}
	h, st, _ := probe(ctx, root, entry)
	if st != probeOK {
		return false, entry, "", ctx.Err()
	}
	return true, entry, h.Version, nil
}

// ensureDaemon implements EnsureDaemon and also returns the health answer
// (for the process ID).
func ensureDaemon(ctx context.Context, root, exe, version string, log *slog.Logger) (workspace.Entry, health, error) {
	entry, err := workspace.Register(root)
	if err != nil {
		return entry, health{}, fmt.Errorf("registering the workspace: %w", err)
	}
	h, st, perr := probe(ctx, root, entry)
	if err := ctx.Err(); err != nil {
		return entry, health{}, err
	}
	switch st {
	case probeOK:
		if h.Version == version {
			return entry, h, nil
		}
		log.Info("the running Tsumiki process has another version; restarting it", "running", h.Version, "version", version, "pid", h.PID)
		if err := shutdown(ctx, root, entry, h.PID); err != nil {
			return entry, h, fmt.Errorf("stopping the running Tsumiki process (version %s): %w", h.Version, err)
		}
	case probeOther:
		old := entry.Port
		entry, err = workspace.Reallocate(root)
		if err != nil {
			return entry, health{}, fmt.Errorf("choosing another port: %w", err)
		}
		log.Warn("the workspace's port answers as another program; moved to a new port", "old", old, "port", entry.Port, "reason", perr)
	}
	started, h, err := startDaemon(ctx, root, exe, version, entry, log)
	// Another program may take the port between the probe above and the
	// start, and then the new process cannot listen and ends. Then the
	// workspace moves to another port and the process is started once more.
	var ended *endedAtStartupError
	if err == nil || !errors.As(err, &ended) || ctx.Err() != nil || !portTaken(entry.Port) {
		return started, h, err
	}
	// The process of this workspace that another relay started at the same
	// moment may hold the port: never start a second one on another port.
	if h, st, _ := probe(ctx, root, entry); st == probeOK {
		return entry, h, nil
	}
	old := entry.Port
	entry, rerr := workspace.Reallocate(root)
	if rerr != nil {
		return started, h, err
	}
	log.Warn("the Tsumiki process ended at startup and its port is taken; moved to a new port", "old", old, "port", entry.Port)
	return startDaemon(ctx, root, exe, version, entry, log)
}

// spawnServe starts the resident process (a variable so that tests can
// replace it).
var spawnServe = spawn

// endedAtStartupError is the error of startDaemon when the started process
// ended without answering.
type endedAtStartupError struct {
	exit error
	log  string
}

func (e *endedAtStartupError) Error() string {
	return fmt.Sprintf("the Tsumiki process ended at startup (%v); see %s", e.exit, e.log)
}

// portTaken reports whether something listens on 127.0.0.1:port.
func portTaken(port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = ln.Close()
	return false
}

// startDaemon starts the resident process and waits until it answers.
func startDaemon(ctx context.Context, root, exe, version string, entry workspace.Entry, log *slog.Logger) (workspace.Entry, health, error) {
	cmd, err := spawnServe(exe, root)
	if err != nil {
		return entry, health{}, err
	}
	log.Info("started the Tsumiki process", "pid", cmd.Process.Pid, "port", entry.Port, "log", daemonLogPath(root))
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }() // also reaps the process when it ends later
	deadline := time.Now().Add(startTimeout)
	var exitErr error
	gone := false
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		h, st, perr := probe(ctx, root, entry)
		if st == probeOK {
			if h.Version != version {
				log.Warn("another Tsumiki version answered after the start", "running", h.Version, "version", version)
			}
			return entry, h, nil
		}
		if time.Now().After(deadline) {
			if gone {
				return entry, health{}, &endedAtStartupError{exit: exitErr, log: daemonLogPath(root)}
			}
			return entry, health{}, fmt.Errorf("the Tsumiki process did not answer on port %d within %s (last error: %v); see %s",
				entry.Port, startTimeout, perr, daemonLogPath(root))
		}
		select {
		case <-ctx.Done():
			return entry, health{}, ctx.Err()
		case err := <-exited:
			gone, exited = true, nil
			exitErr = err
			if exitErr == nil {
				exitErr = errors.New("exit status 0")
			}
			if d := time.Now().Add(exitGrace); d.Before(deadline) {
				deadline = d
			}
		case <-tick.C:
		}
	}
}

// spawn starts `exe serve` for the workspace, detached from this process
// (no console window, its own process group or session, stdio on the null
// device) so that it outlives the relay.
func spawn(exe, root string) (*exec.Cmd, error) {
	dir, err := workspace.UserDir()
	if err != nil {
		// The working folder only matters for not keeping a project folder busy.
		dir = os.TempDir()
	}
	logFile := daemonLogPath(root)
	cmd, err := startDetached(func() *exec.Cmd {
		c := exec.Command(exe, "serve", "--workspace", root, "--log-file", logFile)
		c.Dir = dir
		return c
	})
	if err != nil {
		return nil, fmt.Errorf("starting %q serve: %w", exe, err)
	}
	return cmd, nil
}

// daemonLogPath is the resident process's log file of a workspace.
func daemonLogPath(root string) string {
	return filepath.Join(root, workspace.DirName, "logs", "daemon.log")
}

func baseURL(e workspace.Entry) string { return fmt.Sprintf("http://127.0.0.1:%d", e.Port) }

// probe asks the port of a workspace who is there (GET /api/health with the token).
func probe(ctx context.Context, root string, e workspace.Entry) (health, probeState, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL(e)+"/api/health", nil)
	if err != nil {
		return health{}, probeOther, err
	}
	req.Header.Set("Authorization", "Bearer "+e.Token)
	resp, err := probeClient.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return health{}, probeDown, err
		}
		return health{}, probeOther, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return health{}, probeOther, fmt.Errorf("GET /api/health answered %s", resp.Status)
	}
	var h health
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&h); err != nil {
		return health{}, probeOther, fmt.Errorf("GET /api/health did not answer JSON: %w", err)
	}
	if h.App != "tsumiki" {
		return health{}, probeOther, fmt.Errorf("the program on port %d is not Tsumiki", e.Port)
	}
	if !workspace.SamePath(h.Workspace, root) {
		return health{}, probeOther, fmt.Errorf("the port %d belongs to the Tsumiki process of %s", e.Port, h.Workspace)
	}
	return h, probeOK, nil
}

// shutdown asks the resident process to stop and waits until it has saved
// the models and exited (pid 0: until the port is closed).
func shutdown(ctx context.Context, root string, e workspace.Entry, pid int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL(e)+"/api/shutdown", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+e.Token)
	resp, err := probeClient.Do(req)
	if err != nil {
		return fmt.Errorf("asking the Tsumiki process to stop: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("asking the Tsumiki process to stop: %s", resp.Status)
	}
	deadline := time.Now().Add(stopTimeout)
	for {
		var gone bool
		if pid > 0 {
			gone = !processAlive(pid)
		} else {
			_, st, _ := probe(ctx, root, e)
			gone = st == probeDown
		}
		if gone {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the Tsumiki process (pid %d) did not exit within %s", pid, stopTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
