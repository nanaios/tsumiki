package ops

import (
	"math"
	"slices"

	"github.com/nanaios/tsumiki/internal/model"
)

// Block and item model limits (Minecraft's JSON model format).
const (
	blockMin = -16.0
	blockMax = 32.0
	// eps absorbs floating point noise from moves (e.g. 0.1+0.2).
	eps = 1e-9
)

// blockAngles are the cube rotation angles block and item models allow.
var blockAngles = []float64{-45, -22.5, 0, 22.5, 45}

// MaxTextureSize is the largest texture space (width or height).
const MaxTextureSize = 4096

// Validate checks the kind-specific constraints of a whole model: for block
// and item models every cube rotation is on at most one axis with an angle
// of -45, -22.5, 0, 22.5 or 45, groups are not rotated, inflate is 0 and
// cubes stay within -16..32. It returns a *model.Error (INVALID_OP).
//
// It also checks the rules of every kind: entity cubes are not rotated,
// sizes are >= 0, numbers are finite, part names are non-empty and at most
// 64 characters, the outliner has no cycles and the texture space is
// within 1..4096. Parts are checked in ID order and the first problem is
// reported, naming the part ("c3 ear: entity cubes can't rotate; ...").
func Validate(m *model.Model) error {
	if m == nil {
		return model.Errf(model.CodeInvalidOp, "no model")
	}
	if m.TexW < 1 || m.TexW > MaxTextureSize || m.TexH < 1 || m.TexH > MaxTextureSize {
		return model.Errf(model.CodeInvalidOp, "texture size must be 1..4096 on each side, got %dx%d", m.TexW, m.TexH)
	}
	if err := checkCycles(m); err != nil {
		return err
	}
	ids := make([]string, 0, len(m.Groups)+len(m.Cubes))
	for id := range m.Groups {
		ids = append(ids, id)
	}
	for id := range m.Cubes {
		ids = append(ids, id)
	}
	model.SortIDs(ids)
	for _, id := range ids {
		if err := validatePart(m, id); err != nil {
			return err
		}
	}
	return nil
}

// checkCycles reports a group that is its own ancestor.
func checkCycles(m *model.Model) error {
	limit := len(m.Groups) + 1
	ids := make([]string, 0, len(m.Groups))
	for id := range m.Groups {
		ids = append(ids, id)
	}
	model.SortIDs(ids)
	for _, id := range ids {
		steps := 0
		for p := m.Groups[id].Parent; p != ""; p = m.ParentOf(p) {
			if p == id || steps > limit {
				return model.Errf(model.CodeInvalidOp, "group %s is inside itself (cycle in the outliner)", id)
			}
			steps++
		}
	}
	return nil
}

// validatePart checks one group or cube. It returns nil for unknown IDs.
func validatePart(m *model.Model, id string) *model.Error {
	if g := m.Groups[id]; g != nil {
		return validateGroup(m, g)
	}
	if c := m.Cubes[id]; c != nil {
		return validateCube(m, c)
	}
	return nil
}

// partErr returns an INVALID_OP error about a part: "c3 ear: <message>".
func partErr(id, name, format string, v ...any) *model.Error {
	label := id
	if name != "" {
		label += " " + name
	}
	return model.Errf(model.CodeInvalidOp, label+": "+format, v...)
}

func finiteVec(v model.Vec3) bool {
	for _, f := range v {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

func finite(fs ...float64) bool {
	for _, f := range fs {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

func kindName(k model.Kind) string {
	if k == "" {
		return "block"
	}
	return string(k)
}

func validateGroup(m *model.Model, g *model.Group) *model.Error {
	if msg := nameProblem(g.Name); msg != "" {
		return partErr(g.ID, "", "name %s", msg)
	}
	if !finiteVec(g.Origin) || !finiteVec(g.Rotation) {
		return partErr(g.ID, g.Name, "origin and rotation must be finite numbers")
	}
	if m.Kind != model.KindEntity && !g.Rotation.IsZero() {
		return partErr(g.ID, g.Name, "groups in %s models can't rotate (they are folders only); rotate the cubes instead (one axis, -45..45 in 22.5 degree steps)", kindName(m.Kind))
	}
	return nil
}

func validateCube(m *model.Model, c *model.Cube) *model.Error {
	if msg := nameProblem(c.Name); msg != "" {
		return partErr(c.ID, "", "name %s", msg)
	}
	if !finiteVec(c.From) || !finiteVec(c.Size) || !finiteVec(c.Origin) || !finiteVec(c.Rotation) ||
		!finite(c.Inflate, c.UVOffset[0], c.UVOffset[1]) {
		return partErr(c.ID, c.Name, "from, size, origin, rotation, inflate and uv_offset must be finite numbers")
	}
	for _, f := range c.Faces {
		if f != nil && !finite(f.UV[0], f.UV[1], f.UV[2], f.UV[3]) {
			return partErr(c.ID, c.Name, "face UVs must be finite numbers")
		}
	}
	if c.Size[0] < 0 || c.Size[1] < 0 || c.Size[2] < 0 {
		return partErr(c.ID, c.Name, "size must be >= 0 on every axis, got size%s", fmtVec(c.Size))
	}
	if m.Kind == model.KindEntity {
		if !c.Rotation.IsZero() {
			return partErr(c.ID, c.Name, "entity cubes can't rotate; rotate a group instead (got rotation%s)", fmtVec(c.Rotation))
		}
		return nil
	}
	kind := kindName(m.Kind)
	axes, allowed := 0, true
	for _, r := range c.Rotation {
		if r != 0 {
			axes++
		}
		if !slices.Contains(blockAngles, r) {
			allowed = false
		}
	}
	if axes > 1 || !allowed {
		return partErr(c.ID, c.Name, "%s cubes can rotate around one axis only, by -45, -22.5, 0, 22.5 or 45 degrees (got rotation%s)", kind, fmtVec(c.Rotation))
	}
	if c.Inflate != 0 {
		return partErr(c.ID, c.Name, "%s models can't use inflate; change the size instead (got inflate %s)", kind, FormatNum(c.Inflate))
	}
	to := c.To()
	for k := 0; k < 3; k++ {
		if c.From[k] < blockMin-eps || to[k] > blockMax+eps {
			return partErr(c.ID, c.Name, "%s cubes must stay within -16..32 on every axis (from%s to%s)", kind, fmtVec(c.From), fmtVec(to))
		}
	}
	return nil
}
