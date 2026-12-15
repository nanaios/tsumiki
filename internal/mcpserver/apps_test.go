package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
)

const testViewerHTML = "<!doctype html><title>viewer</title>"

// newAppsEnv is newEnv with a built viewer (or none).
func newAppsEnv(t *testing.T, built bool) *env {
	t.Helper()
	e := newEnv(t)
	viewer := func() []byte { return nil }
	if built {
		viewer = func() []byte { return []byte(testViewerHTML) }
	}
	e.srv = New(Options{
		Manager:   e.mgr,
		Version:   "test",
		EditorURL: func(id string) string { return "http://127.0.0.1:47300/?model=" + id },
		Viewer:    viewer,
	})
	return e
}

// connectApps connects a client that declares MCP Apps (apps true) or not.
func (e *env) connectApps(apps bool) *mcp.ClientSession {
	e.t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := e.srv.Connect(ctx, st, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	opts := &mcp.ClientOptions{}
	if apps {
		opts.Capabilities = AppsCapabilities()
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opts).Connect(ctx, ct, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Close()
	})
	return cs
}

func listTools(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

func listResourceURIs(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range res.Resources {
		out = append(out, r.URI)
	}
	return out
}

// structured decodes a result's structuredContent into v.
func structured(t *testing.T, res *mcp.CallToolResult, v any) {
	t.Helper()
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("structuredContent %s: %v", data, err)
	}
}

func TestSupportsApps(t *testing.T) {
	if SupportsApps(nil) || SupportsApps(&mcp.ClientCapabilities{}) {
		t.Fatal("no extension: supported")
	}
	if !SupportsApps(AppsCapabilities()) {
		t.Fatal("AppsCapabilities: not supported")
	}
	other := &mcp.ClientCapabilities{}
	other.AddExtension(AppsExtension, map[string]any{"mimeTypes": []any{"text/html"}})
	if SupportsApps(other) {
		t.Fatal("other MIME type: supported")
	}
	decoded := &mcp.ClientCapabilities{}
	if err := json.Unmarshal([]byte(`{"extensions":{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}}`), decoded); err != nil {
		t.Fatal(err)
	}
	if !SupportsApps(decoded) {
		t.Fatal("decoded capabilities: not supported")
	}
}

// Text-only hosts (Claude Code) see the tools and results of before.
func TestAppsHiddenFromOtherHosts(t *testing.T) {
	for _, tc := range []struct {
		name        string
		built, apps bool
	}{
		{"text-only host", true, false},
		{"viewer not built", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAppsEnv(t, tc.built)
			cs := e.connectApps(tc.apps)
			tools := listTools(t, cs)
			if len(tools) != 6 || tools[ViewerTool] != nil {
				t.Fatalf("tools = %v", tools)
			}
			for name, tool := range tools {
				if tool.Meta != nil {
					t.Errorf("%s has _meta %v", name, tool.Meta)
				}
			}
			if uris := listResourceURIs(t, cs); len(uris) != 0 {
				t.Fatalf("resources = %v", uris)
			}
			ok(t, cs, "model", map[string]any{"action": "new", "model": "block/box"})
			_, res := callTool(t, cs, "render", map[string]any{"size": 32})
			if res.IsError || res.StructuredContent != nil || len(res.Content) != 2 {
				t.Fatalf("render result = %+v", res)
			}
			text, res := callTool(t, cs, ViewerTool, map[string]any{"model": "block/box"})
			if !res.IsError || !strings.Contains(text, `unknown tool "viewer"`) {
				t.Fatalf("viewer call = %v %q", res.IsError, text)
			}
			// The server's own tool definitions keep their metadata.
			if Tools()[4].Meta == nil {
				t.Fatal("the gate changed the shared render tool")
			}
		})
	}
}

func TestAppsForAppsHosts(t *testing.T) {
	e := newAppsEnv(t, true)
	cs := e.connectApps(true)

	tools := listTools(t, cs)
	if len(tools) != 7 {
		t.Fatalf("tools = %v", tools)
	}
	ui, _ := tools["render"].Meta["ui"].(map[string]any)
	if ui["resourceUri"] != ViewerURI || tools["render"].Meta["ui/resourceUri"] != ViewerURI {
		t.Fatalf("render _meta = %v", tools["render"].Meta)
	}
	vui, _ := tools[ViewerTool].Meta["ui"].(map[string]any)
	if vis, _ := vui["visibility"].([]any); len(vis) != 1 || vis[0] != "app" {
		t.Fatalf("viewer _meta = %v", tools[ViewerTool].Meta)
	}
	if tools["model"].Meta != nil {
		t.Fatalf("model _meta = %v", tools["model"].Meta)
	}

	if uris := listResourceURIs(t, cs); !slices.Equal(uris, []string{ViewerURI}) {
		t.Fatalf("resources = %v", uris)
	}
	rr, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: ViewerURI})
	if err != nil {
		t.Fatal(err)
	}
	if len(rr.Contents) != 1 || rr.Contents[0].MIMEType != AppMIMEType || rr.Contents[0].Text != testViewerHTML {
		t.Fatalf("viewer resource = %+v", rr.Contents)
	}
	if ui, _ := rr.Contents[0].Meta["ui"].(map[string]any); ui["preferredDisplayMode"] != "fullscreen" || ui["prefersBorder"] != true {
		t.Errorf("viewer resource _meta = %v, want the side panel and a border", rr.Contents[0].Meta)
	}

	ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	ok(t, cs, "edit", map[string]any{"ops": wolfOps})

	// render: the content is as before, plus what the viewer needs.
	text, res := callTool(t, cs, "render", map[string]any{"view": "top", "size": 32})
	if res.IsError || len(res.Content) != 2 || !strings.HasPrefix(text, "[entity/wolf] rendered top") {
		t.Fatalf("render = %q %+v", text, res)
	}
	var info struct {
		Model, Kind, View, Show string
		Yaw, Pitch              *float64
		At, Seq                 int64
	}
	structured(t, res, &info)
	if info.Model != "entity/wolf" || info.Kind != "entity" || info.View != "top" || info.Show != "model" ||
		info.Yaw == nil || *info.Yaw != 180 || info.Pitch == nil || *info.Pitch != 90 || info.At <= 0 || info.Seq <= 0 {
		t.Fatalf("render info = %+v", info)
	}
	_, res = callTool(t, cs, "render", map[string]any{"show": "uv", "size": 32})
	var uv struct {
		Show    string
		Yaw     *float64
		At, Seq int64
	}
	structured(t, res, &uv)
	if uv.Show != "uv" || uv.Yaw != nil || uv.Seq <= info.Seq || uv.At < info.At {
		t.Fatalf("uv render info = %+v (after %+v)", uv, info)
	}

	// viewer: the model, then unchanged until it changes.
	type state struct {
		Model, Version, Editor string
		Rev                    int
		Unchanged, Saved       bool
		Doc                    *struct {
			ID    string         `json:"id"`
			Cubes map[string]any `json:"cubes"`
		}
		Textures map[string]string
		Lock     *struct{ Holder, Label string }
	}
	var st state
	_, res = callTool(t, cs, ViewerTool, map[string]any{"model": "entity/wolf"})
	if res.IsError {
		t.Fatalf("viewer = %+v", res)
	}
	structured(t, res, &st)
	if st.Model != "entity/wolf" || st.Rev != 1 || st.Unchanged || st.Doc == nil || st.Doc.ID != "entity/wolf" ||
		len(st.Doc.Cubes) != 3 || st.Lock == nil || st.Lock.Holder != "claude" || st.Editor != "http://127.0.0.1:47300/?model=entity/wolf" ||
		!strings.HasSuffix(st.Version, ".1") {
		t.Fatalf("viewer state = %+v", st)
	}
	first := st.Version
	st = state{}
	_, res = callTool(t, cs, ViewerTool, map[string]any{"model": "entity/wolf", "since": first})
	structured(t, res, &st)
	if !st.Unchanged || st.Version != first || st.Doc != nil || st.Textures != nil {
		t.Fatalf("unchanged viewer state = %+v", st)
	}
	ok(t, cs, "texture", map[string]any{"ops": []any{map[string]any{"op": "create", "name": "wolf", "fill": "#8b5a2b"}, map[string]any{"op": "rect", "x": 0, "y": 0, "w": 8, "h": 8, "color": "#ff0000"}}})
	st = state{}
	_, res = callTool(t, cs, ViewerTool, map[string]any{"model": "entity/wolf", "since": first})
	structured(t, res, &st)
	if st.Unchanged || st.Version == first || st.Doc == nil || len(st.Textures) != 1 {
		t.Fatalf("changed viewer state = %+v", st)
	}

	// Errors are tool errors.
	text, res = callTool(t, cs, ViewerTool, map[string]any{"model": "entity/nope"})
	if !res.IsError || !strings.Contains(text, "NOT_FOUND") {
		t.Fatalf("missing model = %q", text)
	}
	text, res = callTool(t, cs, ViewerTool, map[string]any{})
	if !res.IsError || !strings.Contains(text, "INVALID_OP") {
		t.Fatalf("no model = %q", text)
	}
}

// The viewer shares Claude's connection: it must not take Claude's
// LOCK_LOST notice.
func TestViewerLeavesLockLostToClaude(t *testing.T) {
	e := newAppsEnv(t, true)
	cs := e.connectApps(true)
	ok(t, cs, "model", map[string]any{"action": "new", "model": "entity/wolf"})
	ok(t, cs, "edit", map[string]any{"ops": wolfOps, "label": "Build"})
	d, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	human := core.Actor{Kind: core.Human, ID: "tab"}
	if _, err := d.ForceTake(human); err != nil {
		t.Fatal(err)
	}
	_, res := callTool(t, cs, ViewerTool, map[string]any{"model": "entity/wolf"})
	if res.IsError {
		t.Fatalf("viewer = %+v", res)
	}
	var st struct{ Lock struct{ Holder string } }
	structured(t, res, &st)
	if st.Lock.Holder != "human" {
		t.Fatalf("viewer lock = %+v", st)
	}
	fails(t, cs, "query", nil, "LOCK_LOST")
}

// A model loaded again starts its revisions again: the version tells the
// loads apart.
func TestViewerVersionNamesTheLoad(t *testing.T) {
	e := newAppsEnv(t, true)
	cs := e.connectApps(true)
	ok(t, cs, "model", map[string]any{"action": "new", "model": "block/box"})
	d, err := e.mgr.Get("block/box")
	if err != nil {
		t.Fatal(err)
	}
	if d.Generation() == "" {
		t.Fatal("no generation")
	}
	if v := version(d.Generation(), 3); v != d.Generation()+".3" {
		t.Fatalf("version = %q", v)
	}
	// The same model in another manager (another load).
	other := newAppsEnv(t, true)
	ok(t, other.connectApps(true), "model", map[string]any{"action": "new", "model": "block/box"})
	od, err := other.mgr.Get("block/box")
	if err != nil {
		t.Fatal(err)
	}
	if od.Generation() == d.Generation() {
		t.Fatal("two loads share a generation")
	}
}
