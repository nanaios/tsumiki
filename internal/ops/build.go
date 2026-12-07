package ops

import (
	"math"
	"slices"

	"github.com/nanaios/tsumiki/internal/model"
)

// vecOr decodes an optional [x,y,z] field, or returns def when it is absent.
func (a *args) vecOr(field string, def model.Vec3) (model.Vec3, error) {
	v, ok, err := a.vec(field)
	if err != nil || !ok {
		return def, err
	}
	return v, nil
}

// boolOr decodes an optional true/false field, or returns def.
func (a *args) boolOr(field string, def bool) (bool, error) {
	v, ok, err := a.boolean(field)
	if err != nil || !ok {
		return def, err
	}
	return v, nil
}

// numberOr decodes an optional number field, or returns def.
func (a *args) numberOr(field string, def float64) (float64, error) {
	v, ok, err := a.number(field)
	if err != nil || !ok {
		return def, err
	}
	return v, nil
}

// boxOnlyErr rejects a Box UV field (mirror, uv_offset) in a per-face model.
func boxOnlyErr(a *args, m *model.Model, field string) error {
	return a.errf(`%q is for box UV (entity) models only; %s models use per-face UVs (set "faces")`, a.name(field), kindName(m.Kind))
}

// perFaceOnlyErr rejects "faces" in a Box UV model.
func perFaceOnlyErr(a *args, field string) error {
	return a.errf("%q can't be edited in box UV (entity) models: face UVs follow from uv_offset, size and mirror (set uv_offset instead), and every face uses the model's texture", a.name(field))
}

// elementFlags are the cube fields of Minecraft's JSON model elements that
// only block and item models have.
var elementFlags = []string{"shade", "light_emission"}

// checkElementFlags rejects elementFlags in entity models.
func checkElementFlags(a *args, m *model.Model) error {
	if m.Kind != model.KindEntity {
		return nil
	}
	for _, f := range elementFlags {
		if a.has(f) {
			return a.errf("%q is for block and item models only (a field of Minecraft's JSON model elements); entity models don't have it", a.name(f))
		}
	}
	return nil
}

// elementFlagFields decodes shade (default true) and light_emission
// (0..15, default 0).
func elementFlagFields(a *args) (shade bool, light int, err error) {
	if shade, err = a.boolOr("shade", true); err != nil {
		return false, 0, err
	}
	light, _, err = a.integer("light_emission", 0, model.MaxLightEmission)
	return shade, light, err
}

// addGroup implements add_group.
func (b *batch) addGroup(a *args) error {
	if err := a.allow("name", "parent", "origin", "rotation", "visible", "index", "as"); err != nil {
		return err
	}
	m := b.m
	name, ok, err := a.partName("name")
	if err != nil {
		return err
	}
	if !ok {
		return a.errf(`missing "name"`)
	}
	parent, err := b.parentField(a, "parent")
	if err != nil {
		return err
	}
	defOrigin := model.Vec3{}
	if parent != "" {
		defOrigin = m.Groups[parent].Origin
	}
	origin, err := a.vecOr("origin", defOrigin)
	if err != nil {
		return err
	}
	rotation, err := a.vecOr("rotation", model.Vec3{})
	if err != nil {
		return err
	}
	visible, err := a.boolOr("visible", true)
	if err != nil {
		return err
	}
	index, err := indexField(a)
	if err != nil {
		return err
	}
	alias, err := b.aliasOne(a)
	if err != nil {
		return err
	}

	id, uuid := m.NewGroupID()
	m.Groups[id] = &model.Group{ID: id, UUID: uuid, Name: name, Origin: origin, Rotation: rotation, Visible: visible}
	m.Attach(id, parent, index)
	if alias != "" {
		if err := b.defineAlias(a, alias, id); err != nil {
			return err
		}
	}
	b.mention(id)
	return nil
}

// addCube implements add_cube.
func (b *batch) addCube(a *args) error {
	if err := a.allow("name", "parent", "from", "size", "origin", "rotation", "inflate", "mirror", "uv_offset", "faces", "shade", "light_emission", "visible", "index", "as"); err != nil {
		return err
	}
	m := b.m
	box := m.UVMode == model.UVBox
	if err := checkElementFlags(a, m); err != nil {
		return err
	}
	name, ok, err := a.partName("name")
	if err != nil {
		return err
	}
	if !ok {
		name = "cube"
	}
	parent, err := b.parentField(a, "parent")
	if err != nil {
		return err
	}
	from, ok, err := a.vec("from")
	if err != nil {
		return err
	}
	if !ok {
		return a.errf(`missing "from" (the cube's minimum corner, like [-4,0,-4])`)
	}
	size, ok, err := a.vec("size")
	if err != nil {
		return err
	}
	if !ok {
		return a.errf(`missing "size" (like [8,8,8])`)
	}
	if size[0] < 0 || size[1] < 0 || size[2] < 0 {
		return a.errf(`"size" must be >= 0 on every axis, got %s`, fmtVec(size))
	}
	defOrigin := from.Add(size.Scale(0.5))
	if m.Kind == model.KindEntity {
		defOrigin = model.Vec3{}
		if parent != "" {
			defOrigin = m.Groups[parent].Origin
		}
	}
	origin, err := a.vecOr("origin", defOrigin)
	if err != nil {
		return err
	}
	rotation, err := a.vecOr("rotation", model.Vec3{})
	if err != nil {
		return err
	}
	inflate, err := a.numberOr("inflate", 0)
	if err != nil {
		return err
	}
	if !box {
		for _, f := range []string{"mirror", "uv_offset"} {
			if a.has(f) {
				return boxOnlyErr(a, m, f)
			}
		}
	} else if a.has("faces") {
		return perFaceOnlyErr(a, "faces")
	}
	mirror, err := a.boolOr("mirror", false)
	if err != nil {
		return err
	}
	var uv [2]float64
	uvGiven := a.has("uv_offset")
	if uvGiven {
		n, err := a.numbers("uv_offset", 2, false)
		if err != nil {
			return err
		}
		uv = [2]float64{*n[0], *n[1]}
	}
	var faces *facesPatch
	if a.has("faces") {
		if faces, err = b.parseFaces(a, "faces"); err != nil {
			return err
		}
	}
	shade, light, err := elementFlagFields(a)
	if err != nil {
		return err
	}
	visible, err := a.boolOr("visible", true)
	if err != nil {
		return err
	}
	index, err := indexField(a)
	if err != nil {
		return err
	}
	alias, err := b.aliasOne(a)
	if err != nil {
		return err
	}

	id, uuid := m.NewCubeID()
	c := &model.Cube{ID: id, UUID: uuid, Name: name, From: from, Size: size, Origin: origin, Rotation: rotation,
		Inflate: inflate, Mirror: mirror, UVOffset: uv, Visible: visible}
	c.SetShade(shade)
	c.SetLightEmission(light)
	c.EnsureFaces()
	if t := m.DefaultTexture(); t != nil {
		for _, f := range c.Faces {
			f.Texture = t.ID
		}
	}
	m.Cubes[id] = c
	m.Attach(id, parent, index)
	noSpace := false
	if box {
		if !uvGiven {
			pos, ok := placeNew(m, id)
			c.UVOffset, noSpace = pos, !ok // pos is [0,0] when there is no space
		}
		m.SyncBoxUV(c)
	} else {
		setDefaultUVs(m, c)
		if faces != nil {
			faces.apply(c)
		}
	}
	if alias != "" {
		if err := b.defineAlias(a, alias, id); err != nil {
			return err
		}
	}
	b.mention(id)
	if noSpace {
		b.entries = append(b.entries, entry{kind: entryNoSpace, id: id})
	}
	return nil
}

// deleteParts implements delete: groups (with their subtree), cubes and
// textures. Every ID is checked before anything is removed, so a part inside
// a group listed earlier may be listed too.
func (b *batch) deleteParts(a *args) error {
	if err := a.allow("ids"); err != nil {
		return err
	}
	raw, ok, err := a.idList("ids")
	if err != nil {
		return err
	}
	if !ok {
		return a.errf(`missing "ids"`)
	}
	if len(raw) == 0 {
		return a.errf(`"ids" is empty`)
	}
	m := b.m
	ids := make([]string, 0, len(raw))
	for _, s := range raw {
		id, err := b.resolve(a, "ids", s)
		if err != nil {
			return err
		}
		switch {
		case m.Exists(id), m.Texture(id) != nil:
		case id == "":
			return a.errf(`"ids" contains an empty ID`)
		default:
			return a.notFoundf("no group, cube or texture %s", describeRef(s, id))
		}
		if slices.Contains(ids, id) {
			return a.errf(`%s is listed twice in "ids"`, id)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		if m.Texture(id) != nil {
			b.deleteTexture(id)
			continue
		}
		if !m.Exists(id) {
			continue // removed with a group listed before it
		}
		nodes := append([]string{id}, m.Descendants(id)...)
		d := &deletion{nodes: make([]delNode, 0, len(nodes))}
		for _, n := range nodes {
			d.nodes = append(d.nodes, delNode{id: n, parent: m.ParentOf(n)})
		}
		m.RemoveNode(id)
		for _, n := range nodes {
			b.touch(n)
		}
		b.entries = append(b.entries, entry{kind: entryDeletion, del: d})
	}
	return nil
}

// deleteTexture removes a texture; faces that used it get texture "".
func (b *batch) deleteTexture(id string) {
	m := b.m
	idx := m.TextureIndex(id)
	t := m.Textures[idx]
	users := 0
	for cid, c := range m.Cubes {
		used := false
		for _, f := range c.Faces {
			if f == nil {
				continue
			}
			if f.Enabled && m.FaceTexture(f) == t {
				used = true
			}
			if f.Texture == id {
				f.Texture = ""
				b.texCleared[cid] = true
			}
		}
		if used {
			users++
		}
	}
	m.Textures = slices.Delete(m.Textures, idx, idx+1)
	b.entries = append(b.entries, entry{kind: entryTexture, id: id, name: t.Name, users: users})
}

// checkGrowth fails when copying the subtrees of ids would take the model
// past MaxParts (checked before copying anything).
func (b *batch) checkGrowth(a *args, ids []string) error {
	n := len(b.m.Groups) + len(b.m.Cubes)
	for _, id := range ids {
		n += 1 + len(b.m.Descendants(id))
	}
	if n > MaxParts {
		return a.errf("the model would have %d parts; the limit is %d", n, MaxParts)
	}
	return nil
}

// copyTree deep-copies the subtree of root (a group or a cube) with new IDs
// and UUIDs and attaches the copy under parent at index (-1 appends). The
// subtree is read before anything is attached, so parent may lie inside
// it. editGroup and editCube are called for every copy (top is true for the
// copy of root) before it is attached. The copies are mentioned in
// pre-order. It returns the ID of the copy of root.
func (b *batch) copyTree(root, parent string, index int, editGroup func(g *model.Group, top bool), editCube func(c *model.Cube, top bool)) string {
	m := b.m
	nodes := append([]string{root}, m.Descendants(root)...)
	parents := make([]string, len(nodes))
	for k, id := range nodes {
		parents[k] = m.ParentOf(id)
	}
	newID := make(map[string]string, len(nodes))
	for k, id := range nodes {
		top := k == 0
		var nid string
		if g := m.Groups[id]; g != nil {
			ng := g.Clone()
			ng.ID, ng.UUID = m.NewGroupID()
			ng.Children = nil
			editGroup(ng, top)
			m.Groups[ng.ID] = ng
			nid = ng.ID
		} else {
			nc := m.Cubes[id].Clone()
			nc.ID, nc.UUID = m.NewCubeID()
			editCube(nc, top)
			m.SyncBoxUV(nc)
			m.Cubes[nc.ID] = nc
			nid = nc.ID
		}
		newID[id] = nid
		if top {
			m.Attach(nid, parent, index)
		} else {
			m.Attach(nid, newID[parents[k]], -1)
		}
		b.mention(nid)
	}
	return newID[root]
}

// duplicate implements duplicate.
func (b *batch) duplicate(a *args) error {
	if err := a.allow("ids", "offset", "parent", "as"); err != nil {
		return err
	}
	ids, err := b.partList(a, "ids")
	if err != nil {
		return err
	}
	offset, err := a.vecOr("offset", model.Vec3{})
	if err != nil {
		return err
	}
	sameParent := !a.has("parent")
	parent := ""
	if !sameParent {
		if parent, err = b.parentField(a, "parent"); err != nil {
			return err
		}
	}
	aliases, err := b.aliasList(a, len(ids))
	if err != nil {
		return err
	}
	if err := b.checkGrowth(a, ids); err != nil {
		return err
	}
	moveGroup := func(g *model.Group, _ bool) { g.Origin = g.Origin.Add(offset) }
	moveCube := func(c *model.Cube, _ bool) {
		c.From = c.From.Add(offset)
		c.Origin = c.Origin.Add(offset)
	}
	for k, id := range ids {
		p, at := parent, -1
		if sameParent {
			p, at = b.m.ParentOf(id), b.m.IndexInParent(id)+1
		}
		nid := b.copyTree(id, p, at, moveGroup, moveCube)
		if aliases != nil {
			if err := b.defineAlias(a, aliases[k], nid); err != nil {
				return err
			}
		}
	}
	return nil
}

// reparent implements reparent. Without "index", parts already under the
// new parent keep their place; with it, the parts are placed in the listed
// order starting at that position (counted without the moved parts).
func (b *batch) reparent(a *args) error {
	if err := a.allow("ids", "parent", "index"); err != nil {
		return err
	}
	ids, err := b.partList(a, "ids")
	if err != nil {
		return err
	}
	if !a.has("parent") {
		return a.errf(`missing "parent" (a group ID, or "" for the root)`)
	}
	parent, err := b.parentField(a, "parent")
	if err != nil {
		return err
	}
	index, err := indexField(a)
	if err != nil {
		return err
	}
	m := b.m
	for _, id := range ids {
		if id == parent {
			return a.errf("can't put %s inside itself", id)
		}
		if m.Groups[id] != nil && m.IsAncestor(id, parent) {
			return a.errf("can't put %s inside %s: %s is inside %s (that would make a cycle)", id, parent, parent, id)
		}
	}
	var moving []string
	for _, id := range ids {
		if index < 0 && m.ParentOf(id) == parent {
			continue // already there; keep its place
		}
		moving = append(moving, id)
	}
	for _, id := range moving {
		m.Detach(id)
	}
	for k, id := range moving {
		at := -1
		if index >= 0 {
			at = index + k
		}
		m.Attach(id, parent, at)
		b.reparented[id] = true
	}
	for _, id := range ids {
		b.mention(id)
	}
	return nil
}

// setModel implements set_model.
func (b *batch) setModel(a *args) error {
	if err := a.allow("name", "texture_size", "gui_light"); err != nil {
		return err
	}
	if !a.has("name") && !a.has("texture_size") && !a.has("gui_light") {
		return a.errf(`nothing to change: give "name", "texture_size" and/or "gui_light"`)
	}
	m := b.m
	light, ok, err := a.str("gui_light")
	if err != nil {
		return err
	}
	if ok {
		if m.Kind == model.KindEntity {
			return a.errf(`"gui_light" is for block and item models`)
		}
		if light != "side" && light != "front" {
			return a.errf(`"gui_light" must be "side" (the default, lit like a block) or "front" (lit from the front, like a flat item), got %q`, light)
		}
		m.SetFrontGUILight(light == "front")
	}
	name, ok, err := a.partName("name")
	if err != nil {
		return err
	}
	if ok {
		m.Name = name
	}
	if a.has("texture_size") {
		n, err := a.numbers("texture_size", 2, false)
		if err != nil {
			return err
		}
		var size [2]int
		for k, v := range n {
			if *v != math.Trunc(*v) || *v < 1 || *v > MaxTextureSize {
				return a.errf(`"texture_size" must be two whole numbers from 1 to %d like [64,64], got %s`, MaxTextureSize, clip(a.raw("texture_size")))
			}
			size[k] = int(*v)
		}
		if size[0] != m.TexW || size[1] != m.TexH {
			m.TexW, m.TexH = size[0], size[1]
			b.texSizeChanged = true
		}
	}
	b.entries = append(b.entries, entry{kind: entryModel})
	return nil
}
