package ops

import (
	"math"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// FormatNum formats a number compactly, as in result lines: integers without
// decimals, other values rounded to at most 4 decimals with trailing zeros
// trimmed ("8", "-2.5", "0.3333"). Negative zero prints as "0".
func FormatNum(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if math.Abs(f) < 1e15 {
		f = math.Round(f*1e4) / 1e4
	}
	if f == 0 {
		f = 0 // turns -0 into 0
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// formatTuple formats numbers as "(a,b,c)".
func formatTuple(vals ...float64) string {
	var b strings.Builder
	b.WriteByte('(')
	for k, v := range vals {
		if k > 0 {
			b.WriteByte(',')
		}
		b.WriteString(FormatNum(v))
	}
	b.WriteByte(')')
	return b.String()
}

// fmtVec formats a vector as "(x,y,z)".
func fmtVec(v model.Vec3) string { return formatTuple(v[0], v[1], v[2]) }

// fmtSize formats a cube size as "8x8x8".
func fmtSize(v model.Vec3) string {
	return FormatNum(v[0]) + "x" + FormatNum(v[1]) + "x" + FormatNum(v[2])
}

// parentName returns the parent's ID or "root".
func parentName(p string) string {
	if p == "" {
		return "root"
	}
	return p
}

// addedGroupLine describes a new group: "+ g4 head pivot(0,24,0) in g1".
func addedGroupLine(g *model.Group) string {
	var b strings.Builder
	b.WriteString("+ " + g.ID + " " + g.Name + " pivot" + fmtVec(g.Origin) + " in " + parentName(g.Parent))
	if !g.Rotation.IsZero() {
		b.WriteString(" rot" + fmtVec(g.Rotation))
	}
	if !g.Visible {
		b.WriteString(" hidden")
	}
	return b.String()
}

// addedCubeLine describes a new cube:
// "+ c13 ear_l 2x3x1 at(-3,32,-1) in g1 uv(0,14)".
func addedCubeLine(m *model.Model, c *model.Cube) string {
	var b strings.Builder
	b.WriteString("+ " + c.ID + " " + c.Name + " " + fmtSize(c.Size) + " at" + fmtVec(c.From) + " in " + parentName(c.Parent))
	if m.UVMode == model.UVBox {
		b.WriteString(" uv" + formatTuple(c.UVOffset[0], c.UVOffset[1]))
	}
	if !c.Rotation.IsZero() {
		b.WriteString(" rot" + fmtVec(c.Rotation))
	}
	if c.Inflate != 0 {
		b.WriteString(" inflate(" + FormatNum(c.Inflate) + ")")
	}
	if c.Mirror {
		b.WriteString(" mirror")
	}
	if !c.Shade() {
		b.WriteString(" shade(false)")
	}
	if n := c.LightEmission(); n > 0 {
		b.WriteString(" light_emission(" + strconv.Itoa(n) + ")")
	}
	if !c.Visible {
		b.WriteString(" hidden")
	}
	return b.String()
}

// groupChanges lists the changed fields of a group as line tokens, in the
// order name, parent, index, origin, rotation, visible.
func groupChanges(before, after *model.Group, reordered bool, index int) []string {
	var t []string
	if before.Name != after.Name {
		t = append(t, "name("+after.Name+")")
	}
	if before.Parent != after.Parent {
		t = append(t, "parent "+parentName(after.Parent))
	} else if reordered {
		t = append(t, "index "+strconv.Itoa(index))
	}
	if before.Origin != after.Origin {
		t = append(t, "origin"+fmtVec(after.Origin))
	}
	if before.Rotation != after.Rotation {
		t = append(t, "rotation"+fmtVec(after.Rotation))
	}
	if before.Visible != after.Visible {
		t = append(t, "visible("+strconv.FormatBool(after.Visible)+")")
	}
	return t
}

// cubeChanges lists the changed fields of a cube as line tokens, in the
// order name, parent, index, size, from, origin, rotation, inflate, mirror,
// uv_offset, visible, shade, light_emission, faces. Face changes are only
// reported for per-face models (box UV faces follow from size, uv_offset and
// mirror).
func cubeChanges(m *model.Model, before, after *model.Cube, reordered bool, index int) []string {
	var t []string
	if before.Name != after.Name {
		t = append(t, "name("+after.Name+")")
	}
	if before.Parent != after.Parent {
		t = append(t, "parent "+parentName(after.Parent))
	} else if reordered {
		t = append(t, "index "+strconv.Itoa(index))
	}
	if before.Size != after.Size {
		t = append(t, "size"+fmtVec(after.Size))
	}
	if before.From != after.From {
		t = append(t, "from"+fmtVec(after.From))
	}
	if before.Origin != after.Origin {
		t = append(t, "origin"+fmtVec(after.Origin))
	}
	if before.Rotation != after.Rotation {
		t = append(t, "rotation"+fmtVec(after.Rotation))
	}
	if before.Inflate != after.Inflate {
		t = append(t, "inflate("+FormatNum(after.Inflate)+")")
	}
	if before.Mirror != after.Mirror {
		t = append(t, "mirror("+strconv.FormatBool(after.Mirror)+")")
	}
	if before.UVOffset != after.UVOffset {
		t = append(t, "uv_offset"+formatTuple(after.UVOffset[0], after.UVOffset[1]))
	}
	if before.Visible != after.Visible {
		t = append(t, "visible("+strconv.FormatBool(after.Visible)+")")
	}
	if before.Shade() != after.Shade() {
		t = append(t, "shade("+strconv.FormatBool(after.Shade())+")")
	}
	if before.LightEmission() != after.LightEmission() {
		t = append(t, "light_emission("+strconv.Itoa(after.LightEmission())+")")
	}
	if m.UVMode != model.UVBox {
		if dirs := changedFaces(before, after); len(dirs) > 0 {
			t = append(t, "faces("+strings.Join(dirs, ",")+")")
		}
	}
	return t
}

// changedFaces returns the directions whose face data differs, or ["all"]
// when all six do.
func changedFaces(before, after *model.Cube) []string {
	var dirs []string
	for _, d := range model.AllDirs {
		if !sameFace(before.Faces[d], after.Faces[d]) {
			dirs = append(dirs, string(d))
		}
	}
	if len(dirs) == len(model.AllDirs) {
		return []string{"all"}
	}
	return dirs
}

// sameFace compares the data of two faces (Extra is ignored).
func sameFace(a, b *model.Face) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.UV == b.UV && a.Texture == b.Texture && a.Rotation == b.Rotation &&
		a.Cullface == b.Cullface && a.TintIndex == b.TintIndex && a.Enabled == b.Enabled
}

// modelChanges lists the changed model fields: name and texture_size.
func modelChanges(before, after *model.Model) []string {
	var t []string
	if before.Name != after.Name {
		t = append(t, "name("+after.Name+")")
	}
	if before.TexW != after.TexW || before.TexH != after.TexH {
		t = append(t, "texture_size("+strconv.Itoa(after.TexW)+","+strconv.Itoa(after.TexH)+")")
	}
	if before.FrontGUILight() != after.FrontGUILight() {
		light := "side"
		if after.FrontGUILight() {
			light = "front"
		}
		t = append(t, "gui_light("+light+")")
	}
	return t
}

// plural returns "1 cube" or "3 cubes".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
