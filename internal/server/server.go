// Package server is the HTTP side of the resident process: the editor page
// (/), the WebSocket (/ws), the MCP endpoint (/mcp) and a small API
// (/api/health, /api/shutdown). It listens on 127.0.0.1 only and checks the
// Host and Origin headers on every request (DNS rebinding protection) and
// the bearer token on /mcp and /api.
//
// STUB: the signatures below are the contract; the bodies are to be written.
package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// Options configure New.
type Options struct {
	Workspace *workspace.Workspace
	Entry     workspace.Entry // port and token
	Manager   *core.Manager
	MCP       *mcp.Server
	Version   string
	Logger    *slog.Logger
	// Static holds the built editor (index.html at the root). nil or
	// missing index.html serves a "UI not built" page.
	Static fs.FS
	// ExtraOrigins are additional allowed Origin values (development only,
	// from the TSUMIKI_DEV_ORIGINS environment variable).
	ExtraOrigins []string
}

// Health is the JSON body of GET /api/health.
type Health struct {
	App       string `json:"app"` // "tsumiki"
	Version   string `json:"version"`
	Workspace string `json:"workspace"` // absolute root
	PID       int    `json:"pid"`
}

// Server is the HTTP server.
type Server struct{}

// New returns a server.
func New(o Options) (*Server, error) { panic("not implemented") }

// Handler returns the root handler (used directly by tests).
func (s *Server) Handler() http.Handler { panic("not implemented") }

// ListenAndServe listens on 127.0.0.1:<port> and serves until ctx is done,
// POST /api/shutdown is called, or the idle shutdown triggers. It then shuts
// down gracefully and returns nil.
func (s *Server) ListenAndServe(ctx context.Context) error { panic("not implemented") }
