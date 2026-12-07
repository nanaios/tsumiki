package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// TestMain points TSUMIKI_HOME at a temporary folder (nothing here may touch
// the real user folder).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tsumiki-mcp-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TSUMIKI_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// env is a temporary workspace with a manager and the MCP server.
type env struct {
	t    *testing.T
	root string
	mgr  *core.Manager
	srv  *mcp.Server
}

func newEnv(t *testing.T) *env {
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
	mgr := core.NewManager(ws, nil)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	mgr.SetClock(func() time.Time { return now })
	t.Cleanup(func() { _ = mgr.Close() })
	srv := New(Options{
		Manager: mgr,
		Version: "test",
		EditorURL: func(id string) string {
			if id == "" {
				return "http://127.0.0.1:47300/"
			}
			return "http://127.0.0.1:47300/?model=" + id
		},
	})
	return &env{t: t, root: root, mgr: mgr, srv: srv}
}

// connect returns an in-memory client session.
func (e *env) connect() *mcp.ClientSession {
	e.t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := e.srv.Connect(ctx, st, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Close()
	})
	return cs
}

// call runs a tool and returns its text (text blocks joined) and the result.
func callTool(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (string, *mcp.CallToolResult) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s %v: %v", tool, args, err)
	}
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	return strings.Join(texts, "\n"), res
}

// ok calls a tool and fails the test when it returns an error result.
func ok(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	text, res := callTool(t, cs, tool, args)
	if res.IsError {
		t.Fatalf("%s %v failed:\n%s", tool, args, text)
	}
	return text
}

// fails calls a tool and checks that it returns an error result with code.
func fails(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, code string) string {
	t.Helper()
	text, res := callTool(t, cs, tool, args)
	if !res.IsError {
		t.Fatalf("%s %v succeeded, want %s:\n%s", tool, args, code, text)
	}
	if !strings.Contains(text, code+": ") {
		t.Fatalf("%s %v: error %q does not have code %s", tool, args, text, code)
	}
	lines := strings.Split(text, "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "next: ") {
		t.Fatalf("%s %v: error without a next line:\n%s", tool, args, text)
	}
	return text
}

func mustContain(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Fatalf("output does not contain %q:\n%s", p, text)
		}
	}
}

// wolfOps builds a small entity model: g1 body (c1 torso, g2 head (c2 skull)), c3 tail (hidden).
var wolfOps = []map[string]any{
	{"op": "add_group", "name": "body", "origin": []any{0, 12, 0}, "as": "$body"},
	{"op": "add_cube", "name": "torso", "parent": "$body", "from": []any{-4, 8, -6}, "size": []any{8, 8, 12}, "uv_offset": []any{0, 0}},
	{"op": "add_group", "name": "head", "parent": "$body", "origin": []any{0, 16, -6}, "rotation": []any{0, 20, 0}, "as": "$head"},
	{"op": "add_cube", "name": "skull", "parent": "$head", "from": []any{-3, 13, -12}, "size": []any{6, 6, 6}, "uv_offset": []any{0, 32}, "as": "$skull"},
	{"op": "add_cube", "name": "tail", "from": []any{-1, 6, 6}, "size": []any{2, 8, 2}, "uv_offset": []any{40, 0}, "visible": false},
}

func TestToolDefinitions(t *testing.T) {
	tools := Tools()
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(data, &s); err != nil || s.Type != "object" {
			t.Fatalf("%s: schema %s", tool.Name, data)
		}
		if tool.Description == "" || len(tool.Description) > 300 {
			t.Errorf("%s: description of %d chars", tool.Name, len(tool.Description))
		}
		if p, ok := s.Properties["ops"]; ok {
			if !strings.Contains(string(p), `"type":"array"`) || !strings.Contains(string(p), `"items":{"type":"object"}`) {
				t.Errorf("%s: ops schema %s", tool.Name, p)
			}
		}
	}
	if strings.Join(names, ",") != "model,query,edit,texture,render,help" {
		t.Fatalf("tools = %v", names)
	}
	data, _ := json.Marshal(tools[0].InputSchema)
	for _, want := range []string{`"required":["action"]`, `"lock_request"`, `"texture_size"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("model schema lacks %s: %s", want, data)
		}
	}
	if n := len(Instructions()); n > 600 {
		t.Errorf("instructions have %d chars", n)
	}
}

func TestHelp(t *testing.T) {
	index := Help("")
	for _, topic := range HelpTopics() {
		if !strings.Contains(index, topic+" ") {
			t.Errorf("index lacks %s", topic)
		}
		text := Help(topic)
		if text == index || len(text) < 200 {
			t.Errorf("topic %s: %d chars", topic, len(text))
		}
	}
	for _, topic := range []string{"workflow", "quality", "coords", "kinds", "model", "query", "edit", "edit.ops", "display", "texture", "texture.ops", "render", "uv", "lock", "errors", "export", "export.json", "export.java", "editor"} {
		if Help(topic) == index {
			t.Errorf("contract topic %s is missing", topic)
		}
	}
	if Help("EDIT_OPS") != Help("edit.ops") {
		t.Error("topic names are not normalized")
	}
	if !strings.HasPrefix(Help("nope"), `unknown topic "nope"`) {
		t.Error("unknown topic is not reported")
	}
	// Every op of the ops and paint packages is documented.
	for _, op := range []string{"add_group", "add_cube", "delete", "duplicate", "set", "reparent", "mirror_copy", "auto_uv", "set_model"} {
		if !strings.Contains(Help("edit.ops"), "\n"+op+" ") {
			t.Errorf("edit.ops lacks %s", op)
		}
	}
	for _, op := range []string{"create", "resize", "palette", "pixels", "rect", "line", "flood_fill", "paint_face", "read_region"} {
		if !strings.Contains(Help("texture.ops"), "\n"+op+" ") {
			t.Errorf("texture.ops lacks %s", op)
		}
	}
}

func TestModelLifecycle(t *testing.T) {
	e := newEnv(t)
	cs := e.connect()

	mustContain(t, ok(t, cs, "model", map[string]any{"action": "list"}), "[workspace testmod] no models yet")
	fails(t, cs, "query", nil, "NO_MODEL_SELECTED")
	fails(t, cs, "model", map[string]any{"action": "new", "model": "wolf"}, "INVALID_OP")
	fails(t, cs, "model", map[string]any{"action": "new", "model": "entity/Wolf"}, "INVALID_OP")
	fails(t, cs, "model", map[string]any{"action": "new", "model": "block/wolf", "kind": "entity"}, "INVALID_OP")

	out := ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	want := strings.Join([]string{
		"[entity/wolf] wolf (entity, box UV, texture space 64x64)  (created and selected)",
		"parts: 0 groups, 0 cubes",
		"textures: none",
		"lock: free",
		"human selection: none",
		"saved: yes (rev 0)",
		"editor: http://127.0.0.1:47300/?model=entity/wolf",
	}, "\n")
	if out != want {
		t.Fatalf("new:\n%s\nwant\n%s", out, want)
	}
	if _, err := os.Stat(filepath.Join(e.root, "models", "entity", "wolf.bbmodel")); err != nil {
		t.Fatal(err)
	}
	fails(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"}, "ALREADY_EXISTS")
	ok(t, cs, "model", map[string]any{"action": "new", "model": "stone", "kind": "block", "texture_size": []any{32, 32}})
	ok(t, cs, "model", map[string]any{"action": "select", "model": "entity/wolf"})

	out = ok(t, cs, "edit", map[string]any{"ops": wolfOps, "label": "Build the wolf"})
	mustContain(t, out, "[entity/wolf] ok (rev 1): 5 ops", "+ g1 body pivot(0,12,0) in root", "+ c2 skull 6x6x6 at(-3,13,-12) in g2 uv(0,32)", "$body = g1", "$head = g2", "$skull = c2")

	out = ok(t, cs, "query", nil)
	want = strings.Join([]string{
		"[entity/wolf] wolf: 2 groups, 3 cubes, texture space 64x64 (page 1/1)",
		"g1 body  pivot(0,12,0)",
		"  c1 torso    8x8x12  at(-4,8,-6)    uv(0,0)",
		"  g2 head  pivot(0,16,-6)  rot(0,20,0)",
		"    c2 skull  6x6x6   at(-3,13,-12)  uv(0,32)",
		"c3 tail       2x8x2   at(-1,6,6)     uv(40,0)  hidden",
		"textures: none",
	}, "\n")
	if out != want {
		t.Fatalf("outline:\n%s\nwant\n%s", out, want)
	}
	out = ok(t, cs, "query", map[string]any{"ids": []any{"g2"}, "depth": 0})
	mustContain(t, out, "\ng2 head  pivot(0,16,-6)  rot(0,20,0)\ntextures: none")
	fails(t, cs, "query", map[string]any{"ids": []any{"c99"}}, "NOT_FOUND")

	out = ok(t, cs, "query", map[string]any{"what": "element", "ids": []any{"c1", "g2"}, "fields": []any{"size", "to", "children"}})
	mustContain(t, out, "[entity/wolf] 2 elements (rev 1):\n"+`{"id":"c1","size":[8,8,12],"to":[4,16,6]}`+"\n"+`{"id":"g2","children":["c2"]}`)
	fails(t, cs, "query", map[string]any{"what": "element", "ids": []any{"c1"}, "fields": []any{"sizes"}}, "INVALID_OP")

	out = ok(t, cs, "query", map[string]any{"what": "uv_layout"})
	mustContain(t, out, "c1 torso uv(0,0) 40x20\nc2 skull uv(0,32) 24x12\nc3 tail uv(40,0) 8x10")
	if strings.Contains(out, "overlap") || strings.Contains(out, "outside") {
		t.Fatalf("unexpected overlap:\n%s", out)
	}

	out = ok(t, cs, "texture", map[string]any{"ops": []any{
		map[string]any{"op": "create", "name": "wolf"},
		map[string]any{"op": "paint_face", "cube": "c1", "color": "#8b5a2b"},
		map[string]any{"op": "read_region", "x": 12, "y": 12, "w": 4, "h": 2},
	}, "label": "Paint the torso"})
	mustContain(t, out, "[entity/wolf] ok (rev 2): 3 ops", "+ t1 wolf 64x64 at src/main/resources/assets/testmod/textures/entity/wolf.png", "t1 (12,12)-(15,13) 4x2", "a=#8b5a2b")
	out = ok(t, cs, "texture", map[string]any{"ops": []any{map[string]any{"op": "read_region", "x": 0, "y": 0, "w": 2, "h": 2}}})
	mustContain(t, out, "[entity/wolf] read (rev 2)")
	out = ok(t, cs, "query", map[string]any{"what": "textures"})
	mustContain(t, out, "t1 wolf 64x64 src/main/resources/assets/testmod/textures/entity/wolf.png  palette: none")

	text, res := callTool(t, cs, "render", map[string]any{"size": 64, "highlight": []any{"c2"}})
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("render: %s", text)
	}
	mustContain(t, text, "[entity/wolf] rendered iso 64px (texture), highlighted c2")
	img, ok2 := res.Content[1].(*mcp.ImageContent)
	if !ok2 || img.MIMEType != "image/png" {
		t.Fatalf("render content = %#v", res.Content[1])
	}
	if p, err := png.Decode(bytes.NewReader(img.Data)); err != nil || p.Bounds().Dx() != 64 {
		t.Fatalf("render image: %v", err)
	}
	text, _ = callTool(t, cs, "render", map[string]any{"yaw": 30, "pitch": 10, "show": "uv"})
	mustContain(t, text, "rendered yaw 30 pitch 10 512px (uv)")
	text, res = callTool(t, cs, "render", map[string]any{"view": "sheet", "show": "model", "size": 100})
	mustContain(t, text, "[entity/wolf] rendered sheet (iso, iso back, front, right) 100px (model)")
	if p, err := png.Decode(bytes.NewReader(res.Content[1].(*mcp.ImageContent).Data)); err != nil || p.Bounds().Dx() != 100 {
		t.Fatalf("sheet image: %v", err)
	}
	fails(t, cs, "render", map[string]any{"view": "sideways"}, "INVALID_OP")
	fails(t, cs, "render", map[string]any{"size": 1024}, "INVALID_OP")
	fails(t, cs, "edit", map[string]any{"ops": []any{map[string]any{"op": "set", "id": "c1", "shade": false}}}, "INVALID_OP")

	out = ok(t, cs, "model", map[string]any{"action": "info"})
	mustContain(t, out, "parts: 2 groups, 3 cubes", "lock: claude (you, 60 s left)", "saved: no (rev 2)", "recent: rev 2 claude: Paint the torso; rev 1 claude: Build the wolf")

	out = ok(t, cs, "model", map[string]any{"action": "save"})
	if out != "[entity/wolf] saved: models/entity/wolf.bbmodel, src/main/resources/assets/testmod/textures/entity/wolf.png" {
		t.Fatalf("save: %s", out)
	}
	out = ok(t, cs, "model", map[string]any{"action": "list"})
	mustContain(t, out, "[workspace testmod] models (page 1/1):\n  block/stone  stone  block  loaded\n* entity/wolf  wolf  entity  loaded lock=claude\neditor: http://127.0.0.1:47300/")

	fails(t, cs, "model", map[string]any{"action": "export"}, "NOT_IMPLEMENTED")
	out = ok(t, cs, "model", map[string]any{"action": "lock_release"})
	mustContain(t, out, "[entity/wolf] lock: free")

	// Block models export JSON.
	ok(t, cs, "texture", map[string]any{"model": "block/stone", "ops": []any{map[string]any{"op": "create", "name": "stone", "fill": "#808080"}}})
	ok(t, cs, "edit", map[string]any{"model": "block/stone", "ops": []any{map[string]any{"op": "add_cube", "name": "block", "from": []any{0, 0, 0}, "size": []any{16, 16, 16}}}})
	out = ok(t, cs, "model", map[string]any{"action": "export", "model": "block/stone"})
	mustContain(t, out, "[block/stone] exported json: src/main/resources/assets/testmod/models/block/stone.json, ")
	out = ok(t, cs, "query", map[string]any{"model": "block/stone", "what": "uv_layout"})
	mustContain(t, out, "per-face UV", "c1 north (0,0)-(32,32) t1")
	out = ok(t, cs, "model", map[string]any{"action": "export", "model": "block/stone"})
	mustContain(t, out, "kept (they already exist): ")

	// Element flags of block cubes: edit result, outline, element and render.
	out = ok(t, cs, "edit", map[string]any{"model": "block/stone", "ops": []any{
		map[string]any{"op": "add_cube", "name": "flame", "from": []any{7, 16, 7}, "size": []any{2, 3, 2}, "shade": false, "light_emission": 12},
		map[string]any{"op": "set", "id": "c1", "light_emission": 3},
	}})
	mustContain(t, out, "+ c2 flame 2x3x2 at(7,16,7) in root shade(false) light_emission(12)", "~ c1 block light_emission(3)")
	out = ok(t, cs, "query", map[string]any{"model": "block/stone"})
	mustContain(t, out, "light_emission(3)", "at(7,16,7)  shade(false)  light_emission(12)")
	out = ok(t, cs, "query", map[string]any{"model": "block/stone", "what": "element", "ids": []any{"c1", "c2"}, "fields": []any{"shade", "light_emission"}})
	mustContain(t, out, `{"id":"c1","shade":true,"light_emission":3}`, `{"id":"c2","shade":false,"light_emission":12}`)
	text, _ = callTool(t, cs, "render", map[string]any{"model": "block/stone", "view": "sheet", "size": 64})
	mustContain(t, text, "[block/stone] rendered sheet (iso, iso back, front, top) 64px (texture)")
	fails(t, cs, "edit", map[string]any{"model": "block/stone", "ops": []any{map[string]any{"op": "set", "id": "c2", "light_emission": 16}}}, "INVALID_OP")

	// Display settings: set_display, gui_light, the outline's display line.
	out = ok(t, cs, "query", map[string]any{"model": "block/stone"})
	mustContain(t, out, "display: every slot from the parent minecraft:block/block")
	out = ok(t, cs, "edit", map[string]any{"model": "block/stone", "ops": []any{
		map[string]any{"op": "set_display", "slot": "gui", "rotation": []any{30, 45, 0}, "translation": []any{0, 0, 0}, "scale": []any{0.5, 0.5, 0.5}},
		map[string]any{"op": "set_model", "gui_light": "front"},
	}})
	mustContain(t, out, "~ display gui rotation(30,45,0) translation(0,0,0) scale(0.5,0.5,0.5)", "~ model gui_light(front)")
	out = ok(t, cs, "query", map[string]any{"model": "block/stone"})
	mustContain(t, out, "display: gui rot(30,45,0) move(0,0,0) scale(0.5,0.5,0.5); others from the parent minecraft:block/block; gui_light front")
	fails(t, cs, "edit", map[string]any{"ops": []any{map[string]any{"op": "set_display", "slot": "gui", "scale": []any{1, 1, 1}}}}, "INVALID_OP") // entity/wolf
	if out = ok(t, cs, "query", map[string]any{}); strings.Contains(out, "display:") {
		t.Fatalf("entity outline with a display line:\n%s", out)
	}
}

// The editors turn their camera to what Claude renders (EventRender).
func TestRenderTellsTheEditors(t *testing.T) {
	e := newEnv(t)
	cs := e.connect()
	ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	ok(t, cs, "edit", map[string]any{"ops": wolfOps})
	d, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.RenderView
	var actors []core.Actor
	cancel := d.Subscribe(func(ev core.Event) {
		if ev.Type == core.EventRender {
			mu.Lock()
			got = append(got, ev.Render)
			actors = append(actors, ev.Actor)
			mu.Unlock()
		}
	})
	defer cancel()
	ok(t, cs, "render", map[string]any{"size": 64})
	ok(t, cs, "render", map[string]any{"view": "top", "size": 64})
	ok(t, cs, "render", map[string]any{"view": "sheet", "size": 64})
	ok(t, cs, "render", map[string]any{"view": "front", "yaw": 200, "pitch": -15, "size": 64})
	ok(t, cs, "render", map[string]any{"show": "uv", "size": 64})            // no 3D view: no event
	fails(t, cs, "render", map[string]any{"view": "sideways"}, "INVALID_OP") // failed: no event
	mu.Lock()
	defer mu.Unlock()
	want := []core.RenderView{{View: "iso", Yaw: 45, Pitch: 30}, {View: "top", Yaw: 180, Pitch: 90}, {View: "sheet", Yaw: 45, Pitch: 30}, {Yaw: 200, Pitch: -15}}
	if !slices.Equal(got, want) {
		t.Fatalf("render events = %+v, want %+v", got, want)
	}
	for _, a := range actors {
		if a.Kind != core.Claude || a.ID == "" {
			t.Fatalf("render event actor = %+v, want this Claude connection", a)
		}
	}
}

func TestSelectionAndArguments(t *testing.T) {
	e := newEnv(t)
	cs := e.connect()
	ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	ok(t, cs, "edit", map[string]any{"ops": wolfOps})

	mustContain(t, ok(t, cs, "query", map[string]any{"what": "selection"}), "[entity/wolf] nothing is selected in the editor")
	d, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	d.SetSelection(core.Actor{Kind: core.Human, ID: "tab"}, []string{"c2", "g1"})
	out := ok(t, cs, "query", map[string]any{"what": "selection"})
	mustContain(t, out, "[entity/wolf] human selection: c2 skull, g1 body\nc2 skull  6x6x6  at(-3,13,-12)  uv(0,32)\ng1 body  pivot(0,12,0)")
	mustContain(t, ok(t, cs, "model", map[string]any{"action": "info"}), "human selection: c2 skull, g1 body")

	text := fails(t, cs, "query", map[string]any{"wat": "outline"}, "INVALID_OP")
	mustContain(t, text, `unknown argument "wat"`)
	text = fails(t, cs, "edit", map[string]any{"ops": "add_cube"}, "INVALID_OP")
	mustContain(t, text, `argument "ops" must be an array of objects`)
	fails(t, cs, "edit", map[string]any{"ops": []any{}}, "INVALID_OP")
	text = fails(t, cs, "edit", map[string]any{"ops": []any{map[string]any{"op": "set", "id": "c1", "size": []any{1, 1, 1}}, map[string]any{"op": "set", "id": "c9"}}}, "NOT_FOUND")
	mustContain(t, text, "[entity/wolf] NOT_FOUND: ops[1]: ")
	fails(t, cs, "model", map[string]any{"action": "fly"}, "INVALID_OP")
	fails(t, cs, "model", map[string]any{"action": "select", "model": "entity/nope"}, "NOT_FOUND")
	mustContain(t, ok(t, cs, "help", map[string]any{"topic": "lock"}), "Lock (one per model)")
}

func TestLockResults(t *testing.T) {
	e := newEnv(t)
	cs := e.connect()
	ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	d, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	other := core.Actor{Kind: core.Claude, ID: "other-session"}
	human := core.Actor{Kind: core.Human, ID: "tab"}

	// Another Claude holds the lock.
	if _, err := d.Acquire(other, "Busy"); err != nil {
		t.Fatal(err)
	}
	fails(t, cs, "edit", map[string]any{"ops": wolfOps}, "LOCKED_BY_OTHER_CLAUDE")
	mustContain(t, ok(t, cs, "model", map[string]any{"action": "info"}), "lock: claude (another session)")
	d.Release(other)

	// The human holds it: Claude can ask for it.
	if _, err := d.Acquire(human, ""); err != nil {
		t.Fatal(err)
	}
	text := fails(t, cs, "edit", map[string]any{"ops": wolfOps}, "LOCKED_BY_HUMAN")
	mustContain(t, text, "lock_request")
	out := ok(t, cs, "model", map[string]any{"action": "lock_request", "label": "I want to add the legs"})
	mustContain(t, out, "[entity/wolf] lock: human (requested: yes)")
	if l := d.Lock(); !l.Requested || l.RequestNote != "I want to add the legs" {
		t.Fatalf("lock = %+v", l)
	}
	d.Release(human)

	// The human takes the lock over: LOCK_LOST once, with a summary.
	ok(t, cs, "edit", map[string]any{"ops": wolfOps, "label": "Build"})
	if _, err := d.ForceTake(human); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Edit(human, []json.RawMessage{json.RawMessage(`{"op":"set","id":"c1","move":[1,0,0]}`)}, "Move c1"); err != nil {
		t.Fatal(err)
	}
	text = fails(t, cs, "query", nil, "LOCK_LOST")
	mustContain(t, text, "[entity/wolf] LOCK_LOST: ", "rev 2 human: Move c1")
	ok(t, cs, "query", nil)
	fails(t, cs, "edit", map[string]any{"ops": wolfOps}, "LOCKED_BY_HUMAN")

	// lock_acquire and lock_release.
	d.Release(human)
	mustContain(t, ok(t, cs, "model", map[string]any{"action": "lock_acquire", "label": "Painting"}), "lock: claude (you, 60 s left)")
	if l := d.Lock(); l.Label != "Painting" {
		t.Fatalf("label = %q", l.Label)
	}
	mustContain(t, ok(t, cs, "model", map[string]any{"action": "lock_release"}), "lock: free")
}

// headerTransport adds the connection header to every request.
type headerTransport struct{ key string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(ConnectionHeader, h.key)
	return http.DefaultTransport.RoundTrip(r)
}

func TestConnectionsKeepTheirSelection(t *testing.T) {
	e := newEnv(t)
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return e.srv }, nil))
	defer ts.Close()
	connect := func(key string) *mcp.ClientSession {
		tr := &mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: &http.Client{Transport: headerTransport{key}}, DisableStandaloneSSE: true}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), tr, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}
	a, b := connect("conn-a"), connect("conn-b")
	ok(t, a, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	ok(t, b, "model", map[string]any{"action": "new", "model": "block/stone"})
	mustContain(t, ok(t, a, "query", nil), "[entity/wolf] wolf:")
	mustContain(t, ok(t, b, "query", nil), "[block/stone] stone:")

	// The locks belong to the connections too.
	ok(t, a, "edit", map[string]any{"ops": wolfOps})
	fails(t, b, "edit", map[string]any{"model": "entity/wolf", "ops": wolfOps}, "LOCKED_BY_OTHER_CLAUDE")
	mustContain(t, ok(t, b, "model", map[string]any{"action": "list"}), "  entity/wolf  wolf  entity  loaded lock=claude unsaved", "* block/stone")
}
