package render

import (
	"image"
	"unicode/utf8"

	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// rgb is an opaque color.
type rgb struct{ r, g, b uint8 }

var (
	bgColor    = rgb{70, 70, 70}    // background: neutral mid-dark gray
	ghostColor = rgb{106, 106, 106} // transparent texels facing the camera (shaded toward bgColor)
	plainColor = rgb{200, 200, 200} // faces without a texture in show "texture"
	hlTint     = rgb{255, 140, 0}   // highlight fill (blended)
	hlLine     = rgb{255, 200, 0}   // highlight outline
	textColor  = rgb{240, 240, 240}
	textShadow = rgb{16, 16, 16}
	checkLight = rgb{204, 204, 204} // checkerboard behind transparent texels
	checkDark  = rgb{160, 160, 160}
	hatchColor = rgb{48, 48, 48} // stripes marking the area outside the UV space
)

// palette holds the colors of the top-level parts in show "model" (and of
// their UV outlines in show "uv"). Orange is left out: it marks highlights.
var palette = []rgb{
	{78, 121, 167},  // blue
	{89, 161, 79},   // green
	{225, 87, 89},   // red
	{176, 122, 161}, // purple
	{118, 183, 178}, // teal
	{237, 201, 72},  // yellow
	{255, 157, 167}, // pink
	{156, 117, 95},  // brown
	{134, 188, 246}, // light blue
	{160, 203, 94},  // lime
	{143, 111, 216}, // violet
	{211, 114, 149}, // rose
}

// partColor returns the color of the top-level part with index top.
func partColor(top int) rgb {
	if top < 0 {
		top = 0
	}
	return palette[top%len(palette)]
}

// clampByte rounds x and clamps it to 0..255.
func clampByte(x float64) uint8 {
	x += 0.5
	switch {
	case x >= 255:
		return 255
	case x <= 0:
		return 0
	}
	return uint8(x)
}

// scaleByte returns v*f rounded and clamped to 0..255.
func scaleByte(v uint8, f float64) uint8 { return clampByte(float64(v) * f) }

// scale returns the color with its brightness multiplied by f.
func (c rgb) scale(f float64) rgb {
	return rgb{scaleByte(c.r, f), scaleByte(c.g, f), scaleByte(c.b, f)}
}

// mix returns a blend of c and d: d with weight a (0..1).
func mix(c, d rgb, a float64) rgb {
	m := func(x, y uint8) uint8 { return clampByte(float64(x)*(1-a) + float64(y)*a) }
	return rgb{m(c.r, d.r), m(c.g, d.g), m(c.b, d.b)}
}

// lighten mixes c with white.
func lighten(c rgb, a float64) rgb { return mix(c, rgb{255, 255, 255}, a) }

// setPix writes pixel i of an image whose stride is 4*width.
func setPix(pix []uint8, i int, c rgb) {
	p := pix[i*4 : i*4+4 : i*4+4]
	p[0], p[1], p[2], p[3] = c.r, c.g, c.b, 255
}

// getPix reads pixel i of an image whose stride is 4*width.
func getPix(pix []uint8, i int) rgb {
	p := pix[i*4 : i*4+3 : i*4+3]
	return rgb{p[0], p[1], p[2]}
}

// fill paints the whole image.
func fill(img *image.NRGBA, c rgb) {
	n := img.Rect.Dx() * img.Rect.Dy()
	for i := 0; i < n; i++ {
		setPix(img.Pix, i, c)
	}
}

// set paints one pixel; points outside the image are ignored.
func set(img *image.NRGBA, x, y int, c rgb) {
	if !(image.Point{x, y}.In(img.Rect)) {
		return
	}
	o := img.PixOffset(x, y)
	p := img.Pix[o : o+4 : o+4]
	p[0], p[1], p[2], p[3] = c.r, c.g, c.b, 255
}

// blend mixes c into one pixel with weight a; points outside the image are
// ignored.
func blend(img *image.NRGBA, x, y int, c rgb, a float64) {
	if !(image.Point{x, y}.In(img.Rect)) {
		return
	}
	o := img.PixOffset(x, y)
	p := img.Pix[o : o+3 : o+3]
	b := mix(rgb{p[0], p[1], p[2]}, c, a)
	p[0], p[1], p[2] = b.r, b.g, b.b
}

// label is a line of text rendered with basicfont.Face7x13 and cropped to
// its ink.
type label struct {
	w, h int
	ink  []bool
}

// newLabel renders s.
func newLabel(s string) label {
	f := basicfont.Face7x13
	cw, ch := f.Advance*utf8.RuneCountInString(s), f.Ascent+f.Descent
	if cw == 0 {
		return label{}
	}
	full := make([]bool, cw*ch)
	x := 0
	for _, r := range s {
		dr, mask, mp, adv, _ := f.Glyph(fixed.P(x, f.Ascent), r)
		if a, ok := mask.(*image.Alpha); ok {
			for yy := max(dr.Min.Y, 0); yy < min(dr.Max.Y, ch); yy++ {
				for xx := max(dr.Min.X, 0); xx < min(dr.Max.X, cw); xx++ {
					if a.AlphaAt(mp.X+xx-dr.Min.X, mp.Y+yy-dr.Min.Y).A >= 128 {
						full[yy*cw+xx] = true
					}
				}
			}
		}
		x += adv.Round()
	}
	x0, y0, x1, y1 := cw, ch, -1, -1
	for i, on := range full {
		if on {
			px, py := i%cw, i/cw
			x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
		}
	}
	if x1 < 0 {
		return label{}
	}
	l := label{w: x1 - x0 + 1, h: y1 - y0 + 1}
	l.ink = make([]bool, l.w*l.h)
	for y := 0; y < l.h; y++ {
		src := (y+y0)*cw + x0
		copy(l.ink[y*l.w:(y+1)*l.w], full[src:src+l.w])
	}
	return l
}

// at reports whether (x, y) of the label is ink.
func (l label) at(x, y int) bool {
	return x >= 0 && y >= 0 && x < l.w && y < l.h && l.ink[y*l.w+x]
}

// draw paints the label with its top-left ink pixel at (x, y), in fg with
// a 1 px outline in bg so it stays readable on any background.
func (l label) draw(img *image.NRGBA, x, y int, fg, bg rgb) {
	for yy := -1; yy <= l.h; yy++ {
		for xx := -1; xx <= l.w; xx++ {
			switch {
			case l.at(xx, yy):
				set(img, x+xx, y+yy, fg)
			case l.at(xx-1, yy) || l.at(xx+1, yy) || l.at(xx, yy-1) || l.at(xx, yy+1) ||
				l.at(xx-1, yy-1) || l.at(xx+1, yy-1) || l.at(xx-1, yy+1) || l.at(xx+1, yy+1):
				set(img, x+xx, y+yy, bg)
			}
		}
	}
}

// drawNote writes a message in the middle of the image.
func drawNote(img *image.NRGBA, msg string) {
	l := newLabel(msg)
	l.draw(img, (img.Rect.Dx()-l.w)/2, (img.Rect.Dy()-l.h)/2, textColor, textShadow)
}
