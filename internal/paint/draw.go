package paint

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nanaios/tsumiki/internal/model"
)

// opPixels writes individual pixels: a list of points, or a grid of rows
// with a key (the read_region format).
func (s *state) opPixels(a *args) error {
	t, err := s.texture(a)
	if err != nil {
		return err
	}
	if err := s.needImage(a, t); err != nil {
		return err
	}
	hasPoints := a.has("points")
	hasGrid := a.has("rows") || a.has("key") || a.has("x") || a.has("y")
	switch {
	case hasPoints && hasGrid:
		return a.errf(`give either "points" or "x", "y", "rows" and "key", not both`)
	case !hasPoints && !hasGrid:
		return a.errf(`give "points" [[x, y, color], ...] or "x", "y", "rows" ["ab.."] and "key" {"a": color}`)
	}
	if hasPoints {
		return s.pixelPoints(a, t)
	}
	return s.pixelGrid(a, t)
}

// pixelPoints writes the "points" of a pixels op.
func (s *state) pixelPoints(a *args, t *model.Texture) error {
	r := a.trimmed("points")
	var pts [][]json.RawMessage
	if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &pts) != nil {
		return a.errf(`"points" must be an array of [x, y, color]`)
	}
	if len(pts) == 0 {
		return a.errf(`"points" is empty`)
	}
	type point struct {
		x, y int
		c    color.NRGBA
	}
	list := make([]point, len(pts))
	colors := map[string]color.NRGBA{}
	for i, p := range pts {
		if len(p) != 3 {
			return a.errf("points[%d] must be [x, y, color]", i)
		}
		x, okX := intValue(p[0])
		y, okY := intValue(p[1])
		if !okX || !okY {
			return a.errf("points[%d]: x and y must be whole numbers between %d and %d", i, -maxCoord, maxCoord)
		}
		cs, ok := stringValue(p[2])
		if !ok {
			return a.errf("points[%d]: the color must be a string", i)
		}
		c, ok := colors[cs]
		if !ok {
			var err error
			if c, err = parseColor(cs, t); err != nil {
				return a.errf("points[%d]: %v", i, err)
			}
			colors[cs] = c
		}
		list[i] = point{x, y, c}
	}
	cv := s.draw(t)
	outside := 0
	for _, p := range list {
		if !cv.set(p.x, p.y, p.c) {
			outside++
		}
	}
	if outside > 0 {
		w, h := cv.size()
		s.warnf(a, "%d of %d points are outside the %s image of %s (skipped)", outside, len(list), sizeString(w, h), t.ID)
	}
	return nil
}

// pixelGrid writes the "rows" of a pixels op, with "key" mapping tokens to
// colors and "." leaving pixels unchanged.
func (s *state) pixelGrid(a *args, t *model.Texture) error {
	x, err := a.reqInt("x", -maxCoord, maxCoord)
	if err != nil {
		return err
	}
	y, err := a.reqInt("y", -maxCoord, maxCoord)
	if err != nil {
		return err
	}
	if !a.has("rows") {
		return a.errf(`missing "rows" (one string per pixel row, e.g. ["aab.", ".bba"])`)
	}
	rows, err := a.strList("rows")
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return a.errf(`"rows" is empty`)
	}
	if !a.has("key") {
		return a.errf(`missing "key" (e.g. {"a": "#8b5a2b", "b": "fur_dark"})`)
	}
	kvs, err := a.object("key")
	if err != nil {
		return err
	}
	key := make(map[string]color.NRGBA, len(kvs))
	tokenLen, mixed := 0, false
	for _, kv := range kvs {
		tok := kv.key
		if tok == "" || strings.ContainsFunc(tok, unicode.IsSpace) {
			return a.errf("key %q: tokens must be non-empty and without spaces", tok)
		}
		if strings.Trim(tok, ".") == "" {
			return a.errf(`key %q: "." is reserved (in rows it leaves the pixel unchanged); give transparent another character, e.g. {"_": "transparent"}`, tok)
		}
		v, ok := stringValue(kv.value)
		if !ok {
			return a.errf("key %q must map to a color string", tok)
		}
		c, err := parseColor(v, t)
		if err != nil {
			return a.errf("key %q: %v", tok, err)
		}
		key[tok] = c
		switch n := utf8.RuneCountInString(tok); {
		case tokenLen == 0:
			tokenLen = n
		case tokenLen != n:
			mixed = true
		}
	}

	type write struct {
		x, y int
		c    color.NRGBA
	}
	var writes []write
	for r, row := range rows {
		toks, err := splitRow(row, tokenLen, mixed)
		if err != nil {
			return a.errf("rows[%d]: %v", r, err)
		}
		for col, tok := range toks {
			if strings.Trim(tok, ".") == "" {
				continue // leave unchanged
			}
			c, ok := key[tok]
			if !ok {
				return a.errf("rows[%d] column %d: %q is not in key (key: %s)", r, col, tok, keyList(kvs))
			}
			writes = append(writes, write{x + col, y + r, c})
		}
	}
	cv := s.draw(t)
	outside := 0
	for _, w := range writes {
		if !cv.set(w.x, w.y, w.c) {
			outside++
		}
	}
	if outside > 0 {
		w, h := cv.size()
		s.warnf(a, "%d of %d grid pixels are outside the %s image of %s (skipped)", outside, len(writes), sizeString(w, h), t.ID)
	}
	return nil
}

// splitRow splits one row of a pixels grid into tokens: by spaces when the
// row has any, else into pieces of tokenLen characters (the length of every
// key token), else into single characters.
func splitRow(row string, tokenLen int, mixed bool) ([]string, error) {
	if strings.ContainsFunc(row, unicode.IsSpace) {
		return strings.Fields(row), nil
	}
	runes := []rune(row)
	if len(runes) == 0 {
		return nil, nil
	}
	if mixed {
		return nil, fmt.Errorf("the key tokens have different lengths; separate the tokens in rows with spaces")
	}
	if tokenLen <= 1 {
		out := make([]string, len(runes))
		for i, r := range runes {
			out[i] = string(r)
		}
		return out, nil
	}
	if len(runes)%tokenLen != 0 {
		return nil, fmt.Errorf("%d characters is not a multiple of the key token length %d; separate the tokens with spaces", len(runes), tokenLen)
	}
	out := make([]string, 0, len(runes)/tokenLen)
	for i := 0; i < len(runes); i += tokenLen {
		out = append(out, string(runes[i:i+tokenLen]))
	}
	return out, nil
}

// keyList lists the tokens of a key, for error messages.
func keyList(kvs []keyValue) string {
	if len(kvs) == 0 {
		return "empty"
	}
	toks := make([]string, len(kvs))
	for i, kv := range kvs {
		toks[i] = kv.key
	}
	return strings.Join(toks, " ")
}

// opRect fills a rectangle or draws its 1-pixel outline.
func (s *state) opRect(a *args) error {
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
	w, err := a.reqInt("w", 1, maxCoord)
	if err != nil {
		return err
	}
	h, err := a.reqInt("h", 1, maxCoord)
	if err != nil {
		return err
	}
	cf, err := colorFieldOf(a)
	if err != nil {
		return err
	}
	colors, err := cf.resolve(a, t)
	if err != nil {
		return err
	}
	fill, err := a.optBool("fill", true)
	if err != nil {
		return err
	}
	cv := s.draw(t)
	full := image.Rect(x, y, x+w, y+h)
	clip := full.Intersect(cv.bounds())
	iw, ih := cv.size()
	if clip.Empty() {
		s.warnf(a, "%s is outside the %s image of %s; nothing drawn", rectString(full), sizeString(iw, ih), t.ID)
		return nil
	}
	if clip != full {
		s.warnf(a, "%s clipped to %s (the image of %s is %s)", rectString(full), rectString(clip), t.ID, sizeString(iw, ih))
	}
	// A gradient spans the whole rectangle, also where it is clipped.
	paint := func(r image.Rectangle) { cv.fillRect(r, colors[0]) }
	if cf.gradient() {
		g := newGradientFill(colors, cf.angle, w, h)
		at := func(px, py int) color.NRGBA { return g.at(px-x, py-y) }
		paint = func(r image.Rectangle) { cv.paintRect(r, at) }
	}
	if fill {
		paint(clip)
		return nil
	}
	for _, edge := range [4]image.Rectangle{
		image.Rect(full.Min.X, full.Min.Y, full.Max.X, full.Min.Y+1), // top
		image.Rect(full.Min.X, full.Max.Y-1, full.Max.X, full.Max.Y), // bottom
		image.Rect(full.Min.X, full.Min.Y, full.Min.X+1, full.Max.Y), // left
		image.Rect(full.Max.X-1, full.Min.Y, full.Max.X, full.Max.Y), // right
	} {
		paint(edge.Intersect(clip))
	}
	return nil
}

// opLine draws a 1-pixel Bresenham line.
func (s *state) opLine(a *args) error {
	t, err := s.texture(a)
	if err != nil {
		return err
	}
	if err := s.needImage(a, t); err != nil {
		return err
	}
	var p [4]int
	for i, name := range [4]string{"x1", "y1", "x2", "y2"} {
		if p[i], err = a.reqInt(name, -maxCoord, maxCoord); err != nil {
			return err
		}
	}
	c, err := s.colorOf(a, "color", t)
	if err != nil {
		return err
	}
	cv := s.draw(t)
	total, outside := 0, 0
	forEachLinePixel(p[0], p[1], p[2], p[3], func(x, y int) {
		total++
		if !cv.set(x, y, c) {
			outside++
		}
	})
	if outside > 0 {
		w, h := cv.size()
		if outside == total {
			s.warnf(a, "the line is outside the %s image of %s; nothing drawn", sizeString(w, h), t.ID)
		} else {
			s.warnf(a, "%d of %d pixels are outside the %s image of %s (skipped)", outside, total, sizeString(w, h), t.ID)
		}
	}
	return nil
}

// forEachLinePixel calls fn for every pixel of the 1-pixel line from
// (x1,y1) to (x2,y2), both ends included, in order from the start. It is
// the integer Bresenham algorithm for all octants, the same one the
// editor's preview uses (web/src/lib/paint.ts), so both draw the same
// pixels.
func forEachLinePixel(x1, y1, x2, y2 int, fn func(x, y int)) {
	dx := abs(x2 - x1)
	dy := -abs(y2 - y1)
	sx, sy := 1, 1
	if x1 >= x2 {
		sx = -1
	}
	if y1 >= y2 {
		sy = -1
	}
	err := dx + dy
	x, y := x1, y1
	for {
		fn(x, y)
		if x == x2 && y == y2 {
			return
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x += sx
		}
		if e2 <= dx {
			err += dx
			y += sy
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// opFloodFill fills the 4-connected area of similar color around a pixel,
// or every similar pixel of the image.
func (s *state) opFloodFill(a *args) error {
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
	c, err := s.colorOf(a, "color", t)
	if err != nil {
		return err
	}
	tol, err := a.optInt("tolerance", 0, 0, 255)
	if err != nil {
		return err
	}
	contiguous, err := a.optBool("contiguous", true)
	if err != nil {
		return err
	}
	cv := s.draw(t)
	w, h := cv.size()
	if x < 0 || y < 0 || x >= w || y >= h {
		s.warnf(a, "the start (%d,%d) is outside the %s image of %s; nothing filled", x, y, sizeString(w, h), t.ID)
		return nil
	}
	mask, r := floodMask(cv.tex.Image, w, h, x, y, tol, contiguous)
	img := cv.writable()
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			if mask[py*w+px] {
				put(img, px, py, c)
			}
		}
	}
	cv.mark(r)
	return nil
}

// floodMask returns the pixels a flood fill from (x, y) covers (index
// y*w+x) and their bounds: pixels whose channels all differ from the start
// pixel's by at most tol, 4-connected to it when contiguous, otherwise all
// of them. Fully transparent pixels count as (0,0,0,0).
func floodMask(img *image.NRGBA, w, h, x, y, tol int, contiguous bool) ([]bool, image.Rectangle) {
	start := canon(pixel(img, x, y))
	match := func(px, py int) bool { return maxDiff(canon(pixel(img, px, py)), start) <= tol }
	mask := make([]bool, w*h)
	minX, minY, maxX, maxY := w, h, -1, -1
	mark := func(py, from, to int) {
		for i := from; i <= to; i++ {
			mask[py*w+i] = true
		}
		minX, maxX = min(minX, from), max(maxX, to)
		minY, maxY = min(minY, py), max(maxY, py)
	}
	if !contiguous {
		for py := 0; py < h; py++ {
			for px := 0; px < w; px++ {
				if match(px, py) {
					mark(py, px, px)
				}
			}
		}
	} else {
		// Scanline fill: fill the whole run around a seed, then push one
		// seed for every run of matching pixels right above and below it.
		stack := []int{x, y}
		for len(stack) > 0 {
			sx, sy := stack[len(stack)-2], stack[len(stack)-1]
			stack = stack[:len(stack)-2]
			row := sy * w
			if mask[row+sx] || !match(sx, sy) {
				continue
			}
			lx, rx := sx, sx
			for lx > 0 && !mask[row+lx-1] && match(lx-1, sy) {
				lx--
			}
			for rx < w-1 && !mask[row+rx+1] && match(rx+1, sy) {
				rx++
			}
			mark(sy, lx, rx)
			for _, ny := range [2]int{sy - 1, sy + 1} {
				if ny < 0 || ny >= h {
					continue
				}
				inRun := false
				for i := lx; i <= rx; i++ {
					ok := !mask[ny*w+i] && match(i, ny)
					if ok && !inRun {
						stack = append(stack, i, ny)
					}
					inRun = ok
				}
			}
		}
	}
	if maxX < 0 {
		return mask, image.Rectangle{}
	}
	return mask, image.Rect(minX, minY, maxX+1, maxY+1)
}
