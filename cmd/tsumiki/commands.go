package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/mcpserver"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/relay"
	"github.com/nanaios/tsumiki/internal/server"
	"github.com/nanaios/tsumiki/internal/webui"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// mcpSnippet is the .mcp.json content that adds Tsumiki to Claude Code.
const mcpSnippet = `{ "mcpServers": { "tsumiki": { "command": "tsumiki", "args": ["mcp"] } } }`

// ---- init -------------------------------------------------------------------

const initHelp = `
Creates the .tsumiki/ folder in dir (default: the current folder), which
should be the mod's root folder (the one with build.gradle). The mod id and
the Java package are read from neoforge.mods.toml, mods.toml,
fabric.mod.json or gradle.properties when they are not given. Running init
again keeps the settings and fills in what is missing; options given replace
the saved values. The port and the token are kept in ~/.tsumiki/, never in
the project.

Options:
  --modid id         the mod id (the namespace of the assets)
  --package name     the mod's Java package
  --models-dir dir   the folder of the .bbmodel files (default models)
  --assets-dir dir   the assets folder (default src/main/resources/assets)
  --mcp-json         also add Tsumiki to dir/.mcp.json for Claude Code
                     (other entries of the file are kept)`

func cmdInit(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("init")
	var o workspace.InitOptions
	flags.StringVar(&o.ModID, "modid", "", "")
	flags.StringVar(&o.Package, "package", "", "")
	flags.StringVar(&o.ModelsDir, "models-dir", "", "")
	flags.StringVar(&o.AssetsDir, "assets-dir", "", "")
	mcpJSON := flags.Bool("mcp-json", false, "")
	pos, code, ok := parseCommand("init", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		return usageError(stderr, "init", "too many arguments")
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	ws, err := workspace.Init(dir, o)
	if err != nil {
		return fail(stderr, "init", err)
	}
	entry, _, err := workspace.Lookup(ws.Root)
	if err != nil {
		return fail(stderr, "init", err)
	}
	c := ws.Config
	fmt.Fprintf(stdout, "Tsumiki workspace: %s\n", ws.Root)
	fmt.Fprintf(stdout, "  modid       %s\n", orText(c.ModID, "(not found; set it with --modid)"))
	fmt.Fprintf(stdout, "  package     %s\n", orText(c.Package, "(not found; set it with --package)"))
	fmt.Fprintf(stdout, "  models      %s\n", c.ModelsDir)
	fmt.Fprintf(stdout, "  assets      %s\n", c.AssetsDir)
	fmt.Fprintf(stdout, "  port        %d (the editor: %s once running)\n", entry.Port, editorURL(entry.Port, ""))
	fmt.Fprintln(stdout, "Commit .tsumiki/ to Git: it keeps the short part IDs stable (its logs/ are ignored).")
	fmt.Fprintln(stdout)
	if *mcpJSON {
		p := filepath.Join(ws.Root, ".mcp.json")
		changed, err := mergeMCPJSON(p)
		if err != nil {
			return fail(stderr, "init", fmt.Errorf("updating %s: %w", p, err))
		}
		if changed {
			fmt.Fprintf(stdout, "Added Tsumiki to %s. Claude Code asks once whether to use it.\n", p)
		} else {
			fmt.Fprintf(stdout, "%s already has a tsumiki entry; it was left as it is.\n", p)
		}
		return exitOK
	}
	fmt.Fprintln(stdout, "Connect Claude Code with the plugin (/plugin marketplace add nanaios/tsumiki, then")
	fmt.Fprintln(stdout, "/plugin install tsumiki@tsumiki), or add this to .mcp.json in this folder")
	fmt.Fprintln(stdout, "(tsumiki init --mcp-json does it for you):")
	fmt.Fprintln(stdout, "  "+mcpSnippet)
	return exitOK
}

func orText(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// ---- mcp --------------------------------------------------------------------

const mcpHelp = `
The MCP server that Claude Code starts; it talks MCP on stdin and stdout.
It looks for the workspace from $TSUMIKI_WORKSPACE, else $CLAUDE_PROJECT_DIR,
else the current folder, starts the workspace's resident process when it is
not running, and forwards the tool calls to it. Its log goes to stderr.

Configure it in .mcp.json (or install the Claude Code plugin):
  ` + mcpSnippet

func cmdMCP(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("mcp")
	pos, code, ok := parseCommand("mcp", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		return usageError(stderr, "mcp", "no arguments expected")
	}
	start := os.Getenv("TSUMIKI_WORKSPACE")
	if start == "" {
		start = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	if start == "" {
		wd, err := os.Getwd()
		if err != nil {
			return fail(stderr, "mcp", err)
		}
		start = wd
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(stderr, "mcp", fmt.Errorf("finding this program's path: %w", err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	err = relay.Run(ctx, relay.Options{Version: version, Exe: exe, Start: start, Stdin: os.Stdin, Stdout: stdout, Logger: log})
	if err != nil {
		return fail(stderr, "mcp", err)
	}
	return exitOK
}

// ---- serve ------------------------------------------------------------------

const serveHelp = `
Runs the resident process of a workspace in the foreground: the editor
pages, the WebSocket and the MCP endpoint on 127.0.0.1. Usually
"tsumiki mcp" and "tsumiki open" start it in the background when needed.
Stop it with Ctrl+C or "tsumiki stop"; open models are saved first.

Options:
  --workspace dir   the workspace (default: found from the current folder)
  --log-file file   write the log as JSON lines to this file (default: stderr)

Environment:
  TSUMIKI_DEV_ORIGINS   extra origins (comma-separated) allowed to use the
                        editor connection, e.g. http://localhost:5173 for the
                        Vite dev server (development only)`

// maxLogSize is the size from which serve starts a new log file (the old
// one is kept as <file>.1).
const maxLogSize = 10 << 20

func cmdServe(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("serve")
	wsDir := flags.String("workspace", "", "")
	logFile := flags.String("log-file", "", "")
	pos, code, ok := parseCommand("serve", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		return usageError(stderr, "serve", "no arguments expected (use --workspace dir)")
	}
	dir := *wsDir
	if dir == "" {
		dir = "."
	}
	root, err := workspace.Find(dir)
	if err != nil {
		return fail(stderr, "serve", err)
	}
	log, closeLog, err := openLog(*logFile, stderr)
	if err != nil {
		return fail(stderr, "serve", err)
	}
	defer closeLog()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, root, log, *logFile == "", stderr); err != nil {
		log.Error("the Tsumiki process failed", "error", err)
		return fail(stderr, "serve", err)
	}
	return exitOK
}

// serve runs the resident process of the workspace at root until ctx is
// done, a shutdown request, or the idle shutdown.
func serve(ctx context.Context, root string, log *slog.Logger, announce bool, stderr io.Writer) error {
	ws, err := workspace.Open(root)
	if err != nil {
		return err
	}
	entry, err := workspace.Register(ws.Root)
	if err != nil {
		return fmt.Errorf("registering the workspace: %w", err)
	}
	if running, e, v, _ := relay.Status(ctx, ws.Root); running {
		return fmt.Errorf("the Tsumiki process of this workspace is already running (version %s, %s)", v, editorURL(e.Port, ""))
	}
	mgr := core.NewManager(ws, log)
	mcpSrv := mcpserver.New(mcpserver.Options{
		Manager:   mgr,
		Version:   version,
		EditorURL: func(id string) string { return editorURL(entry.Port, id) },
		Logger:    log,
	})
	var static fs.FS
	if dist, ok := webui.Dist(); ok {
		static = dist
	} else {
		log.Warn("the editor is not built into this program; the page explains how to build it")
	}
	srv, err := server.New(server.Options{
		Workspace:    ws,
		Entry:        entry,
		Manager:      mgr,
		MCP:          mcpSrv,
		Version:      version,
		Logger:       log,
		Static:       static,
		ExtraOrigins: devOrigins(),
	})
	if err != nil {
		_ = mgr.Close()
		return err
	}
	mgr.Start(ctx)
	if announce {
		fmt.Fprintf(stderr, "Tsumiki %s is serving %s at %s (Ctrl+C to stop)\n", version, ws.Root, editorURL(entry.Port, ""))
	}
	err = srv.ListenAndServe(ctx)
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "listen" {
		err = fmt.Errorf("%w\nThe port %d is used by another program; \"tsumiki open\" moves this workspace to a free port", err, entry.Port)
	}
	// When listening failed nothing was served and the manager is still
	// open (Close is a no-op after a normal shutdown).
	if cerr := mgr.Close(); cerr != nil && err == nil {
		err = cerr
	}
	return err
}

// devOrigins returns the extra origins of TSUMIKI_DEV_ORIGINS.
func devOrigins() []string {
	var out []string
	for _, o := range strings.Split(os.Getenv("TSUMIKI_DEV_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// openLog returns the logger of serve: JSON lines appended to file, or text
// on stderr when file is "". A log file over maxLogSize is moved to
// <file>.1 first.
func openLog(file string, stderr io.Writer) (*slog.Logger, func(), error) {
	if file == "" {
		return slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo})), func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, nil, fmt.Errorf("creating the log folder: %w", err)
	}
	if fi, err := os.Stat(file); err == nil && fi.Size() > maxLogSize {
		_ = os.Remove(file + ".1")
		_ = os.Rename(file, file+".1")
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the log file: %w", err)
	}
	return slog.New(slog.NewJSONHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo})), func() { _ = f.Close() }, nil
}

// editorURL returns the editor URL of a model ("" = the model list). The
// ID's segments are escaped and its slashes kept, like the editor's links.
func editorURL(port int, id string) string {
	base := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if id == "" {
		return base
	}
	segs := strings.Split(id, "/")
	for i, s := range segs {
		segs[i] = strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
	}
	return base + "?model=" + strings.Join(segs, "/")
}

// ---- open, status, stop --------------------------------------------------------

const openHelp = `
Starts the resident process of the workspace (found from the current folder)
when it is not running and prints the editor URL: the model list, or the
page of the given model (e.g. entity/wolf). Open it in a browser, for
example the built-in browser of the Claude desktop app.

Options:
  --browser   also open the URL in the default browser`

func cmdOpen(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("open")
	browser := flags.Bool("browser", false, "")
	pos, code, ok := parseCommand("open", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		return usageError(stderr, "open", "at most one model ID expected")
	}
	id := ""
	if len(pos) == 1 {
		id = strings.Trim(strings.ReplaceAll(pos[0], `\`, "/"), "/")
		if err := model.ValidModelID(id); err != nil {
			return fail(stderr, "open", err)
		}
	}
	root, err := findHere()
	if err != nil {
		return fail(stderr, "open", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(stderr, "open", fmt.Errorf("finding this program's path: %w", err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	entry, err := relay.EnsureDaemon(ctx, root, exe, version)
	if err != nil {
		return fail(stderr, "open", err)
	}
	if id != "" {
		if ws, err := workspace.Open(root); err == nil {
			if p, err := ws.ModelPath(id); err == nil {
				if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
					fmt.Fprintf(stderr, "tsumiki open: there is no model %s yet (no %s)\n", id, p)
				}
			}
		}
	}
	u := editorURL(entry.Port, id)
	fmt.Fprintln(stdout, u)
	if *browser {
		if err := openBrowser(u); err != nil {
			return fail(stderr, "open", fmt.Errorf("opening the browser: %w", err))
		}
	}
	return exitOK
}

// openBrowser opens a URL in the default browser.
func openBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

const statusHelp = `
Shows the workspace found from the current folder (mod id, folders, port)
and whether its resident process is running, with the editor URL.`

func cmdStatus(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("status")
	pos, code, ok := parseCommand("status", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		return usageError(stderr, "status", "no arguments expected")
	}
	root, err := findHere()
	if err != nil {
		return fail(stderr, "status", err)
	}
	ws, err := workspace.Open(root)
	if err != nil {
		return fail(stderr, "status", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	running, entry, ver, err := relay.Status(ctx, root)
	if err != nil {
		return fail(stderr, "status", err)
	}
	c := ws.Config
	fmt.Fprintf(stdout, "Workspace  %s\n", ws.Root)
	fmt.Fprintf(stdout, "  modid     %s\n", orText(c.ModID, "(not set; tsumiki init --modid <id>)"))
	models := "?"
	if ids, err := ws.ListModels(); err == nil {
		models = fmt.Sprint(len(ids))
	}
	fmt.Fprintf(stdout, "  models    %s (%s)\n", c.ModelsDir, models)
	fmt.Fprintf(stdout, "  assets    %s\n", c.AssetsDir)
	if entry.Port > 0 {
		fmt.Fprintf(stdout, "  port      %d\n", entry.Port)
	} else {
		fmt.Fprintln(stdout, "  port      (not registered yet; tsumiki init or tsumiki open does it)")
	}
	if running {
		fmt.Fprintf(stdout, "Process    running (version %s)\n", ver)
		fmt.Fprintf(stdout, "  editor    %s\n", editorURL(entry.Port, ""))
	} else {
		fmt.Fprintln(stdout, "Process    not running (Claude Code starts it when it uses Tsumiki; or tsumiki open)")
	}
	fmt.Fprintf(stdout, "  log       %s\n", filepath.Join(ws.Root, workspace.DirName, "logs", "daemon.log"))
	return exitOK
}

const stopHelp = `
Stops the resident process of the workspace found from the current folder.
It saves the open models first. Claude Code starts it again when it next
uses Tsumiki.`

func cmdStop(args []string, stdout, stderr io.Writer) int {
	flags := newFlags("stop")
	pos, code, ok := parseCommand("stop", flags, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		return usageError(stderr, "stop", "no arguments expected")
	}
	root, err := findHere()
	if err != nil {
		return fail(stderr, "stop", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped, err := relay.StopDaemon(ctx, root)
	if err != nil {
		return fail(stderr, "stop", err)
	}
	if !stopped {
		fmt.Fprintf(stdout, "The Tsumiki process of %s is not running.\n", root)
		return exitOK
	}
	fmt.Fprintf(stdout, "Stopped the Tsumiki process of %s (open models were saved).\n", root)
	return exitOK
}

// findHere finds the workspace from the current folder.
func findHere() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("finding the current folder: %w", err)
	}
	return workspace.Find(wd)
}
