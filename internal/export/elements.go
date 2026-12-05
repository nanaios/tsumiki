package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Minecraft's limits for block and item models.
const (
	minCoord = -16.0
	maxCoord = 32.0
	eps      = 1e-9
)

// allowedAngles are the cube rotation angles every 1.21.x version accepts
// (the same rule as the edit operations).
var allowedAngles = [...]float64{-45, -22.5, 0, 22.5, 45}

// exporter converts one model; it collects warnings on the way.
type exporter struct {
	m        *model.Model
	ns       string                    // mod ID (resource namespace)
	texRoot  string                    // "<assets>/<modid>/textures/"
	refs     map[*model.Texture]string // resource locations already checked
	warnings []string
}

// element is a cube on its way into the "elements" list.
type element struct {
	cube  *model.Cube
	faces []face
}

// face is an exported face with its normalized values.
type face struct {
	dir      model.Dir
	f        *model.Face
	tex      *model.Texture
	rotation int    // 0, 90, 180 or 270
	cullface string // "" or a direction
}

func (e *exporter) warnf(format string, args ...any) {
	e.warnings = append(e.warnings, fmt.Sprintf(format, args...))
}

// warnList adds one warning listing parts, if there are any.
func (e *exporter) warnList(msg string, parts []string) {
	if len(parts) > 0 {
		e.warnf("%s: %s", msg, strings.Join(parts, ", "))
	}
}

// model builds the main model document.
func (e *exporter) model() (obj, error) {
	elems, used, err := e.collect()
	if err != nil {
		return nil, err
	}
	textures, vars, err := e.textures(used)
	if err != nil {
		return nil, err
	}
	doc := obj{{"credit", Credit}, {"parent", e.parent()}}
	if ao, ok := e.ambientOcclusion(); ok {
		doc = append(doc, kv{"ambientocclusion", ao})
	}
	list := make([]any, 0, len(elems))
	for _, el := range elems {
		list = append(list, e.element(el, vars))
	}
	doc = append(doc, kv{"textures", textures}, kv{"elements", list})
	if d, ok := e.display(); ok {
		doc = append(doc, kv{"display", d})
	}
	return doc, nil
}

// collect validates the cubes in outliner order and picks the faces to
// export. used reports the textures those faces use.
func (e *exporter) collect() ([]element, map[*model.Texture]bool, error) {
	m := e.m
	used := map[*model.Texture]bool{}
	var out []element
	var notExported, faceless, bare, hidden, outside []string
	for _, id := range m.CubeIDs() {
		c := m.Cubes[id]
		label := part(c.ID, c.Name)
		if v, ok := rawBool(c.Extra, "export"); ok && !v {
			notExported = append(notExported, label)
			continue
		}
		if err := e.checkCube(c, label); err != nil {
			return nil, nil, err
		}
		el := element{cube: c}
		var untextured []string
		for _, d := range model.AllDirs {
			f := c.Faces[d]
			if f == nil || !f.Enabled {
				continue
			}
			tex := m.FaceTexture(f)
			if tex == nil {
				if f.Texture != "" {
					e.warnf("cube %s: face %s uses the unknown texture %q; the face is left out", label, d, f.Texture)
				} else {
					untextured = append(untextured, string(d))
				}
				continue
			}
			rot := f.Rotation % 360
			if rot < 0 {
				rot += 360
			}
			if rot%90 != 0 {
				return nil, nil, model.Errf(model.CodeInvalidOp, "cube %s: face %s has the UV rotation %d; Minecraft allows 0, 90, 180 and 270", label, d, f.Rotation)
			}
			cull := f.Cullface
			if _, ok := model.ParseDir(cull); cull != "" && !ok {
				e.warnf("cube %s: face %s has the unknown cullface %q; it is left out", label, d, cull)
				cull = ""
			}
			el.faces = append(el.faces, face{dir: d, f: f, tex: tex, rotation: rot, cullface: cull})
		}
		if len(el.faces) == 0 {
			faceless = append(faceless, label)
			continue
		}
		for _, f := range el.faces {
			used[f.tex] = true
		}
		if len(untextured) > 0 {
			bare = append(bare, label+" ("+strings.Join(untextured, ", ")+")")
		}
		if !m.EffectiveVisible(id) {
			hidden = append(hidden, label)
		}
		lo, hi := bounds(c)
		for k := 0; k < 3; k++ {
			if lo[k] < minCoord-eps || hi[k] > maxCoord+eps {
				outside = append(outside, label)
				break
			}
		}
		out = append(out, el)
	}
	e.warnList(`cubes marked "export": false in the .bbmodel are left out`, notExported)
	e.warnList("cubes without an enabled face that has a texture are left out (Minecraft needs at least one face per element)", faceless)
	e.warnList("faces without a texture are left out", bare)
	e.warnList("hidden cubes are exported too (Minecraft models have no hidden elements)", hidden)
	e.warnList("cubes reach outside -16..32, so Minecraft will refuse to load the model", outside)
	if len(out) == 0 {
		e.warnf("no cube has an enabled face with a texture; the exported model has no elements")
	}
	return out, used, nil
}

// checkCube validates the numbers and the rotation of a cube and of the
// groups above it (JSON models have no groups, so they must not rotate).
func (e *exporter) checkCube(c *model.Cube, label string) error {
	if !finiteVec(c.From) || !finiteVec(c.Size) || !finiteVec(c.Origin) || !finiteVec(c.Rotation) || !finite(c.Inflate) {
		return model.Errf(model.CodeInvalidOp, "cube %s: from, size, origin, rotation and inflate must be finite numbers", label)
	}
	for _, d := range model.AllDirs {
		if f := c.Faces[d]; f != nil && f.Enabled && !(finite(f.UV[0]) && finite(f.UV[1]) && finite(f.UV[2]) && finite(f.UV[3])) {
			return model.Errf(model.CodeInvalidOp, "cube %s: the UV of face %s must be finite numbers", label, d)
		}
	}
	if n, _, angle := rotationAxis(c.Rotation); n > 1 || n == 1 && !allowedAngle(angle) {
		return model.Errf(model.CodeInvalidOp, "cube %s: %s models can rotate a cube around one axis only, by -45, -22.5, 0, 22.5 or 45 degrees (got rotation %s)", label, e.m.Kind, vecString(c.Rotation))
	}
	for _, a := range e.m.Ancestors(c.ID) {
		if g := e.m.Groups[a]; g != nil && !g.Rotation.IsZero() {
			return model.Errf(model.CodeInvalidOp, "group %s is rotated %s, but Minecraft %s models have no groups; set its rotation to 0 and rotate the cubes instead", part(g.ID, g.Name), vecString(g.Rotation), e.m.Kind)
		}
	}
	return nil
}

// textures builds the "textures" object: a variable per used texture in
// model order ("0", "1", ...) and "particle". vars maps each used texture
// to its variable.
func (e *exporter) textures(used map[*model.Texture]bool) (obj, map[*model.Texture]string, error) {
	var particle *model.Texture
	for _, t := range e.m.Textures {
		if v, ok := rawBool(t.Extra, "particle"); ok && v {
			particle = t
			break
		}
	}
	out := obj{}
	vars := map[*model.Texture]string{}
	for _, t := range e.m.Textures {
		if !used[t] || vars[t] != "" {
			continue
		}
		ref, err := e.textureRef(t)
		if err != nil {
			return nil, nil, err
		}
		v := strconv.Itoa(len(vars))
		vars[t] = v
		out = append(out, kv{v, ref})
		if particle == nil {
			particle = t
		}
	}
	if particle != nil {
		ref, err := e.textureRef(particle)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, kv{"particle", ref})
	}
	return out, vars, nil
}

// textureRef returns the resource location of a texture ("mymod:block/lamp")
// derived from its path below <assets>/<modid>/textures/.
func (e *exporter) textureRef(t *model.Texture) (string, error) {
	if ref, ok := e.refs[t]; ok {
		return ref, nil
	}
	label := part(t.ID, t.Name)
	if t.Path == "" {
		return "", model.Errf(model.CodeInvalidOp, "texture %s has no file path; Minecraft needs it as a PNG under %s", label, e.texRoot)
	}
	p := path.Clean(strings.ReplaceAll(t.Path, `\`, "/"))
	rest, ok := strings.CutPrefix(p, e.texRoot)
	if !ok {
		return "", model.Errf(model.CodeInvalidOp, "texture %s: %s is not under %s; Minecraft can only use the mod's own textures (move the PNG there)", label, t.Path, e.texRoot)
	}
	stem, ok := strings.CutSuffix(rest, ".png")
	if !ok {
		return "", model.Errf(model.CodeInvalidOp, "texture %s: %s is not a .png file", label, t.Path)
	}
	for _, seg := range strings.Split(stem, "/") {
		if !validSegment(seg) {
			return "", model.Errf(model.CodeInvalidOp, "texture %s: %s is not a valid Minecraft resource location (use lowercase letters, digits, '_', '-', '.' and '/'); rename the file", label, t.Path)
		}
	}
	ref := e.ns + ":" + stem
	if first, _, _ := strings.Cut(stem, "/"); first != "block" && first != "item" {
		e.warnf("texture %s (%s) is not in textures/block/ or textures/item/; Minecraft's block atlas only has those folders unless the mod adds an atlas source", label, ref)
	}
	e.refs[t] = ref
	return ref, nil
}

// element converts a cube.
func (e *exporter) element(el element, vars map[*model.Texture]string) obj {
	c := el.cube
	lo, hi := bounds(c)
	o := obj{{"name", c.Name}, {"from", vec(lo)}, {"to", vec(hi)}}
	if n, axis, angle := rotationAxis(c.Rotation); n == 1 {
		r := obj{{"origin", vec(c.Origin)}, {"axis", axis}, {"angle", angle}}
		if v, ok := rawBool(c.Extra, "rescale"); ok && v {
			r = append(r, kv{"rescale", true})
		}
		o = append(o, kv{"rotation", r})
	}
	if v, ok := rawBool(c.Extra, "shade"); ok && !v {
		o = append(o, kv{"shade", false})
	}
	if n, ok := lightEmission(c.Extra); ok {
		o = append(o, kv{"light_emission", n})
	}
	tw, th := float64(e.m.TexW), float64(e.m.TexH)
	faces := make(obj, 0, len(el.faces))
	for _, f := range el.faces {
		uv := f.f.UV
		fo := obj{
			// Multiply first: integer UVs then scale exactly.
			{"uv", []float64{uv[0] * 16 / tw, uv[1] * 16 / th, uv[2] * 16 / tw, uv[3] * 16 / th}},
			{"texture", "#" + vars[f.tex]},
		}
		if f.rotation != 0 {
			fo = append(fo, kv{"rotation", f.rotation})
		}
		if f.cullface != "" {
			fo = append(fo, kv{"cullface", f.cullface})
		}
		if f.f.TintIndex >= 0 {
			fo = append(fo, kv{"tintindex", f.f.TintIndex})
		}
		faces = append(faces, kv{string(f.dir), fo})
	}
	return append(o, kv{"faces", faces})
}

// parent returns the model's parent: the .bbmodel "parent" or DefaultParent.
func (e *exporter) parent() string {
	raw, ok := e.m.Extra["parent"]
	if !ok || isNull(raw) {
		return DefaultParent
	}
	var s string
	if !isString(raw) || json.Unmarshal(raw, &s) != nil {
		e.warnf(`the .bbmodel "parent" is not a string; using %s`, DefaultParent)
		return DefaultParent
	}
	if s == "" {
		return DefaultParent
	}
	return s
}

// ambientOcclusion returns the .bbmodel "ambientocclusion" flag, if set.
func (e *exporter) ambientOcclusion() (value, ok bool) {
	raw, found := e.m.Extra["ambientocclusion"]
	if !found || isNull(raw) {
		return false, false
	}
	if v, ok := rawBool(e.m.Extra, "ambientocclusion"); ok {
		return v, true
	}
	e.warnf(`the .bbmodel "ambientocclusion" is not true or false; it is left out`)
	return false, false
}

// display returns the .bbmodel "display" object (keys in their order), if set.
func (e *exporter) display() (obj, bool) {
	raw, found := e.m.Extra["display"]
	if !found || isNull(raw) {
		return nil, false
	}
	v, err := parseJSON(raw)
	o, isObj := v.(obj)
	if err != nil || !isObj {
		e.warnf(`the .bbmodel "display" is not a JSON object; it is left out`)
		return nil, false
	}
	return o, true
}

// bounds returns the corners of a cube grown by its inflate (Minecraft has
// no inflate, so it is baked into from and to).
func bounds(c *model.Cube) (lo, hi model.Vec3) {
	inf := model.Vec3{c.Inflate, c.Inflate, c.Inflate}
	return c.From.Sub(inf), c.To().Add(inf)
}

// rotationAxis returns how many axes are rotated and, for the last rotated
// one, its name and angle.
func rotationAxis(r model.Vec3) (n int, axis string, angle float64) {
	for k, name := range [3]string{"x", "y", "z"} {
		if r[k] != 0 {
			n, axis, angle = n+1, name, r[k]
		}
	}
	return n, axis, angle
}

func allowedAngle(a float64) bool {
	for _, v := range allowedAngles {
		if a == v {
			return true
		}
	}
	return false
}

// lightEmission returns the .bbmodel "light_emission" of a cube when it is
// an integer from 1 to 15.
func lightEmission(extra map[string]json.RawMessage) (int, bool) {
	raw, ok := extra["light_emission"]
	if !ok {
		return 0, false
	}
	var v float64
	if json.Unmarshal(raw, &v) != nil || v < 1 || v > 15 || v != math.Trunc(v) {
		return 0, false
	}
	return int(v), true
}

// rawBool reads a boolean from preserved .bbmodel keys; ok is false when
// the key is missing or not a boolean.
func rawBool(extra map[string]json.RawMessage, key string) (value, ok bool) {
	switch string(bytes.TrimSpace(extra[key])) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

func isString(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '"'
}

// part names a part the way the edit operations do: "c3 ear".
func part(id, name string) string {
	if name == "" {
		return id
	}
	return id + " " + name
}

func vec(v model.Vec3) []float64 { return []float64{v[0], v[1], v[2]} }

// vecString formats a vector for messages: "[0, 30, 0]".
func vecString(v model.Vec3) string {
	s := make([]string, 3)
	for i, x := range v {
		s[i] = strconv.FormatFloat(x, 'f', -1, 64)
	}
	return "[" + strings.Join(s, ", ") + "]"
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func finiteVec(v model.Vec3) bool { return finite(v[0]) && finite(v[1]) && finite(v[2]) }
