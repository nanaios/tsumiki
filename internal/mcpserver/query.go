package mcpserver

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/ops"
)

// pageLines is the number of part lines per page of query results.
const pageLines = 200

func (c *call) query(a QueryArgs) *mcp.CallToolResult {
	d, res := c.open(a.Model)
	if res != nil {
		return res
	}
	m := d.Model()
	switch strings.TrimSpace(a.What) {
	case "", "outline":
		return outlineResult(m, a)
	case "element":
		return elementResult(m, d.Rev(), a)
	case "selection":
		return selectionResult(m, d.Selection())
	case "textures":
		return texturesResult(m)
	case "uv_layout":
		return uvLayoutResult(m, a.Page)
	}
	return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "unknown what %q (outline, element, selection, textures, uv_layout)", a.What))
}

// num formats a number compactly (integers without decimals, up to 4
// decimals otherwise), like the edit result lines.
func num(f float64) string { return ops.FormatNum(f) }

func tuple(vs ...float64) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = num(v)
	}
	return "(" + strings.Join(parts, ",") + ")"
}

func vec(v model.Vec3) string { return tuple(v[0], v[1], v[2]) }

func sizeText(v model.Vec3) string { return num(v[0]) + "x" + num(v[1]) + "x" + num(v[2]) }

// outlineItem is one part of an outline, before formatting.
type outlineItem struct {
	id    string
	depth int
}

// outlineItems lists the parts of an outline in outliner order: the whole
// tree, or the subtrees of ids (depth relative to them). depth < 0 means
// no limit. Unknown IDs are returned in missing.
func outlineItems(m *model.Model, ids []string, depth int) (items []outlineItem, missing []string) {
	var walk func(id string, d int)
	walk = func(id string, d int) {
		items = append(items, outlineItem{id, d})
		if g := m.Groups[id]; g != nil && (depth < 0 || d < depth) {
			for _, ch := range g.Children {
				walk(ch, d+1)
			}
		}
	}
	if len(ids) == 0 {
		for _, id := range m.Root {
			walk(id, 0)
		}
		return items, nil
	}
	listed := map[string]bool{}
	for _, id := range ids {
		if !m.Exists(id) {
			missing = append(missing, id)
			continue
		}
		listed[id] = true
	}
	// Outliner order; a listed part inside another listed subtree is shown there.
	m.Walk(func(id string, _ int) bool {
		if !listed[id] {
			return true
		}
		for _, anc := range m.Ancestors(id) {
			if listed[anc] {
				return true
			}
		}
		walk(id, 0)
		return false
	})
	return items, missing
}

// outlineLines formats outline items: group lines "g1 head  pivot(0,24,0)"
// and cube lines with aligned columns "c1 skull  8x8x8  at(-4,24,-4)
// uv(0,0)" (uv in box mode), followed by rot(...), pivot(...) for rotated
// cubes, inflate(n), mirror, shade(false), light_emission(n) and hidden when
// they apply.
func outlineLines(m *model.Model, items []outlineItem) []string {
	box := m.UVMode == model.UVBox
	type cubeCols struct{ name, size, at, rest string }
	cols := map[int]cubeCols{}
	wName, wSize, wAt := 0, 0, 0
	for i, it := range items {
		c := m.Cubes[it.id]
		if c == nil {
			continue
		}
		cc := cubeCols{
			name: strings.Repeat("  ", it.depth) + c.ID + " " + c.Name,
			size: sizeText(c.Size),
			at:   "at" + vec(c.From),
		}
		var rest []string
		if box {
			rest = append(rest, "uv"+tuple(c.UVOffset[0], c.UVOffset[1]))
		}
		if !c.Rotation.IsZero() {
			rest = append(rest, "rot"+vec(c.Rotation), "pivot"+vec(c.Origin))
		}
		if c.Inflate != 0 {
			rest = append(rest, "inflate("+num(c.Inflate)+")")
		}
		if c.Mirror {
			rest = append(rest, "mirror")
		}
		if !c.Shade() {
			rest = append(rest, "shade(false)")
		}
		if n := c.LightEmission(); n > 0 {
			rest = append(rest, fmt.Sprintf("light_emission(%d)", n))
		}
		if !c.Visible {
			rest = append(rest, "hidden")
		}
		cc.rest = strings.Join(rest, "  ")
		cols[i] = cc
		wName = max(wName, len(cc.name))
		wSize = max(wSize, len(cc.size))
		wAt = max(wAt, len(cc.at))
	}
	out := make([]string, 0, len(items))
	for i, it := range items {
		if g := m.Groups[it.id]; g != nil {
			line := strings.Repeat("  ", it.depth) + g.ID + " " + g.Name + "  pivot" + vec(g.Origin)
			if !g.Rotation.IsZero() {
				line += "  rot" + vec(g.Rotation)
			}
			if !g.Visible {
				line += "  hidden"
			}
			out = append(out, line)
			continue
		}
		cc, ok := cols[i]
		if !ok {
			continue
		}
		line := pad(cc.name, wName) + "  " + pad(cc.size, wSize) + "  " + pad(cc.at, wAt)
		if cc.rest != "" {
			line += "  " + cc.rest
		}
		out = append(out, strings.TrimRight(line, " "))
	}
	return out
}

func pad(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(s))
}

// pageOf returns the 1-based page p (clamped to at least 1) of n items and
// the page count; ok is false when p is past the last page.
func pageOf(p, n int) (page, pages, from, to int, ok bool) {
	pages = max(1, (n+pageLines-1)/pageLines)
	page = max(p, 1)
	if page > pages {
		return page, pages, 0, 0, false
	}
	return page, pages, (page - 1) * pageLines, min(page*pageLines, n), true
}

func outlineResult(m *model.Model, a QueryArgs) *mcp.CallToolResult {
	depth := -1
	if a.Depth != nil {
		if *a.Depth < 0 {
			return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "depth must be 0 or more"))
		}
		depth = *a.Depth
	}
	items, missing := outlineItems(m, a.IDs, depth)
	if len(missing) > 0 {
		return errorResult(m.ID, model.Errf(model.CodeNotFound, "no part %s in the model", strings.Join(missing, ", ")))
	}
	page, pages, from, to, ok := pageOf(a.Page, len(items))
	if !ok {
		return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "page %d does not exist (pages 1..%d)", page, pages))
	}
	lines := []string{fmt.Sprintf("[%s] %s: %s, %s, texture space %dx%d (page %d/%d)", m.ID, m.Name, count(len(m.Groups), "group"), count(len(m.Cubes), "cube"), m.TexW, m.TexH, page, pages)}
	if len(items) == 0 {
		lines = append(lines, `(no parts yet; add some with the edit tool: help topic edit.ops)`)
	}
	lines = append(lines, outlineLines(m, items[from:to])...)
	lines = append(lines, "textures: "+textureList(m))
	if m.Kind != model.KindEntity {
		lines = append(lines, "display: "+displaySummary(m))
	}
	if page < pages {
		lines = append(lines, fmt.Sprintf("next page: query page %d", page+1))
	}
	return linesResult(lines)
}

// displaySummary lists the display slots a block or item model sets:
// "gui rot(30,225,0) move(0,0,0) scale(0.625,0.625,0.625); others from the
// parent minecraft:block/block", plus "; gui_light front" when set.
func displaySummary(m *model.Model) string {
	parent := m.ParentModel()
	if parent == "" {
		parent = "minecraft:block/block"
	}
	disp := m.Display()
	var parts []string
	for _, s := range model.DisplaySlots {
		if t, ok := disp[s]; ok {
			parts = append(parts, fmt.Sprintf("%s rot%s move%s scale%s", s, vecString(t.Rotation), vecString(t.Translation), vecString(t.Scale)))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "every slot from the parent "+parent)
	} else if len(parts) < len(model.DisplaySlots) {
		parts = append(parts, "others from the parent "+parent)
	}
	if m.FrontGUILight() {
		parts = append(parts, "gui_light front")
	}
	return strings.Join(parts, "; ")
}

// vecString formats a vector as "(1,2.5,0)".
func vecString(v model.Vec3) string {
	return "(" + num(v[0]) + "," + num(v[1]) + "," + num(v[2]) + ")"
}

// textureList is "t1 wolf 64x64, t2 eyes 16x16" or "none".
func textureList(m *model.Model) string {
	if len(m.Textures) == 0 {
		return "none"
	}
	parts := make([]string, len(m.Textures))
	for i, t := range m.Textures {
		parts[i] = fmt.Sprintf("%s %s %dx%d", t.ID, t.Name, t.Width(), t.Height())
	}
	return strings.Join(parts, ", ")
}

// Fields of query element, in output order.
var (
	cubeFields    = []string{"id", "name", "parent", "from", "size", "to", "origin", "rotation", "inflate", "mirror", "uv_offset", "visible", "shade", "light_emission", "faces"}
	groupFields   = []string{"id", "name", "parent", "origin", "rotation", "visible", "children"}
	textureFields = []string{"id", "name", "path", "width", "height", "palette"}
)

func elementResult(m *model.Model, rev int, a QueryArgs) *mcp.CallToolResult {
	if len(a.IDs) == 0 {
		return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "element needs ids (part or texture IDs, e.g. [\"c1\",\"g2\"])"))
	}
	var missing []string
	for _, id := range a.IDs {
		if !m.Exists(id) && m.Texture(id) == nil {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return errorResult(m.ID, model.Errf(model.CodeNotFound, "no part or texture %s in the model", strings.Join(missing, ", ")))
	}
	var unknown []string
	for _, f := range a.Fields {
		if !slices.Contains(cubeFields, f) && !slices.Contains(groupFields, f) && !slices.Contains(textureFields, f) {
			unknown = append(unknown, f)
		}
	}
	if len(unknown) > 0 {
		return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "unknown field %s (cubes: %s; groups: %s; textures: %s)",
			strings.Join(unknown, ", "), strings.Join(cubeFields, " "), strings.Join(groupFields, " "), strings.Join(textureFields, " ")))
	}
	lines := []string{fmt.Sprintf("[%s] %s (rev %d):", m.ID, count(len(a.IDs), "element"), rev)}
	seen := map[string]bool{}
	doc := m.Doc()
	for _, id := range a.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		var (
			v     any
			order []string
		)
		switch {
		case doc.Cubes[id] != nil:
			v, order = doc.Cubes[id], cubeFields
		case doc.Groups[id] != nil:
			v, order = doc.Groups[id], groupFields
		default:
			for i := range doc.Textures {
				if doc.Textures[i].ID == id {
					v, order = doc.Textures[i], textureFields
				}
			}
		}
		line, err := elementJSON(m, v, order, a.Fields)
		if err != nil {
			return errorResult(m.ID, err)
		}
		lines = append(lines, line)
	}
	return linesResult(lines)
}

// elementJSON encodes v as one compact JSON object with the fields of order
// (only those in want, when given; "id" always). Cubes get the computed
// field "to" (from + size) when it is asked for, and in block and item
// models the element flags "shade" and "light_emission".
func elementJSON(m *model.Model, v any, order, want []string) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", model.Errf(model.CodeInternal, "encode element: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", model.Errf(model.CodeInternal, "encode element: %v", err)
	}
	if c, ok := v.(*model.Cube); ok {
		to, _ := json.Marshal(c.To())
		fields["to"] = to
		if m.Kind != model.KindEntity {
			fields["shade"] = json.RawMessage(strconv.FormatBool(c.Shade()))
			fields["light_emission"] = json.RawMessage(strconv.Itoa(c.LightEmission()))
		}
	}
	var b strings.Builder
	b.WriteByte('{')
	n := 0
	for _, k := range order {
		raw, ok := fields[k]
		if !ok {
			continue
		}
		if k != "id" && (len(want) > 0 && !slices.Contains(want, k) || len(want) == 0 && k == "to") {
			continue
		}
		if n > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		b.Write(key)
		b.WriteByte(':')
		b.Write(raw)
		n++
	}
	b.WriteByte('}')
	return b.String(), nil
}

func selectionResult(m *model.Model, sel []string) *mcp.CallToolResult {
	if len(sel) == 0 {
		return textResult(fmt.Sprintf("[%s] nothing is selected in the editor", m.ID))
	}
	names := make([]string, len(sel))
	items := make([]outlineItem, len(sel))
	for i, id := range sel {
		names[i] = id + " " + partName(m, id)
		items[i] = outlineItem{id: id}
	}
	lines := []string{fmt.Sprintf("[%s] human selection: %s", m.ID, strings.Join(names, ", "))}
	lines = append(lines, outlineLines(m, items)...)
	return linesResult(lines)
}

func partName(m *model.Model, id string) string {
	if g := m.Groups[id]; g != nil {
		return g.Name
	}
	if c := m.Cubes[id]; c != nil {
		return c.Name
	}
	return ""
}

func texturesResult(m *model.Model) *mcp.CallToolResult {
	if len(m.Textures) == 0 {
		return linesResult([]string{
			fmt.Sprintf("[%s] no textures (texture space %dx%d)", m.ID, m.TexW, m.TexH),
			`create one with the texture tool: {"op":"create","name":"<name>"}`,
		})
	}
	lines := []string{fmt.Sprintf("[%s] textures (texture space %dx%d):", m.ID, m.TexW, m.TexH)}
	for _, t := range m.Textures {
		line := fmt.Sprintf("%s %s %dx%d %s", t.ID, t.Name, t.Width(), t.Height(), t.Path)
		if len(t.Palette) == 0 {
			line += "  palette: none"
		} else {
			parts := make([]string, len(t.Palette))
			for i, p := range t.Palette {
				parts[i] = p.Name + "=" + p.Color
			}
			line += "  palette: " + strings.Join(parts, " ")
		}
		lines = append(lines, line)
	}
	return linesResult(lines)
}

// rect is a normalized rectangle in UV space.
type rect struct{ x1, y1, x2, y2 float64 }

func normRect(uv [4]float64) rect {
	return rect{math.Min(uv[0], uv[2]), math.Min(uv[1], uv[3]), math.Max(uv[0], uv[2]), math.Max(uv[1], uv[3])}
}

func (r rect) empty() bool { return r.x2 <= r.x1 || r.y2 <= r.y1 }

func (r rect) intersect(o rect) rect {
	return rect{math.Max(r.x1, o.x1), math.Max(r.y1, o.y1), math.Min(r.x2, o.x2), math.Min(r.y2, o.y2)}
}

func (r rect) union(o rect) rect {
	if r.empty() {
		return o
	}
	return rect{math.Min(r.x1, o.x1), math.Min(r.y1, o.y1), math.Max(r.x2, o.x2), math.Max(r.y2, o.y2)}
}

func (r rect) String() string { return tuple(r.x1, r.y1) + "-" + tuple(r.x2, r.y2) }

func uvLayoutResult(m *model.Model, p int) *mcp.CallToolResult {
	var lines []string
	if m.UVMode == model.UVBox {
		lines = boxLayoutLines(m)
	} else {
		lines = faceLayoutLines(m)
	}
	page, pages, from, to, ok := pageOf(p, len(lines))
	if !ok {
		return errorResult(m.ID, model.Errf(model.CodeInvalidOp, "page %d does not exist (pages 1..%d)", page, pages))
	}
	mode := "box UV"
	if m.UVMode == model.UVPerFace {
		mode = "per-face UV"
	}
	out := []string{fmt.Sprintf("[%s] uv_layout (%s, texture space %dx%d, page %d/%d):", m.ID, mode, m.TexW, m.TexH, page, pages)}
	if len(lines) == 0 {
		out = append(out, "(no cubes)")
	}
	out = append(out, lines[from:to]...)
	if page < pages {
		out = append(out, fmt.Sprintf("next page: query what uv_layout page %d", page+1))
	}
	return linesResult(out)
}

// boxLayoutLines: one line per cube "c1 skull uv(0,0) 32x16" (offset and
// footprint), then overlaps between cubes and rectangles outside the
// texture space.
func boxLayoutLines(m *model.Model) []string {
	ids := m.CubeIDs()
	faces := make([][]rect, len(ids))
	var lines []string
	for i, id := range ids {
		c := m.Cubes[id]
		w, h, dd := math.Abs(c.Size[0]), math.Abs(c.Size[1]), math.Abs(c.Size[2])
		line := fmt.Sprintf("%s %s uv%s %sx%s", c.ID, c.Name, tuple(c.UVOffset[0], c.UVOffset[1]), num(2*dd+2*w), num(dd+h))
		if c.Mirror {
			line += " mirror"
		}
		lines = append(lines, line)
		for _, r := range model.BoxUVRects(c.Size, c.UVOffset, c.Mirror) {
			if nr := normRect(r); !nr.empty() {
				faces[i] = append(faces[i], nr)
			}
		}
	}
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			var area rect
			for _, a := range faces[i] {
				for _, b := range faces[j] {
					if x := a.intersect(b); !x.empty() {
						area = area.union(x)
					}
				}
			}
			if area.empty() {
				continue
			}
			line := fmt.Sprintf("overlap: %s %s at %s", ids[i], ids[j], area)
			ci, cj := m.Cubes[ids[i]], m.Cubes[ids[j]]
			if ci.UVOffset == cj.UVOffset && absVec(ci.Size) == absVec(cj.Size) {
				line += " (same layout: fine for parts that share pixels, like a mirrored pair)"
			}
			lines = append(lines, line)
		}
	}
	space := rect{0, 0, float64(m.TexW), float64(m.TexH)}
	for i, id := range ids {
		var all rect
		for _, r := range faces[i] {
			all = all.union(r)
		}
		if all.empty() || (all.x1 >= space.x1 && all.y1 >= space.y1 && all.x2 <= space.x2 && all.y2 <= space.y2) {
			continue
		}
		lines = append(lines, fmt.Sprintf("outside: %s %s exceeds %dx%d", id, all, m.TexW, m.TexH))
	}
	return lines
}

func absVec(v model.Vec3) model.Vec3 {
	return model.Vec3{math.Abs(v[0]), math.Abs(v[1]), math.Abs(v[2])}
}

// faceLayoutLines: one line per enabled face "c1 north (0,0)-(16,16) t1 rot90".
func faceLayoutLines(m *model.Model) []string {
	var lines []string
	for _, id := range m.CubeIDs() {
		c := m.Cubes[id]
		for _, d := range model.AllDirs {
			f := c.Faces[d]
			if f == nil || !f.Enabled {
				continue
			}
			line := fmt.Sprintf("%s %s %s-%s", c.ID, d, tuple(f.UV[0], f.UV[1]), tuple(f.UV[2], f.UV[3]))
			if f.Texture != "" {
				line += " " + f.Texture
			} else {
				line += " no-texture"
			}
			if f.Rotation != 0 {
				line += fmt.Sprintf(" rot%d", f.Rotation)
			}
			r := normRect(f.UV)
			if r.x1 < 0 || r.y1 < 0 || r.x2 > float64(m.TexW) || r.y2 > float64(m.TexH) {
				line += " outside"
			}
			lines = append(lines, line)
		}
	}
	return lines
}
