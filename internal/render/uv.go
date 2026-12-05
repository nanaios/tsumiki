package render

import (
	"image"
	"math"

	"github.com/nanaios/tsumiki/internal/model"
)

// sheet maps UV coordinates to image pixels in show "uv".
type sheet struct {
	size   int
	k      float64 // pixels per UV unit
	ox, oy float64 // image position of UV (0, 0)
}

// x and y return the pixel column/row of a UV coordinate, clamped to just
// outside the image.
func (sh sheet) x(u float64) int { return sh.pixel(sh.ox + u*sh.k) }
func (sh sheet) y(v float64) int { return sh.pixel(sh.oy + v*sh.k) }

func (sh sheet) pixel(p float64) int {
	return int(math.Round(math.Max(-4, math.Min(float64(sh.size+4), p))))
}

// bounds returns the inclusive pixel rectangle of a UV rectangle.
func (sh sheet) bounds(r [4]float64) (x0, y0, x1, y1 int) {
	x0, y0 = sh.x(r[0]), sh.y(r[1])
	x1, y1 = max(sh.x(r[2])-1, x0), max(sh.y(r[3])-1, y0)
	return x0, y0, x1, y1
}

// stroke draws the 1 px outline of a UV rectangle inside its pixels.
func (sh sheet) stroke(img *image.NRGBA, r [4]float64, c rgb) {
	x0, y0, x1, y1 := sh.bounds(r)
	for x := x0; x <= x1; x++ {
		set(img, x, y0, c)
		set(img, x, y1, c)
	}
	for y := y0; y <= y1; y++ {
		set(img, x0, y, c)
		set(img, x1, y, c)
	}
}

// tint blends c over a UV rectangle.
func (sh sheet) tint(img *image.NRGBA, r [4]float64, c rgb, a float64) {
	x0, y0, x1, y1 := sh.bounds(r)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			blend(img, x, y, c, a)
		}
	}
}

// uvRect is the UV rectangle (normalized) of one face of a cube.
type uvRect struct {
	cube int // index into the cube list
	dir  model.Dir
	r    [4]float64
}

// uvRects returns all cubes (hidden ones included) in outliner order and
// the non-empty UV rectangles of their enabled faces drawn with tex (every
// enabled face when tex is nil, i.e. the model has no texture).
func uvRects(m *model.Model, tex *model.Texture) ([]cubeRef, []uvRect) {
	cubes := listCubes(m, false)
	var rects []uvRect
	for ci, ref := range cubes {
		c := m.Cubes[ref.id]
		for _, d := range model.AllDirs {
			f := c.Faces[d]
			if f == nil || !f.Enabled || (tex != nil && m.FaceTexture(f) != tex) {
				continue
			}
			r := model.NormRect(f.UV)
			if !(r[2]-r[0] > 0 && r[3]-r[1] > 0) {
				continue // empty (or NaN) rectangle
			}
			rects = append(rects, uvRect{cube: ci, dir: d, r: r})
		}
	}
	return cubes, rects
}

// drawUV draws the texture sheet: the texture scaled to fit (nearest
// neighbour) over a checkerboard, the area outside the UV space hatched,
// and the UV rectangles of the enabled faces that use the texture (of all
// cubes, hidden ones included) outlined in their part colors and labeled
// with the cube ID. Highlighted cubes are tinted and outlined in orange.
func drawUV(m *model.Model, o Options, high map[string]bool) *image.NRGBA {
	size := o.Size
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	tex := m.DefaultTexture()
	if o.Texture != "" {
		tex = findTexture(m, o.Texture)
	}
	var timg *image.NRGBA
	if tex != nil && tex.Image != nil && !tex.Image.Rect.Empty() {
		timg = tex.Image
	}
	tw, th := float64(m.TexW), float64(m.TexH)
	if tw <= 0 || th <= 0 {
		tw, th = 16, 16
		if timg != nil {
			tw, th = float64(timg.Rect.Dx()), float64(timg.Rect.Dy())
		}
	}

	cubes, rects := uvRects(m, tex)

	// The sheet shows the UV space plus the rectangles sticking out of it
	// (up to one UV space beyond each side).
	x0, y0, x1, y1 := 0.0, 0.0, tw, th
	for _, fr := range rects {
		x0, y0 = math.Min(x0, fr.r[0]), math.Min(y0, fr.r[1])
		x1, y1 = math.Max(x1, fr.r[2]), math.Max(y1, fr.r[3])
	}
	x0, y0 = math.Max(x0, -tw), math.Max(y0, -th)
	x1, y1 = math.Min(x1, 2*tw), math.Min(y1, 2*th)
	avail := float64(size - 2*max(2, size/32))
	sh := sheet{size: size, k: math.Min(avail/(x1-x0), avail/(y1-y0))}
	sh.ox = (float64(size)-(x1-x0)*sh.k)/2 - x0*sh.k
	sh.oy = (float64(size)-(y1-y0)*sh.k)/2 - y0*sh.k

	// Background: texture over a checkerboard inside the UV space, hatching
	// outside.
	pix := img.Pix
	for py := 0; py < size; py++ {
		v := (float64(py) + 0.5 - sh.oy) / sh.k
		for px := 0; px < size; px++ {
			u := (float64(px) + 0.5 - sh.ox) / sh.k
			i := py*size + px
			if u < 0 || v < 0 || u >= tw || v >= th {
				c := bgColor
				if (px+py)%6 < 2 {
					c = hatchColor
				}
				setPix(pix, i, c)
				continue
			}
			c := checkLight
			if (int((float64(px)-sh.ox)/8)+int((float64(py)-sh.oy)/8))%2 != 0 {
				c = checkDark
			}
			if timg != nil {
				ix, iy := int(u*float64(timg.Rect.Dx())/tw), int(v*float64(timg.Rect.Dy())/th)
				if ix < timg.Rect.Dx() && iy < timg.Rect.Dy() {
					p := timg.PixOffset(timg.Rect.Min.X+ix, timg.Rect.Min.Y+iy)
					t := timg.Pix[p : p+4 : p+4]
					c = mix(c, rgb{t[0], t[1], t[2]}, float64(t[3])/255)
				}
			}
			setPix(pix, i, c)
		}
	}

	for _, fr := range rects {
		if high[cubes[fr.cube].id] {
			sh.tint(img, fr.r, hlTint, 0.45)
		}
	}
	// Outlines, highlighted ones last (on top).
	for _, pass := range [2]bool{false, true} {
		for _, fr := range rects {
			ref := cubes[fr.cube]
			if high[ref.id] != pass {
				continue
			}
			c := lighten(partColor(ref.top), 0.3)
			if pass {
				c = hlLine
			}
			sh.stroke(img, fr.r, c)
		}
	}
	if size >= 64 {
		drawUVLabels(img, m, sh, cubes, rects, high)
	}

	switch {
	case len(m.Cubes) == 0 && timg == nil:
		drawNote(img, "empty model")
	case tex == nil:
		drawNote(img, "no texture")
	}
	return img
}

// anchor is a label on the UV sheet, written at the top left of r.
type anchor struct {
	cube int
	r    [4]float64
	text string
}

// labelAnchors returns the labels of the UV sheet: in Box UV mode the cube
// ID once per cube at the top left of its footprint (the corner no face
// uses); in per-face mode the cube ID once per distinct rectangle of each
// cube, followed by the initials of the faces using it (n e s w u d) when
// the cube's faces use several rectangles.
func labelAnchors(m *model.Model, cubes []cubeRef, rects []uvRect) []anchor {
	var anchors []anchor
	if m.UVMode == model.UVBox {
		byCube := map[int]int{} // cube index -> anchors index
		for _, fr := range rects {
			if k, ok := byCube[fr.cube]; ok {
				a := &anchors[k].r
				a[0], a[1] = math.Min(a[0], fr.r[0]), math.Min(a[1], fr.r[1])
				continue
			}
			byCube[fr.cube] = len(anchors)
			anchors = append(anchors, anchor{cube: fr.cube, r: fr.r, text: cubes[fr.cube].id})
		}
	} else {
		type key struct {
			cube int
			r    [4]float64
		}
		var keys []key
		faces := map[key]string{}
		distinct := map[int]int{}
		for _, fr := range rects {
			k := key{fr.cube, fr.r}
			if _, ok := faces[k]; !ok {
				keys = append(keys, k)
				distinct[fr.cube]++
			}
			faces[k] += string(fr.dir[0])
		}
		for _, k := range keys {
			text := cubes[k.cube].id
			if distinct[k.cube] > 1 {
				text += " " + faces[k]
			}
			anchors = append(anchors, anchor{cube: k.cube, r: k.r, text: text})
		}
	}
	return anchors
}

// drawUVLabels writes the labels of labelAnchors, highlighted cubes last.
// Labels that would cover an earlier label are moved down or right when
// there is room.
func drawUVLabels(img *image.NRGBA, m *model.Model, sh sheet, cubes []cubeRef, rects []uvRect, high map[string]bool) {
	anchors := labelAnchors(m, cubes, rects)
	var placed []image.Rectangle
	free := func(r image.Rectangle) bool {
		if !r.In(img.Rect) {
			return false
		}
		for _, p := range placed {
			if p.Overlaps(r) {
				return false
			}
		}
		return true
	}
	for _, pass := range [2]bool{false, true} {
		for _, a := range anchors {
			if high[cubes[a.cube].id] != pass {
				continue
			}
			l := newLabel(a.text)
			x, y := sh.x(a.r[0])+2, sh.y(a.r[1])+2
			box := func(x, y int) image.Rectangle { return image.Rect(x-1, y-1, x+l.w+1, y+l.h+1) }
			for _, d := range [][2]int{{0, 0}, {0, l.h + 3}, {0, 2 * (l.h + 3)}, {l.w + 4, 0}} {
				if free(box(x+d[0], y+d[1])) {
					x, y = x+d[0], y+d[1]
					break
				}
			}
			placed = append(placed, box(x, y))
			fg := textColor
			if pass {
				fg = hlLine
			}
			l.draw(img, x, y, fg, textShadow)
		}
	}
}
