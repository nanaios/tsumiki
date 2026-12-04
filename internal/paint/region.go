package paint

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// tokenChars are the characters of read_region tokens, in order.
const tokenChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// opReadRegion adds a text grid of a region of a texture to the output.
func (s *state) opReadRegion(a *args) error {
	t, err := s.texture(a)
	if err != nil {
		return err
	}
	if err := s.needImage(a, t); err != nil {
		return err
	}
	x, err := a.reqInt("x", -maxCoord, maxCoord)
	if err != nil {
		return err
	}
	y, err := a.reqInt("y", -maxCoord, maxCoord)
	if err != nil {
		return err
	}
	w, err := a.reqInt("w", 1, maxReadPixels)
	if err != nil {
		return err
	}
	h, err := a.reqInt("h", 1, maxReadPixels)
	if err != nil {
		return err
	}
	if w*h > maxReadPixels {
		return a.errf("w*h must be at most %d pixels, got %dx%d = %d; read smaller regions", maxReadPixels, w, h, w*h)
	}
	img := t.Image
	iw, ih := img.Bounds().Dx(), img.Bounds().Dy()
	want := image.Rect(x, y, x+w, y+h)
	r := want.Intersect(image.Rect(0, 0, iw, ih))
	if r.Empty() {
		return a.errf("%s is outside the %s image of %s", rectString(want), sizeString(iw, ih), t.ID)
	}
	if r != want {
		s.warnf(a, "%s clipped to %s (the image of %s is %s)", rectString(want), rectString(r), t.ID, sizeString(iw, ih))
	}
	s.output = append(s.output, formatRegion(t, img, r))
	return nil
}

// formatRegion returns the read_region text block for region r of img (a
// texture's image): a header, the key and one line per pixel row.
func formatRegion(t *model.Texture, img *image.NRGBA, r image.Rectangle) string {
	var colors []color.NRGBA
	index := map[color.NRGBA]int{}
	cells := make([]int, 0, r.Dx()*r.Dy()) // color index, -1 = transparent
	transparent := false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			p := pixel(img, x, y)
			if p.A == 0 {
				cells = append(cells, -1)
				transparent = true
				continue
			}
			i, ok := index[p]
			if !ok {
				i = len(colors)
				index[p] = i
				colors = append(colors, p)
			}
			cells = append(cells, i)
		}
	}
	width := tokenWidth(len(colors))
	sep := ""
	if width > 1 {
		sep = " "
	}
	dots := strings.Repeat(".", width)
	names := paletteLookup(t)

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s\nkey:", t.ID, rectString(r), sizeString(r.Dx(), r.Dy()))
	if transparent {
		b.WriteString(" " + dots + "=transparent")
	}
	for i, c := range colors {
		b.WriteString(" " + token(i, width) + "=" + model.FormatColor(c))
		if n, ok := names[c]; ok {
			b.WriteString("(" + n + ")")
		}
	}
	k := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		b.WriteByte('\n')
		for x := r.Min.X; x < r.Max.X; x++ {
			if x > r.Min.X {
				b.WriteString(sep)
			}
			if i := cells[k]; i < 0 {
				b.WriteString(dots)
			} else {
				b.WriteString(token(i, width))
			}
			k++
		}
	}
	return b.String()
}

// tokenWidth returns the token length needed for n distinct colors: 1 up
// to 62 colors, 2 up to 3844, then 3.
func tokenWidth(n int) int {
	w, capacity := 1, len(tokenChars)
	for n > capacity {
		w++
		capacity *= len(tokenChars)
	}
	return w
}

// token returns the token of color number i with w characters: "a".."9"
// for w = 1, "aa", "ab", ... for w = 2.
func token(i, w int) string {
	b := make([]byte, w)
	for k := w - 1; k >= 0; k-- {
		b[k] = tokenChars[i%len(tokenChars)]
		i /= len(tokenChars)
	}
	return string(b)
}
