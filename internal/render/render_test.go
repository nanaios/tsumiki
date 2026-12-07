package render

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
)

func f64(v float64) *float64 { return &v }

func fillRegion(img *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

func solidImage(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	fillRegion(img, 0, 0, w, h, c)
	return img
}

// addCube adds a visible cube with six enabled faces under parent.
func addCube(m *model.Model, id, parent string, from, size model.Vec3) *model.Cube {
	c := &model.Cube{ID: id, Name: id, From: from, Size: size, Visible: true}
	c.EnsureFaces()
	m.Cubes[id] = c
	m.Attach(id, parent, -1)
	return c
}

// addGroup adds a visible group under parent.
func addGroup(m *model.Model, id, parent string, origin, rot model.Vec3) *model.Group {
	g := &model.Group{ID: id, Name: id, Origin: origin, Rotation: rot, Visible: true}
	m.Groups[id] = g
	m.Attach(id, parent, -1)
	return g
}

var (
	white      = color.NRGBA{255, 255, 255, 255}
	faceColors = map[model.Dir]color.NRGBA{
		model.North: {220, 30, 30, 255},
		model.East:  {30, 200, 30, 255},
		model.South: {30, 30, 220, 255},
		model.West:  {220, 220, 30, 255},
		model.Up:    {30, 220, 220, 255},
		model.Down:  {220, 30, 220, 255},
	}
	faceRects = map[model.Dir][4]float64{
		model.North: {0, 0, 4, 4}, model.East: {4, 0, 8, 4}, model.South: {8, 0, 12, 4},
		model.West: {12, 0, 16, 4}, model.Up: {0, 4, 4, 8}, model.Down: {4, 4, 8, 8},
	}
)

// dieModel returns a block model with one 8x8x8 cube centered on the
// origin. Each face shows its own color (4x4 texels) with a white top-left
// texel.
func dieModel() *model.Model {
	m := model.New("block/die", "die", model.KindBlock)
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for d, r := range faceRects {
		x, y := int(r[0]), int(r[1])
		fillRegion(img, x, y, x+4, y+4, faceColors[d])
		img.SetNRGBA(x, y, white)
	}
	m.Textures = []*model.Texture{{ID: "t1", Name: "die", Image: img}}
	c := addCube(m, "c1", "", model.Vec3{-4, -4, -4}, model.Vec3{8, 8, 8})
	for d, f := range c.Faces {
		f.UV = faceRects[d]
		f.Texture = "t1"
	}
	return m
}

// renderPNG renders through Render and decodes the PNG.
func renderPNG(t *testing.T, m *model.Model, o Options) *image.NRGBA {
	t.Helper()
	data, err := Render(m, o)
	if err != nil {
		t.Fatalf("Render(%+v): %v", o, err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	out := image.NewNRGBA(img.Bounds())
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			out.Set(x, y, img.At(x, y))
		}
	}
	return out
}

func renderImage(t *testing.T, m *model.Model, o Options) *image.NRGBA {
	t.Helper()
	img, err := RenderImage(m, o)
	if err != nil {
		t.Fatalf("RenderImage(%+v): %v", o, err)
	}
	return img
}

func nrgba(c rgb) color.NRGBA { return color.NRGBA{c.r, c.g, c.b, 255} }

func countColor(img *image.NRGBA, c rgb) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] == c.r && img.Pix[i+1] == c.g && img.Pix[i+2] == c.b {
			n++
		}
	}
	return n
}

func checkCorners(t *testing.T, name string, img *image.NRGBA, want rgb) {
	t.Helper()
	b := img.Bounds()
	for _, p := range []image.Point{{0, 0}, {b.Dx() - 1, 0}, {0, b.Dy() - 1}, {b.Dx() - 1, b.Dy() - 1}} {
		if got := img.NRGBAAt(p.X, p.Y); got != nrgba(want) {
			t.Errorf("%s: corner %v = %v, want %v", name, p, got, nrgba(want))
		}
	}
}

func TestPNGSize(t *testing.T) {
	m := dieModel()
	for _, tc := range []struct{ size, want int }{{0, DefaultSize}, {16, 16}, {100, 100}, {256, 256}, {MaxSize, MaxSize}} {
		for _, show := range []string{ShowModel, ShowTexture, ShowUV} {
			img := renderPNG(t, m, Options{Size: tc.size, Show: show})
			if b := img.Bounds(); b.Dx() != tc.want || b.Dy() != tc.want {
				t.Errorf("size %d show %s: got %v, want %dx%d", tc.size, show, b, tc.want, tc.want)
			}
		}
	}
}

// TestSheet checks the view sheet: each cell is the single view of its
// angles at the cell size (apart from the label), the lines between the
// cells, the labels, and the last view per model kind.
func TestSheet(t *testing.T) {
	entity := bigModel(12)
	for _, tc := range []struct {
		m    *model.Model
		last string
	}{{dieModel(), "top"}, {entity, "right"}} {
		views := SheetViews(tc.m.Kind)
		if len(views) != 4 || views[0].Name != "iso" || views[1].Name != "iso back" || views[2].Name != "front" || views[3].Name != tc.last {
			t.Fatalf("%s: views %+v", tc.m.Kind, views)
		}
		const size = 131 // odd: the last pixel column and row are line color
		cell := (size - sheetGap) / 2
		img := renderPNG(t, tc.m, Options{View: ViewSheet, Size: size, Highlight: []string{"c1"}})
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Fatalf("%s: sheet bounds %v", tc.m.Kind, b)
		}
		for i, v := range views {
			x0, y0 := (i%2)*(cell+sheetGap), (i/2)*(cell+sheetGap)
			one := renderPNG(t, tc.m, Options{Yaw: f64(v.Yaw), Pitch: f64(v.Pitch), Size: cell, Highlight: []string{"c1"}})
			diff, label := 0, 0
			for y := 0; y < cell; y++ {
				for x := 0; x < cell; x++ {
					got := img.NRGBAAt(x0+x, y0+y)
					if y < 20 && x < 70 {
						if got == nrgba(textColor) {
							label++
						}
						continue // the label
					}
					if got != one.NRGBAAt(x, y) {
						diff++
					}
				}
			}
			if diff > 0 || label == 0 {
				t.Errorf("%s cell %s: %d pixels differ from the single view, %d label pixels", tc.m.Kind, v.Name, diff, label)
			}
		}
		for k := 0; k < size; k++ {
			for _, p := range []image.Point{{cell, k}, {cell + 1, k}, {k, cell}, {k, cell + 1}, {size - 1, k}, {k, size - 1}} {
				if got := img.NRGBAAt(p.X, p.Y); got != nrgba(sheetLine) {
					t.Fatalf("%s: line pixel %v = %v", tc.m.Kind, p, got)
				}
			}
		}
	}
}

// TestNoShade checks that a cube with "shade": false is drawn without
// directional shading: every visible face shows the texture color.
func TestNoShade(t *testing.T) {
	col := color.NRGBA{200, 120, 40, 255}
	m := model.New("block/lamp", "lamp", model.KindBlock)
	m.Textures = []*model.Texture{{ID: "t1", Name: "lamp", Image: solidImage(16, 16, col)}}
	c := addCube(m, "c1", "", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16})
	for _, f := range c.Faces {
		f.UV = [4]float64{0, 0, 16, 16}
		f.Texture = "t1"
	}
	want := rgb{col.R, col.G, col.B}
	shaded := countColor(renderPNG(t, m, Options{Size: 64}), want)
	c.SetShade(false)
	flat := renderPNG(t, m, Options{Size: 64})
	unshaded := countColor(flat, want)
	cube := 64*64 - countColor(flat, bgColor)
	if unshaded != cube || shaded >= unshaded {
		t.Errorf("texture-colored pixels: shaded %d, unshaded %d of %d cube pixels", shaded, unshaded, cube)
	}
}

func TestFrontShowsTextureColor(t *testing.T) {
	m := model.New("block/solid", "solid", model.KindBlock)
	col := color.NRGBA{200, 120, 40, 255}
	m.Textures = []*model.Texture{{ID: "t1", Name: "solid", Image: solidImage(16, 16, col)}}
	c := addCube(m, "c1", "", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16})
	for _, f := range c.Faces {
		f.UV = [4]float64{0, 0, 16, 16}
		f.Texture = "t1"
	}
	img := renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(32, 32); got != col {
		t.Errorf("center = %v, want texture color %v", got, col)
	}
	checkCorners(t, "front", img, bgColor)
}

// TestAxisViews checks the camera conventions: each axis view shows the
// expected face, upright (its top-left texel at the top left).
func TestAxisViews(t *testing.T) {
	m := dieModel()
	want := map[string]model.Dir{
		"front": model.North, "back": model.South, "left": model.West,
		"right": model.East, "top": model.Up, "bottom": model.Down,
	}
	// 64 px: the 8 px cube spans pixels 14.7..49.3, 8.66 px per texel.
	for view, dir := range want {
		img := renderPNG(t, m, Options{View: view, Size: 64})
		if got := img.NRGBAAt(19, 19); got != white {
			t.Errorf("%s: top-left texel = %v, want white", view, got)
		}
		for _, p := range []image.Point{{45, 19}, {19, 45}, {45, 45}} {
			if got := img.NRGBAAt(p.X, p.Y); got != faceColors[dir] {
				t.Errorf("%s: pixel %v = %v, want %s color %v", view, p, got, dir, faceColors[dir])
			}
		}
		checkCorners(t, view, img, bgColor)
	}
}

func TestViewsDiffer(t *testing.T) {
	m := dieModel()
	imgs := map[string][]byte{}
	for _, v := range viewNames {
		imgs[v] = renderImage(t, m, Options{View: v, Size: 64}).Pix
	}
	for i, a := range viewNames {
		for _, b := range viewNames[i+1:] {
			if bytes.Equal(imgs[a], imgs[b]) {
				t.Errorf("views %s and %s render the same image", a, b)
			}
		}
	}
	// A box with distinct proportions differs between front and top in
	// show "model" too.
	box := model.New("block/box", "box", model.KindBlock)
	addCube(box, "c1", "", model.Vec3{0, 0, 0}, model.Vec3{16, 8, 4})
	front := renderImage(t, box, Options{View: "front", Show: ShowModel, Size: 64})
	top := renderImage(t, box, Options{View: "top", Show: ShowModel, Size: 64})
	if bytes.Equal(front.Pix, top.Pix) {
		t.Error("box: top equals front")
	}
}

func TestYawPitchOverride(t *testing.T) {
	m := dieModel()
	same := func(a, b Options) bool {
		return bytes.Equal(renderImage(t, m, a).Pix, renderImage(t, m, b).Pix)
	}
	cases := []struct {
		a, b Options
		want bool
	}{
		{Options{View: "front", Yaw: f64(90)}, Options{View: "right"}, true},
		{Options{Yaw: f64(45), Pitch: f64(30)}, Options{View: "iso"}, true},
		{Options{Yaw: f64(180), Pitch: f64(90)}, Options{View: "top"}, true},
		{Options{Yaw: f64(180), Pitch: f64(-90)}, Options{View: "bottom"}, true},
		{Options{View: "back", Pitch: f64(0)}, Options{View: "front"}, true},
		{Options{Yaw: f64(-90)}, Options{View: "left"}, true},
		{Options{Yaw: f64(90)}, Options{View: "front"}, false},
		{Options{Yaw: f64(30), Pitch: f64(-20)}, Options{View: "iso"}, false},
	}
	for _, c := range cases {
		if got := same(c.a, c.b); got != c.want {
			t.Errorf("%+v vs %+v: same = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestShowModelColorsAndOutlines(t *testing.T) {
	m := dieModel()
	m.Textures = nil // default show is then "model"
	img := renderPNG(t, m, Options{View: "front", Size: 64})
	if got, want := img.NRGBAAt(32, 32), nrgba(partColor(0)); got != want {
		t.Errorf("center = %v, want part color %v", got, want)
	}
	// Pixel 15 is the first covered pixel of row 32: a dark outline.
	if got, want := img.NRGBAAt(15, 32), nrgba(partColor(0).scale(0.4)); got != want {
		t.Errorf("outline = %v, want %v", got, want)
	}
	if got := img.NRGBAAt(14, 32); got != nrgba(bgColor) {
		t.Errorf("left of the cube = %v, want background", got)
	}
	// Distinct top-level parts get distinct colors.
	addCube(m, "c2", "", model.Vec3{-4, -4, 4}, model.Vec3{8, 8, 8})
	addGroup(m, "g1", "", model.Vec3{}, model.Vec3{})
	addCube(m, "c3", "g1", model.Vec3{4, -4, -4}, model.Vec3{4, 4, 4})
	img = renderPNG(t, m, Options{View: "back", Size: 128, Show: ShowModel})
	if countColor(img, partColor(1)) == 0 {
		t.Error("second part color missing")
	}
	img = renderPNG(t, m, Options{View: "right", Size: 128, Show: ShowModel})
	if countColor(img, partColor(2)) == 0 {
		t.Error("group part color missing")
	}
}

func TestUntexturedFacesAreGray(t *testing.T) {
	m := dieModel()
	for _, f := range m.Cubes["c1"].Faces {
		f.Texture = ""
	}
	img := renderPNG(t, m, Options{View: "front", Size: 64, Show: ShowTexture})
	if got := img.NRGBAAt(32, 32); got != nrgba(plainColor) {
		t.Errorf("center = %v, want neutral gray %v", got, nrgba(plainColor))
	}
}

func TestEntityUsesFirstTexture(t *testing.T) {
	m := model.New("entity/e", "e", model.KindEntity)
	green, red := color.NRGBA{40, 180, 60, 255}, color.NRGBA{200, 0, 0, 255}
	m.Textures = []*model.Texture{
		{ID: "t1", Name: "skin", Image: solidImage(64, 64, green)},
		{ID: "t2", Name: "other", Image: solidImage(64, 64, red)},
	}
	c := addCube(m, "c1", "", model.Vec3{-4, -4, -4}, model.Vec3{8, 8, 8})
	m.SyncBoxUV(c)
	for _, f := range c.Faces {
		f.Texture = "t2" // ignored: entity models are single-texture
	}
	img := renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(32, 32); got != green {
		t.Errorf("center = %v, want first texture %v", got, green)
	}
}

func TestRotation(t *testing.T) {
	m := dieModel()
	// Turning 90 degrees around Y brings the east face to the north.
	addGroup(m, "g1", "", model.Vec3{}, model.Vec3{0, 90, 0})
	m.Detach("c1")
	m.Attach("c1", "g1", -1)
	img := renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(45, 45); got != faceColors[model.East] {
		t.Errorf("front of rotated cube = %v, want east color", got)
	}
	if got := img.NRGBAAt(19, 19); got != white {
		t.Errorf("top-left texel = %v, want white", got)
	}
}

func TestCullingDisabledAndTransparent(t *testing.T) {
	m := dieModel()
	m.Cubes["c1"].Faces[model.South].Enabled = false
	img := renderPNG(t, m, Options{View: "back", Size: 64})
	// Through the missing south face only back faces would show.
	if got := img.NRGBAAt(32, 32); got != nrgba(bgColor) {
		t.Errorf("back view without south face: center = %v, want background", got)
	}
	img = renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(45, 45); got != faceColors[model.North] {
		t.Errorf("front view: %v, want north color", got)
	}

	// Transparent texels are skipped: the inside is culled, so the pixel
	// shows the ghost background; a cube behind shows through.
	m = dieModel()
	fillRegion(m.Textures[0].Image, 0, 0, 4, 4, color.NRGBA{255, 0, 0, 100})
	img = renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(32, 32); got != nrgba(ghostColor) {
		t.Errorf("transparent face: center = %v, want ghost %v", got, nrgba(ghostColor))
	}
	behind := addCube(m, "c2", "", model.Vec3{-4, -4, 8}, model.Vec3{8, 8, 8})
	for d, f := range behind.Faces {
		f.UV, f.Texture = faceRects[d], "t1"
	}
	behind.Faces[model.North].UV = faceRects[model.East]
	img = renderPNG(t, m, Options{View: "front", Size: 64})
	if got := img.NRGBAAt(32, 32); got != faceColors[model.East] {
		t.Errorf("cube behind a transparent face: center = %v, want %v", got, faceColors[model.East])
	}
}

func TestHighlight(t *testing.T) {
	m := model.New("entity/hl", "hl", model.KindEntity)
	addCube(m, "c1", "", model.Vec3{-8, 0, -4}, model.Vec3{8, 8, 8})
	addGroup(m, "g1", "", model.Vec3{}, model.Vec3{})
	addCube(m, "c2", "g1", model.Vec3{0, 0, -4}, model.Vec3{8, 8, 8})
	o := Options{View: "front", Size: 128}
	base := renderImage(t, m, o)
	o.Highlight = []string{"c2"}
	hl := renderImage(t, m, o)
	if bytes.Equal(base.Pix, hl.Pix) {
		t.Fatal("highlight changed nothing")
	}
	// c2 (+X) is on the left in the front view; its inside is tinted.
	if got, want := hl.NRGBAAt(40, 64), nrgba(mix(partColor(1), hlTint, 0.5)); got != want {
		t.Errorf("tinted pixel = %v, want %v", got, want)
	}
	if got := hl.NRGBAAt(90, 64); got != base.NRGBAAt(90, 64) {
		t.Errorf("c1 changed: %v vs %v", got, base.NRGBAAt(90, 64))
	}
	if countColor(hl, hlLine) == 0 {
		t.Error("no highlight outline")
	}
	o.Highlight = []string{"g1"}
	if !bytes.Equal(renderImage(t, m, o).Pix, hl.Pix) {
		t.Error("highlighting the group differs from highlighting its only cube")
	}
	// A cube hidden behind c1 still gets its outline.
	addCube(m, "c3", "", model.Vec3{-6, 2, 8}, model.Vec3{4, 4, 4})
	o.Highlight = nil
	base = renderImage(t, m, o)
	o.Highlight = []string{"c3"}
	if countColor(renderImage(t, m, o), hlLine) == 0 || countColor(base, hlLine) != 0 {
		t.Error("occluded highlight not outlined")
	}
}

func TestUVSheet(t *testing.T) {
	m := model.New("entity/uv", "uv", model.KindEntity)
	m.TexW, m.TexH = 64, 32
	red := color.NRGBA{200, 0, 0, 255}
	img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	fillRegion(img, 8, 8, 16, 16, red) // north face of c1
	m.Textures = []*model.Texture{{ID: "t1", Name: "uv", Image: img}}
	c := addCube(m, "c1", "", model.Vec3{0, 0, 0}, model.Vec3{8, 8, 8})
	m.SyncBoxUV(c)

	// 128 px, margin 4: 1.875 px per UV unit, UV (0,0) at pixel (4,34).
	out := renderPNG(t, m, Options{Show: ShowUV, Size: 128})
	if got := out.NRGBAAt(26, 56); got != red {
		t.Errorf("inside the north rectangle = %v, want texture %v", got, red)
	}
	if got, want := out.NRGBAAt(19, 56), nrgba(lighten(partColor(0), 0.3)); got != want {
		t.Errorf("north rectangle outline = %v, want %v", got, want)
	}
	if got := out.NRGBAAt(79, 41); got != nrgba(checkLight) && got != nrgba(checkDark) {
		t.Errorf("transparent texel = %v, want checkerboard", got)
	}
	for _, p := range []image.Point{{64, 10}, {64, 120}, {65, 10}} {
		if got := out.NRGBAAt(p.X, p.Y); got != nrgba(bgColor) && got != nrgba(hatchColor) {
			t.Errorf("outside the UV space %v = %v, want hatching", p, got)
		}
	}
	if countColor(out, hatchColor) == 0 {
		t.Error("no hatching outside the UV space")
	}
	label := 0
	for y := 34; y < 52; y++ {
		for x := 4; x < 24; x++ {
			if out.NRGBAAt(x, y) == nrgba(textColor) {
				label++
			}
		}
	}
	if label == 0 {
		t.Error("no cube label at the footprint corner")
	}

	hl := renderPNG(t, m, Options{Show: ShowUV, Size: 128, Highlight: []string{"c1"}})
	if got, want := hl.NRGBAAt(26, 56), nrgba(mix(rgb{200, 0, 0}, hlTint, 0.45)); got != want {
		t.Errorf("highlighted rectangle = %v, want %v", got, want)
	}
	if got := hl.NRGBAAt(19, 56); got != nrgba(hlLine) {
		t.Errorf("highlighted outline = %v, want %v", got, nrgba(hlLine))
	}

	// A rectangle outside the UV space widens the sheet.
	c2 := addCube(m, "c2", "", model.Vec3{0, 0, 0}, model.Vec3{4, 4, 4})
	c2.UVOffset = [2]float64{56, 0}
	m.SyncBoxUV(c2)
	wide := renderImage(t, m, Options{Show: ShowUV, Size: 128})
	if bytes.Equal(wide.Pix, out.Pix) {
		t.Error("rectangle outside the UV space changed nothing")
	}
}

func TestUVPerFaceTextures(t *testing.T) {
	m := model.New("block/two", "two", model.KindBlock)
	m.Textures = []*model.Texture{
		{ID: "t1", Name: "one", Image: solidImage(16, 16, color.NRGBA{0, 0, 200, 255})},
		{ID: "t2", Name: "two", Image: solidImage(16, 16, color.NRGBA{0, 200, 0, 255})},
	}
	c := addCube(m, "c1", "", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16})
	for d, f := range c.Faces {
		f.UV, f.Texture = [4]float64{8, 8, 16, 16}, "t1"
		if d == model.North {
			f.UV, f.Texture = [4]float64{0, 0, 8, 8}, "t2"
		}
	}
	// 64 px, margin 2: 3.75 px per unit from pixel 2.
	outline := nrgba(lighten(partColor(0), 0.3))
	for _, tc := range []struct {
		texture string
		at      image.Point // left edge of the rectangle using it
		other   image.Point // left edge of the other rectangle
	}{
		{"", image.Point{32, 50}, image.Point{2, 15}},
		{"t2", image.Point{2, 15}, image.Point{32, 50}},
		{"two", image.Point{2, 15}, image.Point{32, 50}},
	} {
		img := renderPNG(t, m, Options{Show: ShowUV, Size: 64, Texture: tc.texture})
		if got := img.NRGBAAt(tc.at.X, tc.at.Y); got != outline {
			t.Errorf("texture %q: %v = %v, want outline", tc.texture, tc.at, got)
		}
		if got := img.NRGBAAt(tc.other.X, tc.other.Y); got == outline {
			t.Errorf("texture %q: rectangle of the other texture outlined", tc.texture)
		}
	}
}

func TestUVLabels(t *testing.T) {
	texts := func(m *model.Model) string {
		cubes, rects := uvRects(m, m.DefaultTexture())
		var out []string
		for _, a := range labelAnchors(m, cubes, rects) {
			out = append(out, fmt.Sprintf("%s@%g,%g", a.text, a.r[0], a.r[1]))
		}
		return strings.Join(out, " ")
	}
	// Per-face: one label per distinct rectangle, with the faces when a
	// cube uses several rectangles.
	m := dieModel()
	c2 := addCube(m, "c2", "", model.Vec3{}, model.Vec3{1, 1, 1})
	for _, f := range c2.Faces {
		f.UV, f.Texture = [4]float64{0, 8, 8, 16}, "t1"
	}
	c2.Faces[model.Down].Enabled = false
	want := "c1 n@0,0 c1 e@4,0 c1 s@8,0 c1 w@12,0 c1 u@0,4 c1 d@4,4 c2@0,8"
	if got := texts(m); got != want {
		t.Errorf("per-face labels:\n got %s\nwant %s", got, want)
	}
	c2.Faces[model.Up].UV = [4]float64{8, 8, 16, 16}
	if got, want := texts(m), "c2 nesw@0,8 c2 u@8,8"; !strings.HasSuffix(got, want) {
		t.Errorf("per-face labels: got %s, want suffix %s", got, want)
	}
	// Box UV: one label per cube at the top left of its footprint.
	e := model.New("entity/e", "e", model.KindEntity)
	e.Textures = []*model.Texture{{ID: "t1", Name: "e", Image: solidImage(64, 64, white)}}
	for i, uv := range [][2]float64{{0, 0}, {32, 16}} {
		c := addCube(e, fmt.Sprintf("c%d", i+1), "", model.Vec3{}, model.Vec3{8, 4, 6})
		c.UVOffset, c.Mirror = uv, i == 1
		e.SyncBoxUV(c)
	}
	if got, want := texts(e), "c1@0,0 c2@32,16"; got != want {
		t.Errorf("box labels: got %s, want %s", got, want)
	}
}

func TestEmptyAndHidden(t *testing.T) {
	notes := func(name string, m *model.Model, o Options) {
		t.Helper()
		img := renderPNG(t, m, o)
		if o.Show != ShowUV {
			checkCorners(t, name, img, bgColor)
		}
		if countColor(img, textColor) < 20 {
			t.Errorf("%s: no note", name)
		}
	}
	empty := model.New("block/e", "e", model.KindBlock)
	notes("empty", empty, Options{Size: 128})
	notes("empty uv", empty, Options{Size: 128, Show: ShowUV})

	m := dieModel()
	m.Cubes["c1"].Visible = false
	notes("hidden cube", m, Options{Size: 128})

	m = dieModel()
	addGroup(m, "g1", "", model.Vec3{}, model.Vec3{})
	m.Detach("c1")
	m.Attach("c1", "g1", -1)
	m.Groups["g1"].Visible = false
	notes("hidden group", m, Options{Size: 128})
	// Hidden cubes still show on the texture sheet.
	uv := renderPNG(t, m, Options{Size: 128, Show: ShowUV})
	if countColor(uv, lighten(partColor(0), 0.3)) == 0 {
		t.Error("hidden cube missing on the UV sheet")
	}
}

func TestInvalidOptions(t *testing.T) {
	m := dieModel()
	cases := []struct {
		o        Options
		code     string
		contains string
	}{
		{Options{View: "frnt"}, model.CodeInvalidOp, "front, back, left, right, top, bottom, iso"},
		{Options{Show: "wire"}, model.CodeInvalidOp, "model, texture or uv"},
		{Options{Size: 8}, model.CodeInvalidOp, "16..768"},
		{Options{Size: 800}, model.CodeInvalidOp, "16..768"},
		{Options{View: ViewSheet, Size: 40}, model.CodeInvalidOp, "too small for the sheet (64..768)"},
		{Options{Size: -1}, model.CodeInvalidOp, "size"},
		{Options{Yaw: f64(math.NaN())}, model.CodeInvalidOp, "yaw"},
		{Options{Yaw: f64(math.Inf(1))}, model.CodeInvalidOp, "yaw"},
		{Options{Pitch: f64(91)}, model.CodeInvalidOp, "-90..90"},
		{Options{Highlight: []string{"c1", "c99"}}, model.CodeNotFound, `"c99"`},
		{Options{Texture: "t9"}, model.CodeNotFound, "t1 die"},
	}
	for _, c := range cases {
		_, err := Render(m, c.o)
		var me *model.Error
		if !errors.As(err, &me) {
			t.Errorf("%+v: error %v is not a *model.Error", c.o, err)
			continue
		}
		if me.Code != c.code || !strings.Contains(me.Message, c.contains) {
			t.Errorf("%+v: got %s %q, want %s containing %q", c.o, me.Code, me.Message, c.code, c.contains)
		}
	}
	if _, err := Render(nil, Options{}); err == nil {
		t.Error("nil model: no error")
	}
}

func TestNormalize(t *testing.T) {
	m := dieModel()
	o, err := Normalize(m, Options{})
	if err != nil || o.Size != DefaultSize || o.View != "iso" || o.Show != ShowTexture || o.Yaw != nil || o.Pitch != nil {
		t.Errorf("defaults: %+v, %v", o, err)
	}
	if o, err := Normalize(m, Options{View: ViewSheet}); err != nil || o.Size != DefaultSheetSize || o.View != ViewSheet {
		t.Errorf("sheet defaults: %+v, %v", o, err)
	}
	if o, err := Normalize(m, Options{View: ViewSheet, Show: ShowUV}); err != nil || o.Size != DefaultSize {
		t.Errorf("sheet with show uv: %+v, %v", o, err)
	}
	pitch := 20.0
	if o, err := Normalize(m, Options{View: ViewSheet, Pitch: &pitch, Size: 40}); err != nil || o.View != "" || o.Size != 40 {
		t.Errorf("sheet with explicit angles: %+v, %v", o, err)
	}
	yaw := 30.0
	o, err = Normalize(m, Options{View: "top", Yaw: &yaw, Size: 64})
	if err != nil || o.View != "" || o.Yaw == nil || *o.Yaw != 30 || o.Pitch == nil || *o.Pitch != 0 || o.Yaw == &yaw {
		t.Errorf("explicit angles: %+v, %v", o, err)
	}
	m.Textures = nil
	if o, _ := Normalize(m, Options{}); o.Show != ShowModel {
		t.Errorf("show without texture = %q, want model", o.Show)
	}
}

func TestCamera(t *testing.T) {
	m := dieModel()
	yaw, pitch := 30.0, -10.0
	for _, tc := range []struct {
		name       string
		kind       model.Kind
		o          Options
		yaw, pitch float64
		ok         bool
	}{
		{"default iso", model.KindBlock, Options{}, 45, 30, true},
		{"top", model.KindBlock, Options{View: "top"}, 180, 90, true},
		{"bottom", model.KindItem, Options{View: "bottom"}, 180, -90, true},
		{"left", model.KindEntity, Options{View: "left"}, -90, 0, true},
		{"sheet: its first view", model.KindEntity, Options{View: ViewSheet}, 45, 30, true},
		{"explicit angles win over the view", model.KindBlock, Options{View: "front", Yaw: &yaw, Pitch: &pitch}, 30, -10, true},
		{"only a yaw", model.KindBlock, Options{Yaw: &yaw}, 30, 0, true},
		{"uv has no camera", model.KindBlock, Options{View: "front", Show: ShowUV}, 0, 0, false},
	} {
		n, err := Normalize(m, tc.o)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		y, p, ok := Camera(tc.kind, n)
		if y != tc.yaw || p != tc.pitch || ok != tc.ok {
			t.Errorf("%s: Camera = %v, %v, %v; want %v, %v, %v", tc.name, y, p, ok, tc.yaw, tc.pitch, tc.ok)
		}
	}
}

func TestDeterministicAndConcurrent(t *testing.T) {
	m := bigModel(40)
	first, err := Render(m, Options{Highlight: []string{"g1"}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, show := range []string{ShowModel, ShowTexture, ShowUV, ShowTexture} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := Render(m, Options{Show: show, Highlight: []string{"g1"}})
			if err != nil {
				t.Error(err)
			} else if show == ShowTexture && !bytes.Equal(data, first) {
				t.Error("render is not deterministic")
			}
		}()
	}
	wg.Wait()
}

func TestOddInput(t *testing.T) {
	m := dieModel()
	c := m.Cubes["c1"]
	c.Faces[model.North].UV = [4]float64{-100, 1e300, math.NaN(), 5}
	c.Faces[model.East].UV = [4]float64{60, 60, 90, 90} // outside the texture
	c.Faces[model.Up].Rotation = 270
	bad := addCube(m, "c2", "", model.Vec3{math.NaN(), 0, 0}, model.Vec3{1, 1, 1})
	bad.Faces[model.South].UV = [4]float64{math.Inf(-1), 0, math.Inf(1), 4}
	addCube(m, "c3", "", model.Vec3{1e6, 0, 0}, model.Vec3{0, 0, 0})
	m.TexW, m.TexH = 0, 0
	for _, show := range []string{ShowModel, ShowTexture, ShowUV} {
		for _, v := range viewNames {
			if _, err := Render(m, Options{View: v, Show: show, Size: MinSheetSize}); err != nil {
				t.Errorf("%s %s: %v", v, show, err)
			}
		}
	}
}

// bigModel returns an entity model with n cubes in 25 rotated groups and a
// patterned 64x64 texture.
func bigModel(n int) *model.Model {
	m := model.New("entity/big", "big", model.KindEntity)
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := uint8(255)
			if (x*7+y*13)%11 == 0 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 4), uint8(y * 4), uint8((x ^ y) * 4), a})
		}
	}
	m.Textures = []*model.Texture{{ID: "t1", Name: "big", Image: img}}
	groups := 25
	for i := 0; i < n; i++ {
		g := fmt.Sprintf("g%d", i%groups+1)
		if m.Groups[g] == nil {
			k := float64(i % groups)
			addGroup(m, g, "", model.Vec3{k * 2, 8, 0}, model.Vec3{k * 3, k * 5, 0})
		}
		fi := float64(i)
		c := addCube(m, fmt.Sprintf("c%d", i+1), g,
			model.Vec3{math.Mod(fi*3, 40) - 20, math.Mod(fi*5, 30), math.Mod(fi*7, 24) - 12},
			model.Vec3{2 + math.Mod(fi, 5), 2 + math.Mod(fi, 3), 2 + math.Mod(fi, 4)})
		c.UVOffset = [2]float64{math.Mod(fi*9, 48), math.Mod(fi*5, 48)}
		m.SyncBoxUV(c)
	}
	return m
}

func TestBigModelSpeed(t *testing.T) {
	m := bigModel(500)
	for _, show := range []string{ShowTexture, ShowModel, ShowUV} {
		start := time.Now()
		if _, err := Render(m, Options{Show: show, Size: MaxSize, Highlight: []string{"g3"}}); err != nil {
			t.Fatal(err)
		}
		t.Logf("500 cubes, %s, %d px: %v", show, MaxSize, time.Since(start))
	}
}

func benchmarkRender(b *testing.B, o Options) {
	m := bigModel(500)
	o.Size = MaxSize
	for b.Loop() {
		if _, err := Render(m, o); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRender500Texture(b *testing.B) { benchmarkRender(b, Options{Show: ShowTexture}) }
func BenchmarkRender500Model(b *testing.B) {
	benchmarkRender(b, Options{Show: ShowModel, Highlight: []string{"g1"}})
}
func BenchmarkRender500UV(b *testing.B) { benchmarkRender(b, Options{Show: ShowUV}) }
