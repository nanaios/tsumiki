package relay

import (
	"bytes"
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
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/mcpserver"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// The tests run the relay over in-memory pipes against a stand-in for the
// resident process: an HTTP server on the workspace's registered port that
// answers /api/health and serves the six tools on /mcp, remembering the
// selected model per connection key like the real one. A "restart" replaces
// its MCP handler (old sessions become unknown), clears the selections and
// changes the process ID it reports.

const testVersion = "relay-test"

// noProgram is the executable given to the relay: starting it must fail.
const noProgram = "tsumiki-relay-test-no-such-program"

// mode is how the stand-in's MCP endpoint keeps sessions.
type mode int

const (
	// stateful: like the real resident process (sessions; a restart loses them).
	stateful mode = iota
	// legacy: stateful, and only the 2025-11-25 protocol.
	legacy
	// stateless: no sessions; a restart goes unnoticed by the transport.
	stateless
)

func (m mode) String() string { return [...]string{"stateful", "legacy", "stateless"}[m] }

type seenCall struct {
	tool, key, auth, args string
	// apps: the call came from a client that declares MCP Apps.
	apps bool
}

type standIn struct {
	t       *testing.T
	root    string
	entry   workspace.Entry
	version string
	mode    mode

	ln  net.Listener
	srv *http.Server

	mcp       atomic.Pointer[http.Handler]
	shutdowns atomic.Int32

	mu       sync.Mutex
	pid      int
	calls    []seenCall
	selected map[string]string
}

// fakePID is a process ID that does not exist, so that waiting for the
// stand-in to exit after a shutdown request ends at once.
var fakePID atomic.Int32

func init() { fakePID.Store(999_000) }

// newWorkspace creates a registered workspace in a temporary folder with a
// temporary TSUMIKI_HOME and returns its root and entry.
func newWorkspace(t *testing.T) (string, workspace.Entry) {
	t.Helper()
	t.Setenv("TSUMIKI_HOME", t.TempDir())
	ws, err := workspace.Init(t.TempDir(), workspace.InitOptions{ModID: "relaytest"})
	if err != nil {
		t.Fatal(err)
	}
	e, ok, err := workspace.Lookup(ws.Root)
	if err != nil || !ok {
		t.Fatalf("lookup: %v %v", ok, err)
	}
	return ws.Root, e
}

// newStandIn starts the stand-in on the workspace's port.
func newStandIn(t *testing.T, root string, e workspace.Entry, m mode) *standIn {
	t.Helper()
	s := &standIn{t: t, root: root, entry: e, version: testVersion, mode: m}
	s.restart()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", e.Port))
	if err != nil {
		t.Fatal(err)
	}
	s.ln = ln
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(w, r) {
			return
		}
		s.mu.Lock()
		h := health{App: "tsumiki", Version: s.version, Workspace: s.root, PID: s.pid}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(h)
	})
	mux.HandleFunc("/api/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(w, r) {
			return
		}
		s.shutdowns.Add(1)
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(w, r) {
			return
		}
		(*s.mcp.Load()).ServeHTTP(w, r)
	})
	s.srv = &http.Server{Handler: mux}
	go func() { _ = s.srv.Serve(ln) }()
	t.Cleanup(s.stop)
	return s
}

func (s *standIn) stop() { _ = s.srv.Close() }

func (s *standIn) authorized(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer "+s.entry.Token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// restart simulates a new resident process: new MCP handler, no selections, new PID.
func (s *standIn) restart() {
	opts := &mcp.ServerOptions{}
	if s.mode == legacy {
		opts.SupportedProtocolVersions = []string{"2025-11-25"}
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "tsumiki", Version: s.version}, opts)
	for _, tool := range append(mcpserver.Tools(), mcpserver.AppTools()...) {
		srv.AddTool(tool, s.tool)
	}
	mcpserver.AddApps(srv, func() []byte { return []byte("<!doctype html><title>stand-in</title>") })
	var h http.Handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: s.mode == stateless})
	s.mcp.Store(&h)
	s.mu.Lock()
	s.pid = int(fakePID.Add(1))
	s.selected = map[string]string{}
	s.calls = nil
	s.mu.Unlock()
}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: isError, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// tool answers like the resident process, as far as the relay cares.
func (s *standIn) tool(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	key := req.Extra.Header.Get(mcpserver.ConnectionHeader)
	auth := req.Extra.Header.Get("Authorization")
	var a struct {
		Action string `json:"action"`
		Model  string `json:"model"`
	}
	_ = json.Unmarshal(req.Params.Arguments, &a)
	s.mu.Lock()
	defer s.mu.Unlock()
	apps := mcpserver.SupportsApps(req.ClientCapabilities())
	s.calls = append(s.calls, seenCall{tool: req.Params.Name, key: key, auth: auth, args: string(req.Params.Arguments), apps: apps})
	if req.Params.Name == "model" && (a.Action == "select" || a.Action == "new") {
		s.selected[key] = a.Model
		return textResult("["+a.Model+"] selected", false), nil
	}
	id := a.Model
	if id == "" {
		id = s.selected[key]
	}
	if id == "" {
		return textResult("NO_MODEL_SELECTED: no model is selected for this connection\nnext: select one", true), nil
	}
	res := textResult(fmt.Sprintf("[%s] %s ok", id, req.Params.Name), false)
	if req.Params.Name == "render" || req.Params.Name == mcpserver.ViewerTool {
		res.StructuredContent = map[string]any{"model": id}
	}
	return res, nil
}

func (s *standIn) seen() []seenCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]seenCall(nil), s.calls...)
}

// logBuffer keeps the relay's log; it is printed when a test fails.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startRelay runs the relay over pipes and connects an MCP client to it.
func startRelay(t *testing.T, start string) (*mcp.ClientSession, *logBuffer) {
	t.Helper()
	return startRelayFor(t, start, false)
}

// testViewer is the viewer HTML the relays of the tests serve.
const testViewer = "<!doctype html><title>relay viewer</title>"

// startRelayFor is startRelay with a client that declares MCP Apps (apps)
// or not.
func startRelayFor(t *testing.T, start string, apps bool) (*mcp.ClientSession, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("relay log:\n%s", logs)
		}
	})
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), Options{
			Version: testVersion,
			Exe:     noProgram,
			Start:   start,
			Stdin:   stdinR,
			Stdout:  stdoutW,
			Viewer:  func() []byte { return []byte(testViewer) },
			Logger:  slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	opts := &mcp.ClientOptions{}
	if apps {
		opts.Capabilities = mcpserver.AppsCapabilities()
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opts).
		Connect(ctx, &mcp.IOTransport{Reader: stdoutR, Writer: stdinW}, nil)
	if err != nil {
		t.Fatalf("connecting to the relay: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Run did not return after stdin was closed")
		}
	})
	return cs, logs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func TestLocalHelpAndNoWorkspace(t *testing.T) {
	t.Setenv("TSUMIKI_HOME", t.TempDir())
	dir := t.TempDir()
	cs, _ := startRelay(t, dir)

	if got := cs.InitializeResult().Instructions; got != mcpserver.Instructions() {
		t.Errorf("instructions = %q", got)
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 6 {
		t.Fatalf("tools: %v %v", tools, err)
	}

	res := call(t, cs, "help", map[string]any{"topic": "edit.ops"})
	if res.IsError || resultText(res) != mcpserver.Help("edit.ops") {
		t.Errorf("help edit.ops = %v %q", res.IsError, resultText(res))
	}
	res = call(t, cs, "help", map[string]any{"topik": "x"})
	if !res.IsError || !strings.HasPrefix(resultText(res), "INVALID_OP: ") {
		t.Errorf("help with a wrong argument = %v %q", res.IsError, resultText(res))
	}

	for _, name := range []string{"model", "query", "edit", "texture", "render"} {
		res := call(t, cs, name, map[string]any{"action": "list"})
		text := resultText(res)
		want := "NO_WORKSPACE: no .tsumiki folder found above "
		next := "\nnext: run \"tsumiki init\" in the mod's root folder (the one with build.gradle), then call again"
		if !res.IsError || !strings.HasPrefix(text, want) || !strings.HasSuffix(text, next) {
			t.Errorf("%s without a workspace = %v %q", name, res.IsError, text)
		}
	}
}

func TestForwardAddsTokenAndKey(t *testing.T) {
	root, e := newWorkspace(t)
	s := newStandIn(t, root, e, stateful)
	cs, _ := startRelay(t, root)

	res := call(t, cs, "model", map[string]any{"action": "select", "model": "entity/wolf"})
	if res.IsError || resultText(res) != "[entity/wolf] selected" {
		t.Fatalf("select = %v %q", res.IsError, resultText(res))
	}
	res = call(t, cs, "edit", map[string]any{"ops": []any{map[string]any{"op": "delete", "ids": []string{"c1"}}}, "label": "x"})
	if res.IsError || resultText(res) != "[entity/wolf] edit ok" {
		t.Fatalf("edit = %v %q", res.IsError, resultText(res))
	}
	calls := s.seen()
	if len(calls) != 2 {
		t.Fatalf("calls = %+v", calls)
	}
	hexKey := regexp.MustCompile(`^[0-9a-f]{32}$`)
	for _, c := range calls {
		if c.auth != "Bearer "+e.Token || !hexKey.MatchString(c.key) || c.key != calls[0].key {
			t.Errorf("call %+v: auth or key wrong", c)
		}
	}
	if !strings.Contains(calls[1].args, `"op":"delete"`) || !strings.Contains(calls[1].args, `"label":"x"`) {
		t.Errorf("arguments not forwarded as given: %s", calls[1].args)
	}

	// Another relay is another connection.
	cs2, _ := startRelay(t, root)
	res = call(t, cs2, "query", nil)
	if !res.IsError || !strings.HasPrefix(resultText(res), "NO_MODEL_SELECTED") {
		t.Errorf("second relay query = %v %q", res.IsError, resultText(res))
	}
	if calls := s.seen(); calls[len(calls)-1].key == calls[0].key {
		t.Error("two relays used the same connection key")
	}
}

func TestReplaySelectionAfterRestart(t *testing.T) {
	for _, m := range []mode{stateful, legacy, stateless} {
		t.Run(m.String(), func(t *testing.T) {
			root, e := newWorkspace(t)
			s := newStandIn(t, root, e, m)
			cs, logs := startRelay(t, root)

			call(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
			s.restart()
			res := call(t, cs, "query", map[string]any{"what": "outline"})
			if res.IsError || resultText(res) != "[entity/wolf] query ok" {
				t.Fatalf("query after a restart = %v %q", res.IsError, resultText(res))
			}
			// With sessions the lost session is noticed before the call
			// runs; without, the call answers NO_MODEL_SELECTED first.
			want := []string{"model select", "query"}
			if m == stateless {
				want = []string{"query", "model select", "query"}
			}
			var got []string
			for _, c := range s.seen() {
				name := c.tool
				if strings.Contains(c.args, `"action":"select"`) && strings.Contains(c.args, "entity/wolf") {
					name += " select"
				}
				got = append(got, name)
			}
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("calls after the restart = %v, want %v", got, want)
			}
			l := logs.String()
			if !strings.Contains(l, "selected the model again") || (m != stateless) != strings.Contains(l, "connecting again") {
				t.Errorf("unexpected log:\n%s", l)
			}
		})
	}
}

func TestNoReplayWithoutSelection(t *testing.T) {
	root, e := newWorkspace(t)
	s := newStandIn(t, root, e, stateful)
	cs, _ := startRelay(t, root)
	res := call(t, cs, "query", nil)
	if !res.IsError || !strings.HasPrefix(resultText(res), "NO_MODEL_SELECTED") {
		t.Errorf("query = %v %q", res.IsError, resultText(res))
	}
	if n := len(s.seen()); n != 1 {
		t.Errorf("%d calls reached the process, want 1", n)
	}
}

func TestStartFailure(t *testing.T) {
	root, _ := newWorkspace(t)
	oldTimeout := startTimeout
	startTimeout = time.Second
	t.Cleanup(func() { startTimeout = oldTimeout })
	cs, _ := startRelay(t, root)
	res := call(t, cs, "model", map[string]any{"action": "list"})
	text := resultText(res)
	if !res.IsError || !strings.HasPrefix(text, "INTERNAL: the Tsumiki process for ") || !strings.Contains(text, noProgram) ||
		!strings.Contains(text, "daemon.log") {
		t.Errorf("model list = %v %q", res.IsError, text)
	}
}

func TestEnsureDaemonOtherVersion(t *testing.T) {
	root, e := newWorkspace(t)
	s := newStandIn(t, root, e, stateful)
	s.version = "older"
	got, err := EnsureDaemon(context.Background(), root, noProgram, testVersion)
	if err == nil || !strings.Contains(err.Error(), noProgram) {
		t.Errorf("EnsureDaemon = %+v, %v", got, err)
	}
	if s.shutdowns.Load() != 1 {
		t.Errorf("shutdown requests = %d, want 1", s.shutdowns.Load())
	}

	// The same version is used as it is.
	s.version = testVersion
	got, err = EnsureDaemon(context.Background(), root, noProgram, testVersion)
	if err != nil || got != e {
		t.Errorf("EnsureDaemon = %+v, %v", got, err)
	}
}

func TestEnsureDaemonForeignPort(t *testing.T) {
	root, e := newWorkspace(t)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", e.Port))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<html>someone else</html>")
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	oldTimeout := startTimeout
	startTimeout = 500 * time.Millisecond
	t.Cleanup(func() { startTimeout = oldTimeout })
	if _, err := EnsureDaemon(context.Background(), root, noProgram, testVersion); err == nil {
		t.Error("EnsureDaemon started a program that does not exist")
	}
	moved, _, err := workspace.Lookup(root)
	if err != nil || moved.Port == e.Port || moved.Token != e.Token {
		t.Errorf("after a foreign port: %+v (was %+v), %v", moved, e, err)
	}
}

// quickExit starts a process that ends at once (this test program running
// no tests): a resident process that could not start.
func quickExit() (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	return cmd, cmd.Start()
}

// takePort answers as another program on 127.0.0.1:port until the test
// ends. A port that something else already holds is left as it is (the
// tests of other packages use the same range of ports).
func takePort(t *testing.T, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<html>someone else</html>")
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
}

func TestEnsureDaemonPortTakenAtStart(t *testing.T) {
	oldTimeout, oldGrace, oldSpawn := startTimeout, exitGrace, spawnServe
	startTimeout, exitGrace = 5*time.Second, 200*time.Millisecond
	t.Cleanup(func() { startTimeout, exitGrace, spawnServe = oldTimeout, oldGrace, oldSpawn })

	// Another program takes the port after the relay found it free and
	// before the started process listens (seen when the tests of several
	// packages ran at once): the process ends, and the relay moves the
	// workspace to another port and starts it once more.
	root, e := newWorkspace(t)
	var starts []int
	spawnServe = func(_, root string) (*exec.Cmd, error) {
		cur, _, err := workspace.Lookup(root)
		if err != nil {
			return nil, err
		}
		starts = append(starts, cur.Port)
		if len(starts) == 1 {
			takePort(t, cur.Port)
		} else {
			newStandIn(t, root, cur, stateful)
		}
		return quickExit()
	}
	got, err := EnsureDaemon(context.Background(), root, noProgram, testVersion)
	if err != nil || len(starts) != 2 || starts[0] != e.Port || got.Port == e.Port || got.Port != starts[1] || got.Token != e.Token {
		t.Fatalf("EnsureDaemon = %+v, %v; starts on ports %v (first port %d)", got, err, starts, e.Port)
	}
	if moved, _, err := workspace.Lookup(root); err != nil || moved != got {
		t.Errorf("registry entry = %+v, %v; want %+v", moved, err, got)
	}

	// The relay moves and starts again only once: when the new port is taken
	// too, the error comes back.
	root, _ = newWorkspace(t)
	starts = nil
	spawnServe = func(_, root string) (*exec.Cmd, error) {
		cur, _, err := workspace.Lookup(root)
		if err != nil {
			return nil, err
		}
		starts = append(starts, cur.Port)
		takePort(t, cur.Port)
		return quickExit()
	}
	if _, err := EnsureDaemon(context.Background(), root, noProgram, testVersion); err == nil ||
		!strings.Contains(err.Error(), "ended at startup") || len(starts) != 2 || starts[0] == starts[1] {
		t.Errorf("EnsureDaemon = %v; starts on ports %v, want 2 different ports", err, starts)
	}
}

func TestStatusAndStop(t *testing.T) {
	root, e := newWorkspace(t)
	ctx := context.Background()
	if running, _, _, err := Status(ctx, root); running || err != nil {
		t.Errorf("Status without a process = %v, %v", running, err)
	}
	if stopped, err := StopDaemon(ctx, root); stopped || err != nil {
		t.Errorf("StopDaemon without a process = %v, %v", stopped, err)
	}

	s := newStandIn(t, root, e, stateful)
	running, got, ver, err := Status(ctx, root)
	if !running || got != e || ver != testVersion || err != nil {
		t.Errorf("Status = %v %+v %q %v", running, got, ver, err)
	}
	stopped, err := StopDaemon(ctx, root)
	if !stopped || err != nil || s.shutdowns.Load() != 1 {
		t.Errorf("StopDaemon = %v, %v (shutdowns %d)", stopped, err, s.shutdowns.Load())
	}

	// A workspace that was never registered.
	t.Setenv("TSUMIKI_HOME", t.TempDir())
	if running, _, _, err := Status(ctx, root); running || err != nil {
		t.Errorf("Status of an unregistered workspace = %v, %v", running, err)
	}
}

func TestHelpers(t *testing.T) {
	tests := map[string]string{
		"[entity/wolf] wolf (entity)":    "entity/wolf",
		"[block/a b] ok":                 "block/a b",
		"[workspace mymod] models":       "",
		"NO_MODEL_SELECTED: [x] nothing": "",
		"[] empty":                       "",
		"[a/../b] bad":                   "",
	}
	for text, want := range tests {
		if got := resultModel(textResult(text, false)); got != want {
			t.Errorf("resultModel(%q) = %q, want %q", text, got, want)
		}
	}
	if !isNoModelSelected(textResult("NO_MODEL_SELECTED: none", true)) || isNoModelSelected(textResult("NO_MODEL_SELECTED: none", false)) ||
		isNoModelSelected(textResult("[x] NOT_FOUND: y", true)) {
		t.Error("isNoModelSelected")
	}

	// A refused connection certainly did not deliver the call.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	_, err = (&http.Client{Transport: newHTTPTransport()}).Get("http://" + addr + "/mcp")
	if err == nil || !notProcessed(fmt.Errorf("calling: %w", err)) {
		t.Errorf("notProcessed(%v) = false", err)
	}
	if !notProcessed(mcp.ErrSessionMissing) || !notProcessed(errUnauthorized) || notProcessed(errors.New("connection reset")) {
		t.Error("notProcessed")
	}
}

// Hosts that render MCP Apps get the viewer from the relay; the relay
// forwards its tool and declares MCP Apps upstream. Text-only hosts get
// nothing of it.
func TestAppsThroughTheRelay(t *testing.T) {
	for _, m := range []mode{stateful, stateless} {
		t.Run(m.String(), func(t *testing.T) {
			root, e := newWorkspace(t)
			s := newStandIn(t, root, e, m)

			apps, _ := startRelayFor(t, root, true)
			tools, err := apps.ListTools(context.Background(), nil)
			if err != nil || len(tools.Tools) != 7 {
				t.Fatalf("apps host tools: %v %v", tools, err)
			}
			rr, err := apps.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: mcpserver.ViewerURI})
			if err != nil || len(rr.Contents) != 1 || rr.Contents[0].Text != testViewer || rr.Contents[0].MIMEType != mcpserver.AppMIMEType {
				t.Fatalf("viewer resource: %+v %v", rr, err)
			}
			res := call(t, apps, "render", map[string]any{"model": "entity/wolf"})
			if res.IsError || res.StructuredContent == nil {
				t.Fatalf("apps host render = %+v", res)
			}
			res = call(t, apps, mcpserver.ViewerTool, map[string]any{"model": "entity/wolf"})
			if res.IsError || resultText(res) != "[entity/wolf] viewer ok" || res.StructuredContent == nil {
				t.Fatalf("viewer = %v %q", res.IsError, resultText(res))
			}

			text, _ := startRelayFor(t, root, false)
			tools, err = text.ListTools(context.Background(), nil)
			if err != nil || len(tools.Tools) != 6 {
				t.Fatalf("text host tools: %v %v", tools, err)
			}
			for _, tool := range tools.Tools {
				if tool.Meta != nil {
					t.Errorf("text host: %s has _meta %v", tool.Name, tool.Meta)
				}
			}
			res = call(t, text, "render", map[string]any{"model": "entity/wolf"})
			if res.IsError || res.StructuredContent != nil {
				t.Fatalf("text host render = %+v", res)
			}
			res = call(t, text, mcpserver.ViewerTool, map[string]any{"model": "entity/wolf"})
			if !res.IsError {
				t.Fatalf("text host viewer = %q", resultText(res))
			}

			calls := s.seen()
			var names []string
			for _, c := range calls {
				names = append(names, c.tool)
				if !c.apps {
					t.Errorf("call %+v: the relay did not declare MCP Apps", c)
				}
			}
			if strings.Join(names, ",") != "render,viewer,render" {
				t.Fatalf("forwarded = %v", names)
			}
		})
	}
}
