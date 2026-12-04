// Package bbmodel reads and writes Blockbench .bbmodel files (format 5.0,
// Modded Entity and Java Block/Item) and Tsumiki's per-model side file.
//
// Load and Decode are in decode.go, Save and Encode in encode.go, the side
// file in side.go, PNG and atomic file helpers in files.go and the stable
// JSON writer in json.go.
package bbmodel

import (
	"github.com/nanaios/tsumiki/internal/model"
)

// Paths maps between workspace-relative and absolute paths, so that texture
// paths are stored relative to the workspace and never escape it.
// *workspace.Workspace implements it.
type Paths interface {
	// Resolve turns a workspace-relative path into an absolute one. It fails
	// with a *model.Error (model.CodeOutOfWorkspace) for paths outside.
	Resolve(rel string) (string, error)
	// Rel turns an absolute path into a workspace-relative one with forward
	// slashes. It fails with model.CodeOutOfWorkspace for paths outside.
	Rel(abs string) (string, error)
}

// LoadOptions are the inputs of Load and Decode.
type LoadOptions struct {
	ID       string // model ID ("entity/wolf")
	File     string // absolute path of the .bbmodel file
	SideFile string // absolute path of the side file; it may not exist ("" = none)
	Paths    Paths
	// TexturePath returns the workspace-relative path to use for a texture
	// that has no usable file path (embedded data only). May be nil.
	TexturePath func(m *model.Model, name string) string
}

// SaveOptions are the inputs of Save.
type SaveOptions struct {
	File     string // absolute path of the .bbmodel file
	SideFile string // absolute path of the side file ("" = do not write)
	Paths    Paths
	// WriteTextures writes every texture's PNG to its Path (normally true).
	WriteTextures bool
}

// Side is the per-model side file (.tsumiki/models/<id>.json). It keeps the
// short IDs stable across Blockbench round trips.
type Side struct {
	Version int        `json:"version"` // 1
	Kind    model.Kind `json:"kind"`
	// Alloc maps bbmodel uuids to short IDs and holds the next numbers.
	Alloc model.IDAlloc `json:"alloc"`
	// Palettes maps a texture uuid to its named colors.
	Palettes map[string][]model.PaletteColor `json:"palettes"`
}
