package bbmodel

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// formatVersion is the Blockbench format version Tsumiki writes.
const formatVersion = "5.0"

// metaDerived are the meta keys Tsumiki derives from the model when writing;
// the loaded values of all other meta keys are preserved.
var metaDerived = keySet("format_version", "model_format", "box_uv")

// Save writes the textures (PNG), the .bbmodel and the side file. Every file
// is written atomically (temporary file + rename) and parent folders are
// created.
//
// The model is encoded before anything is written, so a model that cannot be
// encoded leaves every file untouched. Textures are written first, then the
// side file, then the .bbmodel, so that a .bbmodel on disk never refers to a
// PNG or a uuid that is not saved yet. Files whose content would not change
// are left alone. A texture whose pixels could not be loaded (it was given a
// blank image) is only written once something has been painted on it.
// Textures without a file (see Encode) are embedded in the .bbmodel.
// Save does not modify m.
func Save(m *model.Model, o SaveOptions) error {
	if m == nil {
		return errors.New("save: no model")
	}
	if o.File == "" {
		return errors.New("save: no .bbmodel path")
	}
	data, err := Encode(m, o.File, o.Paths)
	if err != nil {
		return err
	}
	if o.WriteTextures {
		if err := saveTextures(m, o); err != nil {
			return err
		}
	}
	if o.SideFile != "" {
		side, err := EncodeSide(SideOf(m))
		if err != nil {
			return err
		}
		if _, err := writeIfChanged(o.SideFile, side); err != nil {
			return fmt.Errorf("save side file: %w", err)
		}
	}
	if _, err := writeIfChanged(o.File, data); err != nil {
		return fmt.Errorf("save model: %w", err)
	}
	return nil
}

// saveTextures writes the PNG of every texture that lives in a file.
func saveTextures(m *model.Model, o SaveOptions) error {
	for _, t := range m.Textures {
		if t == nil || t.Image == nil || !fileBacked(t, o.Paths, o.File) {
			continue
		}
		if _, unloaded := t.Extra[keyUnloaded]; unloaded && transparent(t.Image) {
			continue // never replace an unreadable file with a blank image
		}
		abs, err := o.Paths.Resolve(t.Path)
		if err != nil {
			return fmt.Errorf("save texture %q: %w", t.Name, err)
		}
		if _, err := writePNGIfChanged(abs, t.Image); err != nil {
			return fmt.Errorf("save texture %q: %w", t.Name, err)
		}
	}
	return nil
}

// fileBacked reports whether a texture is stored as a PNG file (and
// referenced by relative_path) rather than embedded in the .bbmodel.
func fileBacked(t *model.Texture, p Paths, file string) bool {
	return t.Path != "" && p != nil && file != ""
}

// Encode returns the .bbmodel JSON for m as it would be saved at file.
//
// The output is stable (same model, same bytes) and diff-friendly; see
// json.go for the layout. Texture paths are written as relative_path,
// relative to the folder of file. A texture that has no file (empty Path,
// or no p or file to place it) is embedded as a PNG data URL instead, so
// that its pixels are not lost. Encode does not modify m.
func Encode(m *model.Model, file string, p Paths) ([]byte, error) {
	if m == nil {
		return nil, errors.New("encode: no model")
	}
	e := &encoder{
		m:       m,
		p:       p,
		file:    file,
		entity:  m.Kind == model.KindEntity,
		box:     m.UVMode == model.UVBox,
		written: map[string]bool{},
	}
	if file != "" {
		e.dir = filepath.Dir(file)
	}
	top, err := e.encode()
	if err == nil {
		var data []byte
		if data, err = marshalPretty(top); err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("encode model %s: %w", m.ID, err)
}

// encoder holds the state of one Encode call.
type encoder struct {
	m      *model.Model
	p      Paths
	file   string
	dir    string // folder of file ("" when unknown)
	entity bool
	box    bool
	err    error // first invalid value found

	texIndex   map[string]int  // texture short ID -> index in "textures"
	groupUUIDs map[string]bool // uuids of the model's groups
	written    map[string]bool // groups and cubes already written
	elements   []any           // "elements", in outliner order
	groups     []any           // "groups", in outliner order
	unsup      []*unsupportedElement
	unsupAt    map[unsupSlot][]*unsupportedElement
	unsupDone  map[*unsupportedElement]bool
	uuidCache  map[string]string // short ID -> uuid written for it
}

// unsupSlot is an outliner position of an unsupported element: right after
// the node with uuid after ("" = first) in the group with uuid parent ("" =
// top level).
type unsupSlot struct{ parent, after string }

func (e *encoder) fail(format string, args ...any) {
	if e.err == nil {
		e.err = fmt.Errorf(format, args...)
	}
}

func (e *encoder) encode() (*jObject, error) {
	m := e.m
	e.uuidCache = map[string]string{}
	e.groupUUIDs = map[string]bool{}
	for id := range m.Groups {
		e.groupUUIDs[e.uuidOf(id)] = true
	}
	if err := e.prepareUnsupported(); err != nil {
		return nil, err
	}

	textures := []any{}
	e.texIndex = map[string]int{}
	for _, t := range m.Textures {
		if t == nil {
			continue
		}
		obj, err := e.texture(len(textures), t)
		if err != nil {
			return nil, err
		}
		e.texIndex[t.ID] = len(textures)
		textures = append(textures, obj)
	}

	outliner := e.level("", e.rootList())
	// Unsupported elements that found no place (their group was not
	// written) go to the top level; elements without a uuid have no
	// outliner entry at all.
	for _, u := range e.unsup {
		if e.unsupDone[u] {
			continue
		}
		e.unsupDone[u] = true
		e.elements = append(e.elements, u.Element)
		if u.UUID != "" {
			outliner = append(outliner, u.UUID)
		}
	}
	if e.err != nil {
		return nil, e.err
	}

	top := newObject()
	meta := newObject()
	meta.set("format_version", formatVersion)
	if e.entity {
		meta.set("model_format", "modded_entity")
	} else {
		meta.set("model_format", "java_block")
	}
	meta.set("box_uv", e.entity)
	addExtra(meta, m.Meta, metaDerived)
	top.set("meta", meta)
	top.set("name", m.Name)
	res := newObject()
	res.set("width", m.TexW)
	res.set("height", m.TexH)
	top.set("resolution", res)
	top.set("elements", nonNil(e.elements))
	top.set("groups", nonNil(e.groups))
	top.set("outliner", outliner)
	top.set("textures", textures)
	if len(m.Animations) > 0 {
		anims := make([]any, len(m.Animations))
		for i, a := range m.Animations {
			anims[i] = a
		}
		top.set("animations", anims)
	}
	addExtra(top, m.Extra, topKnown)
	return top, nil
}

// rootList returns the top-level nodes: Root, then (defensively) every group
// or cube that cannot be reached from Root, so that nothing is lost.
func (e *encoder) rootList() []string {
	m := e.m
	seen := map[string]bool{}
	var walk func(ids []string)
	walk = func(ids []string) {
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if g := m.Groups[id]; g != nil {
				walk(g.Children)
			}
		}
	}
	walk(m.Root)
	var lost []string
	for id := range m.Groups {
		if !seen[id] {
			lost = append(lost, id)
		}
	}
	for id := range m.Cubes {
		if !seen[id] {
			lost = append(lost, id)
		}
	}
	if len(lost) == 0 {
		return m.Root
	}
	model.SortIDs(lost)
	return append(append([]string(nil), m.Root...), lost...)
}

// level writes the children of one outliner level (parent is the group's
// uuid, "" for the top level) and returns the outliner entries.
func (e *encoder) level(parent string, ids []string) []any {
	out := []any{}
	out = e.placeUnsupported(out, unsupSlot{parent, ""})
	for _, id := range ids {
		node, uuid, ok := e.node(id)
		if !ok {
			continue
		}
		out = append(out, node)
		out = e.placeUnsupported(out, unsupSlot{parent, uuid})
	}
	// Unsupported elements of this level whose neighbour is gone (or that
	// never had one) go to the end.
	for _, u := range e.unsup {
		if !e.unsupDone[u] && u.UUID != "" && e.unsupParent(u) == parent {
			out = e.putUnsupported(out, parent, u)
		}
	}
	return out
}

// node writes a group (with its subtree) or a cube and returns its outliner
// entry and uuid. ok is false for unknown or already written IDs.
func (e *encoder) node(id string) (entry any, uuid string, ok bool) {
	if e.written[id] {
		return nil, "", false
	}
	if g := e.m.Groups[id]; g != nil {
		e.written[id] = true
		uuid = e.uuidOf(id)
		e.groups = append(e.groups, e.group(g, uuid))
		n := newObject()
		n.set("uuid", uuid)
		n.set("isOpen", groupOpen(g))
		n.set("children", e.level(uuid, g.Children))
		return n, uuid, true
	}
	if c := e.m.Cubes[id]; c != nil {
		e.written[id] = true
		uuid = e.uuidOf(id)
		e.elements = append(e.elements, e.cube(c, uuid))
		return uuid, uuid, true
	}
	return nil, "", false
}

// uuidOf returns the uuid written for a group or cube: its UUID, or one
// derived from the model and short ID when it has none.
func (e *encoder) uuidOf(id string) string {
	if u, ok := e.uuidCache[id]; ok {
		return u
	}
	u := ""
	if g := e.m.Groups[id]; g != nil {
		u = g.UUID
	} else if c := e.m.Cubes[id]; c != nil {
		u = c.UUID
	}
	if u == "" {
		u = derivedUUID(e.m.ID, "id", id)
	}
	e.uuidCache[id] = u
	return u
}

// ---- groups and cubes ----

func (e *encoder) group(g *model.Group, uuid string) *jObject {
	e.finite(fmt.Sprintf("group %q", g.Name), g.Origin[:], g.Rotation[:])
	o := newObject()
	o.set("name", g.Name)
	o.set("origin", vec(g.Origin[:]))
	o.set("rotation", vec(g.Rotation[:]))
	o.set("uuid", uuid)
	o.set("export", true)
	o.set("mirror_uv", false)
	o.set("isOpen", true)
	o.set("locked", false)
	o.set("visibility", g.Visible)
	o.set("autouv", 0)
	o.set("color", 0)
	o.set("children", []any{})
	addExtra(o, g.Extra, groupKnown)
	return o
}

// groupOpen is the group's preserved isOpen value (true by default).
func groupOpen(g *model.Group) bool {
	if b, ok := rawBool(g.Extra["isOpen"]); ok {
		return b
	}
	return true
}

func (e *encoder) cube(c *model.Cube, uuid string) *jObject {
	what := fmt.Sprintf("cube %q", c.Name)
	to := c.To()
	e.finite(what, c.From[:], to[:], c.Origin[:], c.Rotation[:], c.UVOffset[:], []float64{c.Inflate})
	o := newObject()
	o.set("name", c.Name)
	o.set("box_uv", e.entity)
	o.set("from", vec(c.From[:]))
	o.set("to", vec(to[:]))
	o.set("autouv", 0)
	o.set("color", 0)
	if c.Inflate != 0 {
		o.set("inflate", c.Inflate)
	}
	if !c.Rotation.IsZero() {
		o.set("rotation", vec(c.Rotation[:]))
	}
	o.set("origin", vec(c.Origin[:]))
	if c.UVOffset != [2]float64{} {
		o.set("uv_offset", vec(c.UVOffset[:]))
	}
	if c.Mirror {
		o.set("mirror_uv", true)
	}
	if !c.Visible {
		o.set("visibility", false)
	}
	var rects map[model.Dir][4]float64
	if e.box {
		rects = model.BoxUVRects(c.Size, c.UVOffset, c.Mirror)
	}
	faces := newObject()
	for _, d := range model.AllDirs {
		f := c.Faces[d]
		if f == nil {
			f = model.NewFace()
		}
		uv := f.UV
		if rects != nil {
			uv = rects[d]
		}
		e.finite(what+" face "+string(d), uv[:])
		fo := newObject()
		fo.set("uv", vec(uv[:]))
		if f.Rotation != 0 {
			fo.set("rotation", f.Rotation)
		}
		if !f.Enabled {
			fo.set("texture", nil)
		} else if i, ok := e.faceTexture(f); ok {
			fo.set("texture", i)
		}
		if f.Cullface != "" {
			fo.set("cullface", f.Cullface)
		}
		if f.TintIndex != -1 {
			fo.set("tint", f.TintIndex)
		}
		addExtra(fo, f.Extra, faceKnown)
		faces.set(string(d), fo)
	}
	o.set("faces", faces)
	o.set("type", "cube")
	o.set("uuid", uuid)
	addExtra(o, c.Extra, elementKnown)
	return o
}

// faceTexture returns the index of the texture an enabled face uses: the
// first texture for entity models, else the face's own texture.
func (e *encoder) faceTexture(f *model.Face) (int, bool) {
	if e.entity {
		return 0, len(e.texIndex) > 0
	}
	if f.Texture == "" {
		return 0, false
	}
	i, ok := e.texIndex[f.Texture]
	return i, ok
}

// finite records an error when a value is NaN or infinite.
func (e *encoder) finite(what string, lists ...[]float64) {
	for _, l := range lists {
		for _, v := range l {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				e.fail("%s has an invalid number (%v)", what, v)
				return
			}
		}
	}
}

// ---- textures ----

func (e *encoder) texture(i int, t *model.Texture) (*jObject, error) {
	uuid := t.UUID
	if uuid == "" {
		uuid = derivedUUID(e.m.ID, "texture", t.ID)
	}
	o := newObject()
	o.set("name", t.Name)
	embedded := !fileBacked(t, e.p, e.file)
	if !embedded {
		rel, err := e.relativePath(t.Path)
		if err != nil {
			return nil, fmt.Errorf("texture %q: %w", t.Name, err)
		}
		o.set("relative_path", rel)
	}
	ns, folder := textureFolder(t.Path)
	o.set("folder", folder)
	o.set("namespace", ns)
	o.set("id", strconv.Itoa(i))
	w, h := t.Width(), t.Height()
	if t.Image == nil {
		w, h = e.m.TexW, e.m.TexH
	}
	o.set("width", w)
	o.set("height", h)
	o.set("uv_width", e.m.TexW)
	o.set("uv_height", e.m.TexH)
	o.set("particle", false)
	o.set("render_mode", "default")
	o.set("visible", true)
	o.set("internal", embedded)
	o.set("saved", true)
	o.set("uuid", uuid)
	if embedded && t.Image != nil {
		data, err := EncodePNG(t.Image)
		if err != nil {
			return nil, fmt.Errorf("texture %q: %w", t.Name, err)
		}
		o.set("source", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data))
	}
	addExtra(o, t.Extra, textureKnown)
	return o, nil
}

// relativePath returns the path of a texture file relative to the folder of
// the .bbmodel, with forward slashes. The texture must be in the workspace.
func (e *encoder) relativePath(rel string) (string, error) {
	abs, err := e.p.Resolve(rel)
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(e.dir, abs)
	if err != nil {
		return "", fmt.Errorf("%s cannot be reached from %s: %w", rel, e.dir, err)
	}
	return filepath.ToSlash(r), nil
}

// textureFolder derives the namespace and folder of a texture from a path of
// the form .../assets/<namespace>/textures/<folder>/<file>.png; both are ""
// for other paths.
func textureFolder(p string) (namespace, folder string) {
	segs := strings.Split(strings.ReplaceAll(p, `\`, "/"), "/")
	n := len(segs)
	if n < 4 || !strings.HasSuffix(strings.ToLower(segs[n-1]), ".png") {
		return "", ""
	}
	for i := n - 4; i >= 0; i-- {
		if segs[i] == "assets" && segs[i+1] != "" && segs[i+2] == "textures" {
			return segs[i+1], strings.Join(segs[i+3:n-1], "/")
		}
	}
	return "", ""
}

// ---- unsupported elements ----

// prepareUnsupported reads the unsupported elements kept by Decode and
// indexes their outliner positions.
func (e *encoder) prepareUnsupported() error {
	e.unsupAt = map[unsupSlot][]*unsupportedElement{}
	e.unsupDone = map[*unsupportedElement]bool{}
	raw := e.m.Extra[keyUnsupported]
	if len(raw) == 0 || isNull(raw) {
		return nil
	}
	var list []*unsupportedElement
	if err := json.Unmarshal(raw, &list); err != nil {
		return fmt.Errorf("unsupported elements: %w", err)
	}
	for _, u := range list {
		if u == nil || len(u.Element) == 0 || isNull(u.Element) {
			continue
		}
		e.unsup = append(e.unsup, u)
		if u.UUID != "" && u.After != nil {
			slot := unsupSlot{e.unsupParent(u), *u.After}
			if slot.parent != u.Parent {
				continue // its group is gone: placed at the end of the top level
			}
			e.unsupAt[slot] = append(e.unsupAt[slot], u)
		}
	}
	return nil
}

// unsupParent is the uuid of the group an unsupported element is written
// in: its own group, or the top level when that group no longer exists.
func (e *encoder) unsupParent(u *unsupportedElement) string {
	if u.Parent != "" && !e.groupUUIDs[u.Parent] {
		return ""
	}
	return u.Parent
}

// placeUnsupported appends the unsupported elements that belong at slot.
func (e *encoder) placeUnsupported(out []any, slot unsupSlot) []any {
	for _, u := range e.unsupAt[slot] {
		if !e.unsupDone[u] {
			out = e.putUnsupported(out, slot.parent, u)
		}
	}
	return out
}

// putUnsupported writes one unsupported element (and the ones that follow
// it) into the outliner and the elements.
func (e *encoder) putUnsupported(out []any, parent string, u *unsupportedElement) []any {
	e.unsupDone[u] = true
	e.elements = append(e.elements, u.Element)
	out = append(out, u.UUID)
	return e.placeUnsupported(out, unsupSlot{parent, u.UUID})
}

// ---- helpers ----

// addExtra adds preserved keys to o in byte order. Keys Tsumiki derives
// (known) and internal keys are skipped; a preserved key that o already has
// replaces the default value in place.
func addExtra(o *jObject, extra map[string]json.RawMessage, known map[string]bool) {
	for _, k := range sortedKeys(extra) {
		if known[k] || strings.HasPrefix(k, internalPrefix) {
			continue
		}
		o.set(k, extra[k])
	}
}

// vec converts numbers to a JSON array.
func vec(v []float64) []any {
	out := make([]any, len(v))
	for i, f := range v {
		out[i] = f
	}
	return out
}

// nonNil returns an empty array instead of nil, so that it is written as [].
func nonNil(a []any) []any {
	if a == nil {
		return []any{}
	}
	return a
}
