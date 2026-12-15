// Package relay implements `tsumiki mcp`: a stdio MCP server that Claude
// Code starts. It finds the workspace, starts the resident process if it is
// not running, and forwards every tool call to the resident process's
// Streamable HTTP endpoint with the token and a per-relay connection key.
//
// The six tools are registered locally (mcpserver.Tools), so Claude Code
// sees them even before a workspace exists; help is answered locally and
// the other tools answer NO_WORKSPACE until `tsumiki init` has been run.
// Hosts that render MCP Apps also get the in-chat viewer (its resource is
// served here; its app-only viewer tool is forwarded like the others).
// The workspace is looked up again on every call until it is found.
//
// When the resident process cannot be reached and the call certainly did
// not arrive (connection refused, unknown session, wrong token), the relay
// starts or reconnects once and sends the call again; after the process
// restarted it first selects the model the connection had selected, so the
// call works as before. Any other failure becomes an error result that
// tells Claude to check the state before retrying.
//
// stdout is the MCP channel: the relay logs only to its Logger (stderr).
package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/mcpserver"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/webui"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// Options configure Run.
type Options struct {
	Version string
	// Exe is the tsumiki executable used to start the resident process
	// ("tsumiki serve --workspace <root>").
	Exe string
	// Start is where the workspace search begins: $TSUMIKI_WORKSPACE, else
	// $CLAUDE_PROJECT_DIR, else the current directory (decided by the caller).
	Start string
	// Stdin and Stdout default to os.Stdin and os.Stdout.
	Stdin  io.Reader
	Stdout io.Writer
	// Viewer returns the in-chat viewer's HTML (nil when not built).
	// Default: webui.Viewer.
	Viewer func() []byte
	Logger *slog.Logger
}

// Run serves MCP over stdio until stdin is closed or ctx is done.
func Run(ctx context.Context, o Options) error {
	if o.Stdin == nil {
		o.Stdin = os.Stdin
	}
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Exe == "" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("finding the tsumiki executable: %w", err)
		}
		o.Exe = exe
	}
	if o.Start == "" {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("finding the current folder: %w", err)
		}
		o.Start = wd
	}
	key, err := newKey()
	if err != nil {
		return err
	}
	r := &relay{o: o, log: o.Logger, key: key, base: newHTTPTransport()}
	defer r.close()

	srv := mcp.NewServer(&mcp.Implementation{Name: mcpserver.ServerName, Version: o.Version},
		&mcp.ServerOptions{Instructions: mcpserver.Instructions(), Logger: o.Logger})
	for _, t := range append(mcpserver.Tools(), mcpserver.AppTools()...) {
		srv.AddTool(t, r.handle)
	}
	// The in-chat viewer for hosts that render MCP Apps; the gate keeps it
	// (and the app-only viewer tool) away from the other hosts.
	if o.Viewer == nil {
		o.Viewer = webui.Viewer
	}
	mcpserver.AddApps(srv, o.Viewer)
	r.log.Info("relay started", "version", o.Version, "start", o.Start)
	err = srv.Run(ctx, &mcp.IOTransport{Reader: readCloser(o.Stdin), Writer: nopWriteCloser{o.Stdout}})
	switch {
	case err == nil, errors.Is(err, io.EOF), errors.Is(err, mcp.ErrConnectionClosed):
		err = nil
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		err = nil
	}
	r.log.Info("relay stopped", "error", err)
	return err
}

// newKey returns a random 128-bit connection key in hex.
func newKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating the connection key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// readCloser makes r an io.ReadCloser without closing what the caller owns
// (unless it is a ReadCloser already, like os.Stdin).
func readCloser(r io.Reader) io.ReadCloser {
	if rc, ok := r.(io.ReadCloser); ok {
		return rc
	}
	return io.NopCloser(r)
}

// nopWriteCloser is an io.WriteCloser whose Close does nothing (stdout stays open).
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// relay is the state of one `tsumiki mcp` process.
type relay struct {
	o    Options
	log  *slog.Logger
	key  string // the Tsumiki-Connection value of this relay
	base http.RoundTripper

	mu   sync.Mutex
	root string    // the workspace root, once found
	up   *upstream // the connection to the resident process; nil when there is none
	// lastPID is the process ID of the resident process of the last
	// connection (0 before the first one); a new PID means the process
	// restarted and forgot this connection's selected model.
	lastPID int
	// selected is the model this connection selected (with model select
	// or new), replayed after the resident process restarted.
	selected string
	closed   bool
}

// upstream is one MCP client session with the resident process.
type upstream struct {
	cs    *mcp.ClientSession
	entry workspace.Entry
	pid   int
	// calls counts the calls in flight and dropped marks a session that
	// failed; it is closed once no call uses it (both guarded by relay.mu).
	calls   int
	dropped bool
}

// handle is the handler of every tool: help locally, the rest forwarded.
func (r *relay) handle(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var name string
	var args json.RawMessage
	if req != nil && req.Params != nil {
		name, args = req.Params.Name, req.Params.Arguments
	}
	if res, ok := mcpserver.LocalResult(name, args); ok {
		return res, nil
	}
	return r.forward(ctx, name, args), nil
}

// forward sends a tool call to the resident process and returns its result
// as is. See the package comment for the retry rules.
func (r *relay) forward(ctx context.Context, name string, args json.RawMessage) *mcp.CallToolResult {
	params := &mcp.CallToolParams{Name: name}
	if len(bytes.TrimSpace(args)) > 0 {
		params.Arguments = args
	}
	retried := false
	for {
		up, res := r.acquire(ctx)
		if res != nil {
			return res
		}
		out, err := up.cs.CallTool(ctx, params)
		if err != nil {
			if ctx.Err() != nil {
				// The call was cancelled; the session itself is fine.
				r.release(up, false)
				return lostResult(ctx.Err())
			}
			r.release(up, true)
			if !retried && notProcessed(err) {
				retried = true
				r.log.Info("the Tsumiki process did not get the call; connecting again", "tool", name, "error", err)
				continue
			}
			r.log.Warn("a call to the Tsumiki process failed", "tool", name, "error", err)
			return lostResult(err)
		}
		r.release(up, false)
		if !retried && isNoModelSelected(out) {
			// The resident process restarted without our noticing (the
			// sessionless protocol has nothing to lose): select the model
			// again, then repeat the call, which certainly did nothing.
			if id := r.selection(); id != "" {
				retried = true
				if r.replay(ctx, id) {
					continue
				}
			}
		}
		r.noteSelection(name, args, out)
		return out
	}
}

// acquire returns the connection to the resident process, starting the
// process and connecting when needed, and counts a call on it; release
// must follow. On failure it returns the error result to send instead.
func (r *relay) acquire(ctx context.Context) (*upstream, *mcp.CallToolResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, mcpserver.ErrorResult("", model.Errf(model.CodeInternal, "the Tsumiki relay is shutting down"), "")
	}
	if r.up == nil {
		if res := r.connectLocked(ctx); res != nil {
			return nil, res
		}
	}
	r.up.calls++
	return r.up, nil
}

// release ends a call on up; failed drops the session (the next call
// connects again). A dropped session is closed when no call uses it.
func (r *relay) release(up *upstream, failed bool) {
	r.mu.Lock()
	up.calls--
	if failed {
		up.dropped = true
		if r.up == up {
			r.up = nil
		}
	}
	closeNow := up.dropped && up.calls == 0
	r.mu.Unlock()
	if closeNow {
		go func() { _ = up.cs.Close() }()
	}
}

// connectLocked finds the workspace, makes sure its resident process runs
// and connects to it (r.mu held). It returns an error result on failure.
func (r *relay) connectLocked(ctx context.Context) *mcp.CallToolResult {
	if r.root == "" {
		root, err := workspace.Find(r.o.Start)
		if err != nil {
			return mcpserver.ErrorResult("", err, "")
		}
		r.root = root
		r.log.Info("workspace found", "root", root)
	}
	entry, h, err := ensureDaemon(ctx, r.root, r.o.Exe, r.o.Version, r.log)
	if err != nil {
		if ctx.Err() != nil {
			return lostResult(ctx.Err())
		}
		r.log.Error("the Tsumiki process could not be started", "root", r.root, "error", err)
		return startFailedResult(r.root, err)
	}
	cs, err := r.dial(ctx, entry)
	if err != nil {
		if ctx.Err() != nil {
			return lostResult(ctx.Err())
		}
		r.log.Error("connecting to the Tsumiki process failed", "port", entry.Port, "error", err)
		return startFailedResult(r.root, fmt.Errorf("connecting to the Tsumiki process on port %d: %w", entry.Port, err))
	}
	up := &upstream{cs: cs, entry: entry, pid: h.PID}
	restarted := r.lastPID != 0 && h.PID != r.lastPID
	r.lastPID = h.PID
	r.up = up
	r.log.Info("connected to the Tsumiki process", "port", entry.Port, "pid", h.PID, "version", h.Version)
	if restarted && r.selected != "" {
		// A new process does not know this connection's model yet. (r.mu
		// is held, so no other call can use or drop the session meanwhile.)
		if !r.replaySelect(ctx, up, r.selected) {
			r.selected = ""
		}
	}
	return nil
}

// dial opens an MCP client session with the resident process.
func (r *relay) dial(ctx context.Context, e workspace.Entry) (*mcp.ClientSession, error) {
	t := &mcp.StreamableClientTransport{
		Endpoint:             fmt.Sprintf("http://127.0.0.1:%d/mcp", e.Port),
		HTTPClient:           &http.Client{Transport: &headerTransport{base: r.base, token: e.Token, key: r.key}},
		DisableStandaloneSSE: true,
		// The resident process keeps no event store, so a broken stream
		// cannot be resumed: fail at once instead of retrying for seconds.
		MaxRetries: -1,
	}
	// The relay declares MCP Apps so that the resident process sends the
	// viewer's data; the relay's own gate decides what its host gets.
	c := mcp.NewClient(&mcp.Implementation{Name: "tsumiki-relay", Version: r.o.Version},
		&mcp.ClientOptions{Logger: r.log, Capabilities: mcpserver.AppsCapabilities()})
	return c.Connect(ctx, t, nil)
}

// replay selects the model id again on the current connection and reports
// whether it worked.
func (r *relay) replay(ctx context.Context, id string) bool {
	up, res := r.acquire(ctx)
	if res != nil {
		return false
	}
	ok := r.replaySelect(ctx, up, id)
	r.release(up, false)
	return ok
}

// replaySelect selects the model id again for this connection (silently;
// failures are only logged) and reports whether it worked.
func (r *relay) replaySelect(ctx context.Context, up *upstream, id string) bool {
	res, err := up.cs.CallTool(ctx, &mcp.CallToolParams{Name: "model", Arguments: map[string]any{"action": "select", "model": id}})
	if err != nil || res.IsError {
		r.log.Warn("selecting the model again failed", "model", id, "error", err, "result", resultText(res))
		return false
	}
	r.log.Info("selected the model again after the Tsumiki process restarted", "model", id)
	return true
}

func (r *relay) selection() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.selected
}

// noteSelection remembers the model of a successful model select or new.
func (r *relay) noteSelection(name string, args json.RawMessage, res *mcp.CallToolResult) {
	if name != "model" || res == nil || res.IsError {
		return
	}
	var a struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(args, &a) != nil {
		return
	}
	if act := strings.TrimSpace(a.Action); act != "select" && act != "new" {
		return
	}
	if id := resultModel(res); id != "" {
		r.mu.Lock()
		r.selected = id
		r.mu.Unlock()
	}
}

// close ends the relay: no new calls, and the session is closed (the
// resident process keeps running for other sessions and the editor).
func (r *relay) close() {
	r.mu.Lock()
	r.closed = true
	up := r.up
	r.up = nil
	r.mu.Unlock()
	if up == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_ = up.cs.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		r.log.Warn("closing the session with the Tsumiki process timed out")
	}
}

// ---- results --------------------------------------------------------------------

// resultText returns the text of a result's first text content ("" when none).
func resultText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			return t.Text
		}
	}
	return ""
}

// resultModel returns the model ID a result starts with ("[entity/wolf] ...").
func resultModel(res *mcp.CallToolResult) string {
	text := resultText(res)
	if !strings.HasPrefix(text, "[") {
		return ""
	}
	end := strings.IndexByte(text, ']')
	if end < 2 {
		return ""
	}
	id := text[1:end]
	if strings.HasPrefix(id, "workspace ") || model.ValidModelID(id) != nil {
		return ""
	}
	return id
}

// isNoModelSelected reports whether a result is the NO_MODEL_SELECTED error.
func isNoModelSelected(res *mcp.CallToolResult) bool {
	return res != nil && res.IsError && strings.HasPrefix(resultText(res), model.CodeNoModelSelected+":")
}

// lostResult is the result of a call whose fate is unknown.
func lostResult(err error) *mcp.CallToolResult {
	return mcpserver.ErrorResult("", model.Errf(model.CodeInternal,
		"the connection to the Tsumiki process was lost during the call (%v); the call may or may not have been applied", err),
		`check the state with model action "info" (and query) before calling again`)
}

// startFailedResult is the result when the resident process cannot be started or reached.
func startFailedResult(root string, err error) *mcp.CallToolResult {
	return mcpserver.ErrorResult("", model.Errf(model.CodeInternal, "the Tsumiki process for %s could not be started or reached: %v", root, err),
		fmt.Sprintf(`look at %s, or run "tsumiki serve" in that folder to see the error, then call again`, daemonLogPath(root)))
}

// ---- HTTP ---------------------------------------------------------------------

// errUnauthorized is returned by headerTransport for 401 answers: the
// request was refused before anything ran (the token changed).
var errUnauthorized = errors.New("the Tsumiki process refused the token (401)")

// headerTransport adds the bearer token and the connection key to every
// request of the MCP client.
type headerTransport struct {
	base  http.RoundTripper
	token string
	key   string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	r.Header.Set(mcpserver.ConnectionHeader, t.key)
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		return nil, errUnauthorized
	}
	return resp, nil
}

// newHTTPTransport returns a transport for 127.0.0.1 that never uses a proxy.
func newHTTPTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 0, // tool calls may take a while
	}
}

// notProcessed reports whether a failed call certainly never reached a
// tool: the connection was refused, the session is unknown to the server
// (it restarted), or the token was refused.
func notProcessed(err error) bool {
	if errors.Is(err, mcp.ErrSessionMissing) || errors.Is(err, errUnauthorized) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}
