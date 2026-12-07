package paint

import (
	"image"
	"image/color"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// Tests of gradients: a list of colors in rect and paint_face
// (doc/gradient-study.md, doc/contract.md section 4).

func gray(v uint8) color.NRGBA { return color.NRGBA{R: v, G: v, B: v, A: 255} }

func TestGradientDir(t *testing.T) {
	for _, c := range []struct {
		angle  float64
		dx, dy float64
	}{
		{0, 0, -1}, {90, 1, 0}, {180, 0, 1}, {270, -1, 0},
		{360, 0, -1}, {-90, -1, 0}, {450, 1, 0}, {-360, 0, -1},
	} {
		if dx, dy := gradientDir(c.angle); dx != c.dx || dy != c.dy {
			t.Errorf("gradientDir(%g) = (%g, %g), want (%g, %g)", c.angle, dx, dy, c.dx, c.dy)
		}
	}
}

func TestMixColors(t *testing.T) {
	if got := mixColors(gray(0), gray(255), 0.5); got != gray(128) {
		t.Errorf("half of black and white = %v", got)
	}
	// Toward transparent the color stays and only alpha falls.
	if got := mixColors(red, none, 0.5); got != (color.NRGBA{R: 255, A: 128}) {
		t.Errorf("half of red and transparent = %v", got)
	}
	// Different alphas are weighted: red at 25% and opaque blue.
	if got := mixColors(color.NRGBA{R: 255, A: 64}, blue, 0.5); got != (color.NRGBA{R: 51, B: 204, A: 160}) {
		t.Errorf("weighted mix = %v", got)
	}
	if got := mixColors(none, none, 0.5); got != none {
		t.Errorf("transparent mix = %v", got)
	}
}

func TestGradientRect(t *testing.T) {
	m := blockModel()
	rect := func(t *testing.T, op string) *image.NRGBA {
		t.Helper()
		return texOf(t, mustApply(t, m, "", op).Model, "t1")
	}

	// Default angle 180: the first color on the top row, the last on the bottom row.
	img := rect(t, `{"op":"rect","x":0,"y":0,"w":2,"h":4,"color":["#000000","#ffffff"]}`)
	checkPixels(t, img, func(x, y int) color.NRGBA {
		if x >= 2 || y >= 4 {
			return none
		}
		return gray([]uint8{0, 85, 170, 255}[y])
	})

	// 0 = up, 90 = right, 270 = left.
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#000000","#ffffff"],"angle":0}`)
	if pixel(img, 1, 3) != gray(0) || pixel(img, 1, 0) != gray(255) {
		t.Error("angle 0 does not go upwards")
	}
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":4,"h":2,"color":["#000000","#ffffff"],"angle":90}`)
	for x, v := range []uint8{0, 85, 170, 255} {
		if pixel(img, x, 0) != gray(v) || pixel(img, x, 1) != gray(v) {
			t.Errorf("angle 90 column %d = %v %v, want %v", x, pixel(img, x, 0), pixel(img, x, 1), gray(v))
		}
	}
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":4,"h":2,"color":["#000000","#ffffff"],"angle":-90}`)
	if pixel(img, 3, 0) != gray(0) || pixel(img, 0, 0) != gray(255) {
		t.Error("angle -90 does not go to the left")
	}

	// 45: from the bottom-left corner to the top-right corner, in pixels
	// (a wide rectangle keeps the diagonal at 45 degrees).
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":8,"h":2,"color":["#000000","#ffffff"],"angle":45}`)
	if pixel(img, 0, 1) != gray(0) || pixel(img, 7, 0) != gray(255) {
		t.Errorf("angle 45 corners = %v %v", pixel(img, 0, 1), pixel(img, 7, 0))
	}
	if pixel(img, 1, 0) != pixel(img, 2, 1) {
		t.Error("angle 45: pixels on the same diagonal differ")
	}

	// Three colors evenly spaced; the same color twice stays flat between them.
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":1,"h":5,"color":["#ff0000","#00ff00","#0000ff"]}`)
	if pixel(img, 0, 0) != red || pixel(img, 0, 2) != green || pixel(img, 0, 4) != blue {
		t.Errorf("three colors = %v %v %v", pixel(img, 0, 0), pixel(img, 0, 2), pixel(img, 0, 4))
	}
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":1,"h":5,"color":["#ff0000","#ff0000","#0000ff"]}`)
	if pixel(img, 0, 1) != red || pixel(img, 0, 2) != red || pixel(img, 0, 4) != blue {
		t.Error("the same color twice does not stay flat")
	}

	// One pixel wide along the direction: everything gets the first color.
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":1,"h":3,"color":["#ff0000","#0000ff"],"angle":90}`)
	if len(pixelsOf(img, red)) != 3 {
		t.Error("a gradient across one pixel is not the first color")
	}

	// Palette names, and a gradient to transparent keeps the color.
	r := mustApply(t, m, "",
		`{"op":"palette","set":{"glow":"#ff0000","fade":"transparent"}}`,
		`{"op":"rect","x":0,"y":0,"w":1,"h":3,"color":["glow","fade"]}`)
	img = texOf(t, r.Model, "t1")
	if pixel(img, 0, 0) != red || pixel(img, 0, 1) != (color.NRGBA{R: 255, A: 128}) || pixel(img, 0, 2) != none {
		t.Errorf("to transparent = %v %v %v", pixel(img, 0, 0), pixel(img, 0, 1), pixel(img, 0, 2))
	}

	// Clipped: the colors come from the whole rectangle (rows -2..1 of 4).
	img = rect(t, `{"op":"rect","x":0,"y":-2,"w":1,"h":4,"color":["#000000","#ffffff"]}`)
	if pixel(img, 0, 0) != gray(170) || pixel(img, 0, 1) != gray(255) {
		t.Errorf("clipped gradient = %v %v", pixel(img, 0, 0), pixel(img, 0, 1))
	}

	// fill false: the outline pixels get the color of their position.
	img = rect(t, `{"op":"rect","x":0,"y":0,"w":3,"h":4,"color":["#000000","#ffffff"],"fill":false}`)
	checkPixels(t, img, func(x, y int) color.NRGBA {
		if x >= 3 || y >= 4 || x == 1 && (y == 1 || y == 2) {
			return none
		}
		return gray([]uint8{0, 85, 170, 255}[y])
	})
}

func TestGradientPaintFace(t *testing.T) {
	paint := func(t *testing.T, m *model.Model, op string) *image.NRGBA {
		t.Helper()
		return texOf(t, mustApply(t, m, "", op).Model, "t1")
	}
	// A block whose north face is the 4x4 square at (0,0).
	square := func() *model.Model {
		m := blockModel()
		m.Cubes["c1"].Faces[model.North].UV = [4]float64{0, 0, 4, 4}
		return m
	}
	rows := []uint8{0, 85, 170, 255}

	img := paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#ffffff"]}`)
	checkPixels(t, img, func(x, y int) color.NRGBA {
		if x >= 4 || y >= 4 {
			return none
		}
		return gray(rows[y])
	})

	// A UV flipped vertically: the first color is still at the face's top.
	m := square()
	m.Cubes["c1"].Faces[model.North].UV = [4]float64{0, 4, 4, 0}
	img = paint(t, m, `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#ffffff"]}`)
	if pixel(img, 0, 3) != gray(0) || pixel(img, 0, 0) != gray(255) {
		t.Error("a gradient on a flipped UV does not start at the face's top")
	}

	// A UV rotated by 90: the face's top is the image's right column.
	m = square()
	m.Cubes["c1"].Faces[model.North].Rotation = 90
	img = paint(t, m, `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#ffffff"]}`)
	top := pixel(img, 0, 0)
	if top != pixel(img, 0, 3) || top == pixel(img, 3, 0) {
		t.Errorf("a gradient on a rotated UV runs along the wrong image axis: %v %v %v", pixel(img, 0, 0), pixel(img, 0, 3), pixel(img, 3, 0))
	}

	// angle 90 runs along the face's right.
	img = paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#ffffff"],"angle":90}`)
	for x, v := range rows {
		if pixel(img, x, 0) != gray(v) || pixel(img, x, 3) != gray(v) {
			t.Errorf("angle 90 column %d = %v, want %v", x, pixel(img, x, 0), gray(v))
		}
	}

	// The up face counts from its own top edge (north).
	m = blockModel()
	m.Cubes["c1"].Faces[model.Up].UV = [4]float64{0, 0, 4, 4}
	img = paint(t, m, `{"op":"paint_face","cube":"c1","faces":["up"],"color":["#000000","#ffffff"]}`)
	if pixel(img, 0, 0) != gray(0) || pixel(img, 0, 3) != gray(255) {
		t.Error("a gradient on the up face does not start at its north edge")
	}

	// Shading is applied on top of the gradient, the border last.
	img = paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#808080"],"angle":90,"shading":"gradient"}`)
	if pixel(img, 3, 0) != adjust(gray(128), 0.12) || pixel(img, 3, 3) != adjust(gray(128), -0.12) {
		t.Errorf("shading on a gradient = %v %v", pixel(img, 3, 0), pixel(img, 3, 3))
	}
	img = paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":["#000000","#ffffff"],"border":"#ff0000"}`)
	if pixel(img, 0, 0) != red || pixel(img, 3, 3) != red || pixel(img, 1, 1) != gray(85) || pixel(img, 2, 2) != gray(170) {
		t.Errorf("border on a gradient = %v %v %v", pixel(img, 0, 0), pixel(img, 1, 1), pixel(img, 2, 2))
	}
}

func TestGradientErrors(t *testing.T) {
	m := blockModel()
	for _, c := range []struct{ op, fragment string }{
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":"#ff0000","angle":90}`, `"angle" needs a list of colors`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#ff0000"]}`, `lists 1 color`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":[]}`, `empty list`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#000","#111","#222","#333","#444","#555","#666","#777","#888","#999","#aaa","#bbb","#ccc","#ddd","#eee","#fff","#000"]}`, `lists 17 colors`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#ff0000",1]}`, `color[1] must be a string`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#ff0000","nope"]}`, `"color[1]": unknown color "nope"`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":["#ff0000","#0000ff"],"angle":"down"}`, `"angle" must be a number`},
		{`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":5}`, `"color" must be a string (one color), or a list`},
		{`{"op":"paint_face","cube":"c1","color":"#ff0000","angle":0}`, `"angle" needs a list of colors`},
		{`{"op":"line","x1":0,"y1":0,"x2":3,"y2":3,"color":["#ff0000","#0000ff"]}`, `lists of colors (gradients) work with rect and paint_face`},
		{`{"op":"flood_fill","x":0,"y":0,"color":["#ff0000","#0000ff"]}`, `must be one color string`},
	} {
		wantErr(t, applyErr(t, m, "", c.op), model.CodeInvalidOp, 0, c.fragment)
	}
	// The maximum, 16 colors, is fine.
	mustApply(t, m, "", `{"op":"rect","x":0,"y":0,"w":16,"h":16,"color":["#000","#111","#222","#333","#444","#555","#666","#777","#888","#999","#aaa","#bbb","#ccc","#ddd","#eee","#fff"]}`)
}
