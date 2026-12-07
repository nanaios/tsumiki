// Package paint applies texture operations (the MCP texture tool and the
// editor's painting tools) to a model's textures. A batch of operations is
// atomic: either all of them apply or nothing changes.
//
// Apply works on a copy of the model (model.Clone shares the texture
// images). A texture's image is copied the first time an operation writes
// to it, so the input model and its images are never modified.
//
// Operations are JSON objects with "op"; unknown ops, unknown fields and
// values of the wrong type are rejected (INVALID_OP with the op index):
//
//	create      name, width, height, fill, path, as
//	resize      width, height, mode ("canvas" | "scale"), texture_size
//	palette     set {name: color}, remove [names]
//	pixels      points [[x,y,color],...]  or  x, y, rows, key
//	rect        x, y, w, h, color, angle, fill
//	line        x1, y1, x2, y2, color
//	flood_fill  x, y, color, tolerance, contiguous
//	paint_face  cube, faces, color, angle, shading, noise, border, seed
//	read_region x, y, w, h
//
// Every op except create also takes "texture": a short ID or a "$alias"
// given with "as" by an earlier create of the same batch. Without it an op
// uses Apply's defaultTex, else the model's first texture (NOT_FOUND when
// the model has none). paint_face without either uses each face's own
// texture (entity models: the first texture).
//
// Coordinates are integer image pixels with (0,0) at the top-left. Drawing
// is clipped to the image, with a "!" warning line. Colors are "#rrggbb",
// "#rrggbbaa", "#rgb", "#rgba", "transparent" or a palette name of the
// texture drawn on. Writes replace pixels (no alpha blending); fully
// transparent colors are stored as (0,0,0,0). flood_fill treats all fully
// transparent pixels as the same color.
//
// rect and paint_face also take a list of 2..16 colors in "color" (a
// gradient, see gradient.go) and its direction "angle" in degrees (CSS
// convention: 0 = up, 90 = right, 180 = down, the default). rect counts it
// in the image, over the whole rectangle also where it is clipped;
// paint_face in each face's own frame (described below), before shading,
// noise and border.
//
// paint_face paints the face's UV rectangle: normalized, scaled by image
// size / texture space and rounded outward to whole pixels. Shading:
// "gradient" goes from 12% lighter on the face's top row to 12% darker on
// its bottom row; "bevel" makes the top and left 1-pixel edges 15% lighter
// and the bottom and right edges 15% darker; "face" changes the brightness
// by the direction the face points to (up +10%, down -25%, east/west -10%,
// north/south -5%). "Top" is the face's edge that is highest in the world
// (after the cube's and its groups' rotations, and taking flipped and
// rotated UVs into account); horizontal faces use their own top edge
// (model.FaceCorners: up faces north, down faces south). noise adds a
// deterministic per-pixel jitter of up to ±noise×20% from a hash of (seed,
// x, y). Lighter moves each channel toward 255 by the fraction, darker
// scales it toward 0. A border is drawn inside the face's rectangle in the
// flat border color.
//
// read_region returns a text block:
//
//	t1 (0,0)-(15,7) 16x8
//	key: .=transparent a=#8b5a2b(fur) b=#5c3a1a(fur_dark) c=#ffffff
//	................
//	..aaaa....bbbb..
//
// "." is a fully transparent pixel; other colors get a-z, A-Z, 0-9 in order
// of first appearance (row-major), with the palette name in parentheses
// when one has that color. With more than 62 colors the tokens have two
// characters ("aa", "ab", ...; ".." is transparent) separated by spaces
// (three characters beyond 3844 colors). pixels accepts the same grid in
// rows/key, where "." (or "..") leaves the pixel unchanged.
package paint

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Env gives the texture operations what they need from the workspace.
type Env struct {
	// TexturePath returns the workspace-relative PNG path for a new texture
	// of the model. Required for "create".
	TexturePath func(m *model.Model, name string) string
	// Exists reports whether a workspace-relative file exists, so that
	// "create" does not silently take over an existing PNG. May be nil.
	Exists func(rel string) bool
}

// Change describes the pixels changed in one texture.
type Change struct {
	Texture string          // texture ID
	Rect    image.Rectangle // bounds of the changed pixels, in image coordinates
	Pixels  int             // number of pixels whose value changed
}

// Result is the outcome of a successful Apply.
type Result struct {
	// Model is the changed copy of the input model. Textures whose pixels
	// changed have a new Image (copy-on-write); the input is untouched.
	Model *model.Model
	// Changed lists pixel changes per texture (excluding Replaced ones).
	Changed []Change
	// Replaced lists textures created or resized (whole image replaced).
	Replaced []string
	// Lines is the human-readable summary, e.g.
	// "t1: 3 ops, 212 px changed in (0,0)-(31,15)".
	Lines []string
	// Output holds one text block per read_region op, in order.
	Output []string
	// Aliases maps "$alias" names given with "as" to new texture IDs.
	Aliases map[string]string
	// Mutated is false when every op was read-only.
	Mutated bool
	// Touched lists the cube IDs painted with paint_face (for highlighting),
	// sorted.
	Touched []string
}

// opNames lists the operations in the order the help text uses.
var opNames = []string{"create", "resize", "palette", "pixels", "rect", "line", "flood_fill", "paint_face", "read_region"}

// opSpec describes one operation: its fields (besides "op") and its code.
type opSpec struct {
	fields   []string
	readOnly bool
	run      func(s *state, a *args) error
}

// specFor returns the operation's description.
func specFor(op string) (opSpec, bool) {
	switch op {
	case "create":
		return opSpec{fields: []string{"name", "width", "height", "fill", "path", "as"}, run: (*state).opCreate}, true
	case "resize":
		return opSpec{fields: []string{"texture", "width", "height", "mode", "texture_size"}, run: (*state).opResize}, true
	case "palette":
		return opSpec{fields: []string{"texture", "set", "remove"}, run: (*state).opPalette}, true
	case "pixels":
		return opSpec{fields: []string{"texture", "points", "x", "y", "rows", "key"}, run: (*state).opPixels}, true
	case "rect":
		return opSpec{fields: []string{"texture", "x", "y", "w", "h", "color", "angle", "fill"}, run: (*state).opRect}, true
	case "line":
		return opSpec{fields: []string{"texture", "x1", "y1", "x2", "y2", "color"}, run: (*state).opLine}, true
	case "flood_fill":
		return opSpec{fields: []string{"texture", "x", "y", "color", "tolerance", "contiguous"}, run: (*state).opFloodFill}, true
	case "paint_face":
		return opSpec{fields: []string{"texture", "cube", "faces", "color", "angle", "shading", "noise", "border", "seed"}, run: (*state).opPaintFace}, true
	case "read_region":
		return opSpec{fields: []string{"texture", "x", "y", "w", "h"}, readOnly: true, run: (*state).opReadRegion}, true
	}
	return opSpec{}, false
}

// state is one Apply call in progress.
type state struct {
	m          *model.Model // working copy; becomes Result.Model
	env        Env
	defaultTex string
	aliases    map[string]string
	canvases   map[string]*canvas
	order      []string // texture IDs in the order of their first drawing op
	lines      []string // create, resize and palette lines, in op order
	warnings   []string // "! ..." lines, in op order
	output     []string
	replaced   []string
	touched    map[string]bool
	mutated    bool
}

// Apply runs a JSON array of texture operations on a copy of m. defaultTex
// is the texture used by operations without a "texture" field ("" means
// the model's first texture). On failure it returns a *model.Error with
// OpIndex set and m is unchanged.
func Apply(m *model.Model, defaultTex string, ops []json.RawMessage, env Env) (*Result, error) {
	if m == nil {
		return nil, model.Errf(model.CodeInternal, "paint: no model")
	}
	if len(ops) == 0 {
		return nil, model.Errf(model.CodeInvalidOp, "no operations: ops must list at least one texture operation (%s)", strings.Join(opNames, ", "))
	}
	s := &state{
		m:          m.Clone(),
		env:        env,
		defaultTex: defaultTex,
		aliases:    map[string]string{},
		canvases:   map[string]*canvas{},
		touched:    map[string]bool{},
	}
	for i, raw := range ops {
		a, err := parseArgs(i, raw)
		if err != nil {
			return nil, err
		}
		spec, ok := specFor(a.op)
		if !ok {
			return nil, model.OpErrf(i, model.CodeInvalidOp, "unknown op %q (texture ops: %s)", a.op, strings.Join(opNames, ", "))
		}
		if err := a.checkFields(spec.fields); err != nil {
			return nil, err
		}
		if !spec.readOnly {
			s.mutated = true
		}
		if err := spec.run(s, a); err != nil {
			return nil, err
		}
	}
	return s.finish(), nil
}

// ReadOnly reports whether every operation only reads (read_region), so no
// lock is needed. Malformed input counts as not read-only.
func ReadOnly(ops []json.RawMessage) bool {
	for i, raw := range ops {
		a, err := parseArgs(i, raw)
		if err != nil || a.op != "read_region" {
			return false
		}
	}
	return true
}

// finish measures the changes and assembles the result.
func (s *state) finish() *Result {
	r := &Result{
		Model:    s.m,
		Changed:  []Change{},
		Replaced: append([]string{}, s.replaced...),
		Lines:    append([]string{}, s.lines...),
		Output:   append([]string{}, s.output...),
		Aliases:  s.aliases,
		Mutated:  s.mutated,
		Touched:  []string{},
	}
	for _, id := range s.order {
		c := s.canvases[id]
		rect, n := c.changes()
		r.Lines = append(r.Lines, summaryLine(id, c.ops, rect, n))
		if c.replaced {
			continue
		}
		if n == 0 {
			// Nothing changed after all: keep sharing the input's image.
			if c.owned {
				c.tex.Image = c.base
				c.owned = false
			}
			continue
		}
		r.Changed = append(r.Changed, Change{Texture: id, Rect: rect, Pixels: n})
	}
	r.Lines = append(r.Lines, s.warnings...)
	for id := range s.touched {
		r.Touched = append(r.Touched, id)
	}
	model.SortIDs(r.Touched)
	return r
}

// summaryLine formats "t1: 3 ops, 212 px changed in (0,0)-(31,15)".
func summaryLine(id string, ops int, rect image.Rectangle, n int) string {
	unit := "ops"
	if ops == 1 {
		unit = "op"
	}
	line := fmt.Sprintf("%s: %d %s, %d px changed", id, ops, unit, n)
	if n > 0 {
		line += " in " + rectString(rect)
	}
	return line
}

// rectString formats a pixel rectangle with inclusive corners: "(0,0)-(31,15)".
func rectString(r image.Rectangle) string {
	return fmt.Sprintf("(%d,%d)-(%d,%d)", r.Min.X, r.Min.Y, r.Max.X-1, r.Max.Y-1)
}

// warnf adds a "! op N name: ..." warning line.
func (s *state) warnf(a *args, format string, v ...any) {
	s.warnings = append(s.warnings, fmt.Sprintf("! op %d %s: ", a.i, a.op)+fmt.Sprintf(format, v...))
}

// canvas returns the drawing state of a texture of the working model.
func (s *state) canvas(t *model.Texture) *canvas {
	c := s.canvases[t.ID]
	if c == nil {
		c = &canvas{tex: t, base: t.Image}
		s.canvases[t.ID] = c
	}
	return c
}

// draw counts a drawing operation on t and returns its canvas.
func (s *state) draw(t *model.Texture) *canvas {
	c := s.canvas(t)
	if !slices.Contains(s.order, t.ID) {
		s.order = append(s.order, t.ID)
	}
	c.ops++
	return c
}

// addReplaced records a created or resized texture.
func (s *state) addReplaced(id string) {
	if !slices.Contains(s.replaced, id) {
		s.replaced = append(s.replaced, id)
	}
}

// texture returns the texture an operation works on: its "texture" field,
// else the default texture of the call, else the model's first texture.
func (s *state) texture(a *args) (*model.Texture, error) {
	t, err := s.explicitTexture(a)
	if err != nil || t != nil {
		return t, err
	}
	if len(s.m.Textures) == 0 {
		return nil, noTexture(a)
	}
	return s.m.Textures[0], nil
}

// explicitTexture returns the texture named by the op's "texture" field or
// the call's default texture, or nil when neither is given.
func (s *state) explicitTexture(a *args) (*model.Texture, error) {
	if a.has("texture") {
		ref, err := a.str("texture")
		if err != nil {
			return nil, err
		}
		if ref != "" {
			return s.lookupTexture(a, ref)
		}
	}
	if s.defaultTex != "" {
		return s.lookupTexture(a, s.defaultTex)
	}
	return nil, nil
}

// noTexture is the error for an op that needs a texture when the model has
// none.
func noTexture(a *args) error {
	return model.OpErrf(a.i, model.CodeNotFound, `%s: no texture; create one with {"op":"create","name":"..."}`, a.op)
}

// lookupTexture resolves a short ID or "$alias".
func (s *state) lookupTexture(a *args, ref string) (*model.Texture, error) {
	id := ref
	if strings.HasPrefix(ref, "$") {
		v, ok := s.aliases[ref]
		if !ok {
			return nil, a.notFoundf(`alias %s is not defined (define it with "as" on an earlier create in the same call)`, ref)
		}
		id = v
	}
	if t := s.m.Texture(id); t != nil {
		return t, nil
	}
	if len(s.m.Textures) == 0 {
		return nil, a.notFoundf(`texture %q not found; the model has no texture (create one with {"op":"create","name":"..."})`, ref)
	}
	list := make([]string, len(s.m.Textures))
	for i, t := range s.m.Textures {
		list[i] = t.ID + " " + t.Name
	}
	return nil, a.notFoundf("texture %q not found (textures: %s)", ref, strings.Join(list, ", "))
}

// needImage fails when a texture has no pixels (its PNG could not be loaded).
func (s *state) needImage(a *args, t *model.Texture) error {
	if t.Image == nil || t.Image.Bounds().Empty() {
		return a.errf(`texture %s has no pixels (its PNG was not loaded); give it a size with {"op":"resize","texture":"%s","width":%d,"height":%d}`,
			t.ID, t.ID, clampSize(s.m.TexW), clampSize(s.m.TexH))
	}
	return nil
}

// colorOf decodes the required color field name for drawing on t.
func (s *state) colorOf(a *args, name string, t *model.Texture) (color.NRGBA, error) {
	if a.has(name) && a.trimmed(name)[0] == '[' {
		return color.NRGBA{}, a.errf("%q must be one color string; lists of colors (gradients) work with rect and paint_face", name)
	}
	v, err := a.reqStr(name)
	if err != nil {
		return color.NRGBA{}, err
	}
	c, err := parseColor(v, t)
	if err != nil {
		return color.NRGBA{}, a.errf("%q: %v", name, err)
	}
	return c, nil
}

// clampSize brings a texture space dimension into the range of texture
// sizes (1..4096).
func clampSize(n int) int {
	return max(1, min(maxTexSize, n))
}

// sizeString formats an image size: "64x32".
func sizeString(w, h int) string { return fmt.Sprintf("%dx%d", w, h) }
