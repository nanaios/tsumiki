package ops

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// setFieldOrder lists the fields set changes, in the order they apply
// ("move" comes last and shifts the result).
var setFieldOrder = []string{"name", "from", "size", "origin", "rotation", "inflate", "mirror", "uv_offset", "visible", "faces", "shade", "light_emission", "move"}

// groupSetFields are the fields set accepts for groups.
var groupSetFields = []string{"name", "origin", "rotation", "visible", "move"}

// setFields is a decoded set operation.
type setFields struct {
	given                        []string // fields present, in setFieldOrder
	name                         string
	from, size, origin, rotation vecPatch
	inflate                      float64
	mirror, visible              bool
	uvOffset                     [2]*float64
	faces                        *facesPatch
	shade                        bool
	light                        int
	move                         model.Vec3
}

func (s *setFields) has(field string) bool { return slices.Contains(s.given, field) }

// set implements set.
func (b *batch) set(a *args) error {
	if err := a.allow(append([]string{"ids", "id"}, setFieldOrder...)...); err != nil {
		return err
	}
	ids, err := b.setTargets(a)
	if err != nil {
		return err
	}
	s, err := b.parseSet(a)
	if err != nil {
		return err
	}
	m := b.m
	for _, id := range ids {
		if g := m.Groups[id]; g != nil {
			for _, f := range s.given {
				if !slices.Contains(groupSetFields, f) {
					return a.errf("%s %s is a group; groups take only name, origin, rotation, visible and move (got %q)", id, g.Name, f)
				}
			}
		}
	}
	for _, id := range ids {
		if g := m.Groups[id]; g != nil {
			if s.has("name") {
				g.Name = s.name
			}
			g.Origin = s.origin.apply(g.Origin)
			g.Rotation = s.rotation.apply(g.Rotation)
			if s.has("visible") {
				g.Visible = s.visible
			}
		} else {
			c := m.Cubes[id]
			if s.has("name") {
				c.Name = s.name
			}
			c.From = s.from.apply(c.From)
			c.Size = s.size.apply(c.Size)
			c.Origin = s.origin.apply(c.Origin)
			c.Rotation = s.rotation.apply(c.Rotation)
			if s.has("inflate") {
				c.Inflate = s.inflate
			}
			if s.has("mirror") {
				c.Mirror = s.mirror
			}
			for k, v := range s.uvOffset {
				if v != nil {
					c.UVOffset[k] = *v
				}
			}
			if s.has("visible") {
				c.Visible = s.visible
			}
			if s.faces != nil {
				s.faces.apply(c)
			}
			if s.has("shade") {
				c.SetShade(s.shade)
			}
			if s.has("light_emission") {
				c.SetLightEmission(s.light)
			}
			m.SyncBoxUV(c)
		}
		b.mention(id)
	}
	if !s.move.IsZero() {
		b.moveParts(ids, s.move)
	}
	return nil
}

// setTargets reads "id" or "ids".
func (b *batch) setTargets(a *args) ([]string, error) {
	switch {
	case a.has("id") && a.has("ids"):
		return nil, a.errf(`give either "id" or "ids", not both`)
	case a.has("id"):
		s, _, err := a.str("id")
		if err != nil {
			return nil, err
		}
		id, err := b.part(a, "id", s)
		if err != nil {
			return nil, err
		}
		return []string{id}, nil
	case a.has("ids"):
		return b.partList(a, "ids")
	}
	return nil, a.errf(`missing "ids" (or "id")`)
}

// parseSet decodes and checks the fields of a set operation.
func (b *batch) parseSet(a *args) (*setFields, error) {
	s := &setFields{}
	for _, f := range setFieldOrder {
		if a.has(f) {
			s.given = append(s.given, f)
		}
	}
	if len(s.given) == 0 {
		return nil, a.errf("nothing to set: give at least one of %s", strings.Join(setFieldOrder, ", "))
	}
	box := b.m.UVMode == model.UVBox
	if !box {
		for _, f := range []string{"mirror", "uv_offset"} {
			if s.has(f) {
				return nil, boxOnlyErr(a, b.m, f)
			}
		}
	} else if s.has("faces") {
		return nil, perFaceOnlyErr(a, "faces")
	}
	if err := checkElementFlags(a, b.m); err != nil {
		return nil, err
	}
	var err error
	if s.shade, s.light, err = elementFlagFields(a); err != nil {
		return nil, err
	}
	if s.has("name") {
		if s.name, _, err = a.partName("name"); err != nil {
			return nil, err
		}
	}
	for _, v := range []struct {
		field string
		p     *vecPatch
	}{{"from", &s.from}, {"size", &s.size}, {"origin", &s.origin}, {"rotation", &s.rotation}} {
		if *v.p, _, err = a.patch(v.field); err != nil {
			return nil, err
		}
	}
	for _, c := range s.size {
		if c != nil && *c < 0 {
			return nil, a.errf(`"size" must be >= 0 on every axis, got %s`, clip(a.raw("size")))
		}
	}
	if s.inflate, err = a.numberOr("inflate", 0); err != nil {
		return nil, err
	}
	if s.mirror, err = a.boolOr("mirror", false); err != nil {
		return nil, err
	}
	if s.has("uv_offset") {
		n, err := a.numbers("uv_offset", 2, true)
		if err != nil {
			return nil, err
		}
		copy(s.uvOffset[:], n)
	}
	if s.visible, err = a.boolOr("visible", true); err != nil {
		return nil, err
	}
	if s.has("faces") {
		if s.faces, err = b.parseFaces(a, "faces"); err != nil {
			return nil, err
		}
	}
	mv, _, err := a.patch("move")
	if err != nil {
		return nil, err
	}
	s.move = mv.delta()
	return s, nil
}

// moveParts shifts the parts by d: cubes move from and origin, groups their
// origin and every descendant. A part is moved once even when it is listed
// and also inside a listed group. Descendants that are not listed are
// recorded as moved along with their group.
func (b *batch) moveParts(ids []string, d model.Vec3) {
	m := b.m
	listed := map[string]bool{}
	for _, id := range ids {
		listed[id] = true
	}
	moved := map[string]bool{}
	var shift func(id string)
	shift = func(id string) {
		if moved[id] {
			return
		}
		moved[id] = true
		if !listed[id] {
			b.implicit[id] = true
			b.touch(id)
		}
		if g := m.Groups[id]; g != nil {
			g.Origin = g.Origin.Add(d)
			for _, ch := range g.Children {
				shift(ch)
			}
		} else if c := m.Cubes[id]; c != nil {
			c.From = c.From.Add(d)
			c.Origin = c.Origin.Add(d)
		}
	}
	for _, id := range ids {
		shift(id)
	}
}

// facePatch is a partial change of one face; nil fields keep their value.
type facePatch struct {
	uv        [4]*float64
	texture   *string
	rotation  *int
	cullface  *string
	tintIndex *int
	enabled   *bool
}

func (p *facePatch) apply(f *model.Face) {
	for k, v := range p.uv {
		if v != nil {
			f.UV[k] = *v
		}
	}
	if p.texture != nil {
		f.Texture = *p.texture
	}
	if p.rotation != nil {
		f.Rotation = *p.rotation
	}
	if p.cullface != nil {
		f.Cullface = *p.cullface
	}
	if p.tintIndex != nil {
		f.TintIndex = *p.tintIndex
	}
	if p.enabled != nil {
		f.Enabled = *p.enabled
	}
}

// facesPatch is a decoded "faces" field: "all" applies first, then the
// patches of single faces.
type facesPatch struct {
	all  *facePatch
	dirs map[model.Dir]*facePatch
}

func (fp *facesPatch) apply(c *model.Cube) {
	c.EnsureFaces()
	for _, d := range model.AllDirs {
		if fp.all != nil {
			fp.all.apply(c.Faces[d])
		}
		if p := fp.dirs[d]; p != nil {
			p.apply(c.Faces[d])
		}
	}
}

// parseFaces decodes a "faces" object: {"north": {...}, "all": {...}}.
func (b *batch) parseFaces(a *args, field string) (*facesPatch, error) {
	obj, err := a.object(field)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fp := &facesPatch{dirs: map[model.Dir]*facePatch{}}
	for _, k := range keys {
		d, ok := model.ParseDir(k)
		if !ok && k != "all" {
			return nil, a.errf("unknown face %q in %q (use north, east, south, west, up, down or all)", k, a.name(field))
		}
		if isNull(obj[k]) {
			continue
		}
		path := a.name(field) + "." + k
		var fields map[string]json.RawMessage
		if r := bytes.TrimSpace(obj[k]); len(r) == 0 || r[0] != '{' || json.Unmarshal(r, &fields) != nil {
			return nil, a.errf(`%q must be an object like {"uv":[0,0,16,16],"texture":"t1"}`, path)
		}
		p, err := b.parseFace(a.sub(path+".", fields))
		if err != nil {
			return nil, err
		}
		if k == "all" {
			fp.all = p
		} else {
			fp.dirs[d] = p
		}
	}
	if fp.all == nil && len(fp.dirs) == 0 {
		return nil, a.errf(`%q is empty; give faces like {"north":{"uv":[0,0,16,16]}} or {"all":{...}}`, a.name(field))
	}
	return fp, nil
}

// parseFace decodes the patch of one face.
func (b *batch) parseFace(f *args) (*facePatch, error) {
	if err := f.allow("uv", "texture", "rotation", "cullface", "tintindex", "enabled"); err != nil {
		return nil, err
	}
	p := &facePatch{}
	if f.has("uv") {
		n, err := f.numbers("uv", 4, true)
		if err != nil {
			return nil, err
		}
		copy(p.uv[:], n)
	}
	if s, ok, err := f.str("texture"); err != nil {
		return nil, err
	} else if ok {
		id, err := b.texture(f, "texture", s)
		if err != nil {
			return nil, err
		}
		p.texture = &id
	}
	if r, ok, err := f.number("rotation"); err != nil {
		return nil, err
	} else if ok {
		if r != 0 && r != 90 && r != 180 && r != 270 {
			return nil, f.errf("%q must be 0, 90, 180 or 270, got %s", f.name("rotation"), clip(f.raw("rotation")))
		}
		ri := int(r)
		p.rotation = &ri
	}
	if s, ok, err := f.str("cullface"); err != nil {
		return nil, err
	} else if ok {
		if _, valid := model.ParseDir(s); s != "" && !valid {
			return nil, f.errf(`%q must be "" or a direction (north, east, south, west, up, down), got %q`, f.name("cullface"), s)
		}
		p.cullface = &s
	}
	if t, ok, err := f.integer("tintindex", -1, 1<<20); err != nil {
		return nil, err
	} else if ok {
		p.tintIndex = &t
	}
	if e, ok, err := f.boolean("enabled"); err != nil {
		return nil, err
	} else if ok {
		p.enabled = &e
	}
	return p, nil
}
