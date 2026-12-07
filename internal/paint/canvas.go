package paint

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// canvas tracks the drawing on one texture of the working model.
//
// The texture's Image starts out shared with the input model. The first
// write replaces it with a private copy (copy-on-write), so the input's
// pixels are never touched. base is the image the changes are measured
// against: the input's image, or the new image after create/resize.
type canvas struct {
	tex      *model.Texture
	base     *image.NRGBA
	owned    bool            // tex.Image is a private copy that may be written
	dirty    image.Rectangle // bounds of every write since base
	ops      int             // drawing operations on this texture
	replaced bool            // created or resized in this batch
}

// size returns the image size (0x0 without an image).
func (c *canvas) size() (w, h int) {
	if c.tex.Image == nil {
		return 0, 0
	}
	b := c.tex.Image.Bounds()
	return b.Dx(), b.Dy()
}

// bounds returns the image rectangle with its origin at (0,0).
func (c *canvas) bounds() image.Rectangle {
	w, h := c.size()
	return image.Rect(0, 0, w, h)
}

// writable returns the texture's image, copying it first if it may be
// shared. The copy has its origin at (0,0).
func (c *canvas) writable() *image.NRGBA {
	if !c.owned {
		c.tex.Image = model.CloneImage(c.tex.Image)
		c.owned = true
	}
	return c.tex.Image
}

// set writes one pixel. Pixels outside the image are skipped (false).
func (c *canvas) set(x, y int, col color.NRGBA) bool {
	w, h := c.size()
	if x < 0 || y < 0 || x >= w || y >= h {
		return false
	}
	put(c.writable(), x, y, col)
	c.mark(image.Rect(x, y, x+1, y+1))
	return true
}

// fillRect writes col to every pixel of r. r must lie inside the image.
func (c *canvas) fillRect(r image.Rectangle, col color.NRGBA) {
	if r.Empty() {
		return
	}
	img := c.writable()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := img.PixOffset(img.Rect.Min.X+r.Min.X, img.Rect.Min.Y+y)
		row := img.Pix[o : o+4*r.Dx()]
		for i := 0; i < len(row); i += 4 {
			row[i], row[i+1], row[i+2], row[i+3] = col.R, col.G, col.B, col.A
		}
	}
	c.mark(r)
}

// paintRect writes col(x, y) to every pixel (x, y) of r. r must lie inside
// the image.
func (c *canvas) paintRect(r image.Rectangle, col func(x, y int) color.NRGBA) {
	if r.Empty() {
		return
	}
	img := c.writable()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			put(img, x, y, col(x, y))
		}
	}
	c.mark(r)
}

// mark records that the pixels in r were written.
func (c *canvas) mark(r image.Rectangle) { c.dirty = c.dirty.Union(r) }

// replace installs a new image (create, resize). Later changes are
// measured against it.
func (c *canvas) replace(img *image.NRGBA) {
	c.tex.Image = img
	c.base = img
	c.owned = false
	c.dirty = image.Rectangle{}
	c.replaced = true
}

// changes compares the image with base and returns the exact bounds of the
// pixels whose value changed and their number.
func (c *canvas) changes() (image.Rectangle, int) {
	if !c.owned || c.base == nil || c.dirty.Empty() {
		return image.Rectangle{}, 0
	}
	cur := c.tex.Image
	minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, -1, -1
	n := 0
	for y := c.dirty.Min.Y; y < c.dirty.Max.Y; y++ {
		for x := c.dirty.Min.X; x < c.dirty.Max.X; x++ {
			if pixel(c.base, x, y) == pixel(cur, x, y) {
				continue
			}
			n++
			minX, minY = min(minX, x), min(minY, y)
			maxX, maxY = max(maxX, x), max(maxY, y)
		}
	}
	if n == 0 {
		return image.Rectangle{}, 0
	}
	return image.Rect(minX, minY, maxX+1, maxY+1), n
}

// pixel reads the pixel at (x, y) counted from the image's top-left corner.
func pixel(img *image.NRGBA, x, y int) color.NRGBA {
	o := img.PixOffset(img.Rect.Min.X+x, img.Rect.Min.Y+y)
	p := img.Pix[o : o+4 : o+4]
	return color.NRGBA{R: p[0], G: p[1], B: p[2], A: p[3]}
}

// put writes the pixel at (x, y) counted from the image's top-left corner.
// The caller has checked the bounds.
func put(img *image.NRGBA, x, y int, col color.NRGBA) {
	o := img.PixOffset(img.Rect.Min.X+x, img.Rect.Min.Y+y)
	p := img.Pix[o : o+4 : o+4]
	p[0], p[1], p[2], p[3] = col.R, col.G, col.B, col.A
}

// newImage returns a w x h image filled with col.
func newImage(w, h int, col color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if col != (color.NRGBA{}) {
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = col.R, col.G, col.B, col.A
		}
	}
	return img
}

// canon makes every fully transparent color the same (0,0,0,0): the RGB of
// an invisible pixel carries no meaning.
func canon(c color.NRGBA) color.NRGBA {
	if c.A == 0 {
		return color.NRGBA{}
	}
	return c
}

// maxDiff returns the largest difference between the channels of a and b.
func maxDiff(a, b color.NRGBA) int {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return max(d(a.R, b.R), d(a.G, b.G), d(a.B, b.B), d(a.A, b.A))
}

// adjust changes the brightness of c by p (-1..1): a positive p moves each
// RGB channel toward 255 by that fraction, a negative p scales it toward 0.
// Alpha is kept.
func adjust(c color.NRGBA, p float64) color.NRGBA {
	if c.A == 0 {
		return color.NRGBA{}
	}
	if p == 0 {
		return c
	}
	p = math.Max(-1, math.Min(1, p))
	f := func(v uint8) uint8 {
		x := float64(v)
		if p > 0 {
			x += (255 - x) * p
		} else {
			x *= 1 + p
		}
		return uint8(math.Max(0, math.Min(255, math.Round(x))))
	}
	return color.NRGBA{R: f(c.R), G: f(c.G), B: f(c.B), A: c.A}
}

// parseColor parses a color for drawing on texture t (nil: no palette).
func parseColor(s string, t *model.Texture) (color.NRGBA, error) {
	if t == nil {
		return parsePaletteColor(s, "", nil)
	}
	return parsePaletteColor(s, t.ID, t.Palette)
}

// parsePaletteColor parses "#rrggbb", "#rrggbbaa", "#rgb", "#rgba",
// "transparent" or the name of an entry of pal (the palette of texture
// texID). Hex colors need the "#", so that a mistyped palette name is not
// taken for a color. Fully transparent colors become (0,0,0,0).
func parsePaletteColor(s, texID string, pal []model.PaletteColor) (color.NRGBA, error) {
	for _, p := range pal {
		if p.Name == s {
			c, err := model.ParseColor(p.Color)
			if err != nil {
				return color.NRGBA{}, fmt.Errorf("palette color %q of %s is invalid (%q)", s, texID, p.Color)
			}
			return canon(c), nil
		}
	}
	t := strings.TrimSpace(s)
	if strings.EqualFold(t, "transparent") {
		return color.NRGBA{}, nil
	}
	if strings.HasPrefix(t, "#") {
		if c, err := model.ParseColor(t); err == nil {
			return canon(c), nil
		}
		return color.NRGBA{}, fmt.Errorf("invalid color %q: use #rrggbb, #rrggbbaa, #rgb or #rgba", s)
	}
	msg := fmt.Sprintf("unknown color %q: use #rrggbb, #rrggbbaa, #rgb, transparent or a palette name", s)
	switch {
	case texID == "":
	case len(pal) > 0:
		names := make([]string, len(pal))
		for i, p := range pal {
			names[i] = p.Name
		}
		msg += fmt.Sprintf(" of %s (%s)", texID, strings.Join(names, ", "))
	default:
		msg += fmt.Sprintf(" (%s has no palette)", texID)
	}
	return color.NRGBA{}, fmt.Errorf("%s", msg)
}

// paletteLookup maps colors to the first palette name with that color.
func paletteLookup(t *model.Texture) map[color.NRGBA]string {
	out := map[color.NRGBA]string{}
	for _, p := range t.Palette {
		c, err := model.ParseColor(p.Color)
		if err != nil {
			continue
		}
		c = canon(c)
		if _, ok := out[c]; !ok {
			out[c] = p.Name
		}
	}
	return out
}
