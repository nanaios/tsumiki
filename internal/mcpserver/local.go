package mcpserver

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// LocalResult answers the tool calls that need neither a model nor the
// resident process: the help tool. The relay uses it so that help works
// before a workspace exists, with exactly the daemon's answers (strict
// arguments included). ok is false for every other tool.
func LocalResult(name string, args json.RawMessage) (res *mcp.CallToolResult, ok bool) {
	if name != "help" {
		return nil, false
	}
	var a HelpArgs
	if err := decodeArgs(args, &a); err != nil {
		return errorResult("", err), true
	}
	return textResult(Help(a.Topic)), true
}

// ErrorResult is an error result in the format of every tool error:
// "[<modelID>] CODE: message" (without the "[...] " part when modelID is
// empty) and a last line "next: <next>". An empty next uses the default
// hint of the error's code. Errors that are not *model.Error get the code
// INTERNAL.
func ErrorResult(modelID string, err error, next string) *mcp.CallToolResult {
	return errorResultNext(modelID, err, next)
}
