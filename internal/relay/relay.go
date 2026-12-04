// Package relay implements `tsumiki mcp`: a stdio MCP server that Claude
// Code starts. It finds the workspace, starts the resident process if it is
// not running, and forwards every tool call to the resident process's
// Streamable HTTP endpoint with the token and a per-relay connection key.
//
// STUB: the signatures below are the contract; the bodies are to be written.
package relay

import (
	"context"
	"io"
	"log/slog"

	"github.com/nanaios/tsumiki/internal/workspace"
)

// Options configure Run.
type Options struct {
	Version string
	// Exe is the tsumiki executable used to start the resident process
	// ("tsumiki serve --workspace <root>").
	Exe string
	// Start is where the workspace search begins: $TSUMIKI_WORKSPACE, else
	// $CLAUDE_PROJECT_DIR, else the current directory (decided by the caller).
	Start string
	// Stdin and Stdout default to os.Stdin and os.Stdout.
	Stdin  io.Reader
	Stdout io.Writer
	Logger *slog.Logger
}

// Run serves MCP over stdio until stdin is closed or ctx is done.
func Run(ctx context.Context, o Options) error { panic("not implemented") }

// EnsureDaemon makes sure the resident process of the workspace at root is
// running with this version and returns its registry entry. It starts
// `exe serve --workspace root` detached when needed and waits until
// /api/health answers.
func EnsureDaemon(ctx context.Context, root, exe, version string) (workspace.Entry, error) {
	panic("not implemented")
}

// StopDaemon asks the resident process of a workspace to shut down
// (POST /api/shutdown) and waits for it to exit. It returns false when no
// process was running.
func StopDaemon(ctx context.Context, root string) (bool, error) { panic("not implemented") }

// Status reports whether the resident process of a workspace is running.
func Status(ctx context.Context, root string) (running bool, entry workspace.Entry, version string, err error) {
	panic("not implemented")
}
