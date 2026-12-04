package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/webui"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// TestMain points TSUMIKI_HOME at a temporary folder (nothing here may touch
// the real user folder).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tsumiki-server-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TSUMIKI_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// env is a running server on a free port of 127.0.0.1.
type env struct {
	t    *testing.T
	root string
	ws   *workspace.Workspace
	mgr  *core.Manager
	srv  *Server
	port int
	base string // http://127.0.0.1:<port>
	done chan error
	stop context.CancelFunc
}

type envOptions struct {
	static     fstest.MapFS
	noStatic   bool
	idle       int // IdleShutdownMinutes (0 = off for the test)
	extraOrigs []string
}

func newEnv(t *testing.T, o envOptions) *env {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, workspace.DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ws.Config.ModID = "testmod"
	ws.Config.IdleShutdownMinutes = o.idle
	if o.idle == 0 {
		ws.Config.IdleShutdownMinutes = -1
	}
	mgr := core.NewManager(ws, nil)

	mcpSrv := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(mcpSrv, &mcp.Tool{Name: "ping", Description: "answers pong"}, func(ctx context.Context, req *mcp.CallToolRequest, in struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	static := o.static
	if static == nil && !o.noStatic {
		static = fstest.MapFS{
			"index.html":    {Data: []byte("<!doctype html><title>editor</title>")},
			"assets/app.js": {Data: []byte("console.log('app')")},
		}
	}
	opts := Options{
		Workspace:    ws,
		Entry:        workspace.Entry{Path: root, Port: port, Token: testToken},
		Manager:      mgr,
		MCP:          mcpSrv,
		Version:      "test",
		ExtraOrigins: o.extraOrigs,
	}
	if !o.noStatic {
		opts.Static = static
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &env{t: t, root: root, ws: ws, mgr: mgr, srv: srv, port: port, base: fmt.Sprintf("http://127.0.0.1:%d", port), done: make(chan error, 1), stop: cancel}
	go func() { e.done <- srv.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-e.done:
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
		}
	})
	return e
}

// do sends a request with optional headers ("Host" sets the Host).
func (e *env) do(method, path string, headers map[string]string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequest(method, e.base+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func body(t *testing.T, r *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func bearer() map[string]string { return map[string]string{"Authorization": "Bearer " + testToken} }

func TestHostAndOriginChecks(t *testing.T) {
	e := newEnv(t, envOptions{extraOrigs: []string{"http://localhost:5173"}})
	cases := []struct {
		name    string
		path    string
		headers map[string]string
		want    int
	}{
		{"own host", "/", nil, 200},
		{"localhost, any case", "/", map[string]string{"Host": fmt.Sprintf("LocalHost:%d", e.port)}, 200},
		{"foreign host", "/", map[string]string{"Host": fmt.Sprintf("evil.example:%d", e.port)}, 403},
		{"other port", "/", map[string]string{"Host": "127.0.0.1:1"}, 403},
		{"foreign host on the API", "/api/health", map[string]string{"Host": "evil.example", "Authorization": "Bearer " + testToken}, 403},
		{"own origin", "/", map[string]string{"Origin": e.base}, 200},
		{"foreign origin", "/", map[string]string{"Origin": "http://evil.example"}, 403},
		{"foreign origin with token", "/api/health", map[string]string{"Origin": "http://evil.example", "Authorization": "Bearer " + testToken}, 403},
		{"dev origin", "/", map[string]string{"Origin": "http://localhost:5173"}, 200},
		{"dev host", "/", map[string]string{"Host": "localhost:5173"}, 200},
		{"ws without origin", "/ws", nil, 403},
	}
	for _, c := range cases {
		if got := e.do("GET", c.path, c.headers).StatusCode; got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}

func TestTokenAndAPI(t *testing.T) {
	e := newEnv(t, envOptions{})
	for _, path := range []string{"/api/health", "/mcp", "/api/shutdown", "/api/nope"} {
		if r := e.do("GET", path, nil); r.StatusCode != 401 || !strings.Contains(r.Header.Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("%s without a token: %d", path, r.StatusCode)
		}
		if r := e.do("GET", path, map[string]string{"Authorization": "Bearer nope"}); r.StatusCode != 401 {
			t.Errorf("%s with a wrong token: %d", path, r.StatusCode)
		}
	}
	r := e.do("GET", "/api/health", bearer())
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("health: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	var h Health
	if err := json.NewDecoder(r.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h != (Health{App: "tsumiki", Version: "test", Workspace: e.ws.Root, PID: os.Getpid()}) {
		t.Fatalf("health = %+v", h)
	}
	if r := e.do("GET", "/api/nope", bearer()); r.StatusCode != 404 {
		t.Errorf("unknown API path: %d", r.StatusCode)
	}
	if r := e.do("GET", "/api/shutdown", bearer()); r.StatusCode != 405 {
		t.Errorf("GET shutdown: %d", r.StatusCode)
	}
	if r := e.do("POST", "/api/shutdown", bearer()); r.StatusCode != 202 {
		t.Fatalf("POST shutdown: %d", r.StatusCode)
	}
	select {
	case err := <-e.done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
		e.done <- nil // for the cleanup
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop after /api/shutdown")
	}
	if _, err := e.mgr.Get("entity/x"); err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("the manager is still open: %v", err)
	}
}

func TestStaticFiles(t *testing.T) {
	e := newEnv(t, envOptions{})
	for _, path := range []string{"/", "/index.html", "/?model=entity/wolf"} {
		r := e.do("GET", path, nil)
		if r.StatusCode != 200 || body(t, r) != "<!doctype html><title>editor</title>" {
			t.Fatalf("%s: %d", path, r.StatusCode)
		}
		csp := r.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "img-src 'self' data: blob:", "style-src 'self' 'unsafe-inline'", "script-src 'self'",
			fmt.Sprintf("connect-src 'self' ws://127.0.0.1:%d ws://localhost:%d", e.port, e.port), "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: security headers %v", path, r.Header)
		}
	}
	r := e.do("GET", "/assets/app.js", nil)
	if r.StatusCode != 200 || body(t, r) != "console.log('app')" || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") || !strings.Contains(r.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("asset: %d %v", r.StatusCode, r.Header)
	}
	for _, path := range []string{"/assets/missing.js", "/other", "/assets/../index.html.bak", "/favicon.ico"} {
		if r := e.do("GET", path, nil); r.StatusCode != 404 && r.StatusCode != 301 {
			t.Errorf("%s: %d", path, r.StatusCode)
		}
	}
	if r := e.do("POST", "/", nil); r.StatusCode != 405 {
		t.Errorf("POST /: %d", r.StatusCode)
	}

	// Without a built editor: the placeholder page.
	p := newEnv(t, envOptions{noStatic: true})
	r = p.do("GET", "/", nil)
	if r.StatusCode != 200 || body(t, r) != string(webui.Placeholder()) || r.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("placeholder: %d", r.StatusCode)
	}
	if r := p.do("GET", "/assets/app.js", nil); r.StatusCode != 404 {
		t.Errorf("asset without a build: %d", r.StatusCode)
	}
}

// authTransport adds the bearer token.
type authTransport struct{ token string }

func (a authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPEndpoint(t *testing.T) {
	e := newEnv(t, envOptions{})
	before := e.srv.lastMCP.Load()
	time.Sleep(2 * time.Millisecond)
	tr := &mcp.StreamableClientTransport{Endpoint: e.base + "/mcp", HTTPClient: &http.Client{Transport: authTransport{testToken}}, DisableStandaloneSSE: true}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); !ok || tc.Text != "pong" {
		t.Fatalf("result = %#v", res.Content)
	}
	if e.srv.lastMCP.Load() <= before {
		t.Fatal("MCP activity was not recorded")
	}

	// Without the token the client cannot connect.
	bad := &mcp.StreamableClientTransport{Endpoint: e.base + "/mcp", HTTPClient: &http.Client{Transport: authTransport{"wrong"}}, DisableStandaloneSSE: true, MaxRetries: -1}
	if _, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), bad, nil); err == nil {
		t.Fatal("connected with a wrong token")
	}
}

func TestIdleShutdown(t *testing.T) {
	oldUnit, oldInterval := idleUnit, idleCheckInterval
	idleUnit, idleCheckInterval = 200*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { idleUnit, idleCheckInterval = oldUnit, oldInterval })

	e := newEnv(t, envOptions{idle: 1})
	// An editor connection keeps the process alive.
	c := e.dial(t)
	c.send(map[string]any{"t": "list"})
	c.until("models")
	select {
	case <-e.done:
		t.Fatal("stopped while an editor was connected")
	case <-time.After(600 * time.Millisecond):
	}
	c.conn.CloseNow()
	select {
	case err := <-e.done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
		e.done <- nil
	case <-time.After(5 * time.Second):
		t.Fatal("the idle shutdown did not happen")
	}
}

func TestNewChecksOptions(t *testing.T) {
	ws := &workspace.Workspace{Root: t.TempDir()}
	mgr := core.NewManager(ws, nil)
	defer mgr.Close()
	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	good := Options{Workspace: ws, Entry: workspace.Entry{Port: 47300, Token: testToken}, Manager: mgr, MCP: srv}
	if _, err := New(good); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Options){
		func(o *Options) { o.Workspace = nil },
		func(o *Options) { o.Manager = nil },
		func(o *Options) { o.MCP = nil },
		func(o *Options) { o.Entry.Port = 0 },
		func(o *Options) { o.Entry.Token = "short" },
	} {
		o := good
		change(&o)
		if _, err := New(o); err == nil {
			t.Errorf("New accepted %+v", o)
		}
	}
	// A port in use makes ListenAndServe fail.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	o := good
	o.Entry.Port = ln.Addr().(*net.TCPAddr).Port
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ListenAndServe(context.Background()); err == nil || errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("ListenAndServe on a used port: %v", err)
	}
}
