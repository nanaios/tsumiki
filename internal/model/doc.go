package model

import (
	"fmt"
	"strings"
	"unicode"
)

// Doc is the JSON form of a model's structure. The editor receives it over
// the WebSocket (see web/src/lib/types.ts, which mirrors it) and the MCP
// query tool uses the same field names. Texture pixels are not included.
type Doc struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Kind        Kind              `json:"kind"`
	UVMode      UVMode            `json:"uv_mode"`
	TextureSize [2]int            `json:"texture_size"`
	Root        []string          `json:"root"`
	Groups      map[string]*Group `json:"groups"`
	Cubes       map[string]*Cube  `json:"cubes"`
	Textures    []DocTexture      `json:"textures"`
	// Block and item models only (see display.go): the display transforms
	// the model sets by slot, the parent model ("" = unset; the export then
	// uses minecraft:block/block) and the GUI light ("front", or "" for the
	// default side light).
	Display     map[string]DisplayTransform `json:"display,omitempty"`
	ParentModel string                      `json:"parent_model,omitempty"`
	GUILight    string                      `json:"gui_light,omitempty"`
}

// DocTexture is a texture without its pixels.
type DocTexture struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Path    string         `json:"path"`
	Width   int            `json:"width"`
	Height  int            `json:"height"`
	Palette []PaletteColor `json:"palette"`
}

// Doc returns the JSON document of the model. It deep-copies everything,
// so the result may be encoded after the model changes.
func (m *Model) Doc() *Doc {
	d := &Doc{
		ID:          m.ID,
		Name:        m.Name,
		Kind:        m.Kind,
		UVMode:      m.UVMode,
		TextureSize: [2]int{m.TexW, m.TexH},
		Root:        append([]string{}, m.Root...),
		Groups:      make(map[string]*Group, len(m.Groups)),
		Cubes:       make(map[string]*Cube, len(m.Cubes)),
		Textures:    make([]DocTexture, 0, len(m.Textures)),
	}
	for id, g := range m.Groups {
		c := g.Clone()
		if c.Children == nil {
			c.Children = []string{}
		}
		d.Groups[id] = c
	}
	for id, c := range m.Cubes {
		d.Cubes[id] = c.Clone()
	}
	for _, t := range m.Textures {
		p := append([]PaletteColor{}, t.Palette...)
		d.Textures = append(d.Textures, DocTexture{ID: t.ID, Name: t.Name, Path: t.Path, Width: t.Width(), Height: t.Height(), Palette: p})
	}
	if m.Kind != KindEntity {
		if disp := m.Display(); len(disp) > 0 {
			d.Display = disp
		}
		d.ParentModel = m.ParentModel()
		if m.FrontGUILight() {
			d.GUILight = "front"
		}
	}
	return d
}

// ValidModelID checks a model ID ("entity/wolf"): one or more non-empty
// segments separated by "/", none of them "." or "..", without backslashes,
// colons, control characters or characters that Windows forbids in file
// names. It does not check that the model exists.
func ValidModelID(id string) error {
	if id == "" {
		return Errf(CodeInvalidOp, "empty model ID")
	}
	if len(id) > 200 {
		return Errf(CodeInvalidOp, "model ID too long")
	}
	for _, seg := range strings.Split(id, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return Errf(CodeInvalidOp, "invalid model ID %q", id)
		}
		if strings.TrimSpace(seg) != seg || strings.HasSuffix(seg, ".") {
			return Errf(CodeInvalidOp, "invalid model ID %q", id)
		}
		for _, r := range seg {
			if unicode.IsControl(r) || strings.ContainsRune(`\:*?"<>|`, r) {
				return Errf(CodeInvalidOp, "invalid character %q in model ID %q", r, id)
			}
		}
	}
	return nil
}

// ValidResourceName checks a name used for new models and textures: it must
// be a valid Minecraft resource path segment (lowercase a-z, 0-9, "_", "-",
// "."), so that it can be used for asset file names.
func ValidResourceName(name string) error {
	if name == "" {
		return Errf(CodeInvalidOp, "empty name")
	}
	if len(name) > 100 {
		return Errf(CodeInvalidOp, "name too long")
	}
	if name == "." || name == ".." {
		return Errf(CodeInvalidOp, "invalid name %q", name)
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return Errf(CodeInvalidOp, "invalid name %q: use lowercase letters, digits, '_', '-' and '.'", name)
		}
	}
	return nil
}

// KindFromID guesses a model kind from the first segment of a model ID
// ("entity/..", "block/..", "item/.."). ok is false when it cannot tell.
func KindFromID(id string) (Kind, bool) {
	first, _, _ := strings.Cut(id, "/")
	switch first {
	case "entity", "entities":
		return KindEntity, true
	case "block", "blocks":
		return KindBlock, true
	case "item", "items":
		return KindItem, true
	}
	return "", false
}

// ShortSummary returns a one-line description like "wolf (entity, box UV, 64x64)".
func (m *Model) ShortSummary() string {
	uv := "box UV"
	if m.UVMode == UVPerFace {
		uv = "per-face UV"
	}
	return fmt.Sprintf("%s (%s, %s, texture space %dx%d)", m.Name, m.Kind, uv, m.TexW, m.TexH)
}
