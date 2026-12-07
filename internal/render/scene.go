package render

import (
	"image"
	"math"

	"github.com/nanaios/tsumiki/internal/model"
)

type vec = model.Vec3

func dot(a, b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross(a, b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func length(a vec) float64 { return math.Sqrt(dot(a, a)) }

func finite(v vec) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// camera is an orthographic camera: right and up span the image plane,
// toward points from the model to the camera.
type camera struct {
	right, up, toward vec
	// light is the (unnormalized) light direction: from above right of the
	// camera, with light·toward = 1.
	light vec
}

// newCamera returns the camera for yaw and pitch in degrees (see Options).
// Up is the derivative of the camera direction by the pitch, so it never
// degenerates, even straight above or below.
func newCamera(yaw, pitch float64) camera {
	sy, cy := math.Sincos(yaw * math.Pi / 180)
	sp, cp := math.Sincos(pitch * math.Pi / 180)
	toward := vec{sy * cp, sp, -cy * cp}
	up := vec{-sy * sp, cp, cy * sp}
	right := cross(up, toward)
	return camera{right: right, up: up, toward: toward, light: toward.Add(up.Scale(0.5)).Add(right.Scale(0.3))}
}

// shade returns the brightness of a face with unit normal n: 1 for a face
// that looks straight at the camera (so axis views show true texture
// colors), darker for faces turned away from the light.
func (c camera) shade(n vec) float64 {
	return math.Max(0.35, math.Min(1, 0.5+0.5*dot(n, c.light)))
}

// projector maps model space to image space.
type projector struct {
	cam    camera
	center vec     // model point at the image center
	half   float64 // half the image size
	scale  float64 // pixels per model unit
}

// vert is a projected vertex: image position, depth (larger is nearer) and
// texture coordinates in texels.
type vert struct{ x, y, z, u, v float64 }

func (p projector) project(w vec) vert {
	q := w.Sub(p.center)
	return vert{x: p.half + p.scale*dot(q, p.cam.right), y: p.half - p.scale*dot(q, p.cam.up), z: dot(q, p.cam.toward)}
}

// Per-pixel flags of a scene.
const (
	flagPlain uint8 = 1 << iota // drawn without texture: gets dark outlines
	flagHigh                    // a highlighted cube covers the pixel (at any depth)
)

// scene holds the frame buffers of a 3D render.
type scene struct {
	size  int
	img   *image.NRGBA
	depth []float32
	owner []int32 // index into the cube list; -1 = background
	flags []uint8
	// ghost is the depth of the nearest transparent texel in front of
	// everything drawn (-MaxFloat32 = none) and ghostShade its face shade
	// (0..255): background pixels covered only by transparent texels are
	// drawn as a faint shaded silhouette.
	ghost      []float32
	ghostShade []uint8
}

func newScene(size int) *scene {
	n := size * size
	s := &scene{
		size:       size,
		img:        image.NewNRGBA(image.Rect(0, 0, size, size)),
		depth:      make([]float32, n),
		owner:      make([]int32, n),
		flags:      make([]uint8, n),
		ghost:      make([]float32, n),
		ghostShade: make([]uint8, n),
	}
	for i := range s.owner {
		s.owner[i] = -1
		s.depth[i] = -math.MaxFloat32
		s.ghost[i] = -math.MaxFloat32
	}
	fill(s.img, bgColor)
	return s
}

// cubeRef is a cube in outliner order with the index of its top-level
// ancestor in Model.Root (its part color).
type cubeRef struct {
	id  string
	top int
}

// listCubes returns the cubes in outliner order. With visibleOnly, hidden
// cubes and everything in hidden groups are left out (the cubes for which
// Model.EffectiveVisible is true remain).
func listCubes(m *model.Model, visibleOnly bool) []cubeRef {
	var out []cubeRef
	top := -1
	m.Walk(func(id string, depth int) bool {
		if depth == 0 {
			top++
		}
		if g := m.Groups[id]; g != nil {
			return g.Visible || !visibleOnly
		}
		if c := m.Cubes[id]; c != nil && (c.Visible || !visibleOnly) {
			out = append(out, cubeRef{id: id, top: top})
		}
		return true
	})
	return out
}

// drawScene renders the visible cubes of m. flat selects show "model"
// (part colors) instead of textures.
func drawScene(m *model.Model, size int, cam camera, flat bool, high map[string]bool) *image.NRGBA {
	s := newScene(size)
	var cubes []cubeRef
	var corners [][8]vec
	lo := vec{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, ref := range listCubes(m, true) {
		cs := m.CubeCorners(ref.id)
		ok := true
		for _, p := range cs {
			ok = ok && finite(p)
		}
		if !ok {
			continue
		}
		for _, p := range cs {
			for k := 0; k < 3; k++ {
				lo[k], hi[k] = math.Min(lo[k], p[k]), math.Max(hi[k], p[k])
			}
		}
		cubes = append(cubes, ref)
		corners = append(corners, cs)
	}
	if len(cubes) == 0 {
		msg := "empty model"
		if len(m.Cubes) > 0 {
			msg = "no visible cubes"
		}
		drawNote(s.img, msg)
		return s.img
	}
	// Fit the bounding sphere around the box center: the same scale in
	// every view.
	center := lo.Add(hi).Scale(0.5)
	radius := 0.0
	for _, cs := range corners {
		for _, p := range cs {
			radius = math.Max(radius, length(p.Sub(center)))
		}
	}
	if !(radius > 1e-6) || math.IsInf(radius, 0) {
		radius = 1
	}
	half := float64(size) / 2
	margin := float64(max(2, size/32))
	pr := projector{cam: cam, center: center, half: half, scale: (half - margin) / radius}
	hl := make([]bool, len(cubes))
	for i, ref := range cubes {
		hl[i] = high[ref.id]
		s.drawCube(m, i, ref, &corners[i], pr, flat, hl[i])
	}
	s.finish(hl)
	return s.img
}

// faceFill describes how to fill one face.
type faceFill struct {
	owner int32
	high  bool
	plain bool
	color rgb          // shaded flat color (when tex is nil)
	tex   *image.NRGBA // texture, or nil
	shade float64
	lo    [2]int // inclusive texel range of the face's UV rectangle (x, y)
	hi    [2]int
}

// drawCube draws the faces of a cube that look toward the camera.
func (s *scene) drawCube(m *model.Model, idx int, ref cubeRef, w *[8]vec, pr projector, flat, high bool) {
	c := m.Cubes[ref.id]
	var p [8]vert
	for i := range w {
		p[i] = pr.project(w[i])
	}
	for _, dir := range model.AllDirs {
		f := c.Faces[dir]
		if f == nil || !f.Enabled {
			continue
		}
		ci := model.FaceCorners(dir)
		// Outward normal from the corners (TL, TR, BR, BL seen from outside).
		n := cross(w[ci[3]].Sub(w[ci[0]]), w[ci[1]].Sub(w[ci[0]]))
		l := length(n)
		if !(l > 1e-12) {
			continue // degenerate face
		}
		n = n.Scale(1 / l)
		if dot(n, pr.cam.toward) < 1e-6 {
			continue // back face or edge-on
		}
		shade := pr.cam.shade(n)
		if !c.Shade() {
			shade = 1 // like the game: no directional shading
		}
		ff := faceFill{owner: int32(idx), high: high, shade: shade}
		var uv [4][2]float64
		if flat {
			ff.color, ff.plain = partColor(ref.top).scale(ff.shade), true
		} else if t := m.FaceTexture(f); t != nil && t.Image != nil && !t.Image.Rect.Empty() {
			uv = ff.setTexture(m, t.Image, f)
		} else {
			ff.color, ff.plain = plainColor.scale(ff.shade), true
		}
		v := [4]vert{p[ci[0]], p[ci[1]], p[ci[2]], p[ci[3]]}
		for j := range v {
			v[j].u, v[j].v = uv[j][0], uv[j][1]
		}
		s.triangle(v[0], v[1], v[2], &ff)
		s.triangle(v[0], v[2], v[3], &ff)
	}
}

// setTexture prepares texture sampling for a face and returns the texel
// coordinates of its corners (TL, TR, BR, BL). A texel is UV * image size /
// UV space.
func (ff *faceFill) setTexture(m *model.Model, img *image.NRGBA, f *model.Face) [4][2]float64 {
	iw, ih := float64(img.Rect.Dx()), float64(img.Rect.Dy())
	uw, uh := float64(m.TexW), float64(m.TexH)
	if uw <= 0 || uh <= 0 {
		uw, uh = iw, ih
	}
	sx, sy := iw/uw, ih/uh
	ff.tex = img
	ff.lo[0], ff.hi[0] = texelRange(f.UV[0]*sx, f.UV[2]*sx)
	ff.lo[1], ff.hi[1] = texelRange(f.UV[1]*sy, f.UV[3]*sy)
	uv := model.FaceUVCorners(f)
	for i := range uv {
		uv[i][0] *= sx
		uv[i][1] *= sy
	}
	return uv
}

// texelRange returns the inclusive range of texel indexes covered by the
// interval between a and b (in texels). Sampling is clamped to it, so a
// face never shows texels of its neighbours.
func texelRange(a, b float64) (lo, hi int) {
	if a > b {
		a, b = b, a
	}
	lo = int(math.Floor(math.Max(a+1e-6, -1e9)))
	hi = int(math.Ceil(math.Min(b-1e-6, 1e9))) - 1
	if hi < lo {
		hi = lo
	}
	return lo, hi
}

// edgeEps lets pixels exactly on a shared edge belong to both triangles.
const edgeEps = 1e-7

// triangle rasterizes one triangle: pixel centers inside it (either
// winding) are depth-tested and filled.
func (s *scene) triangle(a, b, c vert, f *faceFill) {
	area := (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
	if area < 0 {
		b, c = c, b
		area = -area
	}
	if !(area > 1e-9) || math.IsInf(area, 0) {
		return
	}
	n := s.size
	minX := clampInt(int(math.Floor(math.Max(min(a.x, b.x, c.x), -1))), 0, n-1)
	maxX := clampInt(int(math.Ceil(math.Min(max(a.x, b.x, c.x), float64(n)))), 0, n-1)
	minY := clampInt(int(math.Floor(math.Max(min(a.y, b.y, c.y), -1))), 0, n-1)
	maxY := clampInt(int(math.Ceil(math.Min(max(a.y, b.y, c.y), float64(n)))), 0, n-1)
	inv := 1 / area
	// wa, wb, wc are the edge functions opposite a, b and c: all >= 0
	// inside, summing to area. They change by stepA/B/C per pixel in x.
	stepA, stepB, stepC := b.y-c.y, c.y-a.y, a.y-b.y
	for y := minY; y <= maxY; y++ {
		py, px := float64(y)+0.5, float64(minX)+0.5
		wa := (c.x-b.x)*(py-b.y) - (c.y-b.y)*(px-b.x)
		wb := (a.x-c.x)*(py-c.y) - (a.y-c.y)*(px-c.x)
		wc := (b.x-a.x)*(py-a.y) - (b.y-a.y)*(px-a.x)
		row := y * n
		for x := minX; x <= maxX; x++ {
			if wa >= -edgeEps && wb >= -edgeEps && wc >= -edgeEps {
				s.plot(row+x, wb*inv, wc*inv, &a, &b, &c, f)
			}
			wa += stepA
			wb += stepB
			wc += stepC
		}
	}
}

// plot fills pixel i at barycentric weights lb, lc (of b and c).
func (s *scene) plot(i int, lb, lc float64, a, b, c *vert, f *faceFill) {
	if f.high {
		s.flags[i] |= flagHigh
	}
	z := float32(a.z + lb*(b.z-a.z) + lc*(c.z-a.z))
	if z <= s.depth[i] {
		return
	}
	col := f.color
	if f.tex != nil {
		u := a.u + lb*(b.u-a.u) + lc*(c.u-a.u)
		v := a.v + lb*(b.v-a.v) + lc*(c.v-a.v)
		tx := clampInt(int(math.Floor(math.Max(math.Min(u, 1e9), -1e9))), f.lo[0], f.hi[0])
		ty := clampInt(int(math.Floor(math.Max(math.Min(v, 1e9), -1e9))), f.lo[1], f.hi[1])
		r := f.tex.Rect
		// Texels outside the image count as transparent.
		var t []uint8
		if tx >= 0 && ty >= 0 && tx < r.Dx() && ty < r.Dy() {
			o := f.tex.PixOffset(r.Min.X+tx, r.Min.Y+ty)
			t = f.tex.Pix[o : o+4 : o+4]
		}
		if t == nil || t[3] < 128 {
			if z > s.ghost[i] {
				s.ghost[i], s.ghostShade[i] = z, scaleByte(255, f.shade)
			}
			return
		}
		col = rgb{t[0], t[1], t[2]}.scale(f.shade)
	}
	s.depth[i] = z
	s.owner[i] = f.owner
	if f.plain {
		s.flags[i] |= flagPlain
	} else {
		s.flags[i] &^= flagPlain
	}
	setPix(s.img.Pix, i, col)
}

// depthTol is the depth difference (model units) below which two
// neighbouring pixels count as level.
const depthTol = 0.01

// edgeAgainst reports whether pixel i lies on the outline of its cube
// against neighbour j: j shows the background, or another cube that is
// farther away (ties go to the later cube, so outlines are 1 px).
func (s *scene) edgeAgainst(i, j int) bool {
	o, oj := s.owner[i], s.owner[j]
	if o == oj {
		return false
	}
	if oj < 0 {
		return true
	}
	dz := s.depth[i] - s.depth[j]
	if dz > depthTol {
		return true
	}
	if dz < -depthTol {
		return false
	}
	return oj < o
}

// finish runs the 2D passes: ghosts, dark outlines of untextured cubes and
// the highlight tint and outline.
func (s *scene) finish(high []bool) {
	n := s.size
	pix := s.img.Pix
	for i, o := range s.owner {
		if o < 0 && s.ghost[i] > -math.MaxFloat32 {
			setPix(pix, i, mix(bgColor, ghostColor, float64(s.ghostShade[i])/255))
		}
	}
	mark := make([]bool, n*n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			i := y*n + x
			if s.flags[i]&flagPlain == 0 {
				continue
			}
			mark[i] = (x > 0 && s.edgeAgainst(i, i-1)) || (x+1 < n && s.edgeAgainst(i, i+1)) ||
				(y > 0 && s.edgeAgainst(i, i-n)) || (y+1 < n && s.edgeAgainst(i, i+n))
		}
	}
	for i, on := range mark {
		if on {
			setPix(pix, i, getPix(pix, i).scale(0.4))
		}
	}
	anyHigh := false
	for _, h := range high {
		anyHigh = anyHigh || h
	}
	if !anyHigh {
		return
	}
	for i, o := range s.owner {
		if o >= 0 && high[o] {
			setPix(pix, i, mix(getPix(pix, i), hlTint, 0.5))
		}
	}
	// Outline the highlighted area (including parts hidden behind other
	// cubes): its inner border, and its outer border at larger sizes.
	clear(mark)
	thick := n >= 128
	in := func(i int) bool { return s.flags[i]&flagHigh != 0 }
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			i := y*n + x
			h := in(i)
			if !h && !thick {
				continue
			}
			mark[i] = (x > 0 && in(i-1) != h) || (x+1 < n && in(i+1) != h) ||
				(y > 0 && in(i-n) != h) || (y+1 < n && in(i+n) != h) ||
				(h && (x == 0 || y == 0 || x+1 == n || y+1 == n))
		}
	}
	for i, on := range mark {
		if on {
			setPix(pix, i, hlLine)
		}
	}
}
