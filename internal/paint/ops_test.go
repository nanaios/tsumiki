package paint

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// Tests of each texture operation (doc/contract.md section 4).

var (
	red   = hex("#ff0000")
	green = hex("#00ff00")
	blue  = hex("#0000ff")
	none  = color.NRGBA{}
)

// lines joins result lines for comparisons.
func lines(r *Result) string { return strings.Join(r.Lines, "\n") }

// wantLines compares the result lines with want.
func wantLines(t *testing.T, r *Result, want ...string) {
	t.Helper()
	if got := lines(r); got != strings.Join(want, "\n") {
		t.Errorf("lines =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// pixelsOf returns the pixels of img that have color c, row by row.
func pixelsOf(img *image.NRGBA, c color.NRGBA) [][2]int {
	var out [][2]int
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			if pixel(img, x, y) == c {
				out = append(out, [2]int{x, y})
			}
		}
	}
	return out
}

// --- create ------------------------------------------------------------------

func TestCreate(t *testing.T) {
	m := entityModel()
	r := mustApply(t, m, "", `{"op":"create","name":"overlay","as":"$o"}`)
	wantLines(t, r,
		"+ t2 overlay 64x64 at assets/test/textures/entity/overlay.png",
		"! op 0 create: entity models show only their first texture (t1 test); t2 is not shown on the model")
	tx := r.Model.Texture("t2")
	if tx == nil || tx.Name != "overlay" || tx.Image.Bounds() != image.Rect(0, 0, 64, 64) || tx.UUID == "" {
		t.Fatalf("created texture = %+v", tx)
	}
	if len(pixelsOf(tx.Image, none)) != 64*64 {
		t.Error("a new texture is not transparent")
	}
	if r.Aliases["$o"] != "t2" || len(r.Replaced) != 1 || r.Replaced[0] != "t2" || len(r.Changed) != 0 {
		t.Errorf("aliases %v replaced %v changed %v", r.Aliases, r.Replaced, r.Changed)
	}
	if len(m.Textures) != 1 {
		t.Error("the input model got the texture")
	}

	// Size, fill and path; a later op of the batch uses the alias.
	r = mustApply(t, m, "",
		`{"op":"create","name":"eyes","width":8,"height":4,"fill":"#102030","path":"assets\\custom\\eyes.png","as":"$e"}`,
		`{"op":"rect","texture":"$e","x":0,"y":0,"w":1,"h":1,"color":"#ff0000"}`)
	tx = r.Model.Texture("t2")
	if tx.Path != "assets/custom/eyes.png" || tx.Image.Bounds().Dx() != 8 || tx.Image.Bounds().Dy() != 4 {
		t.Errorf("created %s %v", tx.Path, tx.Image.Bounds())
	}
	if pixel(tx.Image, 0, 0) != red || pixel(tx.Image, 7, 3) != hex("#102030") {
		t.Error("fill or the rect on the alias is wrong")
	}
}

func TestCreatePerFaceAssignsFaces(t *testing.T) {
	m := blockModel()
	m.Textures = nil
	c := m.Cubes["c1"]
	for _, d := range model.AllDirs {
		c.Faces[d].Texture = ""
	}
	c.Faces[model.Down].Enabled = false
	c2 := &model.Cube{ID: "c2", UUID: "uc2", Name: "slab", Size: model.Vec3{16, 8, 16}, Visible: true}
	c2.EnsureFaces()
	c2.Faces[model.Up].Texture = "t9" // keeps its (dangling) texture
	m.Cubes["c2"] = c2
	m.Root = append(m.Root, "c2")
	m.TexW, m.TexH = 16, 16

	r := mustApply(t, m, "", `{"op":"create","name":"stone"}`)
	wantLines(t, r,
		"+ t1 stone 16x16 at assets/test/textures/block/stone.png",
		"~ 10 faces (2 cubes) without a texture now use t1")
	got := r.Model.Cubes
	if got["c1"].Faces[model.North].Texture != "t1" || got["c1"].Faces[model.Down].Texture != "" ||
		got["c2"].Faces[model.Up].Texture != "t9" || got["c2"].Faces[model.East].Texture != "t1" {
		t.Error("face textures after create are wrong")
	}
	if m.Cubes["c1"].Faces[model.North].Texture != "" {
		t.Error("the input model's faces changed")
	}
}

func TestCreateErrors(t *testing.T) {
	m := blockModel() // t1 "stone" at src/main/resources/assets/test/textures/stone.png
	cases := []struct {
		name, op, code, fragment string
	}{
		{"uppercase name", `{"op":"create","name":"Stone"}`, model.CodeInvalidOp, "Stone"},
		{"missing name", `{"op":"create"}`, model.CodeInvalidOp, `missing "name"`},
		{"zero width", `{"op":"create","name":"a","width":0}`, model.CodeInvalidOp, `"width" must be between 1 and 4096`},
		{"too high", `{"op":"create","name":"a","height":4097}`, model.CodeInvalidOp, `"height" must be between 1 and 4096`},
		{"bad fill", `{"op":"create","name":"a","fill":"#12"}`, model.CodeInvalidOp, `"fill"`},
		{"absolute path", `{"op":"create","name":"a","path":"/tmp/a.png"}`, model.CodeOutOfWorkspace, "relative to the workspace"},
		{"drive path", `{"op":"create","name":"a","path":"C:\\a.png"}`, model.CodeOutOfWorkspace, "relative to the workspace"},
		{"escaping path", `{"op":"create","name":"a","path":"x/../../a.png"}`, model.CodeOutOfWorkspace, "leaves the workspace"},
		{"not png", `{"op":"create","name":"a","path":"a.jpg"}`, model.CodeInvalidOp, "must name a .png file"},
		{"path in use", `{"op":"create","name":"a","path":"SRC/main/resources/assets/test/textures/STONE.png"}`, model.CodeInvalidOp, "t1 stone already uses"},
		{"bad alias", `{"op":"create","name":"a","as":"a"}`, model.CodeInvalidOp, `"as" must look like "$name"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantErr(t, applyErr(t, m, "", c.op), c.code, 0, c.fragment)
		})
	}
	e := applyErr(t, m, "", `{"op":"create","name":"a","as":"$x"}`, `{"op":"create","name":"b","as":"$x"}`)
	wantErr(t, e, model.CodeInvalidOp, 1, "alias $x is already defined in this call (it is t2)")
	e = applyErr(t, m, "", `{"op":"create","name":"a"}`, `{"op":"create","name":"a"}`)
	wantErr(t, e, model.CodeInvalidOp, 1, "t2 a already uses assets/test/textures/block/a.png")

	_, err := Apply(m, "", rawOps(`{"op":"create","name":"old"}`), testEnv("assets/test/textures/block/old.png"))
	if code := model.CodeOf(err); code != model.CodeInvalidOp || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("existing file: %v", err)
	}
}

// --- resize -------------------------------------------------------------------

func TestResizeCanvas(t *testing.T) {
	m := blockModel() // t1 16x16 = texture space
	fillImage(m.Textures[0].Image, 5)
	orig := m.Textures[0].Image
	r := mustApply(t, m, "", `{"op":"resize","width":32,"height":8}`)
	wantLines(t, r, "~ t1 stone resized 16x16 -> 32x8 (canvas), texture space 16x16 -> 32x8")
	img := texOf(t, r.Model, "t1")
	checkPixels(t, img, func(x, y int) color.NRGBA {
		if x < 16 {
			return pixel(orig, x, y) // kept at the top-left, cropped below row 8
		}
		return none // extended with transparent pixels
	})
	if r.Model.TexW != 32 || r.Model.TexH != 8 || m.TexW != 16 {
		t.Errorf("texture space %dx%d (input %d)", r.Model.TexW, r.Model.TexH, m.TexW)
	}
	if len(r.Replaced) != 1 || len(r.Changed) != 0 {
		t.Errorf("replaced %v changed %v", r.Replaced, r.Changed)
	}

	// texture_size false keeps the UV space; the same size changes nothing.
	r = mustApply(t, m, "", `{"op":"resize","width":32,"texture_size":false}`)
	wantLines(t, r, "~ t1 stone resized 16x16 -> 32x16 (canvas)")
	if r.Model.TexW != 16 {
		t.Error("texture_size false changed the texture space")
	}
	r = mustApply(t, m, "", `{"op":"resize","width":16,"height":16}`)
	wantLines(t, r, "~ t1 stone already 16x16")
	if len(r.Replaced) != 0 || r.Model.Textures[0].Image != orig {
		t.Error("a resize to the same size replaced the image")
	}
}

func TestResizeScale(t *testing.T) {
	m := blockModel()
	img := m.Textures[0].Image
	// Four 8x8 quadrants of different colors.
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			c := []color.NRGBA{red, green, blue, hex("#ffffff")}[x/8+2*(y/8)]
			put(img, x, y, c)
		}
	}
	r := mustApply(t, m, "", `{"op":"resize","width":4,"height":4,"mode":"scale"}`)
	wantLines(t, r, "~ t1 stone resized 16x16 -> 4x4 (scale)")
	small := texOf(t, r.Model, "t1")
	checkPixels(t, small, func(x, y int) color.NRGBA {
		return []color.NRGBA{red, green, blue, hex("#ffffff")}[x/2+2*(y/2)]
	})
	if r.Model.TexW != 16 {
		t.Error("scale mode changed the texture space by default")
	}

	// Scaling up repeats pixels; texture_size true moves the UV space too.
	r = mustApply(t, m, "", `{"op":"resize","width":32,"height":32,"mode":"scale","texture_size":true}`)
	big := texOf(t, r.Model, "t1")
	checkPixels(t, big, func(x, y int) color.NRGBA { return pixel(img, x/2, y/2) })
	if r.Model.TexW != 32 || r.Model.TexH != 32 {
		t.Errorf("texture space %dx%d", r.Model.TexW, r.Model.TexH)
	}
}

func TestResizeOthersAndErrors(t *testing.T) {
	m := blockModel()
	m.Textures = append(m.Textures, newTex("t2", "overlay", 16, 16))
	r := mustApply(t, m, "", `{"op":"resize","width":32,"height":32}`)
	wantLines(t, r,
		"~ t1 stone resized 16x16 -> 32x32 (canvas), texture space 16x16 -> 32x32",
		"! op 0 resize: t2 overlay stays 16x16 while the texture space is now 32x32 (its UVs are scaled to it)")

	wantErr(t, applyErr(t, m, "", `{"op":"resize"}`), model.CodeInvalidOp, 0, `give "width" and/or "height"`)
	wantErr(t, applyErr(t, m, "", `{"op":"resize","width":8,"mode":"crop"}`), model.CodeInvalidOp, 0, `"mode" must be "canvas"`)
	wantErr(t, applyErr(t, m, "", `{"op":"resize","width":5000}`), model.CodeInvalidOp, 0, "between 1 and 4096")
}

// --- palette ------------------------------------------------------------------

func TestPalette(t *testing.T) {
	m := blockModel()
	r := mustApply(t, m, "",
		`{"op":"palette","set":{"fur":"#8B5A2B","dark":"#5c3a1a80","ink":"fur"}}`,
		`{"op":"rect","x":0,"y":0,"w":2,"h":1,"color":"dark"}`)
	wantLines(t, r,
		"~ t1 palette: +fur=#8b5a2b +dark=#5c3a1a80 +ink=#8b5a2b",
		"t1: 1 op, 2 px changed in (0,0)-(1,0)")
	pal := r.Model.Textures[0].Palette
	if len(pal) != 3 || pal[0].Name != "fur" || pal[1] != (model.PaletteColor{Name: "dark", Color: "#5c3a1a80"}) || pal[2].Color != "#8b5a2b" {
		t.Errorf("palette = %+v", pal)
	}
	if pixel(texOf(t, r.Model, "t1"), 1, 0) != hex("#5c3a1a80") {
		t.Error("a palette name used as a color in the same batch was not resolved")
	}
	if len(m.Textures[0].Palette) != 0 {
		t.Error("the input palette changed")
	}

	m = r.Model
	r = mustApply(t, m, "", `{"op":"palette","set":{"fur":"#8b5a2b","dark":"#000"},"remove":["ink"]}`)
	wantLines(t, r, "~ t1 palette: -ink ~dark=#000000")
	r = mustApply(t, r.Model, "", `{"op":"palette","set":{"fur":"#8b5a2b"}}`)
	wantLines(t, r, "~ t1 palette unchanged")

	cases := []struct{ op, code, fragment string }{
		{`{"op":"palette"}`, model.CodeInvalidOp, `give "set"`},
		{`{"op":"palette","set":{"Fur":"#fff"}}`, model.CodeInvalidOp, `invalid palette name "Fur"`},
		{`{"op":"palette","set":{"1a":"#fff"}}`, model.CodeInvalidOp, `invalid palette name "1a"`},
		{`{"op":"palette","set":{"transparent":"#fff"}}`, model.CodeInvalidOp, "color keyword"},
		{fmt.Sprintf(`{"op":"palette","set":{"%s":"#fff"}}`, strings.Repeat("a", 33)), model.CodeInvalidOp, "1 to 32 characters"},
		{`{"op":"palette","set":{"a":3}}`, model.CodeInvalidOp, "set.a must be a color string"},
		{`{"op":"palette","set":{"a":"nope"}}`, model.CodeInvalidOp, "set.a:"},
		{`{"op":"palette","set":{"fur":"#fff"},"remove":["fur"]}`, model.CodeInvalidOp, `"fur" is both in "set" and in "remove"`},
		{`{"op":"palette","remove":["nope"]}`, model.CodeNotFound, `the palette of t1 has no "nope" (palette: fur, dark, ink)`},
	}
	for _, c := range cases {
		wantErr(t, applyErr(t, m, "", c.op), c.code, 0, c.fragment)
	}
	wantErr(t, applyErr(t, blockModel(), "", `{"op":"palette","remove":["x"]}`), model.CodeNotFound, 0, `t1 has no palette, so it has no "x"`)
}

// --- pixels -------------------------------------------------------------------

func TestPixelsPoints(t *testing.T) {
	m := blockModel()
	r := mustApply(t, m, "",
		`{"op":"palette","set":{"fur":"#00ff00"}}`,
		`{"op":"pixels","points":[[0,0,"#f00"],[1,0,"fur"],[0,0,"#0000ff"],[15,15,"transparent"],[16,0,"#fff"],[-1,3,"#fff"]]}`)
	img := texOf(t, r.Model, "t1")
	if pixel(img, 0, 0) != blue || pixel(img, 1, 0) != green {
		t.Error("points: later points win; palette names are colors")
	}
	wantLines(t, r,
		"~ t1 palette: +fur=#00ff00",
		"t1: 1 op, 2 px changed in (0,0)-(1,0)",
		"! op 1 pixels: 2 of 6 points are outside the 16x16 image of t1 (skipped)")

	cases := []struct{ op, fragment string }{
		{`{"op":"pixels"}`, `give "points"`},
		{`{"op":"pixels","points":[]}`, `"points" is empty`},
		{`{"op":"pixels","points":{"a":1}}`, `"points" must be an array`},
		{`{"op":"pixels","points":[[0,0]]}`, "points[0] must be [x, y, color]"},
		{`{"op":"pixels","points":[[0.5,0,"#fff"]]}`, "points[0]: x and y must be whole numbers"},
		{`{"op":"pixels","points":[[0,0,7]]}`, "points[0]: the color must be a string"},
		{`{"op":"pixels","points":[[0,0,"pink"]]}`, `points[0]: unknown color "pink"`},
		{`{"op":"pixels","points":[[0,0,"#fff"]],"x":0}`, `give either "points" or`},
	}
	for _, c := range cases {
		wantErr(t, applyErr(t, m, "", c.op), model.CodeInvalidOp, 0, c.fragment)
	}
}

func TestPixelsRows(t *testing.T) {
	m := blockModel()
	put(m.Textures[0].Image, 3, 1, blue)
	r := mustApply(t, m, "",
		`{"op":"pixels","x":2,"y":1,"rows":["ab.","_a"],"key":{"a":"#ff0000","b":"#00ff00","_":"transparent"}}`)
	img := texOf(t, r.Model, "t1")
	want := map[[2]int]color.NRGBA{{2, 1}: red, {3, 1}: green, {4, 1}: none, {2, 2}: none, {3, 2}: red}
	for p, c := range want {
		if got := pixel(img, p[0], p[1]); got != c {
			t.Errorf("pixel %v = %v, want %v", p, got, c)
		}
	}
	// "." left (4,1) as it was; (2,2) was transparent already, so 3 pixels changed.
	wantLines(t, r, "t1: 1 op, 3 px changed in (2,1)-(3,2)")

	// Two-character tokens, with and without spaces.
	for _, rows := range []string{`["aabb..","bbaa"]`, `["aa bb ..","bb aa"]`} {
		r = mustApply(t, blockModel(), "", fmt.Sprintf(`{"op":"pixels","x":0,"y":0,"rows":%s,"key":{"aa":"#f00","bb":"#00f"}}`, rows))
		img := texOf(t, r.Model, "t1")
		if pixel(img, 0, 0) != red || pixel(img, 1, 0) != blue || pixel(img, 2, 0) != none || pixel(img, 0, 1) != blue || pixel(img, 1, 1) != red {
			t.Errorf("rows %s drawn wrong", rows)
		}
	}

	cases := []struct{ op, fragment string }{
		{`{"op":"pixels","x":0,"y":0,"rows":["ab"],"key":{"a":"#fff"}}`, `rows[0] column 1: "b" is not in key (key: a)`},
		{`{"op":"pixels","x":0,"y":0,"rows":["a"],"key":{".":"#fff"}}`, `"." is reserved`},
		{`{"op":"pixels","x":0,"y":0,"rows":["aab"],"key":{"a":"#fff","bb":"#000"}}`, "different lengths"},
		{`{"op":"pixels","x":0,"y":0,"rows":["aab"],"key":{"aa":"#fff"}}`, "not a multiple of the key token length 2"},
		{`{"op":"pixels","x":0,"y":0,"rows":["a"]}`, `missing "key"`},
		{`{"op":"pixels","x":0,"y":0,"key":{"a":"#fff"}}`, `missing "rows"`},
		{`{"op":"pixels","x":0,"rows":["a"],"key":{"a":"#fff"}}`, `missing "y"`},
		{`{"op":"pixels","x":0,"y":0,"rows":[],"key":{"a":"#fff"}}`, `"rows" is empty`},
		{`{"op":"pixels","x":0,"y":0,"rows":["a"],"key":{"a":"nope"}}`, `key "a": unknown color "nope"`},
	}
	for _, c := range cases {
		wantErr(t, applyErr(t, m, "", c.op), model.CodeInvalidOp, 0, c.fragment)
	}
}

// TestReadRegionRoundTrip writes back what read_region printed: the image
// must come out the same.
func TestReadRegionRoundTrip(t *testing.T) {
	src := blockModel()
	img := src.Textures[0].Image
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if (x+y)%3 != 0 {
				put(img, x, y, color.NRGBA{R: uint8(x * 16), G: uint8(y * 16), B: 99, A: 255})
			}
		}
	}
	out := mustApply(t, src, "", `{"op":"read_region","x":0,"y":0,"w":16,"h":16}`).Output[0]
	lines := strings.Split(out, "\n")
	// The key line: "key: .=transparent a=#... b=#..."; two-character tokens here (256 colors > 62).
	key := map[string]string{}
	for _, kv := range strings.Fields(strings.TrimPrefix(lines[1], "key:")) {
		tok, c, _ := strings.Cut(kv, "=")
		if strings.Trim(tok, ".") == "" {
			c = "transparent"
			tok = "__"
		}
		key[tok] = c
	}
	var rows []string
	for _, row := range lines[2:] {
		rows = append(rows, strings.ReplaceAll(row, "..", "__"))
	}
	op := map[string]any{"op": "pixels", "x": 0, "y": 0, "rows": rows, "key": key}
	dst := blockModel()
	fillImage(dst.Textures[0].Image, 9)
	r := mustApply(t, dst, "", mustJSON(t, op))
	checkPixels(t, texOf(t, r.Model, "t1"), func(x, y int) color.NRGBA { return pixel(img, x, y) })
}

// --- rect ---------------------------------------------------------------------

func TestRect(t *testing.T) {
	m := blockModel()
	put(m.Textures[0].Image, 5, 5, blue)
	r := mustApply(t, m, "", `{"op":"rect","x":2,"y":3,"w":4,"h":3,"color":"#ff000080"}`)
	// Pixel writes replace (no blending), also over the blue pixel.
	checkPixels(t, texOf(t, r.Model, "t1"), inRect(image.Rect(2, 3, 6, 6), hex("#ff000080"), none))
	wantLines(t, r, "t1: 1 op, 12 px changed in (2,3)-(5,5)")

	// Outline: the 1 px border only.
	r = mustApply(t, blockModel(), "", `{"op":"rect","x":2,"y":3,"w":4,"h":3,"color":"#f00","fill":false}`)
	checkPixels(t, texOf(t, r.Model, "t1"), func(x, y int) color.NRGBA {
		in := x >= 2 && x <= 5 && y >= 3 && y <= 5
		edge := x == 2 || x == 5 || y == 3 || y == 5
		if in && edge {
			return red
		}
		return none
	})
	// One pixel high or wide: a line either way.
	for _, op := range []string{
		`{"op":"rect","x":1,"y":1,"w":5,"h":1,"color":"#f00","fill":false}`,
		`{"op":"rect","x":1,"y":1,"w":1,"h":5,"color":"#f00","fill":false}`,
	} {
		r := mustApply(t, blockModel(), "", op)
		if n := len(pixelsOf(texOf(t, r.Model, "t1"), red)); n != 5 {
			t.Errorf("%s: %d pixels", op, n)
		}
	}
	// Clipped outline: only the edges inside the image are drawn.
	r = mustApply(t, blockModel(), "", `{"op":"rect","x":-2,"y":-2,"w":5,"h":5,"color":"#f00","fill":false}`)
	checkPixels(t, texOf(t, r.Model, "t1"), func(x, y int) color.NRGBA {
		if (x == 2 && y <= 2) || (y == 2 && x <= 2) {
			return red
		}
		return none
	})
	wantLines(t, r, "t1: 1 op, 5 px changed in (0,0)-(2,2)",
		"! op 0 rect: (-2,-2)-(2,2) clipped to (0,0)-(2,2) (the image of t1 is 16x16)")
	r = mustApply(t, blockModel(), "", `{"op":"rect","x":20,"y":0,"w":2,"h":2,"color":"#f00"}`)
	wantLines(t, r, "t1: 1 op, 0 px changed", "! op 0 rect: (20,0)-(21,1) is outside the 16x16 image of t1; nothing drawn")
}

// --- line ---------------------------------------------------------------------

// lineCases pin the Bresenham variant down; web/src/lib/paint.test.ts has
// the same cases, so the editor's preview and this op draw the same pixels.
var lineCases = []struct {
	x1, y1, x2, y2 int
	want           [][2]int
}{
	{0, 0, 0, 0, [][2]int{{0, 0}}},
	{0, 0, 5, 2, [][2]int{{0, 0}, {1, 0}, {2, 1}, {3, 1}, {4, 2}, {5, 2}}},
	{5, 2, 0, 0, [][2]int{{5, 2}, {4, 2}, {3, 1}, {2, 1}, {1, 0}, {0, 0}}},
	{0, 0, 2, 5, [][2]int{{0, 0}, {0, 1}, {1, 2}, {1, 3}, {2, 4}, {2, 5}}},
	{0, 0, 2, 1, [][2]int{{0, 0}, {1, 1}, {2, 1}}},
	{2, 1, 0, 0, [][2]int{{2, 1}, {1, 0}, {0, 0}}},
	{2, 5, 2, 1, [][2]int{{2, 5}, {2, 4}, {2, 3}, {2, 2}, {2, 1}}},
	{0, 0, 3, -3, [][2]int{{0, 0}, {1, -1}, {2, -2}, {3, -3}}},
	{-1, 3, -4, 3, [][2]int{{-1, 3}, {-2, 3}, {-3, 3}, {-4, 3}}},
}

func TestLinePixels(t *testing.T) {
	for _, c := range lineCases {
		var got [][2]int
		forEachLinePixel(c.x1, c.y1, c.x2, c.y2, func(x, y int) { got = append(got, [2]int{x, y}) })
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("(%d,%d)-(%d,%d) = %v, want %v", c.x1, c.y1, c.x2, c.y2, got, c.want)
		}
	}
	// Every direction: max(|dx|,|dy|)+1 pixels, 8-connected, from start to end.
	for x1 := -3; x1 <= 3; x1++ {
		for y1 := -3; y1 <= 3; y1++ {
			for x2 := -4; x2 <= 4; x2++ {
				for y2 := -4; y2 <= 4; y2++ {
					var pts [][2]int
					forEachLinePixel(x1, y1, x2, y2, func(x, y int) { pts = append(pts, [2]int{x, y}) })
					n := max(abs(x2-x1), abs(y2-y1))
					if len(pts) != n+1 || pts[0] != [2]int{x1, y1} || pts[n] != [2]int{x2, y2} {
						t.Fatalf("(%d,%d)-(%d,%d): %v", x1, y1, x2, y2, pts)
					}
					for i := 1; i <= n; i++ {
						if max(abs(pts[i][0]-pts[i-1][0]), abs(pts[i][1]-pts[i-1][1])) != 1 {
							t.Fatalf("(%d,%d)-(%d,%d) not 8-connected: %v", x1, y1, x2, y2, pts)
						}
					}
				}
			}
		}
	}
}

func TestLineOp(t *testing.T) {
	r := mustApply(t, blockModel(), "", `{"op":"line","x1":0,"y1":0,"x2":5,"y2":2,"color":"#f00"}`)
	if got := pixelsOf(texOf(t, r.Model, "t1"), red); fmt.Sprint(got) != fmt.Sprint([][2]int{{0, 0}, {1, 0}, {2, 1}, {3, 1}, {4, 2}, {5, 2}}) {
		t.Errorf("line pixels = %v", got)
	}
	r = mustApply(t, blockModel(), "", `{"op":"line","x1":14,"y1":0,"x2":17,"y2":0,"color":"#f00"}`)
	wantLines(t, r, "t1: 1 op, 2 px changed in (14,0)-(15,0)", "! op 0 line: 2 of 4 pixels are outside the 16x16 image of t1 (skipped)")
	r = mustApply(t, blockModel(), "", `{"op":"line","x1":-5,"y1":-1,"x2":-1,"y2":-1,"color":"#f00"}`)
	wantLines(t, r, "t1: 1 op, 0 px changed", "! op 0 line: the line is outside the 16x16 image of t1; nothing drawn")
	wantErr(t, applyErr(t, blockModel(), "", `{"op":"line","x1":0,"y1":0,"x2":1,"color":"#f00"}`), model.CodeInvalidOp, 0, `missing "y2"`)
}

// --- flood_fill ---------------------------------------------------------------

// floodModel returns a block model whose texture is red with a blue wall
// from (0,8) to (8,8) and (8,0) to (8,8), splitting off the top-left
// 8x8 square, a diagonal-only neighbour at (9,9) and a slightly darker red
// pixel at (12,12).
func floodModel() *model.Model {
	m := blockModel()
	img := m.Textures[0].Image
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			put(img, x, y, red)
		}
	}
	for i := 0; i <= 8; i++ {
		put(img, i, 8, blue)
		put(img, 8, i, blue)
	}
	put(img, 12, 12, color.NRGBA{R: 250, A: 255})
	return m
}

func TestFloodFill(t *testing.T) {
	r := mustApply(t, floodModel(), "", `{"op":"flood_fill","x":2,"y":2,"color":"#0f0"}`)
	checkPixels(t, texOf(t, r.Model, "t1"), func(x, y int) color.NRGBA {
		switch {
		case x < 8 && y < 8:
			return green // the walled-off square only (4-connected)
		case (x == 8 && y <= 8) || (y == 8 && x <= 8):
			return blue
		case x == 12 && y == 12:
			return color.NRGBA{R: 250, A: 255}
		}
		return red
	})
	wantLines(t, r, "t1: 1 op, 64 px changed in (0,0)-(7,7)")

	// Tolerance takes in the darker pixel; the wall still stops the fill.
	r = mustApply(t, floodModel(), "", `{"op":"flood_fill","x":15,"y":15,"color":"#0f0","tolerance":5}`)
	img := texOf(t, r.Model, "t1")
	if pixel(img, 12, 12) != green || pixel(img, 2, 2) != red || pixel(img, 9, 9) != green {
		t.Error("tolerance 5 fill is wrong")
	}
	r = mustApply(t, floodModel(), "", `{"op":"flood_fill","x":15,"y":15,"color":"#0f0","tolerance":4}`)
	if pixel(texOf(t, r.Model, "t1"), 12, 12) != (color.NRGBA{R: 250, A: 255}) {
		t.Error("tolerance 4 took in a pixel 5 away")
	}

	// contiguous false: every matching pixel of the image.
	r = mustApply(t, floodModel(), "", `{"op":"flood_fill","x":15,"y":15,"color":"#0f0","contiguous":false}`)
	if n := len(pixelsOf(texOf(t, r.Model, "t1"), green)); n != 256-17-1 {
		t.Errorf("non-contiguous fill changed %d pixels", n)
	}

	// Fully transparent pixels match whatever their RGB.
	m := blockModel()
	put(m.Textures[0].Image, 3, 0, color.NRGBA{R: 200, G: 10, B: 10, A: 0})
	r = mustApply(t, m, "", `{"op":"flood_fill","x":0,"y":0,"color":"#00f"}`)
	if n := len(pixelsOf(texOf(t, r.Model, "t1"), blue)); n != 256 {
		t.Errorf("transparent fill covered %d pixels", n)
	}

	r = mustApply(t, floodModel(), "", `{"op":"flood_fill","x":16,"y":0,"color":"#00f"}`)
	wantLines(t, r, "t1: 1 op, 0 px changed", "! op 0 flood_fill: the start (16,0) is outside the 16x16 image of t1; nothing filled")
	wantErr(t, applyErr(t, blockModel(), "", `{"op":"flood_fill","x":0,"y":0,"color":"#f00","tolerance":256}`), model.CodeInvalidOp, 0, "between 0 and 255")
}

// --- paint_face -----------------------------------------------------------------

func TestPaintFaceFlat(t *testing.T) {
	m := blockModel()
	c := m.Cubes["c1"]
	c.Faces[model.North].UV = [4]float64{0, 0, 4, 4}
	c.Faces[model.South].UV = [4]float64{4, 0, 8, 2}
	r := mustApply(t, m, "", `{"op":"paint_face","cube":"c1","faces":["north","south"],"color":"#336699"}`)
	want := hex("#336699")
	checkPixels(t, texOf(t, r.Model, "t1"), func(x, y int) color.NRGBA {
		if image.Pt(x, y).In(image.Rect(0, 0, 4, 4)) || image.Pt(x, y).In(image.Rect(4, 0, 8, 2)) {
			return want
		}
		return none
	})
	if fmt.Sprint(r.Touched) != "[c1]" {
		t.Errorf("touched = %v", r.Touched)
	}

	// UVs are scaled from the texture space to the image: a 32x32 image on 16x16.
	m = blockModel()
	m.Textures[0].Image = image.NewNRGBA(image.Rect(0, 0, 32, 32))
	m.Cubes["c1"].Faces[model.Up].UV = [4]float64{2, 4, 4.5, 5} // pixels (4,8)-(9,10), rounded outward
	r = mustApply(t, m, "", `{"op":"paint_face","cube":"c1","faces":"up","color":"#f00"}`)
	checkPixels(t, texOf(t, r.Model, "t1"), inRect(image.Rect(4, 8, 9, 10), red, none))
}

func TestPaintFaceBoxUV(t *testing.T) {
	m := entityModel() // c1 8x8x8 at uv (0,0): north is (8,8)-(16,16)
	r := mustApply(t, m, "", `{"op":"paint_face","cube":"c1","faces":["north","up"],"color":"#f00"}`)
	img := texOf(t, r.Model, "t1")
	// up is [D+W, D] to [D, 0] flipped on both axes: (8,0)-(16,8).
	checkPixels(t, img, func(x, y int) color.NRGBA {
		if image.Pt(x, y).In(image.Rect(8, 8, 16, 16)) || image.Pt(x, y).In(image.Rect(8, 0, 16, 8)) {
			return red
		}
		return none
	})
	r = mustApply(t, m, "", `{"op":"paint_face","cube":"c1","color":"#f00"}`)
	if n := len(pixelsOf(texOf(t, r.Model, "t1"), red)); n != 32*16-2*64 {
		t.Errorf("all faces of an 8x8x8 box painted %d pixels, want %d", n, 32*16-2*64)
	}
}

func TestPaintFaceShading(t *testing.T) {
	base := hex("#808080")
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

	img := paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","shading":"gradient"}`)
	for x := 0; x < 4; x++ {
		if pixel(img, x, 0) != adjust(base, 0.12) || pixel(img, x, 3) != adjust(base, -0.12) || pixel(img, x, 1) != adjust(base, 0.04) {
			t.Errorf("gradient column %d: %v %v %v", x, pixel(img, x, 0), pixel(img, x, 1), pixel(img, x, 3))
		}
	}
	// A UV flipped vertically: the face's top is at the bottom of the image.
	m := square()
	m.Cubes["c1"].Faces[model.North].UV = [4]float64{0, 4, 4, 0}
	img = paint(t, m, `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","shading":"gradient"}`)
	if pixel(img, 0, 3) != adjust(base, 0.12) || pixel(img, 0, 0) != adjust(base, -0.12) {
		t.Error("gradient on a flipped UV is not lighter at the face's top")
	}

	img = paint(t, square(), `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","shading":"bevel"}`)
	light, dark := adjust(base, 0.15), adjust(base, -0.15)
	checkPixels(t, img, func(x, y int) color.NRGBA {
		switch {
		case x >= 4 || y >= 4:
			return none
		case y == 0:
			return light
		case y == 3:
			return dark
		case x == 0:
			return light
		case x == 3:
			return dark
		}
		return base
	})

	// face: brightness by direction.
	m = blockModel()
	for i, d := range model.AllDirs {
		m.Cubes["c1"].Faces[d].UV = [4]float64{float64(2 * i), 0, float64(2*i + 2), 2}
	}
	img = paint(t, m, `{"op":"paint_face","cube":"c1","color":"#808080","shading":"face"}`)
	wantShade := map[model.Dir]float64{model.Up: 0.10, model.Down: -0.25, model.East: -0.10, model.West: -0.10, model.North: -0.05, model.South: -0.05}
	for i, d := range model.AllDirs {
		if got := pixel(img, 2*i, 0); got != adjust(base, wantShade[d]) {
			t.Errorf("face shading of %s = %v, want %v", d, got, adjust(base, wantShade[d]))
		}
	}
}

func TestPaintFaceNoiseAndBorder(t *testing.T) {
	square := func() *model.Model {
		m := blockModel()
		m.Cubes["c1"].Faces[model.North].UV = [4]float64{0, 0, 8, 8}
		return m
	}
	op := `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","noise":0.5%s}`
	a := texOf(t, mustApply(t, square(), "", fmt.Sprintf(op, "")).Model, "t1")
	b := texOf(t, mustApply(t, square(), "", fmt.Sprintf(op, "")).Model, "t1")
	c := texOf(t, mustApply(t, square(), "", fmt.Sprintf(op, `,"seed":7`)).Model, "t1")
	distinct := map[color.NRGBA]bool{}
	differs := false
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			p := pixel(a, x, y)
			if p != pixel(b, x, y) {
				t.Fatal("noise is not deterministic")
			}
			if p != pixel(c, x, y) {
				differs = true
			}
			distinct[p] = true
			// ±noise×20% = ±10%: 128 ± (255-128)*0.1 / 128*0.1.
			if p.R < 115 || p.R > 141 || p.R != p.G || p.G != p.B || p.A != 255 {
				t.Errorf("noisy pixel (%d,%d) = %v", x, y, p)
			}
		}
	}
	if len(distinct) < 8 || !differs {
		t.Errorf("noise: %d distinct values, another seed differs: %v", len(distinct), differs)
	}

	img := texOf(t, mustApply(t, square(), "", `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","border":"#000"}`).Model, "t1")
	checkPixels(t, img, func(x, y int) color.NRGBA {
		switch {
		case x >= 8 || y >= 8:
			return none
		case x == 0 || y == 0 || x == 7 || y == 7:
			return hex("#000")
		}
		return hex("#808080")
	})
	img = texOf(t, mustApply(t, square(), "", `{"op":"paint_face","cube":"c1","faces":["north"],"color":"#808080","border":{"color":"#fff","width":2}}`).Model, "t1")
	if pixel(img, 1, 1) != hex("#fff") || pixel(img, 2, 2) != hex("#808080") || pixel(img, 6, 3) != hex("#fff") {
		t.Error("a border of width 2 is wrong")
	}
}

func TestPaintFaceSkipsAndErrors(t *testing.T) {
	m := blockModel()
	c := m.Cubes["c1"]
	c.Faces[model.Down].Enabled = false
	c.Faces[model.West].Texture = ""
	c.Faces[model.East].UV = [4]float64{3, 3, 3, 9}
	r := mustApply(t, m, "", `{"op":"paint_face","cube":"c1","faces":["down","west","east"],"color":"#f00"}`)
	wantLines(t, r,
		"! op 0 paint_face: c1 down is disabled (skipped)",
		`! op 0 paint_face: c1 west has no texture (skipped); give the face one with edit (set faces), or pass "texture"`,
		"! op 0 paint_face: nothing painted on c1 (1 face with an empty UV rectangle)")
	if len(r.Touched) != 0 {
		t.Errorf("touched = %v", r.Touched)
	}

	m = blockModel()
	m.Groups["g1"] = &model.Group{ID: "g1", UUID: "ug1", Name: "parts", Visible: true, Children: []string{"c1"}}
	m.Cubes["c1"].Parent = "g1"
	m.Root = []string{"g1"}
	cases := []struct{ op, code, fragment string }{
		{`{"op":"paint_face","cube":"g1","color":"#f00"}`, model.CodeInvalidOp, "g1 is a group (parts); paint_face needs a cube ID (cubes in it: c1)"},
		{`{"op":"paint_face","cube":"$head","color":"#f00"}`, model.CodeNotFound, "aliases of edit calls are not known here"},
		{`{"op":"paint_face","cube":"c9","color":"#f00"}`, model.CodeNotFound, `cube "c9" not found`},
		{`{"op":"paint_face","cube":"c1"}`, model.CodeInvalidOp, `missing "color"`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","shading":"glossy"}`, model.CodeInvalidOp, `"shading" must be one of flat, gradient, bevel, face`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","noise":1.5}`, model.CodeInvalidOp, `"noise"`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","faces":["all"]}`, model.CodeInvalidOp, `use "faces": "all"`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","faces":["front"]}`, model.CodeInvalidOp, `faces[0]: unknown face "front"`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","border":{"width":2}}`, model.CodeInvalidOp, `"border" needs "color"`},
		{`{"op":"paint_face","cube":"c1","color":"#f00","border":{"color":"#000","size":2}}`, model.CodeInvalidOp, `unknown field "border.size"`},
		{`{"op":"paint_face","cube":"c1","color":"nope"}`, model.CodeInvalidOp, `"color": unknown color "nope"`},
	}
	for _, c := range cases {
		wantErr(t, applyErr(t, m, "", c.op), c.code, 0, c.fragment)
	}
}

// --- read_region ------------------------------------------------------------------

func TestReadRegionFormat(t *testing.T) {
	m := blockModel()
	img := m.Textures[0].Image
	put(img, 1, 0, hex("#8b5a2b"))
	put(img, 2, 0, hex("#8b5a2b"))
	put(img, 0, 1, hex("#ffffff"))
	put(img, 3, 1, hex("#5c3a1a80"))
	m.Textures[0].Palette = []model.PaletteColor{{Name: "fur", Color: "#8b5a2b"}}
	r := mustApply(t, m, "", `{"op":"read_region","x":0,"y":0,"w":4,"h":2}`)
	want := "t1 (0,0)-(3,1) 4x2\nkey: .=transparent a=#8b5a2b(fur) b=#ffffff c=#5c3a1a80\n.aa.\nb..c"
	if len(r.Output) != 1 || r.Output[0] != want {
		t.Errorf("output =\n%s\nwant\n%s", strings.Join(r.Output, "\n--\n"), want)
	}

	r = mustApply(t, m, "", `{"op":"read_region","x":14,"y":15,"w":4,"h":4}`)
	if r.Output[0] != "t1 (14,15)-(15,15) 2x1\nkey: .=transparent\n.." {
		t.Errorf("clipped output = %q", r.Output[0])
	}
	wantLines(t, r, "! op 0 read_region: (14,15)-(17,18) clipped to (14,15)-(15,15) (the image of t1 is 16x16)")

	wantErr(t, applyErr(t, m, "", `{"op":"read_region","x":16,"y":0,"w":1,"h":1}`), model.CodeInvalidOp, 0, "outside the 16x16 image")
	wantErr(t, applyErr(t, m, "", `{"op":"read_region","x":0,"y":0,"w":65,"h":64}`), model.CodeInvalidOp, 0, "at most 4096 pixels")
}

func TestReadRegionManyColors(t *testing.T) {
	m := blockModel()
	img := m.Textures[0].Image
	for i := 0; i < 63; i++ { // 63 colors: two-character tokens
		put(img, i%16, i/16, color.NRGBA{R: uint8(i), G: 1, B: 2, A: 255})
	}
	out := mustApply(t, m, "", `{"op":"read_region","x":0,"y":0,"w":16,"h":4}`).Output[0]
	rows := strings.Split(out, "\n")
	if !strings.HasPrefix(rows[1], "key: ..=transparent aa=#000102 ab=#010102") || !strings.Contains(rows[1], " ba=#3e0102") {
		t.Errorf("key line = %q", rows[1])
	}
	if rows[2] != "aa ab ac ad ae af ag ah ai aj ak al am an ao ap" || !strings.HasSuffix(rows[5], "a9 ba ..") {
		t.Errorf("rows = %q", rows[2:])
	}
	if tokenWidth(62) != 1 || tokenWidth(63) != 2 || tokenWidth(3844) != 2 || tokenWidth(3845) != 3 || token(62, 2) != "ba" || token(0, 3) != "aaa" {
		t.Error("token helpers")
	}
}

// mustJSON encodes an op for rawOps.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
