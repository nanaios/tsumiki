// Command tsumiki is the Tsumiki model editor for Minecraft Java mods.
//
//	tsumiki init [dir]    create .tsumiki/ in a mod folder
//	tsumiki mcp           stdio MCP server for Claude Code (relay)
//	tsumiki serve         run the resident process in the foreground
//	tsumiki open [model]  print the editor URL (starting the process)
//	tsumiki status        show the workspace and process state
//	tsumiki stop          stop the resident process
//	tsumiki version       print the version
//
// Exit codes: 0 success, 1 failure, 2 wrong usage. Errors go to stderr;
// stdout carries the results (and, for tsumiki mcp, the MCP messages).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// Exit codes.
const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// command is one subcommand.
type command struct {
	name  string
	args  string // the synopsis after the name
	short string // one line for the command list
	help  string // the text of "tsumiki help <name>"
	run   func(args []string, stdout, stderr io.Writer) int
}

var commands []*command

func init() {
	commands = []*command{
		{"init", "[dir] [options]", "create .tsumiki/ in a mod folder (the one with build.gradle)", initHelp, cmdInit},
		{"mcp", "", "the MCP server Claude Code starts (stdio)", mcpHelp, cmdMCP},
		{"serve", "[--workspace dir] [--log-file file]", "run the resident process in the foreground", serveHelp, cmdServe},
		{"open", "[model] [--browser]", "start the resident process and print the editor URL", openHelp, cmdOpen},
		{"status", "", "show the workspace and the resident process", statusHelp, cmdStatus},
		{"stop", "", "stop the resident process (open models are saved)", stopHelp, cmdStop},
		{"version", "", "print the version", "Prints the version of this tsumiki program.", cmdVersion},
		{"help", "[command]", "show the help of a command", "Shows the list of commands, or the help of one command.", cmdHelp},
	}
}

// run runs the command line and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "-help", "--help":
		usage(stdout)
		return exitOK
	case "-v", "-version", "--version":
		return cmdVersion(nil, stdout, stderr)
	}
	if c := findCommand(name); c != nil {
		return c.run(rest, stdout, stderr)
	}
	fmt.Fprintf(stderr, "tsumiki: unknown command %q\n\n", name)
	usage(stderr)
	return exitUsage
}

func findCommand(name string) *command {
	for _, c := range commands {
		if c.name == name {
			return c
		}
	}
	return nil
}

// usage prints the command list.
func usage(w io.Writer) {
	fmt.Fprint(w, `Tsumiki: a Minecraft Java model editor (entity, block and item models) that
you and Claude Code edit together, live in the browser.

Usage: tsumiki <command> [arguments]

Commands:
`)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.short)
	}
	fmt.Fprint(w, `
Run "tsumiki help <command>" for the options of a command.

Environment:
  TSUMIKI_HOME          the user folder with the ports and tokens (default ~/.tsumiki)
  TSUMIKI_WORKSPACE     where "tsumiki mcp" starts looking for the workspace
  TSUMIKI_DEV_ORIGINS   extra origins (comma-separated) the editor may be served from,
                        for developing the editor only
`)
}

func cmdVersion(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return usageError(stderr, "version", "no arguments expected")
	}
	fmt.Fprintf(stdout, "tsumiki %s\n", version)
	return exitOK
}

func cmdHelp(args []string, stdout, stderr io.Writer) int {
	switch len(args) {
	case 0:
		usage(stdout)
		return exitOK
	case 1:
		c := findCommand(args[0])
		if c == nil {
			fmt.Fprintf(stderr, "tsumiki help: unknown command %q\n\n", args[0])
			usage(stderr)
			return exitUsage
		}
		printHelp(stdout, c)
		return exitOK
	}
	return usageError(stderr, "help", "at most one command expected")
}

// printHelp prints the help of a command.
func printHelp(w io.Writer, c *command) {
	synopsis := "tsumiki " + c.name
	if c.args != "" {
		synopsis += " " + c.args
	}
	fmt.Fprintf(w, "Usage: %s\n\n%s\n", synopsis, strings.TrimSpace(c.help))
}

// newFlags returns a flag set for a command. It prints nothing itself:
// parseCommand reports errors and shows the help.
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("tsumiki "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseFlags parses flags that may come before, between or after the
// positional arguments ("tsumiki init mymod --modid x") and returns the
// positional arguments. Everything after "--" is positional.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		// fs.Parse stops at the first positional argument, or after "--".
		consumed := len(args) - len(rest)
		if consumed > 0 && args[consumed-1] == "--" {
			return append(pos, rest...), nil
		}
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// parseCommand parses the flags of a command; on -h it prints the help and
// on errors the usage. ok is false when the command must stop with code.
func parseCommand(name string, fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (pos []string, code int, ok bool) {
	pos, err := parseFlags(fs, args)
	switch {
	case err == nil:
		return pos, exitOK, true
	case errors.Is(err, flag.ErrHelp):
		printHelp(stdout, findCommand(name))
		return nil, exitOK, false
	default:
		return nil, usageError(stderr, name, err.Error()), false
	}
}

// usageError reports wrong usage of a command and returns exitUsage.
func usageError(stderr io.Writer, name, msg string) int {
	fmt.Fprintf(stderr, "tsumiki %s: %s\n", name, msg)
	if c := findCommand(name); c != nil {
		synopsis := "tsumiki " + c.name
		if c.args != "" {
			synopsis += " " + c.args
		}
		fmt.Fprintf(stderr, "Usage: %s (see \"tsumiki help %s\")\n", synopsis, c.name)
	}
	return exitUsage
}

// fail reports an error of a command and returns exitFail. Errors with a
// code are shown with their message only (the code is for Claude).
func fail(stderr io.Writer, name string, err error) int {
	fmt.Fprintf(stderr, "tsumiki %s: %s\n", name, errorText(err))
	if model.CodeOf(err) == model.CodeNoWorkspace {
		fmt.Fprintln(stderr, `Run "tsumiki init" in the mod's root folder (the one with build.gradle) first.`)
	}
	return exitFail
}

// errorText is the message of an error without the code of a *model.Error.
func errorText(err error) string {
	var e *model.Error
	if errors.As(err, &e) && e.Error() == err.Error() {
		return e.Message
	}
	return err.Error()
}
