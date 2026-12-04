package ops

import (
	"fmt"
	"math"
	"slices"

	"github.com/nanaios/tsumiki/internal/model"
)

// DefaultFaceUVs returns Minecraft's default UV rectangles for the faces of
// a cube spanning from..from+size, in the model's UV space: computed in
// block units (0..16), scaled by texW/16 and texH/16 and clamped to the UV
// space. With f = from and t = from+size:
//
//	down  [f.x, 16-t.z, t.x, 16-f.z]     up    [f.x, f.z, t.x, t.z]
//	north [16-t.x, 16-t.y, 16-f.x, 16-f.y] south [f.x, 16-t.y, t.x, 16-f.y]
//	west  [f.z, 16-t.y, t.z, 16-f.y]     east  [16-t.z, 16-t.y, 16-f.z, 16-f.y]
func DefaultFaceUVs(from, size model.Vec3, texW, texH int) map[model.Dir][4]float64 {
	f, t := from, from.Add(size)
	raw := map[model.Dir][4]float64{
		model.Down:  {f[0], 16 - t[2], t[0], 16 - f[2]},
		model.Up:    {f[0], f[2], t[0], t[2]},
		model.North: {16 - t[0], 16 - t[1], 16 - f[0], 16 - f[1]},
		model.South: {f[0], 16 - t[1], t[0], 16 - f[1]},
		model.West:  {f[2], 16 - t[1], t[2], 16 - f[1]},
		model.East:  {16 - t[2], 16 - t[1], 16 - f[2], 16 - f[1]},
	}
	w, h := float64(texW), float64(texH)
	sx, sy := w/16, h/16
	out := make(map[model.Dir][4]float64, 6)
	for d, r := range raw {
		out[d] = [4]float64{
			clampF(r[0]*sx, 0, w), clampF(r[1]*sy, 0, h),
			clampF(r[2]*sx, 0, w), clampF(r[3]*sy, 0, h),
		}
	}
	return out
}

func clampF(v, lo, hi float64) float64 { return math.Min(math.Max(v, lo), hi) }

// setDefaultUVs resets the face UVs of a per-face cube to the defaults.
func setDefaultUVs(m *model.Model, c *model.Cube) {
	c.EnsureFaces()
	for d, uv := range DefaultFaceUVs(c.From, c.Size, m.TexW, m.TexH) {
		c.Faces[d].UV = uv
	}
}

// PackBoxUV gives the listed cubes (all cubes when ids is empty) new
// non-overlapping Box UV offsets inside the model's texture space, keeping
// the other cubes where they are. It fails with INVALID_OP when they do not
// fit, naming the texture size that would be needed.
//
// Group IDs stand for the cubes inside them. Packing is deterministic:
// the cubes are placed largest first (by footprint area, then height, then
// width, then outliner order), each at the top-most, then left-most free
// position of the integer grid, where the footprint of a cube with size
// (W,H,D) is (2D+2W) x (D+H) rounded up and the unlisted cubes' footprints
// are obstacles. m is only changed on success.
func PackBoxUV(m *model.Model, ids []string) error {
	if m == nil {
		return model.Errf(model.CodeInvalidOp, "no model")
	}
	if m.UVMode != model.UVBox {
		return model.Errf(model.CodeInvalidOp, "box UV packing needs a box UV (entity) model; per-face models use default face UVs")
	}
	cubes, err := cubesIn(m, ids)
	if err != nil {
		return err
	}
	if len(cubes) == 0 {
		return nil
	}
	pos, err := packCubes(m, cubes)
	if err != nil {
		return err
	}
	for _, id := range cubes {
		c := m.Cubes[id]
		c.UVOffset = [2]float64{float64(pos[id][0]), float64(pos[id][1])}
		m.SyncBoxUV(c)
	}
	return nil
}

// cubesIn returns the cubes listed in ids (groups stand for the cubes inside
// them), or all cubes when ids is empty, in outliner order without repeats.
func cubesIn(m *model.Model, ids []string) ([]string, error) {
	all := m.CubeIDs()
	if len(ids) == 0 {
		return all, nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		switch {
		case m.Cubes[id] != nil:
			want[id] = true
		case m.Groups[id] != nil:
			for _, d := range m.Descendants(id) {
				if m.Cubes[d] != nil {
					want[d] = true
				}
			}
		default:
			return nil, model.Errf(model.CodeNotFound, "no group or cube %s", id)
		}
	}
	out := make([]string, 0, len(want))
	for _, id := range all {
		if want[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// rect is a half-open integer rectangle [x1,x2) x [y1,y2) on the texture.
type rect struct{ x1, y1, x2, y2 int }

func (r rect) empty() bool { return r.x2 <= r.x1 || r.y2 <= r.y1 }

func (r rect) overlaps(o rect) bool {
	return !r.empty() && !o.empty() && r.x1 < o.x2 && o.x1 < r.x2 && r.y1 < o.y2 && o.y1 < r.y2
}

// coordLimit bounds rectangle coordinates; anything beyond it is outside
// every possible texture space anyway.
const coordLimit = 4 * MaxTextureSize

func toInt(f float64) int {
	return int(clampF(f, -coordLimit, coordLimit))
}

// footSize returns the integer footprint of a cube's Box UV: (2D+2W) x (D+H)
// rounded up.
func footSize(c *model.Cube) (w, h int) {
	fw, fh := model.BoxUVFootprint(c.Size)
	return toInt(math.Ceil(fw - eps)), toInt(math.Ceil(fh - eps))
}

// footRect returns the area a cube's Box UV covers at its current offset,
// rounded outward to whole pixels.
func footRect(c *model.Cube) rect {
	fw, fh := model.BoxUVFootprint(c.Size)
	u, v := c.UVOffset[0], c.UVOffset[1]
	return rect{
		x1: toInt(math.Floor(u + eps)), y1: toInt(math.Floor(v + eps)),
		x2: toInt(math.Ceil(u + fw - eps)), y2: toInt(math.Ceil(v + fh - eps)),
	}
}

// packItem is a cube to place.
type packItem struct {
	id    string
	w, h  int
	order int // outliner position (tie breaker)
}

// obstaclesExcept returns the footprints of all cubes not in skip, in
// outliner order.
func obstaclesExcept(m *model.Model, skip map[string]bool) []rect {
	var out []rect
	for _, id := range m.CubeIDs() {
		if skip[id] {
			continue
		}
		if r := footRect(m.Cubes[id]); !r.empty() {
			out = append(out, r)
		}
	}
	return out
}

// packCubes finds positions for the cubes (others are obstacles) or returns
// an INVALID_OP error naming the texture size that would be needed.
func packCubes(m *model.Model, cubes []string) (map[string][2]int, error) {
	listed := map[string]bool{}
	for _, id := range cubes {
		listed[id] = true
	}
	obstacles := obstaclesExcept(m, listed)
	order := map[string]int{}
	for k, id := range m.CubeIDs() {
		order[id] = k
	}
	items := make([]packItem, 0, len(cubes))
	for _, id := range cubes {
		w, h := footSize(m.Cubes[id])
		items = append(items, packItem{id: id, w: w, h: h, order: order[id]})
	}
	slices.SortFunc(items, func(a, b packItem) int {
		switch {
		case a.w*a.h != b.w*b.h:
			return b.w*b.h - a.w*a.h
		case a.h != b.h:
			return b.h - a.h
		case a.w != b.w:
			return b.w - a.w
		}
		return a.order - b.order
	})
	texW, texH := max(m.TexW, 1), max(m.TexH, 1)
	if pos, ok := packInto(items, obstacles, texW, texH); ok {
		return pos, nil
	}
	what := plural(len(items), "cube")
	if len(items) == 1 {
		c := m.Cubes[items[0].id]
		what = fmt.Sprintf("%s %s (%dx%d)", c.ID, c.Name, items[0].w, items[0].h)
	}
	if w, h, ok := neededSize(items, obstacles, texW, texH); ok {
		return nil, model.Errf(model.CodeInvalidOp, "the box UV of %s does not fit in %dx%d; needs at least %dx%d (set_model texture_size, then auto_uv)", what, texW, texH, w, h)
	}
	return nil, model.Errf(model.CodeInvalidOp, "the box UV of %s does not fit in %dx%d; it would need more than %dx%d", what, texW, texH, MaxTextureSize, MaxTextureSize)
}

// packInto places the items in order into a w x h space with obstacles.
func packInto(items []packItem, obstacles []rect, w, h int) (map[string][2]int, bool) {
	occ := append([]rect(nil), obstacles...)
	pos := make(map[string][2]int, len(items))
	for _, it := range items {
		x, y, ok := findSpot(occ, it.w, it.h, w, h)
		if !ok {
			return nil, false
		}
		pos[it.id] = [2]int{x, y}
		if r := (rect{x, y, x + it.w, y + it.h}); !r.empty() {
			occ = append(occ, r)
		}
	}
	return pos, true
}

// findSpot returns the top-most, then left-most position where a w x h
// rectangle fits inside [0,spaceW) x [0,spaceH) without overlapping occ.
//
// The best position always has y = 0 or y = the bottom edge of some
// rectangle (otherwise it could move up), so only those rows are tried; in
// each row a sweep over the rectangles crossing the band, sorted by x1,
// finds the left-most gap.
func findSpot(occ []rect, w, h, spaceW, spaceH int) (x, y int, ok bool) {
	if w > spaceW || h > spaceH {
		return 0, 0, false
	}
	if w <= 0 || h <= 0 {
		return 0, 0, true
	}
	ys := []int{0}
	for _, r := range occ {
		if r.y2 > 0 && r.y2+h <= spaceH {
			ys = append(ys, r.y2)
		}
	}
	slices.Sort(ys)
	ys = slices.Compact(ys)
	band := make([]rect, 0, len(occ))
	for _, y := range ys {
		band = band[:0]
		for _, r := range occ {
			if r.y1 < y+h && r.y2 > y && r.x2 > 0 && r.x1 < spaceW {
				band = append(band, r)
			}
		}
		slices.SortFunc(band, func(a, b rect) int { return a.x1 - b.x1 })
		x := 0
		for _, r := range band {
			if r.x1 >= x+w {
				break
			}
			if r.x2 > x {
				x = r.x2
			}
		}
		if x+w <= spaceW {
			return x, y, true
		}
	}
	return 0, 0, false
}

// neededSize returns the smallest texture space in the usual progression
// (the smaller side doubles first; on a tie the width) that fits the items.
func neededSize(items []packItem, obstacles []rect, w, h int) (int, int, bool) {
	maxW, maxH := 0, 0
	for _, it := range items {
		maxW, maxH = max(maxW, it.w), max(maxH, it.h)
	}
	grow := func(v, need int) int {
		for v < need && v < MaxTextureSize {
			v *= 2
		}
		return min(v, MaxTextureSize)
	}
	cw, ch := grow(w, maxW), grow(h, maxH)
	for {
		if (cw != w || ch != h) && maxW <= cw && maxH <= ch {
			if _, ok := packInto(items, obstacles, cw, ch); ok {
				return cw, ch, true
			}
		}
		switch {
		case cw >= MaxTextureSize && ch >= MaxTextureSize:
			return 0, 0, false
		case ch < cw || cw >= MaxTextureSize:
			ch = min(ch*2, MaxTextureSize)
		default:
			cw = min(cw*2, MaxTextureSize)
		}
	}
}

// placeNew finds a free Box UV position for a new cube inside the current
// texture space, treating every other cube as an obstacle.
func placeNew(m *model.Model, id string) ([2]float64, bool) {
	c := m.Cubes[id]
	w, h := footSize(c)
	x, y, ok := findSpot(obstaclesExcept(m, map[string]bool{id: true}), w, h, max(m.TexW, 1), max(m.TexH, 1))
	return [2]float64{float64(x), float64(y)}, ok
}

// boxConflict reports whether a cube's Box UV footprint leaves the texture
// space or overlaps another cube's footprint.
func boxConflict(m *model.Model, id string) bool {
	c := m.Cubes[id]
	r := footRect(c)
	if r.empty() {
		return false
	}
	if r.x1 < 0 || r.y1 < 0 || r.x2 > m.TexW || r.y2 > m.TexH {
		return true
	}
	for _, o := range obstaclesExcept(m, map[string]bool{id: true}) {
		if r.overlaps(o) {
			return true
		}
	}
	return false
}

// noSpaceWarning returns the warning for a cube that add_cube could not
// place, or "" when its Box UV no longer conflicts with anything.
func (b *batch) noSpaceWarning(id string) string {
	m := b.m
	c := m.Cubes[id]
	if c == nil || m.UVMode != model.UVBox || !boxConflict(m, id) {
		return ""
	}
	at := formatTuple(c.UVOffset[0], c.UVOffset[1])
	if _, ok := placeNew(m, id); ok {
		return fmt.Sprintf("%s %s: its box UV at uv%s overlaps other cubes or leaves the texture; run auto_uv on it", c.ID, c.Name, at)
	}
	w, h := footSize(c)
	items := []packItem{{id: id, w: w, h: h}}
	obstacles := obstaclesExcept(m, map[string]bool{id: true})
	if nw, nh, ok := neededSize(items, obstacles, max(m.TexW, 1), max(m.TexH, 1)); ok {
		return fmt.Sprintf("%s %s: no free box UV space in %dx%d (needs at least %dx%d); left at uv%s", c.ID, c.Name, m.TexW, m.TexH, nw, nh, at)
	}
	return fmt.Sprintf("%s %s: no free box UV space (its box UV is %dx%d); left at uv%s", c.ID, c.Name, w, h, at)
}

// outsideWarning reports cubes whose UVs leave the texture space (after a
// texture_size change), or returns "".
func outsideWarning(m *model.Model) string {
	tw, th := float64(m.TexW), float64(m.TexH)
	out := func(r [4]float64) bool {
		r = model.NormRect(r)
		return r[0] < -eps || r[1] < -eps || r[2] > tw+eps || r[3] > th+eps
	}
	n := 0
	for _, c := range m.Cubes {
		if m.UVMode == model.UVBox {
			fw, fh := model.BoxUVFootprint(c.Size)
			if fw > 0 && fh > 0 && out([4]float64{c.UVOffset[0], c.UVOffset[1], c.UVOffset[0] + fw, c.UVOffset[1] + fh}) {
				n++
			}
			continue
		}
		for _, f := range c.Faces {
			if f != nil && f.Enabled && out(f.UV) {
				n++
				break
			}
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s %s UVs outside the %dx%d texture space (query uv_layout to see them)", plural(n, "cube"), map[bool]string{true: "has", false: "have"}[n == 1], m.TexW, m.TexH)
}

// autoUV implements auto_uv.
func (b *batch) autoUV(a *args) error {
	if err := a.allow("ids"); err != nil {
		return err
	}
	var cubes []string
	if a.has("ids") {
		raw, _, err := a.idList("ids")
		if err != nil {
			return err
		}
		var ids []string
		for _, s := range raw {
			id, err := b.part(a, "ids", s)
			if err != nil {
				return err
			}
			if slices.Contains(ids, id) {
				return a.errf("%s is listed twice in \"ids\"", id)
			}
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			if cubes, err = cubesIn(b.m, ids); err != nil {
				return err
			}
			if len(cubes) == 0 {
				return nil // only empty groups listed
			}
		}
	}
	if cubes == nil {
		cubes = b.m.CubeIDs()
	}
	if b.m.UVMode == model.UVBox {
		if err := PackBoxUV(b.m, cubes); err != nil {
			return err
		}
	} else {
		for _, id := range cubes {
			setDefaultUVs(b.m, b.m.Cubes[id])
		}
	}
	for _, id := range cubes {
		b.mention(id)
	}
	return nil
}
