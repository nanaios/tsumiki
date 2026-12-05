// Package server is the HTTP side of the resident process: the editor page
// (/), the WebSocket (/ws), the MCP endpoint (/mcp) and a small API
// (/api/health, /api/shutdown). It listens on 127.0.0.1 only and checks the
// Host and Origin headers on every request (DNS rebinding protection) and
// the bearer token on /mcp and /api.
//
// The WebSocket protocol is the one typed in web/src/lib/types.ts: the
// editor says hello for a model and gets a snapshot, then the document's
// events (update, tex, tex_full, lock, saved, selection, closed); its
// requests (op, undo, redo, lock, save, export, create) are answered with
// an ack. The model list page asks for the list and gets "models" messages
// whenever the list changes.
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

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

// Timing of the idle shutdown (variables so that tests can shorten them):
// the resident process stops after IdleShutdownMinutes × idleUnit without
// editors, MCP requests or document activity, checked every
// idleCheckInterval.
var (
	idleUnit          = time.Minute
	idleCheckInterval = 30 * time.Second
)

// shutdownTimeout bounds the wait for running HTTP requests on shutdown.
const shutdownTimeout = 5 * time.Second

// Server is the HTTP server.
type Server struct {
	o       Options
	log     *slog.Logger
	handler http.Handler
	started time.Time

	// lastMCP is the time of the last /mcp request (Unix nanoseconds).
	lastMCP atomic.Int64

	stopOnce sync.Once
	stop     chan struct{} // closed by POST /api/shutdown

	clientsMu sync.Mutex
	clients   map[*client]bool
	closing   bool
	clientsWG sync.WaitGroup

	hosts   map[string]bool // allowed Host values (lowercase)
	origins map[string]bool // allowed Origin values (lowercase)
	csp     string
	index   []byte
}

// New returns a server.
func New(o Options) (*Server, error) {
	switch {
	case o.Workspace == nil:
		return nil, errors.New("server: no workspace")
	case o.Manager == nil:
		return nil, errors.New("server: no manager")
	case o.MCP == nil:
		return nil, errors.New("server: no MCP server")
	case o.Entry.Port <= 0 || o.Entry.Port > 65535:
		return nil, fmt.Errorf("server: invalid port %d", o.Entry.Port)
	case len(o.Entry.Token) < 16:
		return nil, errors.New("server: the token is missing or too short")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{
		o:       o,
		log:     o.Logger,
		started: time.Now(),
		stop:    make(chan struct{}),
		clients: map[*client]bool{},
	}
	s.lastMCP.Store(s.started.UnixNano())
	s.initSecurity()
	s.index = loadIndex(o.Static)
	s.handler = s.routes()
	return s, nil
}

// Handler returns the root handler (used directly by tests).
func (s *Server) Handler() http.Handler { return s.handler }

// ListenAndServe listens on 127.0.0.1:<port> and serves until ctx is done,
// POST /api/shutdown is called, or the idle shutdown triggers. It then shuts
// down gracefully and returns nil (or the error of saving the models).
func (s *Server) ListenAndServe(ctx context.Context) error {
	addr := fmt.Sprintf("127.0.0.1:%d", s.o.Entry.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve is ListenAndServe on an existing listener (tests).
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	hs := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}
	served := make(chan error, 1)
	go func() { served <- hs.Serve(ln) }()
	s.log.Info("serving", "addr", ln.Addr().String(), "workspace", s.o.Workspace.Root, "version", s.o.Version)

	stopIdle := make(chan struct{})
	idle := s.watchIdle(stopIdle)
	var serveErr error
	select {
	case <-ctx.Done():
		s.log.Info("stopping", "reason", "signal")
	case <-s.stop:
		s.log.Info("stopping", "reason", "shutdown request")
	case <-idle:
		s.log.Info("stopping", "reason", "idle")
	case serveErr = <-served:
		s.log.Error("the HTTP server stopped", "error", serveErr)
	}
	close(stopIdle)

	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil {
		_ = hs.Close()
	}
	s.closeClients()
	err := s.o.Manager.Close()
	if err != nil {
		s.log.Error("saving the models on shutdown failed", "error", err)
	}
	s.log.Info("stopped")
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return errors.Join(serveErr, err)
	}
	return err
}

// requestShutdown makes Serve stop (POST /api/shutdown).
func (s *Server) requestShutdown() {
	s.stopOnce.Do(func() { close(s.stop) })
}

// watchIdle returns a channel that is closed when the process has been idle
// for the configured time: no WebSocket clients, and no MCP request and no
// document activity for IdleShutdownMinutes. It never fires when the idle
// shutdown is off (minutes <= 0).
func (s *Server) watchIdle(stop <-chan struct{}) <-chan struct{} {
	minutes := s.o.Workspace.Config.IdleShutdownMinutes
	if minutes <= 0 {
		return nil
	}
	limit := time.Duration(minutes) * idleUnit
	fired := make(chan struct{})
	go func() {
		t := time.NewTicker(idleCheckInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if s.idleFor() >= limit {
					close(fired)
					return
				}
			}
		}
	}()
	return fired
}

// idleFor returns how long nothing has happened (0 while an editor is connected).
func (s *Server) idleFor() time.Duration {
	if s.clientCount() > 0 {
		return 0
	}
	last := time.Unix(0, s.lastMCP.Load())
	if t, viewers := s.o.Manager.LastActivity(); viewers > 0 {
		return 0
	} else if t.After(last) {
		last = t
	}
	return time.Since(last)
}

// noteMCP records an MCP request (for the idle shutdown).
func (s *Server) noteMCP() { s.lastMCP.Store(time.Now().UnixNano()) }
