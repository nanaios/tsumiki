package paint

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Brightness changes of paint_face.
const (
	gradientAmount = 0.12 // gradient: top row +12% ... bottom row -12%
	bevelAmount    = 0.15 // bevel: top/left edge +15%, bottom/right edge -15%
	noiseAmount    = 0.20 // noise 1 jitters up to ±20%
)

// shadings lists the paint_face shading modes.
var shadings = []string{"flat", "gradient", "bevel", "face"}

// faceBorder is the border of a paint_face op.
type faceBorder struct {
	color string // as given; resolved with the palette of each texture
	width int
}

// opPaintFace paints the UV rectangles of faces of a cube.
func (s *state) opPaintFace(a *args) error {
	ref, err := a.reqStr("cube")
	if err != nil {
		return err
	}
	cube, err := s.cubeOf(a, ref)
	if err != nil {
		return err
	}
	dirs, listed, err := faceList(a)
	if err != nil {
		return err
	}
	cf, err := colorFieldOf(a)
	if err != nil {
		return err
	}
	shading, err := a.optStr("shading", "flat")
	if err != nil {
		return err
	}
	if !slices.Contains(shadings, shading) {
		return a.errf(`"shading" must be one of %s, got %q`, strings.Join(shadings, ", "), shading)
	}
	noise, err := a.optFloat("noise", 0, 0, 1)
	if err != nil {
		return err
	}
	var border *faceBorder
	if a.has("border") {
		if border, err = parseBorder(a); err != nil {
			return err
		}
	}
	var seed int64
	hasSeed := a.has("seed")
	if hasSeed {
		if seed, err = a.int64Field("seed"); err != nil {
			return err
		}
	}
	explicit, err := s.explicitTexture(a)
	if err != nil {
		return err
	}
	if explicit == nil && len(s.m.Textures) == 0 {
		return noTexture(a)
	}

	world := s.m.WorldTransform(cube.ID).M
	counted := map[string]bool{} // textures this op was counted on
	painted, empty := 0, 0
	var others []string // per-face models: faces that show another texture than explicit
	for _, d := range dirs {
		f := cube.Faces[d]
		if f == nil || !f.Enabled {
			if listed {
				s.warnf(a, "%s %s is disabled (skipped)", cube.ID, d)
			}
			continue
		}
		own := s.m.FaceTexture(f)
		t := explicit
		if t == nil {
			if own == nil {
				s.warnf(a, `%s %s has no texture (skipped); give the face one with edit (set faces), or pass "texture"`, cube.ID, d)
				continue
			}
			t = own
		} else if own != nil && own != t && s.m.UVMode == model.UVPerFace {
			others = append(others, fmt.Sprintf("%s (%s)", d, own.ID))
		}
		if err := s.needImage(a, t); err != nil {
			return err
		}
		uv, rot := faceUV(s.m, cube, d, f)
		iw, ih := t.Width(), t.Height()
		full := pixelRect(uv, iw, ih, s.m.TexW, s.m.TexH)
		if full.Empty() {
			empty++
			continue
		}
		clip := full.Intersect(image.Rect(0, 0, iw, ih))
		if clip.Empty() {
			s.warnf(a, "%s %s %s is outside the %s image of %s (skipped)", cube.ID, d, rectString(full), sizeString(iw, ih), t.ID)
			continue
		}
		if clip != full {
			s.warnf(a, "%s %s %s is partly outside the %s image of %s (clipped)", cube.ID, d, rectString(full), sizeString(iw, ih), t.ID)
		}
		p := facePainter{
			frame:     newFaceFrame(full, uv, rot, world, d),
			shading:   shading,
			faceShade: faceBrightness(worldDir(world, d)),
			noise:     noise,
			seed:      seed,
		}
		if !hasSeed {
			p.seed = defaultSeed(cube.ID, d)
		}
		colors, err := cf.resolve(a, t)
		if err != nil {
			return err
		}
		p.base = colors[0]
		if cf.gradient() {
			_, _, w, h := p.frame.local(full.Min.X, full.Min.Y)
			p.grad = newGradientFill(colors, cf.angle, w, h)
		}
		if border != nil {
			if p.borderColor, err = parseColor(border.color, t); err != nil {
				return a.errf(`"border": %v`, err)
			}
			p.borderWidth = border.width
		}
		var cv *canvas
		if counted[t.ID] {
			cv = s.canvas(t)
		} else {
			cv = s.draw(t)
			counted[t.ID] = true
		}
		p.paint(cv, clip)
		painted++
	}
	if len(others) > 0 {
		s.warnf(a, "%s faces %s show other textures; painted %s as asked", cube.ID, strings.Join(others, ", "), explicit.ID)
	}
	if painted > 0 && s.m.Kind == model.KindEntity && explicit != nil && explicit != s.m.Textures[0] {
		s.warnf(a, "entity models show only their first texture (%s); painted %s as asked", s.m.Textures[0].ID, explicit.ID)
	}
	if painted == 0 {
		if empty > 0 {
			s.warnf(a, "nothing painted on %s (%d %s with an empty UV rectangle)", cube.ID, empty, plural(empty, "face", "faces"))
		} else {
			s.warnf(a, "nothing painted on %s", cube.ID)
		}
		return nil
	}
	s.touched[cube.ID] = true
	return nil
}

// cubeOf resolves the "cube" field of paint_face.
func (s *state) cubeOf(a *args, ref string) (*model.Cube, error) {
	if c := s.m.Cube(ref); c != nil {
		return c, nil
	}
	if g := s.m.Group(ref); g != nil {
		var cubes []string
		for _, id := range s.m.Descendants(ref) {
			if s.m.Cubes[id] != nil {
				cubes = append(cubes, id)
			}
		}
		if len(cubes) == 0 {
			return nil, a.errf("%s is a group (%s) without cubes; paint_face needs a cube ID", ref, g.Name)
		}
		if len(cubes) > 8 {
			cubes = append(cubes[:8], "...")
		}
		return nil, a.errf("%s is a group (%s); paint_face needs a cube ID (cubes in it: %s)", ref, g.Name, strings.Join(cubes, ", "))
	}
	if strings.HasPrefix(ref, "$") {
		return nil, a.notFoundf("cube %s: aliases of edit calls are not known here; use the cube's short ID from the edit result", ref)
	}
	return nil, a.notFoundf("cube %q not found (query outline lists the cube IDs)", ref)
}

// faceList decodes the "faces" field: "all" (the default), one direction,
// or an array of directions. listed is true when faces were named.
func faceList(a *args) (dirs []model.Dir, listed bool, err error) {
	if !a.has("faces") {
		return model.AllDirs[:], false, nil
	}
	if r := a.trimmed("faces"); r[0] == '"' {
		v, err := a.str("faces")
		if err != nil {
			return nil, false, err
		}
		if v == "all" {
			return model.AllDirs[:], false, nil
		}
		if d, ok := model.ParseDir(v); ok {
			return []model.Dir{d}, true, nil
		}
		return nil, false, a.errf(`"faces" must be "all" or an array of north, east, south, west, up, down; got %q`, v)
	}
	list, err := a.strList("faces")
	if err != nil {
		return nil, false, a.errf(`"faces" must be "all" or an array of north, east, south, west, up, down`)
	}
	if len(list) == 0 {
		return nil, false, a.errf(`"faces" is empty (use "all" for every face)`)
	}
	for i, v := range list {
		d, ok := model.ParseDir(v)
		if !ok {
			if v == "all" {
				return nil, false, a.errf(`use "faces": "all" instead of an array with "all"`)
			}
			return nil, false, a.errf("faces[%d]: unknown face %q (north, east, south, west, up, down)", i, v)
		}
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return dirs, true, nil
}

// parseBorder decodes the "border" field: a color, or {"color": c, "width": n}.
func parseBorder(a *args) (*faceBorder, error) {
	r := a.trimmed("border")
	switch r[0] {
	case '"':
		v, err := a.str("border")
		if err != nil {
			return nil, err
		}
		return &faceBorder{color: v, width: 1}, nil
	case '{':
		kvs, err := a.object("border")
		if err != nil {
			return nil, err
		}
		b := &faceBorder{width: 1}
		hasColor := false
		for _, kv := range kvs {
			switch kv.key {
			case "color":
				v, ok := stringValue(kv.value)
				if !ok {
					return nil, a.errf(`"border.color" must be a color string`)
				}
				b.color, hasColor = v, true
			case "width":
				n, ok := intValue(kv.value)
				if !ok || n < 1 {
					return nil, a.errf(`"border.width" must be a whole number of pixels between 1 and %d`, maxCoord)
				}
				b.width = n
			default:
				return nil, a.errf(`unknown field "border.%s" (fields: color, width)`, kv.key)
			}
		}
		if !hasColor {
			return nil, a.errf(`"border" needs "color"`)
		}
		return b, nil
	}
	return nil, a.errf(`"border" must be a color string or {"color": c, "width": n}`)
}

// faceUV returns a face's UV rectangle and UV rotation. In Box UV mode the
// rectangle is derived from the cube (model.BoxUVRects) and not rotated.
func faceUV(m *model.Model, c *model.Cube, d model.Dir, f *model.Face) ([4]float64, int) {
	if m.UVMode == model.UVBox {
		return model.BoxUVRects(c.Size, c.UVOffset, c.Mirror)[d], 0
	}
	return f.UV, f.Rotation
}

// snapEps absorbs floating-point error when UVs are rounded to pixels.
const snapEps = 1e-6

// pixelRect returns the pixels of an image (imgW x imgH) that a UV
// rectangle covers in a texture space of texW x texH: the rectangle is
// normalized, scaled by image size / texture space and rounded outward to
// whole pixels. It is empty when the UV rectangle has no area. The result
// is not clipped to the image.
func pixelRect(uv [4]float64, imgW, imgH, texW, texH int) image.Rectangle {
	n := model.NormRect(uv)
	if !(n[2] > n[0]) || !(n[3] > n[1]) {
		return image.Rectangle{}
	}
	sx, sy := pxScale(imgW, texW), pxScale(imgH, texH)
	x0, y0 := floorPx(n[0]*sx), floorPx(n[1]*sy)
	x1, y1 := ceilPx(n[2]*sx), ceilPx(n[3]*sy)
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1, y1)
}

// pxScale returns image pixels per UV unit.
func pxScale(img, space int) float64 {
	if space <= 0 {
		return 1
	}
	return float64(img) / float64(space)
}

func floorPx(v float64) int { return clampPx(math.Floor(v + snapEps)) }
func ceilPx(v float64) int  { return clampPx(math.Ceil(v - snapEps)) }

// clampPx converts a pixel coordinate to int, keeping it far from overflow.
func clampPx(v float64) int {
	const lim = 1 << 30
	return int(math.Max(-lim, math.Min(lim, v)))
}

// faceFrame orients the pixels of a face's rectangle: which image axis
// runs from the face's top edge down to its bottom edge, and which from its
// left edge to its right edge, as seen from outside the cube with the
// world's up at the top.
type faceFrame struct {
	full                 image.Rectangle // the face's pixels (not clipped)
	downAxis, downSign   int             // axis 0 = x, 1 = y; sign +1 = increasing
	rightAxis, rightSign int
}

// newFaceFrame orients the face d of a cube whose world rotation is world.
// The face's own frame (model.FaceCorners: TL→TR is right, TL→BL is down)
// is mapped into the image through the UV corners (model.FaceUVCorners,
// which handle flipped and rotated UVs). Then the frame is turned in 90°
// steps so that "down" is the face's direction in which the world height
// falls fastest. Horizontal faces keep their own frame.
func newFaceFrame(full image.Rectangle, uv [4]float64, rot int, world model.Mat3, d model.Dir) faceFrame {
	c := model.FaceUVCorners(&model.Face{UV: uv, Rotation: rot})
	s := [2]float64{c[1][0] - c[0][0], c[1][1] - c[0][1]} // the face's right, in UV
	t := [2]float64{c[3][0] - c[0][0], c[3][1] - c[0][1]} // the face's down, in UV
	fc := model.FaceCorners(d)
	a := world.Apply(unitCorner(fc[1]).Sub(unitCorner(fc[0])))[1] // world height change going right
	b := world.Apply(unitCorner(fc[3]).Sub(unitCorner(fc[0])))[1] // world height change going down
	neg := func(v [2]float64) [2]float64 { return [2]float64{-v[0], -v[1]} }
	const eps = 1e-9
	var dn, rt [2]float64
	switch {
	case math.Abs(a) < eps && math.Abs(b) < eps: // horizontal face
		dn, rt = t, s
	case math.Abs(b) >= math.Abs(a)-eps:
		if b < 0 {
			dn, rt = t, s
		} else { // upside down
			dn, rt = neg(t), neg(s)
		}
	case a < 0: // turned a quarter: its right side is down
		dn, rt = s, neg(t)
	default:
		dn, rt = neg(s), t
	}
	f := faceFrame{full: full}
	f.downAxis, f.downSign = axisOf(dn)
	f.rightAxis, f.rightSign = axisOf(rt)
	if f.rightAxis == f.downAxis {
		f.rightAxis, f.rightSign = 1-f.downAxis, 1
	}
	return f
}

// unitCorner returns corner i of the unit cube (bit 0 = x, 1 = y, 2 = z),
// the corner numbering of model.CubeCorners.
func unitCorner(i int) model.Vec3 {
	return model.Vec3{float64(i & 1), float64(i >> 1 & 1), float64(i >> 2 & 1)}
}

// axisOf returns the image axis (0 = x, 1 = y) of an axis-aligned UV
// direction and its sign.
func axisOf(v [2]float64) (axis, sign int) {
	if math.Abs(v[0]) >= math.Abs(v[1]) {
		if v[0] < 0 {
			return 0, -1
		}
		return 0, 1
	}
	if v[1] < 0 {
		return 1, -1
	}
	return 1, 1
}

// along returns how many pixels (x, y) is from the face's start edge along
// an axis direction, and the face's size along it.
func (f *faceFrame) along(axis, sign, x, y int) (i, n int) {
	if axis == 0 {
		n = f.full.Dx()
		if sign > 0 {
			return x - f.full.Min.X, n
		}
		return f.full.Max.X - 1 - x, n
	}
	n = f.full.Dy()
	if sign > 0 {
		return y - f.full.Min.Y, n
	}
	return f.full.Max.Y - 1 - y, n
}

// local returns pixel (x, y) in the face's own frame: i pixels from its left
// edge and j from its top edge, and the face's width and height in it.
func (f *faceFrame) local(x, y int) (i, j, w, h int) {
	i, w = f.along(f.rightAxis, f.rightSign, x, y)
	j, h = f.along(f.downAxis, f.downSign, x, y)
	return i, j, w, h
}

// shade returns the brightness change of a shading mode at pixel (x, y).
func (f *faceFrame) shade(shading string, x, y int, faceShade float64) float64 {
	switch shading {
	case "gradient":
		i, n := f.along(f.downAxis, f.downSign, x, y)
		if n < 2 {
			return 0
		}
		return gradientAmount * (1 - 2*float64(i)/float64(n-1))
	case "bevel":
		if i, n := f.along(f.downAxis, f.downSign, x, y); i == 0 {
			return bevelAmount
		} else if i == n-1 {
			return -bevelAmount
		}
		if j, n := f.along(f.rightAxis, f.rightSign, x, y); j == 0 {
			return bevelAmount
		} else if j == n-1 {
			return -bevelAmount
		}
		return 0
	case "face":
		return faceShade
	}
	return 0
}

// inBorder reports whether (x, y) is within w pixels of the face's edge.
func (f *faceFrame) inBorder(x, y, w int) bool {
	r := f.full
	return x-r.Min.X < w || r.Max.X-1-x < w || y-r.Min.Y < w || r.Max.Y-1-y < w
}

// worldDir returns the direction a face of a cube with world rotation
// world points to (the nearest axis; ties prefer up/down, then east/west).
func worldDir(world model.Mat3, d model.Dir) model.Dir {
	n := world.Apply(d.Normal())
	ax, ay, az := math.Abs(n[0]), math.Abs(n[1]), math.Abs(n[2])
	const eps = 1e-9
	switch {
	case ay >= ax-eps && ay >= az-eps:
		if n[1] > 0 {
			return model.Up
		}
		return model.Down
	case ax >= az-eps:
		if n[0] > 0 {
			return model.East
		}
		return model.West
	case n[2] > 0:
		return model.South
	}
	return model.North
}

// faceBrightness is the "face" shading of a direction.
func faceBrightness(d model.Dir) float64 {
	switch d {
	case model.Up:
		return 0.10
	case model.Down:
		return -0.25
	case model.East, model.West:
		return -0.10
	}
	return -0.05 // north, south
}

// facePainter computes the color of each pixel of one face.
type facePainter struct {
	frame       faceFrame
	shading     string
	faceShade   float64
	noise       float64
	seed        int64
	base        color.NRGBA
	grad        *gradientFill // a list of colors over the face (nil: base)
	borderWidth int           // 0 = no border
	borderColor color.NRGBA
}

// paint writes the face's pixels inside clip.
func (p *facePainter) paint(cv *canvas, clip image.Rectangle) {
	if p.grad == nil && p.noise == 0 && p.borderWidth == 0 && (p.shading == "flat" || p.shading == "face") {
		cv.fillRect(clip, adjust(p.base, p.frame.shade(p.shading, clip.Min.X, clip.Min.Y, p.faceShade)))
		return
	}
	cv.paintRect(clip, p.at)
}

// at returns the color of pixel (x, y): the gradient's color there (or the
// base color), with the shading and the noise, or the border color.
func (p *facePainter) at(x, y int) color.NRGBA {
	if p.borderWidth > 0 && p.frame.inBorder(x, y, p.borderWidth) {
		return p.borderColor
	}
	base := p.base
	if p.grad != nil {
		i, j, _, _ := p.frame.local(x, y)
		base = p.grad.at(i, j)
	}
	v := p.frame.shade(p.shading, x, y, p.faceShade)
	if p.noise > 0 {
		v += p.noise * noiseAmount * noiseAt(p.seed, x, y)
	}
	return adjust(base, v)
}

// noiseAt returns a deterministic value in [-1, 1) for a seed and a pixel.
func noiseAt(seed int64, x, y int) float64 {
	h := mix64(uint64(seed) ^ mix64(uint64(uint32(x))|uint64(uint32(y))<<32))
	return float64(h>>11)/(1<<53)*2 - 1
}

// mix64 is the splitmix64 finalizer, a fast well-mixing 64-bit hash.
func mix64(z uint64) uint64 {
	z += 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// defaultSeed derives the noise seed of a face from the cube ID and the
// face direction.
func defaultSeed(cube string, d model.Dir) int64 {
	h := fnv.New64a()
	h.Write([]byte(cube + "/" + string(d)))
	return int64(h.Sum64())
}
