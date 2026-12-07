package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The end-to-end tests build the tsumiki program, run "tsumiki init" in a
// temporary mod folder and drive "tsumiki mcp" with an MCP client, which
// starts the resident process ("tsumiki serve") in the background. They are
// skipped with -short.

const e2eVersion = "e2e-test"

var (
	binOnce sync.Once
	binPath string
	binErr  error
	binDir  string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

// tsumikiBin builds the program once per test run.
func tsumikiBin(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the tsumiki program (skipped with -short)")
	}
	binOnce.Do(func() {
		binDir, binErr = os.MkdirTemp("", "tsumiki-e2e-bin-")
		if binErr != nil {
			return
		}
		name := "tsumiki"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		binPath = filepath.Join(binDir, name)
		goTool, err := exec.LookPath("go")
		if err != nil {
			goTool = filepath.Join(runtime.GOROOT(), "bin", "go")
		}
		cmd := exec.Command(goTool, "build", "-o", binPath, "-ldflags", "-X main.version="+e2eVersion, ".")
		out, err := cmd.CombinedOutput()
		if err != nil {
			binErr = err
			binPath = string(out)
		}
	})
	if binErr != nil {
		t.Fatalf("building tsumiki: %v\n%s", binErr, binPath)
	}
	return binPath
}

// testEnv is the environment of the programs: the parent's, without
// Tsumiki's own variables, plus TSUMIKI_HOME (never the real ~/.tsumiki)
// and CLAUDE_PROJECT_DIR.
func testEnv(home, project string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "TSUMIKI_HOME", "TSUMIKI_WORKSPACE", "TSUMIKI_DEV_ORIGINS", "CLAUDE_PROJECT_DIR":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "TSUMIKI_HOME="+home, "CLAUDE_PROJECT_DIR="+project)
}

// runCLI runs the program and returns its stdout and stderr.
func runCLI(t *testing.T, bin, dir string, env []string, args ...string) (string, string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// syncBuffer collects the relay's stderr (written from another goroutine).
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// connectRelay starts "tsumiki mcp" as Claude Code does and connects to it.
func connectRelay(t *testing.T, bin, dir string, env []string) (*mcp.ClientSession, *syncBuffer) {
	t.Helper()
	cmd := exec.Command(bin, "mcp")
	cmd.Dir = dir
	cmd.Env = env
	logs := &syncBuffer{}
	cmd.Stderr = logs
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connecting to tsumiki mcp: %v\nrelay log:\n%s", err, logs)
	}
	return cs, logs
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// callTool calls a tool and fails the test on a transport error.
func callTool(t *testing.T, cs *mcp.ClientSession, logs *syncBuffer, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v\nrelay log:\n%s", name, err, logs)
	}
	return res
}

// mustOK calls a tool and fails the test when it returns an error result.
func mustOK(t *testing.T, cs *mcp.ClientSession, logs *syncBuffer, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res := callTool(t, cs, logs, name, args)
	if res.IsError {
		t.Fatalf("%s %v failed:\n%s\nrelay log:\n%s", name, args, resultText(res), logs)
	}
	return res
}

// logDaemonOnFailure prints the end of the resident process's logs of the
// workspace at root when the test fails: they are in a temporary folder
// that goes away with the test.
func logDaemonOnFailure(t *testing.T, root string) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		for _, name := range []string{"daemon.log.1", "daemon.log"} {
			data, err := os.ReadFile(filepath.Join(root, ".tsumiki", "logs", name))
			if err != nil {
				continue
			}
			const keep = 32 << 10
			if len(data) > keep {
				data = data[len(data)-keep:]
			}
			t.Logf("end of %s:\n%s", name, data)
		}
	})
}

func TestEndToEnd(t *testing.T) {
	bin := tsumikiBin(t)
	home := t.TempDir()
	mod := t.TempDir()
	res := filepath.Join(mod, "src", "main", "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	fabric := `{"schemaVersion":1,"id":"e2emod","version":"1.0.0","entrypoints":{"main":["com.example.e2emod.E2EMod"]}}`
	if err := os.WriteFile(filepath.Join(res, "fabric.mod.json"), []byte(fabric), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "build.gradle"), []byte("// test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := testEnv(home, mod)

	// tsumiki init (from another folder, with the mod folder as argument).
	out, errOut, err := runCLI(t, bin, home, env, "init", mod, "--mcp-json")
	if err != nil {
		t.Fatalf("tsumiki init: %v\n%s%s", err, out, errOut)
	}
	if !strings.Contains(out, "e2emod") || !strings.Contains(out, "com.example.e2emod") {
		t.Errorf("init did not report the detected mod id and package:\n%s", out)
	}
	var cfg struct {
		ModID string `json:"modid"`
	}
	data, err := os.ReadFile(filepath.Join(mod, ".tsumiki", "workspace.json"))
	if err != nil || json.Unmarshal(data, &cfg) != nil || cfg.ModID != "e2emod" {
		t.Fatalf("workspace.json: %v %s", err, data)
	}
	if data, err := os.ReadFile(filepath.Join(mod, ".mcp.json")); err != nil || !strings.Contains(string(data), `"tsumiki"`) {
		t.Errorf(".mcp.json: %v %s", err, data)
	}

	// Always stop the resident process the relay starts.
	t.Cleanup(func() {
		out, errOut, err := runCLI(t, bin, mod, env, "stop")
		if err != nil {
			t.Errorf("tsumiki stop (cleanup): %v\n%s%s", err, out, errOut)
		}
	})
	logDaemonOnFailure(t, mod)

	cs, logs := connectRelay(t, bin, filepath.Join(mod, "src"), env)
	defer cs.Close()

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names) // the SDK lists tools by name
	if strings.Join(names, ",") != "edit,help,model,query,render,texture" {
		t.Errorf("tools = %v", names)
	}
	if init := cs.InitializeResult(); init == nil || !strings.Contains(init.Instructions, "Tsumiki") {
		t.Errorf("instructions missing: %+v", init)
	}

	// help is answered by the relay itself.
	if text := resultText(mustOK(t, cs, logs, "help", map[string]any{"topic": "workflow"})); !strings.Contains(text, "Workflow") {
		t.Errorf("help workflow = %q", text)
	}

	// The first forwarded call starts the resident process.
	text := resultText(mustOK(t, cs, logs, "model", map[string]any{"action": "new", "model": "entity/wolf"}))
	if !strings.HasPrefix(text, "[entity/wolf] ") || !strings.Contains(text, "?model=entity/wolf") {
		t.Errorf("model new = %q", text)
	}
	text = resultText(mustOK(t, cs, logs, "edit", map[string]any{
		"label": "Add the body",
		"ops": []map[string]any{
			{"op": "add_group", "name": "body", "origin": []float64{0, 12, 0}, "as": "$body"},
			{"op": "add_cube", "name": "torso", "parent": "$body", "from": []float64{-4, 8, -6}, "size": []float64{8, 8, 12}},
		},
	}))
	if !strings.Contains(text, "ok (rev") || !strings.Contains(text, "+ c1 torso") {
		t.Errorf("edit = %q", text)
	}
	text = resultText(mustOK(t, cs, logs, "query", nil))
	if !strings.Contains(text, "g1 body") || !strings.Contains(text, "c1 torso") {
		t.Errorf("query outline = %q", text)
	}
	text = resultText(mustOK(t, cs, logs, "texture", map[string]any{
		"label": "Paint the fur",
		"ops": []map[string]any{
			{"op": "create", "name": "wolf"},
			{"op": "paint_face", "cube": "c1", "color": "#8b5a2b", "shading": "face", "noise": 0.2},
		},
	}))
	if !strings.Contains(text, "+ t1 wolf 64x64") {
		t.Errorf("texture = %q", text)
	}
	rendered := mustOK(t, cs, logs, "render", map[string]any{"view": "iso", "size": 64})
	var png *mcp.ImageContent
	for _, c := range rendered.Content {
		if img, ok := c.(*mcp.ImageContent); ok {
			png = img
		}
	}
	if png == nil || png.MIMEType != "image/png" || !bytes.HasPrefix(png.Data, []byte("\x89PNG")) {
		t.Errorf("render returned no PNG: %s", resultText(rendered))
	}
	text = resultText(mustOK(t, cs, logs, "model", map[string]any{"action": "save"}))
	if !strings.HasPrefix(text, "[entity/wolf] saved: ") {
		t.Errorf("save = %q", text)
	}
	for _, p := range []string{
		filepath.Join(mod, "models", "entity", "wolf.bbmodel"),
		filepath.Join(mod, "src", "main", "resources", "assets", "e2emod", "textures", "entity", "wolf.png"),
		filepath.Join(mod, ".tsumiki", "models", "entity", "wolf.json"),
		filepath.Join(mod, ".tsumiki", "logs", "daemon.log"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing after save: %v", err)
		}
	}

	// A second session (another Claude Code session) shares the process
	// but has its own selection.
	cs2, logs2 := connectRelay(t, bin, mod, env)
	text = resultText(callTool(t, cs2, logs2, "query", nil))
	if !strings.HasPrefix(text, "NO_MODEL_SELECTED: ") {
		t.Errorf("second session query = %q", text)
	}
	text = resultText(mustOK(t, cs2, logs2, "model", map[string]any{"action": "list"}))
	if !strings.Contains(text, "entity/wolf") {
		t.Errorf("second session list = %q", text)
	}
	if err := cs2.Close(); err != nil {
		t.Errorf("closing the second session: %v", err)
	}

	// status and open see the running process.
	out, errOut, err = runCLI(t, bin, mod, env, "status")
	if err != nil || !strings.Contains(out, "running (version "+e2eVersion+")") {
		t.Errorf("tsumiki status: %v\n%s%s", err, out, errOut)
	}
	out, errOut, err = runCLI(t, bin, mod, env, "open", "entity/wolf")
	if err != nil || !strings.HasPrefix(out, "http://127.0.0.1:") || !strings.Contains(out, "/?model=entity/wolf") {
		t.Errorf("tsumiki open: %v\n%s%s", err, out, errOut)
	}

	// Stopping the process saves; the relay starts it again on the next
	// call and selects the model again, so the call works as before.
	out, errOut, err = runCLI(t, bin, mod, env, "stop")
	if err != nil || !strings.Contains(out, "Stopped") {
		t.Fatalf("tsumiki stop: %v\n%s%s", err, out, errOut)
	}
	text = resultText(mustOK(t, cs, logs, "query", nil))
	if !strings.Contains(text, "c1 torso") {
		t.Errorf("query after a restart = %q", text)
	}
	if l := logs.String(); !strings.Contains(l, "connecting again") || !strings.Contains(l, "selected the model again") {
		t.Errorf("the relay did not reconnect and select again:\n%s", l)
	}
	if err := cs.Close(); err != nil {
		t.Errorf("closing the session: %v", err)
	}
}

func TestEndToEndNoWorkspace(t *testing.T) {
	bin := tsumikiBin(t)
	home := t.TempDir()
	empty := t.TempDir()
	env := testEnv(home, empty)
	cs, logs := connectRelay(t, bin, empty, env)
	defer cs.Close()

	res := callTool(t, cs, logs, "model", map[string]any{"action": "list"})
	text := resultText(res)
	if !res.IsError || !strings.HasPrefix(text, "NO_WORKSPACE: no .tsumiki folder found above ") ||
		!strings.Contains(text, "\nnext: run \"tsumiki init\" in the mod's root folder") {
		t.Errorf("model list without a workspace = %v %q", res.IsError, text)
	}
	if text := resultText(mustOK(t, cs, logs, "help", nil)); !strings.Contains(text, "workflow") {
		t.Errorf("help index = %q", text)
	}

	// The workspace is looked up again on every call: after init it works.
	out, errOut, err := runCLI(t, bin, empty, env, "init", "--modid", "late")
	if err != nil {
		t.Fatalf("tsumiki init: %v\n%s%s", err, out, errOut)
	}
	t.Cleanup(func() { _, _, _ = runCLI(t, bin, empty, env, "stop") })
	text = resultText(mustOK(t, cs, logs, "model", map[string]any{"action": "list"}))
	if !strings.Contains(text, "[workspace late] no models yet") {
		t.Errorf("model list after init = %q", text)
	}
}
