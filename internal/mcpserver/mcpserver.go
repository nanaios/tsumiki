// Package mcpserver defines Tsumiki's six MCP tools (model, query, edit,
// texture, render, help), their help topics, and the MCP server of the
// resident process. The tool definitions and help texts are also used by
// the stdio relay (package relay), so both always agree.
//
// Every result about a model starts with "[<model id>] ". Errors are tool
// results with IsError set, the text "[<model>] <CODE>: <message>" and a
// last line "next: <what to do>" (see doc/contract.md, section 7).
//
// The connection key tells Claude Code sessions apart: the relay's
// Tsumiki-Connection header, else the MCP session ID, else "anonymous".
// The selected model and the Claude lock belong to that key.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/webui"
)

// ConnectionHeader carries the relay's connection key. Each `tsumiki mcp`
// process generates one random key and sends it on every request, so the
// selected model and the Claude lock belong to that connection. Requests
// without it fall back to the MCP session ID.
const ConnectionHeader = "Tsumiki-Connection"

// ServerName is the MCP server name.
const ServerName = "tsumiki"

// anonymousKey is the connection key of requests that carry neither the
// header nor a session ID.
const anonymousKey = "anonymous"

// Instructions is the MCP server instructions text (short; details are in help).
func Instructions() string {
	return "Tsumiki is a Minecraft Java model editor (entity, block and item models) that a human watches and edits live in a browser while you work. " +
		"Start with the model tool: action list, then select or new. Read help topics workflow and quality once before editing, and check your work with render (view sheet) after every step. " +
		"Units are pixels (16 = 1 block), Y is up, the model's front faces north (-Z). " +
		"Refer to parts by their short IDs (g1, c3, t1). Give every edit and texture call a short label: the human sees it. Save when done."
}

// Options configure New.
type Options struct {
	Manager *core.Manager
	Version string
	// EditorURL returns the editor URL of a model, e.g.
	// "http://127.0.0.1:47300/?model=entity/wolf" (the list page for "").
	EditorURL func(modelID string) string
	// Viewer returns the in-chat viewer's HTML (an MCP App, see apps.go),
	// nil when it is not built. Default: webui.Viewer.
	Viewer func() []byte
	Logger *slog.Logger
}

// New returns the MCP server of the resident process with all six tools,
// and the in-chat viewer for MCP Apps hosts (the relay's connection).
func New(o Options) *mcp.Server {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.EditorURL == nil {
		o.EditorURL = func(string) string { return "" }
	}
	if o.Viewer == nil {
		o.Viewer = webui.Viewer
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: ServerName, Version: o.Version}, &mcp.ServerOptions{Instructions: Instructions()})
	s := &server{o: o, selected: map[string]string{}, watched: map[*mcp.ServerSession]bool{}}
	for _, t := range append(Tools(), AppTools()...) {
		name := t.Name
		srv.AddTool(t, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.call(ctx, name, req), nil
		})
	}
	AddApps(srv, o.Viewer)
	return srv
}

// server holds the per-connection state of the tools.
type server struct {
	o Options

	mu       sync.Mutex
	selected map[string]string // connection key -> selected model ID
	watched  map[*mcp.ServerSession]bool
}

// call runs one tool call. Panics in a tool become INTERNAL results, so a
// bug never takes the resident process down.
func (s *server) call(ctx context.Context, name string, req *mcp.CallToolRequest) (res *mcp.CallToolResult) {
	defer func() {
		if r := recover(); r != nil {
			s.o.Logger.Error("tool panicked", "tool", name, "panic", r)
			res = errorResult("", model.Errf(model.CodeInternal, "the %s tool failed unexpectedly: %v", name, r))
		}
	}()
	c := &call{s: s, ctx: ctx, req: req}
	c.key = s.connectionKey(req)
	var raw json.RawMessage
	if req != nil && req.Params != nil {
		raw = req.Params.Arguments
	}
	switch name {
	case "model":
		var a ModelArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.model(a)
	case "query":
		var a QueryArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.query(a)
	case "edit":
		var a EditArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.edit(a)
	case "texture":
		var a TextureArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.texture(a)
	case "render":
		var a RenderArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.render(a)
	case "help":
		var a HelpArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return textResult(Help(a.Topic))
	case ViewerTool:
		var a ViewerArgs
		if err := decodeArgs(raw, &a); err != nil {
			return errorResult("", err)
		}
		return c.viewer(a)
	}
	return errorResult("", model.Errf(model.CodeInvalidOp, "unknown tool %q", name))
}

// connectionKey returns the key of the calling connection: the relay's
// header, else the MCP session ID, else "anonymous". Selections kept for a
// session ID are forgotten when the session ends.
func (s *server) connectionKey(req *mcp.CallToolRequest) string {
	if req == nil {
		return anonymousKey
	}
	if req.Extra != nil && req.Extra.Header != nil {
		if k := strings.TrimSpace(req.Extra.Header.Get(ConnectionHeader)); k != "" {
			return k
		}
	}
	if req.Session != nil {
		if id := req.Session.ID(); id != "" {
			key := "session:" + id
			s.watch(req.Session, key)
			return key
		}
	}
	return anonymousKey
}

// watch forgets the selection of a session-keyed connection when the
// session ends.
func (s *server) watch(ss *mcp.ServerSession, key string) {
	s.mu.Lock()
	if s.watched[ss] {
		s.mu.Unlock()
		return
	}
	s.watched[ss] = true
	s.mu.Unlock()
	go func() {
		_ = ss.Wait()
		s.mu.Lock()
		delete(s.watched, ss)
		delete(s.selected, key)
		s.mu.Unlock()
	}()
}

func (s *server) selection(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selected[key]
}

func (s *server) setSelection(key, id string) {
	s.mu.Lock()
	s.selected[key] = id
	s.mu.Unlock()
}

// call is one tool call in progress.
type call struct {
	s   *server
	ctx context.Context
	req *mcp.CallToolRequest
	key string
}

// actor is Claude acting through this connection.
func (c *call) actor() core.Actor { return core.Actor{Kind: core.Claude, ID: c.key} }

// open resolves the model of a call (the model argument, else the
// connection's selection), loads it, reports a pending LOCK_LOST (and then
// does nothing else) and records the activity. On failure it returns the
// error result to send.
func (c *call) open(arg string) (*core.Document, *mcp.CallToolResult) {
	id := strings.TrimSpace(arg)
	if id == "" {
		id = c.s.selection(c.key)
	}
	if id == "" {
		return nil, errorResult("", model.Errf(model.CodeNoModelSelected, "no model is selected for this connection"))
	}
	d, err := c.s.o.Manager.Get(id)
	if err != nil {
		if model.CodeOf(err) == model.CodeNotFound {
			return nil, errorResultNext(id, err, `call model with action "list" to see the models, then "select" one (or "new")`)
		}
		return nil, errorResult(id, err)
	}
	a := c.actor()
	if summary, ok := d.ClaimLockLost(a); ok {
		return nil, errorResult(d.ID(), model.Errf(model.CodeLockLost, "the human took over the lock, so this call did nothing. %s", summary))
	}
	d.Touch(a)
	return d, nil
}

// textResult is a successful result with one text block.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// linesResult joins lines into one text result.
func linesResult(lines []string) *mcp.CallToolResult {
	return textResult(strings.Join(lines, "\n"))
}

// errorResult turns err into an error result "[id] CODE: message" with the
// "next:" hint of the code.
func errorResult(id string, err error) *mcp.CallToolResult {
	return errorResultNext(id, err, "")
}

// errorResultNext is errorResult with a specific next hint ("" = the
// code's default).
func errorResultNext(id string, err error, next string) *mcp.CallToolResult {
	code, msg := describe(err)
	head := code + ": " + msg
	if id != "" {
		head = "[" + id + "] " + head
	}
	if next == "" {
		next = nextHint(code)
	}
	text := head
	if next != "" {
		text += "\nnext: " + next
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// describe returns the code and message of an error (with the failing
// operation as "ops[i]").
func describe(err error) (code, msg string) {
	var e *model.Error
	if errors.As(err, &e) {
		msg = e.Message
		if e.OpIndex >= 0 {
			msg = fmt.Sprintf("ops[%d]: %s", e.OpIndex, msg)
		}
		return e.Code, msg
	}
	return model.CodeInternal, err.Error()
}

// nextHint is the default "next:" line of an error code (the spec's error table).
func nextHint(code string) string {
	switch code {
	case model.CodeNoModelSelected:
		return `call model with action "list", then "select" a model (or create one with "new")`
	case model.CodeLockedByHuman:
		return `ask the user, or call model with action "lock_request" (label = a short note) and wait`
	case model.CodeLockedByOtherClaude:
		return "tell the user that another Claude session is editing this model and wait; do not take it over"
	case model.CodeLockLost:
		return "read the summary above (query the outline if needed), then make this call again if you still need it: " +
			"query, render, save and export work while the human holds the lock; edits wait until it is free"
	case model.CodeNotFound:
		return "check the IDs with query (outline or textures)"
	case model.CodeInvalidOp:
		return "fix the input and send it again (nothing was changed)"
	case model.CodeOutOfWorkspace:
		return "use a path inside the workspace"
	case model.CodeAlreadyExists:
		return `select it with model action "select", or choose another name`
	case model.CodeNotImplemented:
		return `save with model action "save" and export Java from Blockbench for now`
	case model.CodeInternal:
		return `check the state with model action "info", then try again`
	case model.CodeNoWorkspace:
		return `run "tsumiki init" in the mod's root folder (the one with build.gradle), then call again`
	}
	return ""
}
