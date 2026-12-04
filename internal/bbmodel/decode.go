package bbmodel

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Keys of Extra maps that start with internalPrefix are Tsumiki's own
// bookkeeping: they are never read from nor written to a .bbmodel file.
const (
	internalPrefix = "_tsumiki_"
	// keyUnsupported (Model.Extra) holds the elements Tsumiki cannot edit
	// (meshes, locators, ...) with their outliner positions, so that they are
	// written back unchanged.
	keyUnsupported = "_tsumiki_unsupported_elements"
	// keyUnloaded (Texture.Extra) marks a texture whose pixels could not be
	// read: it got a blank image, which is only written to its PNG once
	// something has been painted on it.
	keyUnloaded = "_tsumiki_unloaded"
)

// maxOutlinerDepth limits group nesting; deeper groups are flattened into
// their parent (model.Check rejects trees deeper than 1000).
const maxOutlinerDepth = 256

// maxWarnings limits the warnings returned by Load and Decode.
const maxWarnings = 40

// Keys that Tsumiki reads into model fields or derives when writing. All
// other keys are preserved in the Extra maps.
var (
	topKnown     = keySet("meta", "name", "resolution", "elements", "groups", "outliner", "textures", "animations")
	elementKnown = keySet("name", "box_uv", "from", "to", "size", "autouv", "origin", "rotation", "inflate", "uv_offset", "mirror_uv", "visibility", "faces", "type", "uuid")
	groupKnown   = keySet("name", "origin", "rotation", "uuid", "visibility", "autouv", "children")
	faceKnown    = keySet("uv", "texture", "rotation", "cullface", "tint", "tintindex")
	textureKnown = keySet("name", "relative_path", "path", "source", "folder", "namespace", "id", "width", "height", "uv_width", "uv_height", "internal", "saved", "uuid")
	// outlinerNodeKeys are the keys of a format 5.0 outliner group node; a
	// node with any other key carries inline group data (format 4.x).
	outlinerNodeKeys = keySet("uuid", "isOpen", "children")
)

// Preserved keys that Encode writes with a default value when the Extra map
// does not have them (compact JSON). A loaded value equal to the default is
// not kept, so a file that lacks the key and one that has the default load
// the same.
var (
	elementDefaults = map[string]string{"color": "0"}
	groupDefaults   = map[string]string{"export": "true", "mirror_uv": "false", "isOpen": "true", "locked": "false", "color": "0"}
	textureDefaults = map[string]string{"particle": "false", "render_mode": `"default"`, "visible": "true"}
)

func keySet(keys ...string) map[string]bool {
	s := make(map[string]bool, len(keys))
	for _, k := range keys {
		s[k] = true
	}
	return s
}

// unsupportedElement is an element of a type Tsumiki does not edit, kept
// in Model.Extra[keyUnsupported] (a JSON array of these).
type unsupportedElement struct {
	// Element is the element's JSON as read.
	Element json.RawMessage `json:"element"`
	// UUID is the element's uuid; "" when it has none (then it has no
	// outliner position either).
	UUID string `json:"uuid,omitempty"`
	// Parent is the uuid of the group that contains it ("" = top level).
	Parent string `json:"parent,omitempty"`
	// After is the uuid of the outliner node right before it ("" = first
	// child); nil appends it at the end of its parent.
	After *string `json:"after,omitempty"`
}

// warnings collects load warnings, up to maxWarnings.
type warnings struct {
	list    []string
	dropped int
}

func (w *warnings) add(format string, args ...any) {
	if len(w.list) >= maxWarnings {
		w.dropped++
		return
	}
	w.list = append(w.list, fmt.Sprintf(format, args...))
}

func (w *warnings) result() []string {
	out := append([]string(nil), w.list...)
	if w.dropped > 0 {
		out = append(out, fmt.Sprintf("... and %d more warnings", w.dropped))
	}
	return out
}

// decoder holds the state of one Decode call.
type decoder struct {
	o    LoadOptions
	m    *model.Model
	w    warnings
	dir  string // folder of the .bbmodel file ("" when unknown)
	side *Side

	owners map[string]bool // uuids already used by a texture, group or element

	texByIndex []*model.Texture // aligned with the file's textures array
	texByUUID  map[string]*model.Texture
	texByID    map[string]*model.Texture // by the texture's "id" field

	groupData  map[string]map[string]json.RawMessage // groups array, by uuid
	groupOrder []string
	groupDone  map[string]bool // group uuids placed in the tree

	cubes     map[string]*model.Cube // parsed cubes by uuid (ID set when placed)
	cubeOrder []string
	cubeDone  map[string]bool

	unsup      map[string]*unsupportedElement
	unsupOrder []*unsupportedElement // elements array order
	unsupDone  map[*unsupportedElement]bool
	unsupList  []*unsupportedElement // outliner order, then the rest

	groupNodes int // outliner group nodes seen (for derived uuids)

	// counters for warnings that would repeat per element or face
	missingUUIDs  int
	badTexRefs    int
	badRotations  int
	badCullfaces  int
	badNumbers    int
	flippedCubes  int
	rotatedCubes  int
	orphanCubes   int
	danglingRefs  int
	duplicateRefs int
	tooDeep       bool
	perFaceEntity bool
}

// Load reads a .bbmodel file, its textures and its side file. It returns
// warnings for recoverable problems (missing texture file, unknown element
// type skipped, ...).
func Load(o LoadOptions) (*model.Model, []string, error) {
	data, err := os.ReadFile(o.File)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, model.Errf(model.CodeNotFound, "model file %s does not exist", displayPath(o.Paths, o.File))
		}
		return nil, nil, fmt.Errorf("read %s: %w", displayPath(o.Paths, o.File), err)
	}
	return Decode(data, o)
}

// Decode parses .bbmodel data. Textures are read from disk through o.Paths
// (relative_path is resolved against the directory of o.File); the side
// file is read when o.SideFile is set.
func Decode(data []byte, o LoadOptions) (*model.Model, []string, error) {
	d := &decoder{
		o:         o,
		owners:    map[string]bool{},
		texByUUID: map[string]*model.Texture{},
		texByID:   map[string]*model.Texture{},
		groupData: map[string]map[string]json.RawMessage{},
		groupDone: map[string]bool{},
		cubes:     map[string]*model.Cube{},
		cubeDone:  map[string]bool{},
		unsup:     map[string]*unsupportedElement{},
		unsupDone: map[*unsupportedElement]bool{},
	}
	if o.File != "" {
		d.dir = filepath.Dir(o.File)
	}
	m, err := d.decode(bytes.TrimPrefix(data, utf8BOM))
	if err != nil {
		return nil, nil, err
	}
	return m, d.w.result(), nil
}

func (d *decoder) decode(data []byte) (*model.Model, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("parse %s: %w", displayPath(d.o.Paths, d.o.File), err)
	}
	if top == nil {
		return nil, fmt.Errorf("parse %s: not a JSON object", displayPath(d.o.Paths, d.o.File))
	}

	d.readSide()
	meta := map[string]json.RawMessage{}
	if raw, ok := top["meta"]; ok && !isNull(raw) {
		if err := json.Unmarshal(raw, &meta); err != nil || meta == nil {
			d.w.add("meta is not an object; ignored")
			meta = map[string]json.RawMessage{}
		}
	}
	kind := detectKind(d.side, meta, d.o.ID)

	name, _ := rawString(top["name"])
	if strings.TrimSpace(name) == "" {
		name = path.Base("/" + d.o.ID)
		if name == "/" || name == "." {
			name = "model"
		}
	}
	m := model.New(d.o.ID, name, kind)
	d.m = m
	if d.side != nil {
		m.Alloc = d.side.Alloc.Clone()
	}
	m.TexW, m.TexH = 16, 16
	if raw, ok := top["resolution"]; ok {
		var res map[string]json.RawMessage
		_ = json.Unmarshal(raw, &res)
		if w, ok := rawNumber(res["width"]); ok && w >= 1 {
			m.TexW = int(math.Round(w))
		}
		if h, ok := rawNumber(res["height"]); ok && h >= 1 {
			m.TexH = int(math.Round(h))
		}
	}
	for k, v := range meta {
		if strings.HasPrefix(k, internalPrefix) {
			continue
		}
		if m.Meta == nil {
			m.Meta = map[string]json.RawMessage{}
		}
		m.Meta[k] = compactRaw(v)
	}
	m.Extra = extras(top, topKnown, nil)
	if raw, ok := top["animations"]; ok && !isNull(raw) {
		var anims []json.RawMessage
		if err := json.Unmarshal(raw, &anims); err != nil {
			d.w.add("animations is not an array; dropped")
		} else {
			for i, a := range anims {
				anims[i] = compactRaw(a)
			}
			m.Animations = anims
		}
	}
	if kind == model.KindEntity {
		if b, ok := rawBool(meta["box_uv"]); ok && !b {
			d.perFaceEntity = true
		}
	}

	d.readTextures(top["textures"])
	d.readGroups(top["groups"])
	d.readElements(top["elements"])
	d.buildTree(top["outliner"])
	d.finish()

	if err := m.Check(); err != nil {
		return nil, fmt.Errorf("load %s: inconsistent model after repair: %w", displayPath(d.o.Paths, d.o.File), err)
	}
	return m, nil
}

// readSide reads the side file, if any. A broken side file is ignored with
// a warning (short IDs are then assigned afresh).
func (d *decoder) readSide() {
	if d.o.SideFile == "" {
		return
	}
	s, err := ReadSide(d.o.SideFile)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			d.w.add("side file %s cannot be read (%v); short IDs were assigned afresh", displayPath(d.o.Paths, d.o.SideFile), err)
		}
		return
	}
	if s.Version > SideVersion {
		d.w.add("side file %s has version %d (this Tsumiki knows %d); reading it anyway", displayPath(d.o.Paths, d.o.SideFile), s.Version, SideVersion)
	}
	d.side = s
}

// detectKind: the side file's kind, else Modded Entity → entity, else the
// ID prefix (block/... or item/...), else block.
func detectKind(side *Side, meta map[string]json.RawMessage, id string) model.Kind {
	if side != nil && side.Kind.Valid() {
		return side.Kind
	}
	if f, _ := rawString(meta["model_format"]); f == "modded_entity" {
		return model.KindEntity
	}
	if k, ok := model.KindFromID(id); ok && (k == model.KindBlock || k == model.KindItem) {
		return k
	}
	return model.KindBlock
}

// claimUUID returns a uuid for a part: the given one when it is unused, else
// a derived one (stable for the same file) and a warning.
func (d *decoder) claimUUID(uuid, what string, parts ...string) string {
	if uuid == "" {
		d.missingUUIDs++
		uuid = derivedUUID(append([]string{d.o.ID, "missing", what}, parts...)...)
	}
	if d.owners[uuid] {
		d.w.add("%s uses the uuid %s of another part; it was given a new uuid", what, uuid)
		uuid = derivedUUID(append([]string{d.o.ID, "duplicate", what, uuid}, parts...)...)
		for d.owners[uuid] {
			uuid = derivedUUID(d.o.ID, "duplicate", uuid)
		}
	}
	d.owners[uuid] = true
	return uuid
}

// derivedUUID returns a version-5-style uuid derived from the parts, for
// parts that have no usable uuid. It is the same every time the same file is
// read, so short IDs stay stable even before the file is saved again.
func derivedUUID(parts ...string) string {
	h := sha1.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	b := h.Sum(nil)[:16]
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ---- textures ----

func (d *decoder) readTextures(raw json.RawMessage) {
	if raw == nil || isNull(raw) {
		return
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		d.w.add("textures is not an array; ignored")
		return
	}
	for i, r := range list {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil || obj == nil {
			d.w.add("textures[%d] is not an object; skipped", i)
			d.texByIndex = append(d.texByIndex, nil)
			continue
		}
		t := &model.Texture{}
		t.Name, _ = rawString(obj["name"])
		if strings.TrimSpace(t.Name) == "" {
			t.Name = textureNameFrom(obj)
		}
		uuid, _ := rawString(obj["uuid"])
		t.UUID = d.claimUUID(uuid, fmt.Sprintf("texture %q", t.Name), "texture", strconv.Itoa(i))
		t.ID = d.m.Alloc.Assign("t", t.UUID, d.m.Taken())
		t.Extra = extras(obj, textureKnown, textureDefaults)
		d.loadPixels(t, obj)
		if d.side != nil {
			if pal := d.side.Palettes[t.UUID]; len(pal) > 0 {
				t.Palette = append([]model.PaletteColor(nil), pal...)
			}
		}
		d.m.Textures = append(d.m.Textures, t)
		d.texByIndex = append(d.texByIndex, t)
		d.texByUUID[t.UUID] = t
		if id, ok := rawString(obj["id"]); ok && id != "" {
			if _, dup := d.texByID[id]; !dup {
				d.texByID[id] = t
			}
		}
	}
}

// textureNameFrom names a texture without a name after its file.
func textureNameFrom(obj map[string]json.RawMessage) string {
	for _, k := range []string{"relative_path", "path"} {
		if p, _ := rawString(obj[k]); p != "" {
			base := path.Base(strings.ReplaceAll(p, `\`, "/"))
			if base != "" && base != "." && base != "/" {
				return base
			}
		}
	}
	return "texture"
}

// loadPixels finds the texture's image: relative_path (resolved against the
// .bbmodel folder), then path, then the source data URL. Paths outside the
// workspace are ignored with a warning. Texture.Path becomes the file the
// pixels came from, else the first usable location in the workspace, else a
// new location (LoadOptions.TexturePath, or next to the .bbmodel).
func (d *decoder) loadPixels(t *model.Texture, obj map[string]json.RawMessage) {
	var img *image.NRGBA
	var where string     // workspace-relative path the pixels came from
	var candidate string // first usable workspace-relative location
	var missing []string // locations that do not exist
	if d.o.Paths == nil && (hasString(obj["relative_path"]) || hasString(obj["path"])) {
		d.w.add("texture %q: no workspace to read files from; file paths ignored", t.Name)
	}
	for _, key := range []string{"relative_path", "path"} {
		p, _ := rawString(obj[key])
		if p == "" || d.o.Paths == nil {
			continue
		}
		rel, ok := d.textureLocation(t, key, p)
		if !ok {
			continue
		}
		if candidate == "" {
			candidate = rel
		}
		im, err := d.readTextureFile(rel)
		if err == nil {
			img, where = im, rel
			break
		}
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, rel)
		} else {
			d.w.add("texture %q: cannot read %s: %v", t.Name, rel, err)
		}
	}
	embedded := false
	if img == nil {
		if src, _ := rawString(obj["source"]); src != "" {
			if im, err := decodeSource(src); err != nil {
				d.w.add("texture %q: embedded image: %v", t.Name, err)
			} else {
				img, embedded = im, true
			}
		}
	}

	switch {
	case where != "":
		t.Path = where
	case candidate != "":
		t.Path = candidate
	default:
		t.Path = d.newTexturePath(t.Name)
	}
	if t.Path != "" && d.pathUsed(t.Path) {
		old := t.Path
		t.Path = d.newTexturePath(t.Name)
		d.w.add("texture %q: %s is also used by another texture; it will be saved to %s", t.Name, old, t.Path)
	}

	switch {
	case img != nil && embedded && where == "":
		if len(missing) > 0 {
			d.w.add("texture %q: %s not found; using the embedded image, which will be saved there", t.Name, strings.Join(missing, ", "))
		} else {
			d.w.add("texture %q: embedded image will be saved to %s", t.Name, t.Path)
		}
	case img == nil:
		w, h := d.blankSize(obj)
		img = image.NewNRGBA(image.Rect(0, 0, w, h))
		if t.Extra == nil {
			t.Extra = map[string]json.RawMessage{}
		}
		t.Extra[keyUnloaded] = json.RawMessage("true")
		why := "no image data"
		if len(missing) > 0 {
			why = strings.Join(missing, ", ") + " not found"
		}
		d.w.add("texture %q: %s; using a blank %dx%d image (its file is only written once you paint on it)", t.Name, why, w, h)
	}
	t.Image = img
}

// textureLocation turns a relative_path or path value into a
// workspace-relative path. Paths outside the workspace are ignored with a
// warning.
func (d *decoder) textureLocation(t *model.Texture, key, p string) (string, bool) {
	slashed := strings.ReplaceAll(p, `\`, "/")
	var abs string
	switch {
	case filepath.IsAbs(filepath.FromSlash(slashed)):
		abs = filepath.Clean(filepath.FromSlash(slashed))
	case windowsAbs(slashed):
		// A Windows path in a file read on another system.
		d.w.add("texture %q: %s %q is outside the workspace; ignored", t.Name, key, p)
		return "", false
	case d.dir == "":
		d.w.add("texture %q: %s %q cannot be resolved without the model file's location; ignored", t.Name, key, p)
		return "", false
	default:
		abs = filepath.Join(d.dir, filepath.FromSlash(slashed))
	}
	rel, err := d.o.Paths.Rel(abs)
	if err != nil {
		d.w.add("texture %q: %s %q is outside the workspace; ignored", t.Name, key, p)
		return "", false
	}
	return rel, true
}

// windowsAbs reports whether p looks like a Windows absolute path ("C:/x",
// "//server/share").
func windowsAbs(p string) bool {
	if strings.HasPrefix(p, "//") {
		return true
	}
	return len(p) >= 2 && p[1] == ':' && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

// readTextureFile reads a PNG at a workspace-relative path. Resolve also
// rejects symlinks that lead outside the workspace.
func (d *decoder) readTextureFile(rel string) (*image.NRGBA, error) {
	abs, err := d.o.Paths.Resolve(rel)
	if err != nil {
		return nil, err
	}
	return readPNGFile(abs)
}

// decodeSource decodes a texture's embedded data URL (PNG only).
func decodeSource(src string) (*image.NRGBA, error) {
	data, mediaType, err := decodeDataURL(src)
	if err != nil {
		return nil, err
	}
	if mediaType != "" && mediaType != "image/png" {
		return nil, fmt.Errorf("%s images are not supported (PNG only)", mediaType)
	}
	return DecodePNG(data)
}

// blankSize is the size of the image given to a texture without pixels:
// its width/height, else its uv_width/uv_height, else the model's UV space.
func (d *decoder) blankSize(obj map[string]json.RawMessage) (int, int) {
	valid := func(v float64, ok bool) bool { return ok && v >= 1 && v <= maxTextureSide }
	for _, keys := range [][2]string{{"width", "height"}, {"uv_width", "uv_height"}} {
		w, okW := rawNumber(obj[keys[0]])
		h, okH := rawNumber(obj[keys[1]])
		if valid(w, okW) && valid(h, okH) {
			return int(math.Round(w)), int(math.Round(h))
		}
	}
	w, h := d.m.TexW, d.m.TexH
	if w < 1 || w > maxTextureSide {
		w = 16
	}
	if h < 1 || h > maxTextureSide {
		h = 16
	}
	return w, h
}

// newTexturePath picks a workspace-relative PNG path for a texture that has
// no usable file: LoadOptions.TexturePath (or a file next to the .bbmodel),
// with "_2", "_3", ... appended while the path is used by another texture
// of the model or by an existing file.
func (d *decoder) newTexturePath(name string) string {
	base := resourceName(name)
	pick := func(n string) string {
		if d.o.TexturePath != nil {
			return d.o.TexturePath(d.m, n)
		}
		if d.dir == "" || d.o.Paths == nil {
			return ""
		}
		rel, err := d.o.Paths.Rel(filepath.Join(d.dir, n+".png"))
		if err != nil {
			return ""
		}
		return rel
	}
	first := pick(base)
	for i := 1; i <= 1000; i++ {
		n := base
		if i > 1 {
			n = base + "_" + strconv.Itoa(i)
		}
		p := pick(n)
		if p == "" {
			return first
		}
		if !d.pathUsed(p) && !d.fileExists(p) {
			return p
		}
	}
	return first
}

// pathUsed reports whether a texture already loaded has the path.
func (d *decoder) pathUsed(p string) bool {
	for _, t := range d.m.Textures {
		if samePath(t.Path, p) {
			return true
		}
	}
	return false
}

func (d *decoder) fileExists(rel string) bool {
	if d.o.Paths == nil {
		return false
	}
	abs, err := d.o.Paths.Resolve(rel)
	if err != nil {
		return false
	}
	_, err = os.Stat(abs)
	return err == nil
}

// samePath compares workspace-relative paths (case-insensitively on Windows).
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// resourceName turns a texture name into a file name stem: ".png" removed,
// lowercase, characters outside a-z 0-9 _ - . replaced by "_".
func resourceName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.TrimSuffix(n, ".png")
	var b strings.Builder
	for _, r := range n {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	n = strings.Trim(b.String(), ".")
	if n == "" {
		return "texture"
	}
	return n
}

// ---- groups and elements ----

func (d *decoder) readGroups(raw json.RawMessage) {
	if raw == nil || isNull(raw) {
		return
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		d.w.add("groups is not an array; ignored")
		return
	}
	for i, r := range list {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil || obj == nil {
			d.w.add("groups[%d] is not an object; skipped", i)
			continue
		}
		name, _ := rawString(obj["name"])
		uuid, _ := rawString(obj["uuid"])
		uuid = d.claimUUID(uuid, fmt.Sprintf("group %q", name), "group", strconv.Itoa(i))
		d.groupData[uuid] = obj
		d.groupOrder = append(d.groupOrder, uuid)
	}
}

func (d *decoder) readElements(raw json.RawMessage) {
	if raw == nil || isNull(raw) {
		return
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		d.w.add("elements is not an array; ignored")
		return
	}
	for i, r := range list {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil || obj == nil {
			d.w.add("elements[%d] is not an object; skipped", i)
			continue
		}
		name, _ := rawString(obj["name"])
		typ, _ := rawString(obj["type"])
		uuid, _ := rawString(obj["uuid"])
		if typ != "" && typ != "cube" {
			u := &unsupportedElement{Element: append(json.RawMessage(nil), r...)}
			if uuid != "" && !d.owners[uuid] {
				d.owners[uuid] = true
				u.UUID = uuid
				d.unsup[uuid] = u
			}
			d.unsupOrder = append(d.unsupOrder, u)
			label := typ
			if name != "" {
				label = fmt.Sprintf("%q (%s)", name, typ)
			}
			d.w.add("element %s is not supported by Tsumiki; it is kept in the file but cannot be edited", label)
			continue
		}
		uuid = d.claimUUID(uuid, fmt.Sprintf("element %q", name), "element", strconv.Itoa(i))
		d.cubes[uuid] = d.parseCube(obj, uuid)
		d.cubeOrder = append(d.cubeOrder, uuid)
	}
}

// parseCube reads a cube element. Its ID and parent are set when it is
// placed in the tree.
func (d *decoder) parseCube(obj map[string]json.RawMessage, uuid string) *model.Cube {
	c := &model.Cube{UUID: uuid, Visible: true}
	c.Name, _ = rawString(obj["name"])
	if strings.TrimSpace(c.Name) == "" {
		c.Name = "cube"
	}
	from := d.vec3(obj["from"], model.Vec3{})
	to := from
	if raw, ok := obj["to"]; ok && !isNull(raw) {
		to = d.vec3(raw, from)
	} else if raw, ok := obj["size"]; ok && !isNull(raw) {
		to = from.Add(d.vec3(raw, model.Vec3{}))
	}
	flipped := false
	for k := 0; k < 3; k++ {
		if to[k] < from[k] {
			from[k], to[k] = to[k], from[k]
			flipped = true
		}
	}
	if flipped {
		d.flippedCubes++
	}
	c.From = from
	for k := 0; k < 3; k++ {
		c.Size[k] = sizeFor(from[k], to[k])
	}
	c.Origin = d.vec3(obj["origin"], model.Vec3{})
	c.Rotation = d.vec3(obj["rotation"], model.Vec3{})
	if !c.Rotation.IsZero() && d.m.Kind == model.KindEntity {
		d.rotatedCubes++
	}
	c.Inflate = d.number(obj["inflate"], 0)
	uvo := d.floats(obj["uv_offset"], 2, []float64{0, 0})
	c.UVOffset = [2]float64{uvo[0], uvo[1]}
	c.Mirror, _ = rawBool(obj["mirror_uv"])
	if v, ok := rawBool(obj["visibility"]); ok {
		c.Visible = v
	}
	if d.m.Kind == model.KindEntity {
		if b, ok := rawBool(obj["box_uv"]); ok && !b {
			d.perFaceEntity = true
		}
	}
	d.parseFaces(c, obj["faces"])
	c.Extra = extras(obj, elementKnown, elementDefaults)
	return c
}

// sizeFor returns to-from, adjusted by a few ulps when needed so that
// from+size gives back exactly to (the file stores "to"; saving writes
// from+size).
func sizeFor(from, to float64) float64 {
	s := to - from
	for i := 0; i < 4 && from+s != to; i++ {
		if from+s < to {
			s = math.Nextafter(s, math.Inf(1))
		} else {
			s = math.Nextafter(s, math.Inf(-1))
		}
	}
	if from+s != to || s < 0 {
		return math.Max(to-from, 0)
	}
	return s
}

func (d *decoder) parseFaces(c *model.Cube, raw json.RawMessage) {
	var faces map[string]json.RawMessage
	if raw != nil && !isNull(raw) {
		if err := json.Unmarshal(raw, &faces); err != nil {
			d.badNumbers++
		}
	}
	c.Faces = make(map[model.Dir]*model.Face, 6)
	for _, dir := range model.AllDirs {
		f := model.NewFace()
		c.Faces[dir] = f
		fr, ok := faces[string(dir)]
		if !ok {
			continue
		}
		if isNull(fr) {
			f.Enabled = false
			continue
		}
		var fo map[string]json.RawMessage
		if err := json.Unmarshal(fr, &fo); err != nil || fo == nil {
			d.badNumbers++
			continue
		}
		uv := d.floats(fo["uv"], 4, []float64{0, 0, 0, 0})
		f.UV = [4]float64{uv[0], uv[1], uv[2], uv[3]}
		d.faceTexture(f, fo)
		if r, ok := rawNumber(fo["rotation"]); ok {
			steps := math.Round(r / 90)
			if steps*90 != r {
				d.badRotations++
			}
			f.Rotation = ((int(math.Mod(steps, 4))%4 + 4) % 4) * 90
		}
		if cf, ok := rawString(fo["cullface"]); ok && cf != "" {
			if dd, ok := model.ParseDir(cf); ok {
				f.Cullface = string(dd)
			} else {
				d.badCullfaces++
			}
		}
		if v, ok := rawNumber(fo["tint"]); ok {
			f.TintIndex = int(math.Round(v))
		} else if v, ok := rawNumber(fo["tintindex"]); ok {
			f.TintIndex = int(math.Round(v))
		}
		if f.TintIndex < -1 {
			f.TintIndex = -1
		}
		f.Extra = extras(fo, faceKnown, nil)
	}
}

// faceTexture reads a face's "texture": an index into textures, a texture
// uuid (or id), null for a disabled face, false or absent for no texture.
func (d *decoder) faceTexture(f *model.Face, fo map[string]json.RawMessage) {
	raw, ok := fo["texture"]
	if !ok {
		return
	}
	if isNull(raw) {
		f.Enabled = false
		return
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		d.badTex()
		return
	}
	switch x := v.(type) {
	case float64:
		i := int(x)
		if float64(i) == x && i >= 0 && i < len(d.texByIndex) && d.texByIndex[i] != nil {
			f.Texture = d.texByIndex[i].ID
			return
		}
		d.badTex()
	case string:
		if t := d.texByUUID[x]; t != nil {
			f.Texture = t.ID
			return
		}
		if t := d.texByID[strings.TrimPrefix(x, "#")]; t != nil {
			f.Texture = t.ID
			return
		}
		d.badTex()
	case bool:
		if x {
			d.badTex()
		}
	default:
		d.badTex()
	}
}

func (d *decoder) badTex() {
	if d.m.Kind != model.KindEntity { // entity faces always use the first texture
		d.badTexRefs++
	}
}

// ---- outliner ----

// level is the list being built for one parent while walking the outliner.
type level struct {
	parentID   string // short ID of the parent group ("" = top level)
	parentUUID string
	children   []string
	prevUUID   string // uuid of the last node added (for unsupported positions)
}

func (d *decoder) buildTree(raw json.RawMessage) {
	root := &level{}
	if raw != nil && !isNull(raw) {
		var nodes []json.RawMessage
		if err := json.Unmarshal(raw, &nodes); err != nil {
			d.w.add("outliner is not an array; all parts were put at the top level")
		} else {
			d.walk(nodes, root, 0)
		}
	}
	// Groups and cubes that the outliner does not reference go to the top
	// level, so that nothing is lost.
	for _, uuid := range d.groupOrder {
		if !d.groupDone[uuid] {
			g := d.newGroup(uuid, d.groupData[uuid], root)
			d.w.add("group %q is not in the outliner; added at the top level", g.Name)
		}
	}
	for _, uuid := range d.cubeOrder {
		if !d.cubeDone[uuid] {
			d.placeCube(uuid, root)
			d.orphanCubes++
		}
	}
	for _, u := range d.unsupOrder {
		if !d.unsupDone[u] {
			d.unsupDone[u] = true
			d.unsupList = append(d.unsupList, u) // After nil: appended at the end
		}
	}
	d.m.Root = root.children
}

func (d *decoder) walk(nodes []json.RawMessage, lv *level, depth int) {
	for _, raw := range nodes {
		switch firstByte(raw) {
		case '"':
			var uuid string
			_ = json.Unmarshal(raw, &uuid)
			d.placeRef(uuid, lv, depth)
		case '{':
			var node map[string]json.RawMessage
			if err := json.Unmarshal(raw, &node); err != nil {
				d.danglingRefs++
				continue
			}
			d.placeGroupNode(node, lv, depth)
		default:
			d.danglingRefs++
		}
	}
}

// placeRef places an element reference (a uuid string).
func (d *decoder) placeRef(uuid string, lv *level, depth int) {
	switch {
	case d.cubes[uuid] != nil:
		if d.cubeDone[uuid] {
			d.duplicateRefs++
			return
		}
		d.placeCube(uuid, lv)
	case d.unsup[uuid] != nil:
		u := d.unsup[uuid]
		if d.unsupDone[u] {
			d.duplicateRefs++
			return
		}
		d.unsupDone[u] = true
		after := lv.prevUUID
		u.Parent, u.After = lv.parentUUID, &after
		d.unsupList = append(d.unsupList, u)
		lv.prevUUID = uuid
	case d.groupData[uuid] != nil:
		// A group referenced like an element: a group without children.
		d.placeGroupNode(map[string]json.RawMessage{"uuid": json.RawMessage(strconv.Quote(uuid))}, lv, depth)
	default:
		d.danglingRefs++
	}
}

func (d *decoder) placeCube(uuid string, lv *level) {
	c := d.cubes[uuid]
	d.cubeDone[uuid] = true
	c.ID = d.m.Alloc.Assign("c", uuid, d.m.Taken())
	c.Parent = lv.parentID
	d.m.Cubes[c.ID] = c
	lv.children = append(lv.children, c.ID)
	lv.prevUUID = uuid
}

// placeGroupNode places an outliner group node: format 5.0 nodes reference
// the groups array by uuid; format 4.x nodes carry the group data inline
// (inline values override the groups array).
func (d *decoder) placeGroupNode(node map[string]json.RawMessage, lv *level, depth int) {
	d.groupNodes++
	var children []json.RawMessage
	if raw, ok := node["children"]; ok && !isNull(raw) {
		if err := json.Unmarshal(raw, &children); err != nil {
			d.danglingRefs++
		}
	}
	if depth >= maxOutlinerDepth {
		d.tooDeep = true
		d.walk(children, lv, depth)
		return
	}
	inline := false
	for k := range node {
		if !outlinerNodeKeys[k] {
			inline = true
			break
		}
	}
	uuid, _ := rawString(node["uuid"])
	data := d.groupData[uuid]
	switch {
	case uuid != "" && data != nil && d.groupDone[uuid]:
		if !inline {
			// The same group listed twice: keep the first, flatten this one.
			d.duplicateRefs++
			d.walk(children, lv, depth)
			return
		}
		// Another inline group that reuses the uuid: a group of its own.
		uuid = d.claimUUID(uuid, "outliner group", "node", strconv.Itoa(d.groupNodes))
		data = nil
	case data == nil:
		name, _ := rawString(node["name"])
		if !inline {
			d.w.add("outliner group %s has no group data; created as %q", shortUUID(uuid), "group")
		}
		if d.groupDone[uuid] || uuid == "" || d.owners[uuid] {
			// Missing, or already used by a texture, an element or a group.
			uuid = d.claimUUID(uuidIfFree(uuid, d.owners), fmt.Sprintf("group %q", name), "node", strconv.Itoa(d.groupNodes))
		} else {
			d.owners[uuid] = true
		}
	}
	merged := make(map[string]json.RawMessage, len(data)+len(node))
	for k, v := range data {
		merged[k] = v
	}
	for k, v := range node {
		if k != "children" && k != "uuid" {
			merged[k] = v
		}
	}
	g := d.newGroup(uuid, merged, lv)
	sub := &level{parentID: g.ID, parentUUID: uuid}
	d.walk(children, sub, depth+1)
	g.Children = sub.children
}

// uuidIfFree returns uuid when no part uses it yet, else "".
func uuidIfFree(uuid string, owners map[string]bool) string {
	if owners[uuid] {
		return ""
	}
	return uuid
}

// newGroup creates a group from its data and appends it to lv.
func (d *decoder) newGroup(uuid string, data map[string]json.RawMessage, lv *level) *model.Group {
	d.groupDone[uuid] = true
	g := &model.Group{UUID: uuid, Parent: lv.parentID, Visible: true}
	g.Name, _ = rawString(data["name"])
	if strings.TrimSpace(g.Name) == "" {
		g.Name = "group"
	}
	g.Origin = d.vec3(data["origin"], model.Vec3{})
	g.Rotation = d.vec3(data["rotation"], model.Vec3{})
	if v, ok := rawBool(data["visibility"]); ok {
		g.Visible = v
	}
	g.Extra = extras(data, groupKnown, groupDefaults)
	g.ID = d.m.Alloc.Assign("g", uuid, d.m.Taken())
	d.m.Groups[g.ID] = g
	lv.children = append(lv.children, g.ID)
	lv.prevUUID = uuid
	return g
}

// finish stores the unsupported elements, applies the entity rules (single
// texture, Box UV) and adds the summary warnings.
func (d *decoder) finish() {
	m := d.m
	if len(d.unsupList) > 0 {
		data, err := json.Marshal(d.unsupList)
		if err == nil {
			if m.Extra == nil {
				m.Extra = map[string]json.RawMessage{}
			}
			m.Extra[keyUnsupported] = data
		}
	}
	if m.Kind == model.KindEntity {
		tex := ""
		if len(m.Textures) > 0 {
			tex = m.Textures[0].ID
		}
		for _, c := range m.Cubes {
			for _, f := range c.Faces {
				if f.Enabled {
					f.Texture = tex
				} else {
					f.Texture = ""
				}
			}
		}
		m.SyncAllBoxUV()
	}

	w := &d.w
	if d.perFaceEntity {
		w.add("the file uses per-face UV; entity models use Box UV, so face UVs were recomputed from uv_offset")
	}
	if d.rotatedCubes > 0 {
		w.add("%d cube(s) are rotated, but entity cubes can't rotate; set their rotation to 0 and rotate a group instead", d.rotatedCubes)
	}
	if d.danglingRefs > 0 {
		w.add("outliner: %d reference(s) to unknown parts were dropped", d.danglingRefs)
	}
	if d.duplicateRefs > 0 {
		w.add("outliner: %d duplicate reference(s) were dropped", d.duplicateRefs)
	}
	if d.orphanCubes > 0 {
		w.add("%d element(s) were not in the outliner; added at the top level", d.orphanCubes)
	}
	if d.tooDeep {
		w.add("outliner: groups nested deeper than %d levels were flattened", maxOutlinerDepth)
	}
	if d.missingUUIDs > 0 {
		w.add("%d part(s) had no uuid; uuids were generated", d.missingUUIDs)
	}
	if d.badTexRefs > 0 {
		w.add("%d face(s) referenced unknown textures; they have no texture now", d.badTexRefs)
	}
	if d.badRotations > 0 {
		w.add("%d face UV rotation(s) were not multiples of 90 degrees; rounded", d.badRotations)
	}
	if d.badCullfaces > 0 {
		w.add("%d invalid cullface value(s) were removed", d.badCullfaces)
	}
	if d.flippedCubes > 0 {
		w.add("%d cube(s) had \"to\" below \"from\"; corners were swapped", d.flippedCubes)
	}
	if d.badNumbers > 0 {
		w.add("%d invalid value(s) were replaced by defaults", d.badNumbers)
	}
}

// ---- small JSON helpers ----

// extras returns the keys of obj that are not known (nil when none), with
// compacted values. Internal keys and values equal to their default (see
// groupDefaults) are dropped.
func extras(obj map[string]json.RawMessage, known map[string]bool, defaults map[string]string) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	for k, v := range obj {
		if known[k] || strings.HasPrefix(k, internalPrefix) {
			continue
		}
		v = compactRaw(v)
		if def, ok := defaults[k]; ok && string(v) == def {
			continue
		}
		if out == nil {
			out = make(map[string]json.RawMessage)
		}
		out[k] = v
	}
	return out
}

// compactRaw returns a copy of raw without insignificant whitespace, so that
// preserved values compare equal after a save and a reload.
func compactRaw(raw json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return append(json.RawMessage(nil), raw...)
	}
	return json.RawMessage(b.Bytes())
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func firstByte(raw json.RawMessage) byte {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return 0
	}
	return t[0]
}

func hasString(raw json.RawMessage) bool {
	s, ok := rawString(raw)
	return ok && s != ""
}

func rawString(raw json.RawMessage) (string, bool) {
	if firstByte(raw) != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func rawBool(raw json.RawMessage) (bool, bool) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

// rawNumber reads a finite number (numeric strings are accepted too).
func rawNumber(raw json.RawMessage) (float64, bool) {
	switch firstByte(raw) {
	case '"':
		s, _ := rawString(raw)
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// number reads an optional number; invalid values count as bad numbers.
func (d *decoder) number(raw json.RawMessage, def float64) float64 {
	if raw == nil || isNull(raw) {
		return def
	}
	f, ok := rawNumber(raw)
	if !ok {
		d.badNumbers++
		return def
	}
	return f
}

// floats reads an optional array of at least n numbers.
func (d *decoder) floats(raw json.RawMessage, n int, def []float64) []float64 {
	if raw == nil || isNull(raw) {
		return def
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil || len(list) < n {
		d.badNumbers++
		return def
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		f, ok := rawNumber(list[i])
		if !ok {
			d.badNumbers++
			return def
		}
		out[i] = f
	}
	return out
}

func (d *decoder) vec3(raw json.RawMessage, def model.Vec3) model.Vec3 {
	v := d.floats(raw, 3, def[:])
	return model.Vec3{v[0], v[1], v[2]}
}

// shortUUID abbreviates a uuid for messages.
func shortUUID(uuid string) string {
	if len(uuid) > 8 {
		return uuid[:8] + "…"
	}
	if uuid == "" {
		return "(no uuid)"
	}
	return uuid
}

// displayPath shows a path relative to the workspace when possible.
func displayPath(p Paths, abs string) string {
	if p != nil && abs != "" {
		if rel, err := p.Rel(abs); err == nil {
			return rel
		}
	}
	return abs
}
