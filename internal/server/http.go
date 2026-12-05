package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/webui"
)

// initSecurity computes the allowed Host and Origin values and the CSP.
//
// Host must be 127.0.0.1:<port> or localhost:<port>. A development origin
// (TSUMIKI_DEV_ORIGINS, e.g. the Vite dev server http://localhost:5173) is
// also allowed as a Host, because a dev proxy forwards the browser's Host
// header unchanged.
func (s *Server) initSecurity() {
	port := s.o.Entry.Port
	s.hosts = map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", port): true,
		fmt.Sprintf("localhost:%d", port): true,
	}
	s.origins = map[string]bool{
		fmt.Sprintf("http://127.0.0.1:%d", port): true,
		fmt.Sprintf("http://localhost:%d", port): true,
	}
	for _, o := range s.o.ExtraOrigins {
		o = strings.ToLower(strings.TrimRight(strings.TrimSpace(o), "/"))
		if o == "" {
			continue
		}
		s.origins[o] = true
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			s.hosts[u.Host] = true
		}
	}
	s.csp = fmt.Sprintf("default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; "+
		"connect-src 'self' ws://127.0.0.1:%d ws://localhost:%d; frame-ancestors 'none'", port, port)
}

// routes builds the handler: the Host/Origin guard around the routes.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.o.MCP }, &mcp.StreamableHTTPOptions{Logger: s.log})
	mux.Handle("/mcp", s.requireToken(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.noteMCP()
		mcpHandler.ServeHTTP(w, r)
	})))
	mux.Handle("/api/health", s.requireToken(http.HandlerFunc(s.health)))
	mux.Handle("/api/shutdown", s.requireToken(http.HandlerFunc(s.shutdown)))
	mux.Handle("/api/", s.requireToken(http.NotFoundHandler()))
	mux.HandleFunc("/ws", s.serveWS)
	mux.HandleFunc("/", s.serveStatic)
	return s.guard(mux)
}

// guard rejects requests whose Host is not this server (DNS rebinding) or
// whose Origin is another site, and requires a valid Origin on /ws.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !s.hosts[strings.ToLower(r.Host)] {
			s.log.Warn("request with a foreign Host rejected", "host", r.Host, "path", r.URL.Path)
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && !s.origins[strings.ToLower(strings.TrimRight(origin, "/"))] {
			s.log.Warn("request with a foreign Origin rejected", "origin", origin, "path", r.URL.Path)
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if origin == "" && r.URL.Path == "/ws" {
			http.Error(w, "an Origin header is required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireToken checks "Authorization: Bearer <token>" in constant time.
func (s *Server) requireToken(next http.Handler) http.Handler {
	want := []byte(s.o.Entry.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(token)), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="tsumiki"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(Health{App: "tsumiki", Version: s.o.Version, Workspace: s.o.Workspace.Root, PID: os.Getpid()})
}

func (s *Server) shutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	s.requestShutdown()
}

// loadIndex returns index.html of the built editor, or the placeholder page.
func loadIndex(static fs.FS) []byte {
	if static != nil {
		if b, err := fs.ReadFile(static, "index.html"); err == nil {
			return b
		}
	}
	return webui.Placeholder()
}

// serveStatic serves the editor: index.html at "/" (and "/index.html";
// the page reads ?model= itself) and the build's /assets/* files, which
// have hashed names and are cached for a long time. Anything else is 404.
func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/" || p == "/index.html":
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", s.csp)
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Frame-Options", "DENY")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(s.index)
	case strings.HasPrefix(p, "/assets/") && s.o.Static != nil:
		name := strings.TrimPrefix(path.Clean(p), "/")
		if !fs.ValidPath(name) || !strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(s.o.Static, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ctype := mime.TypeByExtension(path.Ext(name))
		if ctype == "" {
			ctype = http.DetectContentType(data)
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}
