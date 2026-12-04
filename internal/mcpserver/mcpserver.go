// Package mcpserver defines Tsumiki's six MCP tools (model, query, edit,
// texture, render, help), their help topics, and the MCP server of the
// resident process. The tool definitions and help texts are also used by
// the stdio relay (package relay), so both always agree.
//
// STUB: the signatures below are the contract; the bodies are to be written.
package mcpserver

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
)

// ConnectionHeader carries the relay's connection key. Each `tsumiki mcp`
// process generates one random key and sends it on every request, so the
// selected model and the Claude lock belong to that connection. Requests
// without it fall back to the MCP session ID.
const ConnectionHeader = "Tsumiki-Connection"

// ServerName is the MCP server name.
const ServerName = "tsumiki"

// Instructions is the MCP server instructions text (short; details are in help).
func Instructions() string { panic("not implemented") }

// Tools returns the six tool definitions with their input schemas.
func Tools() []*mcp.Tool { panic("not implemented") }

// Help returns the help text for a topic ("" or unknown = the topic index).
func Help(topic string) string { panic("not implemented") }

// Options configure New.
type Options struct {
	Manager *core.Manager
	Version string
	// EditorURL returns the editor URL of a model, e.g.
	// "http://127.0.0.1:47300/?model=entity/wolf" (the list page for "").
	EditorURL func(modelID string) string
	Logger    *slog.Logger
}

// New returns the MCP server of the resident process with all six tools.
func New(o Options) *mcp.Server { panic("not implemented") }
