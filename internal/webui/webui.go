// Package webui embeds the built editor (Svelte + three.js) and the in-chat
// viewer (an MCP App, see Viewer). The Vite builds in web/ write to
// internal/webui/ui/dist; ui/placeholder.html is served when the editor has
// not been built.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:ui
var files embed.FS

// Dist returns the built editor files (index.html at the root) and whether
// they exist.
func Dist() (fs.FS, bool) {
	sub, err := fs.Sub(files, "ui/dist")
	if err != nil {
		return nil, false
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, false
	}
	return sub, true
}

// Placeholder returns the page shown when the editor has not been built.
func Placeholder() []byte {
	b, err := files.ReadFile("ui/placeholder.html")
	if err != nil {
		return []byte("<!doctype html><title>Tsumiki</title><p>The editor has not been built.</p>")
	}
	return b
}

// ViewerFile is the name of the in-chat viewer (an MCP App) in the built
// files. The second Vite build (web/vite.viewer.config.ts) writes it as one
// self-contained HTML file next to the editor.
const ViewerFile = "viewer.html"

// Viewer returns the in-chat viewer's HTML, or nil when it has not been
// built.
func Viewer() []byte {
	b, err := files.ReadFile("ui/dist/" + ViewerFile)
	if err != nil {
		return nil
	}
	return b
}
