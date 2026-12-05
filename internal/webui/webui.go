// Package webui embeds the built editor (Svelte + three.js). The Vite build
// in web/ writes to internal/webui/ui/dist; ui/placeholder.html is served
// when the editor has not been built.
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
