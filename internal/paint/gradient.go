package paint

import (
	"image/color"
	"math"

	"github.com/nanaios/tsumiki/internal/model"
)

// Gradients (doc/contract.md section 4): rect and paint_face take a list of
// colors in "color" and an optional "angle". The colors are spread evenly
// from the corner pixel that comes first in the direction of the angle to
// the corner pixel that comes last, which get the first and the last color
// exactly. Neighbouring colors are mixed linearly in RGB, weighted by alpha
// (premultiplied), so a gradient to transparent does not turn dark.

// maxGradientColors is the largest number of colors of a gradient.
const maxGradientColors = 16

// defaultAngle is the direction of a gradient without "angle": downwards
// (the first color at the top).
const defaultAngle = 180

// colorField is the "color" field of rect and paint_face: one color, or a
// list of 2..maxGradientColors colors (a gradient) with its angle.
type colorField struct {
	names []string // as given; resolved with the palette of each texture
	angle float64  // degrees, CSS convention: 0 = up, 90 = right, 180 = down
}

// gradient reports whether the field is a list of colors.
func (f colorField) gradient() bool { return len(f.names) > 1 }

// colorFieldOf decodes the required "color" field and the optional "angle"
// field of rect and paint_face.
func colorFieldOf(a *args) (colorField, error) {
	if !a.has("color") {
		return colorField{}, a.errf(`missing "color"`)
	}
	if a.trimmed("color")[0] != '[' {
		s, err := a.str("color")
		if err != nil {
			return colorField{}, a.errf(`"color" must be a string (one color), or a list of 2 to %d colors for a gradient`, maxGradientColors)
		}
		if a.has("angle") {
			return colorField{}, a.errf(`"angle" needs a list of colors in "color" (a gradient), e.g. "color":["#8fe9ff","#5a3cc0"]`)
		}
		return colorField{names: []string{s}}, nil
	}
	names, err := a.strList("color")
	if err != nil {
		return colorField{}, err
	}
	switch n := len(names); {
	case n == 0:
		return colorField{}, a.errf(`"color" is an empty list; give one color, or 2 to %d colors for a gradient`, maxGradientColors)
	case n == 1:
		return colorField{}, a.errf(`"color" lists 1 color; a gradient needs 2 to %d (give one color as a string)`, maxGradientColors)
	case n > maxGradientColors:
		return colorField{}, a.errf(`"color" lists %d colors; a gradient takes 2 to %d`, n, maxGradientColors)
	}
	angle := float64(defaultAngle)
	if a.has("angle") {
		if angle, err = a.number("angle"); err != nil {
			return colorField{}, err
		}
	}
	return colorField{names: names, angle: angle}, nil
}

// resolve parses the colors of the field for drawing on texture t.
func (f colorField) resolve(a *args, t *model.Texture) ([]color.NRGBA, error) {
	out := make([]color.NRGBA, len(f.names))
	for i, s := range f.names {
		c, err := parseColor(s, t)
		if err != nil {
			if len(f.names) == 1 {
				return nil, a.errf(`"color": %v`, err)
			}
			return nil, a.errf(`"color[%d]": %v`, i, err)
		}
		out[i] = c
	}
	return out, nil
}

// gradientFill gives the colors of a gradient over a w x h area of pixels,
// (0, 0) being its top-left pixel.
type gradientFill struct {
	colors []color.NRGBA
	dx, dy float64 // the direction, in pixels with y down
	m0     float64 // the smallest projection of a corner pixel on the direction
	span   float64 // the largest projection minus m0
}

// newGradientFill spreads colors (at least 2) over a w x h area in the
// direction angle (degrees, CSS convention).
func newGradientFill(colors []color.NRGBA, angle float64, w, h int) *gradientFill {
	g := &gradientFill{colors: colors}
	g.dx, g.dy = gradientDir(angle)
	m0, m1 := math.Inf(1), math.Inf(-1)
	for _, c := range [4][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}} {
		p := g.proj(c[0], c[1])
		m0, m1 = math.Min(m0, p), math.Max(m1, p)
	}
	g.m0, g.span = m0, m1-m0
	return g
}

// gradientDir returns the unit direction of an angle in image pixels (y
// down): 0 = up (0, -1), 90 = right (1, 0). Multiples of 90 are exact.
func gradientDir(angle float64) (dx, dy float64) {
	a := math.Mod(angle, 360)
	if a < 0 {
		a += 360
	}
	if a >= 360 {
		a = 0
	}
	switch a {
	case 0:
		return 0, -1
	case 90:
		return 1, 0
	case 180:
		return 0, 1
	case 270:
		return -1, 0
	}
	r := a * math.Pi / 180
	return math.Sin(r), -math.Cos(r)
}

func (g *gradientFill) proj(i, j int) float64 { return float64(i)*g.dx + float64(j)*g.dy }

// at returns the color of pixel (i, j) of the area.
func (g *gradientFill) at(i, j int) color.NRGBA {
	t := 0.0
	if g.span > 0 {
		t = (g.proj(i, j) - g.m0) / g.span
	}
	return sampleColors(g.colors, t)
}

// sampleColors returns the color at t (0..1) of colors (at least 2) spread
// evenly from 0 to 1.
func sampleColors(colors []color.NRGBA, t float64) color.NRGBA {
	n := len(colors)
	t = math.Max(0, math.Min(1, t))
	s := t * float64(n-1)
	k := min(int(s), n-2)
	return mixColors(colors[k], colors[k+1], s-float64(k))
}

// mixColors mixes c0 and c1 by f (0 = c0, 1 = c1): linearly in each RGB
// channel, weighted by alpha. A fully transparent result is (0,0,0,0).
func mixColors(c0, c1 color.NRGBA, f float64) color.NRGBA {
	if f <= 0 {
		return c0
	}
	if f >= 1 {
		return c1
	}
	a0, a1 := float64(c0.A), float64(c1.A)
	a := a0 + (a1-a0)*f
	alpha := math.Round(a)
	if alpha <= 0 {
		return color.NRGBA{}
	}
	ch := func(v0, v1 uint8) uint8 {
		var v float64
		if c0.A == c1.A { // the weights cancel
			v = float64(v0) + (float64(v1)-float64(v0))*f
		} else {
			p0, p1 := float64(v0)*a0, float64(v1)*a1
			v = (p0 + (p1-p0)*f) / a
		}
		return uint8(math.Max(0, math.Min(255, math.Round(v))))
	}
	return color.NRGBA{R: ch(c0.R, c1.R), G: ch(c0.G, c1.G), B: ch(c0.B, c1.B), A: uint8(min(255, alpha))}
}
