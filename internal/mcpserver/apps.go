package mcpserver

// MCP Apps: the "io.modelcontextprotocol/ui" extension of MCP (spec
// 2026-01-26, https://github.com/modelcontextprotocol/ext-apps). A host that
// renders MCP Apps (Claude Desktop, for example) shows the result of a tool
// whose _meta.ui.resourceUri names a ui:// resource as that resource's HTML,
// in a sandboxed frame inside the chat.
//
// Tsumiki's app is the in-chat viewer (web/src/viewer): every render result
// becomes a view of the model that the human can turn with the mouse. The
// newest view stays live (it asks the app-only viewer tool for changes);
// older views show the image of their render.
//
// Only hosts that declare the extension see any of it (AddApps installs the
// gate): Claude Code and other text-only hosts get exactly the tools and
// results of before. That matters for structuredContent: a text-only host
// may give it to the model in place of the content.

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/model"
)

const (
	// AppsExtension is the MCP Apps extension's identifier in the
	// client capabilities' "extensions".
	AppsExtension = "io.modelcontextprotocol/ui"
	// AppMIMEType is the MIME type of an MCP App's HTML.
	AppMIMEType = "text/html;profile=mcp-app"
	// ViewerURI is the in-chat viewer's resource.
	ViewerURI = "ui://tsumiki/viewer.html"
	// ViewerTool is the app-only tool the viewer reads the model with.
	ViewerTool = "viewer"
)

// ViewerArgs are the arguments of the viewer tool.
type ViewerArgs struct {
	Model string `json:"model" jsonschema:"model ID, e.g. entity/wolf"`
	Since string `json:"since,omitempty" jsonschema:"the version the viewer shows; the answer is unchanged when it is still current"`
}

// renderMeta is the _meta of the render tool: the viewer shows its results.
// The flat "ui/resourceUri" key is the older form of the same link; hosts
// that predate _meta.ui read only that one.
func renderMeta() mcp.Meta {
	return mcp.Meta{"ui": map[string]any{"resourceUri": ViewerURI}, "ui/resourceUri": ViewerURI}
}

// AppTools returns the app-only tools (the viewer tool): hosts list them to
// the app but not to the model. Each call returns new values.
func AppTools() []*mcp.Tool {
	schema, err := inputSchema(toolSpec{name: ViewerTool, args: reflect.TypeFor[ViewerArgs]()})
	if err != nil {
		panic(fmt.Sprintf("mcpserver: schema of %s: %v", ViewerTool, err))
	}
	return []*mcp.Tool{{
		Name:        ViewerTool,
		Title:       "Viewer data",
		Description: "Used by Tsumiki's in-chat viewer to load the model it shows (the model, its textures and its version). Not for the model.",
		InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Meta:        mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}},
	}}
}

// AddApps registers the viewer's resource and the gate that hides the MCP
// Apps parts from hosts that do not render them. viewer returns the
// viewer's HTML, or nil when it has not been built (then no host gets the
// MCP Apps parts).
func AddApps(srv *mcp.Server, viewer func() []byte) {
	srv.AddResource(&mcp.Resource{
		URI:         ViewerURI,
		Name:        "tsumiki-viewer",
		Title:       "Tsumiki viewer",
		Description: "The model in the chat: Tsumiki's view of render results.",
		MIMEType:    AppMIMEType,
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		html := viewer()
		if html == nil {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      ViewerURI,
			MIMEType: AppMIMEType,
			Text:     string(html),
			// No csp: the viewer is one self-contained file and needs no
			// network (the default policy allows none). It asks the server
			// for the model through the host (tools/call).
			// preferredDisplayMode is Claude's extension of _meta.ui (not in
			// the spec): Claude opens the view in its side panel, next to
			// the conversation, where it can. Other hosts ignore it.
			Meta: mcp.Meta{"ui": map[string]any{"prefersBorder": true, "preferredDisplayMode": "fullscreen"}},
		}}}, nil
	})
	srv.AddReceivingMiddleware(appsGate(viewer))
}

// SupportsApps reports whether client capabilities declare MCP Apps with
// HTML views.
func SupportsApps(caps *mcp.ClientCapabilities) bool {
	if caps == nil {
		return false
	}
	ext, ok := caps.Extensions[AppsExtension].(map[string]any)
	if !ok {
		return false
	}
	types, _ := ext["mimeTypes"].([]any)
	for _, t := range types {
		if s, ok := t.(string); ok && s == AppMIMEType {
			return true
		}
	}
	// Values set in-process (not decoded from JSON) keep their Go types.
	if list, ok := ext["mimeTypes"].([]string); ok {
		return slices.Contains(list, AppMIMEType)
	}
	return false
}

// AppsCapabilities returns client capabilities that declare MCP Apps (the
// relay uses them towards the resident process, and gates its own host).
func AppsCapabilities() *mcp.ClientCapabilities {
	c := &mcp.ClientCapabilities{}
	c.AddExtension(AppsExtension, map[string]any{"mimeTypes": []string{AppMIMEType}})
	return c
}

// capsRequest is a request that knows its client's capabilities (from the
// request's _meta in protocol 2026-07-28, else from initialize).
type capsRequest interface {
	ClientCapabilities() *mcp.ClientCapabilities
}

// appsGate hides the MCP Apps parts from clients that do not declare the
// extension (or all clients when the viewer has not been built): the
// app-only tools, the ui metadata of the tools, the ui:// resources and the
// structuredContent of tool results.
func appsGate(viewer func() []byte) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "tools/list", "tools/call", "resources/list":
			default:
				return next(ctx, method, req)
			}
			on := false
			if r, ok := req.(capsRequest); ok {
				on = SupportsApps(r.ClientCapabilities()) && viewer() != nil
			}
			if on {
				return next(ctx, method, req)
			}
			if method == "tools/call" {
				if r, ok := req.(*mcp.CallToolRequest); ok && r.Params != nil && isAppOnly(r.Params.Name) {
					return errorResult("", model.Errf(model.CodeInvalidOp, "unknown tool %q", r.Params.Name)), nil
				}
			}
			res, err := next(ctx, method, req)
			if err != nil || res == nil {
				return res, err
			}
			switch r := res.(type) {
			case *mcp.ListToolsResult:
				out := *r
				out.Tools = make([]*mcp.Tool, 0, len(r.Tools))
				for _, t := range r.Tools {
					if isAppOnly(t.Name) {
						continue
					}
					out.Tools = append(out.Tools, withoutUIMeta(t))
				}
				return &out, nil
			case *mcp.CallToolResult:
				if r.StructuredContent != nil {
					out := *r
					out.StructuredContent = nil
					return &out, nil
				}
			case *mcp.ListResourcesResult:
				out := *r
				out.Resources = slices.DeleteFunc(slices.Clone(r.Resources), func(x *mcp.Resource) bool {
					return strings.HasPrefix(x.URI, "ui://")
				})
				return &out, nil
			}
			return res, nil
		}
	}
}

// isAppOnly reports whether a tool is for the app only.
func isAppOnly(name string) bool { return name == ViewerTool }

// withoutUIMeta returns t without its MCP Apps metadata (a copy when it had
// any: the server's tools are shared).
func withoutUIMeta(t *mcp.Tool) *mcp.Tool {
	_, a := t.Meta["ui"]
	_, b := t.Meta["ui/resourceUri"]
	if !a && !b {
		return t
	}
	c := *t
	c.Meta = mcp.Meta{}
	for k, v := range t.Meta {
		if k != "ui" && k != "ui/resourceUri" {
			c.Meta[k] = v
		}
	}
	if len(c.Meta) == 0 {
		c.Meta = nil
	}
	return &c
}

// renderSeq orders the render results of this process for the viewers
// (with the time: the newest view is the live one).
var renderSeq atomic.Int64

// renderInfo is the structuredContent of a render result (MCP Apps hosts
// only): what the viewer needs to show it.
type renderInfo struct {
	Model string   `json:"model"`
	Kind  string   `json:"kind"`
	View  string   `json:"view,omitempty"`
	Show  string   `json:"show"`
	Yaw   *float64 `json:"yaw,omitempty"`
	Pitch *float64 `json:"pitch,omitempty"`
	// At (Unix milliseconds) and Seq order the views: the newest is live.
	At  int64 `json:"at"`
	Seq int64 `json:"seq"`
}

func newRenderInfo(m *model.Model, view, show string, yaw, pitch float64, angled bool) renderInfo {
	info := renderInfo{Model: m.ID, Kind: string(m.Kind), View: view, Show: show, At: time.Now().UnixMilli(), Seq: renderSeq.Add(1)}
	if angled {
		info.Yaw, info.Pitch = &yaw, &pitch
	}
	return info
}

// viewerState is the structuredContent of a viewer result.
type viewerState struct {
	Model string `json:"model"`
	// Version names the state: the viewer sends it back as since.
	Version   string `json:"version"`
	Rev       int    `json:"rev"`
	Unchanged bool   `json:"unchanged,omitempty"`
	// The rest is left out when unchanged.
	Doc      *model.Doc        `json:"doc,omitempty"`
	Textures map[string]string `json:"textures,omitempty"` // texture ID -> base64 PNG
	Lock     *viewerLock       `json:"lock,omitempty"`
	Saved    bool              `json:"saved,omitempty"`
	Editor   string            `json:"editor,omitempty"`
}

type viewerLock struct {
	Holder string `json:"holder"`
	Label  string `json:"label"`
}

// viewer answers the viewer tool. It reads the model without the steps of
// Claude's calls (no LOCK_LOST, no activity): the viewer shares Claude's
// connection, and must not take its notices or keep its lock alive.
func (c *call) viewer(a ViewerArgs) *mcp.CallToolResult {
	id := strings.TrimSpace(a.Model)
	if id == "" {
		return errorResult("", model.Errf(model.CodeInvalidOp, "model is required"))
	}
	d, err := c.s.o.Manager.Get(id)
	if err != nil {
		return errorResult(id, err)
	}
	gen := d.Generation()
	if rev := d.Rev(); a.Since != "" && a.Since == version(gen, rev) {
		st := viewerState{Model: d.ID(), Version: a.Since, Rev: rev, Unchanged: true}
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("[%s] rev %d (unchanged)", d.ID(), rev)}},
			StructuredContent: st,
		}
	}
	s := d.Snapshot()
	tex := make(map[string]string, len(s.Textures))
	for tid, png := range s.Textures {
		tex[tid] = base64.StdEncoding.EncodeToString(png)
	}
	st := viewerState{
		Model:    d.ID(),
		Version:  version(gen, s.Rev),
		Rev:      s.Rev,
		Doc:      s.Doc,
		Textures: tex,
		Lock:     &viewerLock{Holder: s.Lock.Holder, Label: s.Lock.Label},
		Saved:    s.Saved,
		Editor:   c.s.o.EditorURL(d.ID()),
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("[%s] rev %d", d.ID(), s.Rev)}},
		StructuredContent: st,
	}
}

func version(gen string, rev int) string { return fmt.Sprintf("%s.%d", gen, rev) }
