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
// STUB: to be written.
package main

import (
	"fmt"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	fmt.Fprintln(os.Stderr, "tsumiki: not implemented yet")
	os.Exit(1)
}
