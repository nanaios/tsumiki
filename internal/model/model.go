// Package model holds Tsumiki's in-memory model: a tree of groups and cubes
// plus a list of textures. Every other package works on these types.
//
// Coordinates are in pixels (16 = one block) with Y pointing up, exactly as
// Blockbench stores them in a .bbmodel file. All positions (cube from/origin,
// group origin) are absolute model coordinates, not relative to the parent.
package model

import (
	"encoding/json"
	"fmt"
	"image"
	"sort"
	"strconv"
	"strings"
)

// Vec3 is a 3D vector in model units (pixels; 16 = one block). Y is up.
type Vec3 [3]float64

// Add returns a+b.
func (a Vec3) Add(b Vec3) Vec3 { return Vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

// Sub returns a-b.
func (a Vec3) Sub(b Vec3) Vec3 { return Vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

// Scale returns a*s.
func (a Vec3) Scale(s float64) Vec3 { return Vec3{a[0] * s, a[1] * s, a[2] * s} }

// IsZero reports whether all components are zero.
func (a Vec3) IsZero() bool { return a[0] == 0 && a[1] == 0 && a[2] == 0 }

// Kind is the kind of Minecraft model.
type Kind string

const (
	KindEntity Kind = "entity" // Java entity model (ModelPart / LayerDefinition), Box UV
	KindBlock  Kind = "block"  // JSON block model, per-face UV
	KindItem   Kind = "item"   // JSON item model, per-face UV
)

// Valid reports whether k is one of the known kinds.
func (k Kind) Valid() bool { return k == KindEntity || k == KindBlock || k == KindItem }

// UVMode is how a model maps its texture.
type UVMode string

const (
	// UVBox is Minecraft's box UV: each cube has only uv_offset and mirror,
	// and the six face rectangles follow from the cube size (see BoxUVRects).
	UVBox UVMode = "box"
	// UVPerFace gives every face its own UV rectangle, texture, rotation,
	// cullface and tint index (JSON block and item models).
	UVPerFace UVMode = "per_face"
)

// UVModeFor returns the UV mode Tsumiki uses for a kind: Box UV for
// entities, per-face UV for blocks and items.
func UVModeFor(k Kind) UVMode {
	if k == KindEntity {
		return UVBox
	}
	return UVPerFace
}

// Dir is a cube face direction.
type Dir string

const (
	North Dir = "north" // -Z
	East  Dir = "east"  // +X
	South Dir = "south" // +Z
	West  Dir = "west"  // -X
	Up    Dir = "up"    // +Y
	Down  Dir = "down"  // -Y
)

// AllDirs lists the six faces in Blockbench's order.
var AllDirs = [6]Dir{North, East, South, West, Up, Down}

// ParseDir converts a string to a Dir.
func ParseDir(s string) (Dir, bool) {
	for _, d := range AllDirs {
		if string(d) == s {
			return d, true
		}
	}
	return "", false
}

// Normal returns the outward unit normal of a face in model space.
func (d Dir) Normal() Vec3 {
	switch d {
	case North:
		return Vec3{0, 0, -1}
	case South:
		return Vec3{0, 0, 1}
	case East:
		return Vec3{1, 0, 0}
	case West:
		return Vec3{-1, 0, 0}
	case Up:
		return Vec3{0, 1, 0}
	case Down:
		return Vec3{0, -1, 0}
	}
	return Vec3{}
}

// Face is one face of a cube.
type Face struct {
	// UV is [x1, y1, x2, y2] in UV space (units of Model.TexW x Model.TexH).
	// x1 > x2 or y1 > y2 means the image is mirrored on that axis.
	UV [4]float64 `json:"uv"`
	// Texture is the short ID of the texture ("t1"), or "" for none.
	// Entity models are single-texture: every face uses Model.Textures[0]
	// regardless of this field.
	Texture string `json:"texture"`
	// Rotation is the UV rotation in degrees: 0, 90, 180 or 270.
	Rotation int `json:"rotation"`
	// Cullface is "" or a Dir name.
	Cullface string `json:"cullface"`
	// TintIndex is the tint index, or -1 for none.
	TintIndex int `json:"tintindex"`
	// Enabled is false when the face does not exist (not rendered, not exported).
	Enabled bool `json:"enabled"`
	// Extra holds unknown .bbmodel face keys, preserved on save.
	Extra map[string]json.RawMessage `json:"-"`
}

// NewFace returns an enabled face with no texture and an empty UV.
func NewFace() *Face { return &Face{TintIndex: -1, Enabled: true} }

// Clone returns a deep copy of f.
func (f *Face) Clone() *Face {
	if f == nil {
		return nil
	}
	c := *f
	c.Extra = cloneRaw(f.Extra)
	return &c
}

// Cube is a box element.
type Cube struct {
	ID     string `json:"id"`   // short ID, "c12"
	UUID   string `json:"-"`    // .bbmodel uuid
	Name   string `json:"name"` //
	Parent string `json:"parent"`
	// From is the minimum corner; Size is the extent (both before inflate).
	From Vec3 `json:"from"`
	Size Vec3 `json:"size"`
	// Origin is the rotation pivot.
	Origin Vec3 `json:"origin"`
	// Rotation is in degrees, applied in Z-Y-X order (see RotationMatrix).
	Rotation Vec3 `json:"rotation"`
	// Inflate grows the box on every side without changing its UV.
	Inflate float64 `json:"inflate"`
	// Mirror is Box UV mirroring (bbmodel mirror_uv).
	Mirror bool `json:"mirror"`
	// UVOffset is the Box UV texture offset (bbmodel uv_offset, Java texOffs).
	UVOffset [2]float64 `json:"uv_offset"`
	Visible  bool       `json:"visible"`
	// Faces always has six entries. In Box UV models the UVs are derived
	// from UVOffset/Size/Mirror and kept in sync by Model.SyncBoxUV.
	Faces map[Dir]*Face `json:"faces"`
	// Extra holds unknown .bbmodel element keys, preserved on save.
	Extra map[string]json.RawMessage `json:"-"`
}

// To returns From+Size.
func (c *Cube) To() Vec3 { return c.From.Add(c.Size) }

// Center returns the center of the box.
func (c *Cube) Center() Vec3 { return c.From.Add(c.Size.Scale(0.5)) }

// Clone returns a deep copy of c.
func (c *Cube) Clone() *Cube {
	if c == nil {
		return nil
	}
	n := *c
	n.Faces = make(map[Dir]*Face, len(c.Faces))
	for d, f := range c.Faces {
		n.Faces[d] = f.Clone()
	}
	n.Extra = cloneRaw(c.Extra)
	return &n
}

// EnsureFaces makes sure all six faces exist.
func (c *Cube) EnsureFaces() {
	if c.Faces == nil {
		c.Faces = make(map[Dir]*Face, 6)
	}
	for _, d := range AllDirs {
		if c.Faces[d] == nil {
			c.Faces[d] = NewFace()
		}
	}
}

// Group is a folder in the outliner. In entity models it is a ModelPart
// (bone): its rotation turns all of its children around Origin.
type Group struct {
	ID       string   `json:"id"` // short ID, "g3"
	UUID     string   `json:"-"`
	Name     string   `json:"name"`
	Parent   string   `json:"parent"`
	Origin   Vec3     `json:"origin"`   // pivot
	Rotation Vec3     `json:"rotation"` // degrees, Z-Y-X order
	Visible  bool     `json:"visible"`
	Children []string `json:"children"` // ordered child IDs (groups and cubes)
	// Extra holds unknown .bbmodel group keys, preserved on save.
	Extra map[string]json.RawMessage `json:"-"`
}

// Clone returns a deep copy of g.
func (g *Group) Clone() *Group {
	if g == nil {
		return nil
	}
	n := *g
	n.Children = append([]string(nil), g.Children...)
	n.Extra = cloneRaw(g.Extra)
	return &n
}

// PaletteColor is a named color registered for a texture.
type PaletteColor struct {
	Name  string `json:"name"`
	Color string `json:"color"` // "#rrggbb" or "#rrggbbaa" (see FormatColor)
}

// Texture is a PNG texture of a model.
type Texture struct {
	ID   string `json:"id"` // short ID, "t1"
	UUID string `json:"-"`
	Name string `json:"name"`
	// Path is the PNG location relative to the workspace root, with forward
	// slashes, e.g. "src/main/resources/assets/mymod/textures/entity/wolf.png".
	Path string `json:"path"`
	// Image holds the pixels. Images are copy-on-write: never modify an
	// Image that may be shared with another Model (see Model.Clone); copy it
	// with CloneImage first.
	Image   *image.NRGBA   `json:"-"`
	Palette []PaletteColor `json:"palette"`
	// Extra holds unknown .bbmodel texture keys, preserved on save.
	Extra map[string]json.RawMessage `json:"-"`
}

// Width returns the image width in pixels (0 without an image).
func (t *Texture) Width() int {
	if t.Image == nil {
		return 0
	}
	return t.Image.Bounds().Dx()
}

// Height returns the image height in pixels (0 without an image).
func (t *Texture) Height() int {
	if t.Image == nil {
		return 0
	}
	return t.Image.Bounds().Dy()
}

// Clone copies the texture metadata. The Image pointer is shared.
func (t *Texture) Clone() *Texture {
	if t == nil {
		return nil
	}
	n := *t
	n.Palette = append([]PaletteColor(nil), t.Palette...)
	n.Extra = cloneRaw(t.Extra)
	return &n
}

// CloneImage returns a deep copy of img with its origin at (0,0).
func CloneImage(img *image.NRGBA) *image.NRGBA {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		copy(n.Pix[y*n.Stride:y*n.Stride+b.Dx()*4], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):img.PixOffset(b.Min.X, b.Min.Y+y)+b.Dx()*4])
	}
	return n
}

// Model is one .bbmodel file and its textures.
type Model struct {
	// ID is the model ID: the .bbmodel path relative to the workspace's
	// models folder, without extension ("entity/wolf").
	ID     string
	Name   string
	Kind   Kind
	UVMode UVMode
	// TexW and TexH are the UV space size (bbmodel "resolution").
	TexW, TexH int
	// Root lists the top-level children in order.
	Root     []string
	Groups   map[string]*Group
	Cubes    map[string]*Cube
	Textures []*Texture
	// Animations is reserved: kept as raw JSON from the file and written back.
	Animations []json.RawMessage
	// Alloc assigns and remembers short IDs.
	Alloc IDAlloc
	// Meta holds the bbmodel "meta" object as loaded (preserved keys).
	Meta map[string]json.RawMessage
	// Extra holds unknown top-level .bbmodel keys, preserved on save.
	Extra map[string]json.RawMessage
}

// New returns an empty model with defaults for the kind: entity models use
// Box UV and a 64x64 texture space, block and item models use per-face UV
// and 16x16.
func New(id, name string, kind Kind) *Model {
	m := &Model{
		ID:     id,
		Name:   name,
		Kind:   kind,
		UVMode: UVModeFor(kind),
		TexW:   16,
		TexH:   16,
		Groups: map[string]*Group{},
		Cubes:  map[string]*Cube{},
		Alloc:  NewIDAlloc(),
	}
	if kind == KindEntity {
		m.TexW, m.TexH = 64, 64
	}
	return m
}

// Clone returns a deep copy of the model structure. Texture metadata is
// copied but texture images are shared (copy-on-write; see Texture.Image).
func (m *Model) Clone() *Model {
	n := *m
	n.Root = append([]string(nil), m.Root...)
	n.Groups = make(map[string]*Group, len(m.Groups))
	for id, g := range m.Groups {
		n.Groups[id] = g.Clone()
	}
	n.Cubes = make(map[string]*Cube, len(m.Cubes))
	for id, c := range m.Cubes {
		n.Cubes[id] = c.Clone()
	}
	n.Textures = make([]*Texture, len(m.Textures))
	for i, t := range m.Textures {
		n.Textures[i] = t.Clone()
	}
	n.Animations = append([]json.RawMessage(nil), m.Animations...)
	n.Alloc = m.Alloc.Clone()
	n.Meta = cloneRaw(m.Meta)
	n.Extra = cloneRaw(m.Extra)
	return &n
}

// Group returns the group with the given ID, or nil.
func (m *Model) Group(id string) *Group { return m.Groups[id] }

// Cube returns the cube with the given ID, or nil.
func (m *Model) Cube(id string) *Cube { return m.Cubes[id] }

// Texture returns the texture with the given ID, or nil.
func (m *Model) Texture(id string) *Texture {
	for _, t := range m.Textures {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// TextureIndex returns the index of the texture in Textures, or -1.
func (m *Model) TextureIndex(id string) int {
	for i, t := range m.Textures {
		if t.ID == id {
			return i
		}
	}
	return -1
}

// DefaultTexture returns the first texture, or nil.
func (m *Model) DefaultTexture() *Texture {
	if len(m.Textures) == 0 {
		return nil
	}
	return m.Textures[0]
}

// FaceTexture returns the texture a face is drawn with: the model's first
// texture for entity models (single texture), otherwise the face's own
// texture. It returns nil when the face has none.
func (m *Model) FaceTexture(f *Face) *Texture {
	if m.Kind == KindEntity {
		return m.DefaultTexture()
	}
	if f == nil || f.Texture == "" {
		return nil
	}
	return m.Texture(f.Texture)
}

// Exists reports whether id names a group or a cube.
func (m *Model) Exists(id string) bool {
	return m.Groups[id] != nil || m.Cubes[id] != nil
}

// ParentOf returns the parent group ID of a node ("" for the root).
func (m *Model) ParentOf(id string) string {
	if g := m.Groups[id]; g != nil {
		return g.Parent
	}
	if c := m.Cubes[id]; c != nil {
		return c.Parent
	}
	return ""
}

// Children returns the ordered child list of a group, or the root list for
// parent "". The returned slice must not be modified; use SetChildren.
func (m *Model) Children(parent string) []string {
	if parent == "" {
		return m.Root
	}
	if g := m.Groups[parent]; g != nil {
		return g.Children
	}
	return nil
}

// SetChildren replaces the child list of a group (or the root for "").
func (m *Model) SetChildren(parent string, ids []string) {
	if parent == "" {
		m.Root = ids
		return
	}
	if g := m.Groups[parent]; g != nil {
		g.Children = ids
	}
}

func (m *Model) setParent(id, parent string) {
	if g := m.Groups[id]; g != nil {
		g.Parent = parent
	}
	if c := m.Cubes[id]; c != nil {
		c.Parent = parent
	}
}

// Detach removes a node from its parent's child list. The node stays in the
// Groups/Cubes maps.
func (m *Model) Detach(id string) {
	parent := m.ParentOf(id)
	list := m.Children(parent)
	out := make([]string, 0, len(list))
	for _, c := range list {
		if c != id {
			out = append(out, c)
		}
	}
	m.SetChildren(parent, out)
}

// Attach inserts a detached node into parent's child list at index (clamped;
// a negative index appends) and sets its Parent.
func (m *Model) Attach(id, parent string, index int) {
	list := append([]string(nil), m.Children(parent)...)
	if index < 0 || index > len(list) {
		index = len(list)
	}
	list = append(list, "")
	copy(list[index+1:], list[index:])
	list[index] = id
	m.SetChildren(parent, list)
	m.setParent(id, parent)
}

// IndexInParent returns the position of a node in its parent's child list.
func (m *Model) IndexInParent(id string) int {
	for i, c := range m.Children(m.ParentOf(id)) {
		if c == id {
			return i
		}
	}
	return -1
}

// Descendants returns all nodes below a group in pre-order (not including id).
func (m *Model) Descendants(id string) []string {
	var out []string
	var walk func(string)
	walk = func(gid string) {
		g := m.Groups[gid]
		if g == nil {
			return
		}
		for _, c := range g.Children {
			out = append(out, c)
			walk(c)
		}
	}
	walk(id)
	return out
}

// IsAncestor reports whether anc is a (strict) ancestor of id.
func (m *Model) IsAncestor(anc, id string) bool {
	for p := m.ParentOf(id); p != ""; p = m.ParentOf(p) {
		if p == anc {
			return true
		}
	}
	return false
}

// Ancestors returns the group IDs from the node's parent up to the root.
func (m *Model) Ancestors(id string) []string {
	var out []string
	for p := m.ParentOf(id); p != ""; p = m.ParentOf(p) {
		out = append(out, p)
	}
	return out
}

// RemoveNode detaches a node and deletes it and all its descendants.
func (m *Model) RemoveNode(id string) {
	if !m.Exists(id) {
		return
	}
	m.Detach(id)
	for _, d := range m.Descendants(id) {
		delete(m.Groups, d)
		delete(m.Cubes, d)
	}
	delete(m.Groups, id)
	delete(m.Cubes, id)
}

// Walk visits every node in outliner order (pre-order) with its depth
// (0 for top-level nodes). Returning false from fn skips the node's children.
func (m *Model) Walk(fn func(id string, depth int) bool) {
	var walk func(list []string, depth int)
	walk = func(list []string, depth int) {
		for _, id := range list {
			if !fn(id, depth) {
				continue
			}
			if g := m.Groups[id]; g != nil {
				walk(g.Children, depth+1)
			}
		}
	}
	walk(m.Root, 0)
}

// CubeIDs returns all cube IDs in outliner order.
func (m *Model) CubeIDs() []string {
	var out []string
	m.Walk(func(id string, _ int) bool {
		if m.Cubes[id] != nil {
			out = append(out, id)
		}
		return true
	})
	return out
}

// EffectiveVisible reports whether a node and all its ancestors are visible.
func (m *Model) EffectiveVisible(id string) bool {
	if g := m.Groups[id]; g != nil && !g.Visible {
		return false
	}
	if c := m.Cubes[id]; c != nil && !c.Visible {
		return false
	}
	for _, a := range m.Ancestors(id) {
		if g := m.Groups[a]; g != nil && !g.Visible {
			return false
		}
	}
	return true
}

// SyncBoxUV recomputes the face UVs of a cube from its UVOffset, Size and
// Mirror when the model uses Box UV. It does nothing for per-face models.
func (m *Model) SyncBoxUV(c *Cube) {
	if m.UVMode != UVBox || c == nil {
		return
	}
	c.EnsureFaces()
	rects := BoxUVRects(c.Size, c.UVOffset, c.Mirror)
	for _, d := range AllDirs {
		c.Faces[d].UV = rects[d]
	}
}

// SyncAllBoxUV calls SyncBoxUV for every cube.
func (m *Model) SyncAllBoxUV() {
	for _, c := range m.Cubes {
		m.SyncBoxUV(c)
	}
}

// Check verifies the internal consistency of the tree (every child exists,
// has the right parent, appears exactly once, no cycles, every node is
// reachable). It is meant for tests and for validating loaded files.
func (m *Model) Check() error {
	seen := map[string]bool{}
	var walk func(parent string, list []string, depth int) error
	walk = func(parent string, list []string, depth int) error {
		if depth > 1000 {
			return fmt.Errorf("outliner too deep (cycle?)")
		}
		for _, id := range list {
			if seen[id] {
				return fmt.Errorf("node %s appears twice in the outliner", id)
			}
			seen[id] = true
			switch {
			case m.Groups[id] != nil:
				g := m.Groups[id]
				if g.Parent != parent {
					return fmt.Errorf("group %s has parent %q but is listed under %q", id, g.Parent, parent)
				}
				if err := walk(id, g.Children, depth+1); err != nil {
					return err
				}
			case m.Cubes[id] != nil:
				if m.Cubes[id].Parent != parent {
					return fmt.Errorf("cube %s has parent %q but is listed under %q", id, m.Cubes[id].Parent, parent)
				}
			default:
				return fmt.Errorf("unknown node %s under %q", id, parent)
			}
		}
		return nil
	}
	if err := walk("", m.Root, 0); err != nil {
		return err
	}
	for id := range m.Groups {
		if !seen[id] {
			return fmt.Errorf("group %s is not in the outliner", id)
		}
	}
	for id, c := range m.Cubes {
		if !seen[id] {
			return fmt.Errorf("cube %s is not in the outliner", id)
		}
		if len(c.Faces) != 6 {
			return fmt.Errorf("cube %s has %d faces", id, len(c.Faces))
		}
	}
	ids := map[string]bool{}
	for _, t := range m.Textures {
		if ids[t.ID] {
			return fmt.Errorf("texture %s appears twice", t.ID)
		}
		ids[t.ID] = true
	}
	return nil
}

// IDAlloc assigns short IDs ("g1", "c12", "t1") and remembers which bbmodel
// UUID each one belongs to. Numbers are never reused, even after deletion.
type IDAlloc struct {
	// Next maps a prefix ("g", "c", "t") to the next unused number (>= 1).
	Next map[string]int `json:"next"`
	// ByUUID maps a bbmodel uuid to its short ID. Entries are never removed,
	// so a part that comes back keeps its old ID.
	ByUUID map[string]string `json:"ids"`
}

// NewIDAlloc returns an empty allocator.
func NewIDAlloc() IDAlloc {
	return IDAlloc{Next: map[string]int{}, ByUUID: map[string]string{}}
}

// Clone returns a deep copy.
func (a IDAlloc) Clone() IDAlloc {
	n := NewIDAlloc()
	for k, v := range a.Next {
		n.Next[k] = v
	}
	for k, v := range a.ByUUID {
		n.ByUUID[k] = v
	}
	return n
}

// ensure initializes nil maps.
func (a *IDAlloc) ensure() {
	if a.Next == nil {
		a.Next = map[string]int{}
	}
	if a.ByUUID == nil {
		a.ByUUID = map[string]string{}
	}
}

// Assign returns the short ID for uuid, allocating the next number with the
// given prefix if the uuid is new. If the remembered ID has a different
// prefix (the uuid now belongs to another kind of part), a new ID is
// allocated. taken reports IDs already used in the model being built; an ID
// that is taken is not handed out twice.
func (a *IDAlloc) Assign(prefix, uuid string, taken func(id string) bool) string {
	a.ensure()
	if id, ok := a.ByUUID[uuid]; ok && strings.HasPrefix(id, prefix) && isNumber(id[len(prefix):]) && (taken == nil || !taken(id)) {
		a.bump(prefix, id)
		return id
	}
	id := a.alloc(prefix, taken)
	a.ByUUID[uuid] = id
	return id
}

// New allocates a fresh short ID and a fresh random UUID.
func (a *IDAlloc) New(prefix string, taken func(id string) bool) (id, uuid string) {
	a.ensure()
	uuid = NewUUID()
	id = a.alloc(prefix, taken)
	a.ByUUID[uuid] = id
	return id, uuid
}

func (a *IDAlloc) alloc(prefix string, taken func(id string) bool) string {
	n := a.Next[prefix]
	if n < 1 {
		n = 1
	}
	for {
		id := prefix + strconv.Itoa(n)
		n++
		if taken != nil && taken(id) {
			continue
		}
		if a.usedByOther(id) {
			continue
		}
		a.Next[prefix] = n
		return id
	}
}

// usedByOther reports whether id is remembered for some uuid.
func (a *IDAlloc) usedByOther(id string) bool {
	for _, v := range a.ByUUID {
		if v == id {
			return true
		}
	}
	return false
}

// bump makes sure Next[prefix] is above the number in id.
func (a *IDAlloc) bump(prefix, id string) {
	n, err := strconv.Atoi(id[len(prefix):])
	if err != nil {
		return
	}
	if a.Next[prefix] <= n {
		a.Next[prefix] = n + 1
	}
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Taken returns a function reporting whether an ID is used by a group, cube
// or texture of m. Use it with IDAlloc.Assign and IDAlloc.New.
func (m *Model) Taken() func(id string) bool {
	return func(id string) bool {
		if m.Groups[id] != nil || m.Cubes[id] != nil {
			return true
		}
		return m.Texture(id) != nil
	}
}

// NewGroupID allocates a short ID and UUID for a new group.
func (m *Model) NewGroupID() (id, uuid string) { return m.Alloc.New("g", m.Taken()) }

// NewCubeID allocates a short ID and UUID for a new cube.
func (m *Model) NewCubeID() (id, uuid string) { return m.Alloc.New("c", m.Taken()) }

// NewTextureID allocates a short ID and UUID for a new texture.
func (m *Model) NewTextureID() (id, uuid string) { return m.Alloc.New("t", m.Taken()) }

// SortIDs sorts short IDs by prefix and then numerically ("c2" < "c10").
func SortIDs(ids []string) {
	sort.Slice(ids, func(i, j int) bool { return LessID(ids[i], ids[j]) })
}

// LessID orders short IDs by prefix and then numerically.
func LessID(a, b string) bool {
	pa, na := splitID(a)
	pb, nb := splitID(b)
	if pa != pb {
		return pa < pb
	}
	if na != nb {
		return na < nb
	}
	return a < b
}

func splitID(id string) (string, int) {
	i := 0
	for i < len(id) && (id[i] < '0' || id[i] > '9') {
		i++
	}
	n, _ := strconv.Atoi(id[i:])
	return id[:i], n
}

func cloneRaw(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return nil
	}
	n := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		n[k] = append(json.RawMessage(nil), v...)
	}
	return n
}
