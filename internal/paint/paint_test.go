package paint

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// --- helpers -------------------------------------------------------------

// rawOps turns JSON object strings into an ops array.
func rawOps(list ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(list))
	for i, s := range list {
		out[i] = json.RawMessage(s)
	}
	return out
}

// newTex returns a texture with a transparent w x h image.
func newTex(id, name string, w, h int) *model.Texture {
	return &model.Texture{
		ID:    id,
		UUID:  "uuid-" + id,
		Name:  name,
		Path:  "src/main/resources/assets/test/textures/" + name + ".png",
		Image: image.NewNRGBA(image.Rect(0, 0, w, h)),
	}
}

// entityModel returns an entity model (box UV, texture space 64x64) with
// group g1 "body" and cube c1 "box" (size 8x8x8, uv offset 0,0) in it, and
// texture t1 (64x64, transparent).
func entityModel() *model.Model {
	m := model.New("entity/test", "test", model.KindEntity)
	m.Groups["g1"] = &model.Group{ID: "g1", UUID: "ug1", Name: "body", Visible: true, Children: []string{"c1"}}
	m.Root = []string{"g1"}
	c := &model.Cube{ID: "c1", UUID: "uc1", Name: "box", Parent: "g1", From: model.Vec3{-4, 0, -4}, Size: model.Vec3{8, 8, 8}, Visible: true}
	c.EnsureFaces()
	m.Cubes["c1"] = c
	m.SyncBoxUV(c)
	m.Textures = []*model.Texture{newTex("t1", "test", 64, 64)}
	return m
}

// blockModel returns a block model (per-face UV, texture space 16x16) with
// cube c1 (a full block, every face UV [0,0,16,16] with texture t1) and
// texture t1 (16x16, transparent).
func blockModel() *model.Model {
	m := model.New("block/test", "test", model.KindBlock)
	c := &model.Cube{ID: "c1", UUID: "uc1", Name: "block", Size: model.Vec3{16, 16, 16}, Origin: model.Vec3{8, 8, 8}, Visible: true}
	c.EnsureFaces()
	for _, d := range model.AllDirs {
		c.Faces[d].UV = [4]float64{0, 0, 16, 16}
		c.Faces[d].Texture = "t1"
	}
	m.Cubes["c1"] = c
	m.Root = []string{"c1"}
	m.Textures = []*model.Texture{newTex("t1", "stone", 16, 16)}
	return m
}

// testEnv returns an Env with the default texture path
// "assets/test/textures/<kind>/<name>.png" and the given existing files.
func testEnv(existing ...string) Env {
	return Env{
		TexturePath: func(m *model.Model, name string) string {
			return "assets/test/textures/" + string(m.Kind) + "/" + name + ".png"
		},
		Exists: func(rel string) bool {
			for _, e := range existing {
				if e == rel {
					return true
				}
			}
			return false
		},
	}
}

// mustApply applies ops and fails the test on error.
func mustApply(t *testing.T, m *model.Model, defaultTex string, list ...string) *Result {
	t.Helper()
	r, err := Apply(m, defaultTex, rawOps(list...), testEnv())
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return r
}

// applyErr applies ops that must fail and returns the *model.Error.
func applyErr(t *testing.T, m *model.Model, defaultTex string, list ...string) *model.Error {
	t.Helper()
	r, err := Apply(m, defaultTex, rawOps(list...), testEnv())
	if err == nil {
		t.Fatalf("Apply succeeded, want an error; lines %q", r.Lines)
	}
	var e *model.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v (%T) is not a *model.Error", err, err)
	}
	return e
}

// wantErr checks the code, op index and a message fragment of an error.
func wantErr(t *testing.T, e *model.Error, code string, op int, fragment string) {
	t.Helper()
	if e.Code != code || e.OpIndex != op || !strings.Contains(e.Message, fragment) {
		t.Errorf("error = %s op %d %q; want %s op %d containing %q", e.Code, e.OpIndex, e.Message, code, op, fragment)
	}
}

// hex parses a color for tests.
func hex(s string) color.NRGBA {
	c, err := model.ParseColor(s)
	if err != nil {
		panic(err)
	}
	return c
}

// texOf returns the image of a texture of m.
func texOf(t *testing.T, m *model.Model, id string) *image.NRGBA {
	t.Helper()
	tx := m.Texture(id)
	if tx == nil {
		t.Fatalf("texture %s missing", id)
	}
	return tx.Image
}

// checkPixels compares every pixel of img with want(x, y).
func checkPixels(t *testing.T, img *image.NRGBA, want func(x, y int) color.NRGBA) {
	t.Helper()
	b := img.Bounds()
	bad := 0
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			if got, w := pixel(img, x, y), want(x, y); got != w {
				if bad < 10 {
					t.Errorf("pixel (%d,%d) = %v, want %v", x, y, got, w)
				}
				bad++
			}
		}
	}
	if bad >= 10 {
		t.Errorf("... %d wrong pixels in all", bad)
	}
}

// inRect returns a want function: col inside r, else other.
func inRect(r image.Rectangle, col, other color.NRGBA) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		if image.Pt(x, y).In(r) {
			return col
		}
		return other
	}
}

// fillImage fills an image with a deterministic pattern of opaque colors.
func fillImage(img *image.NRGBA, seed int) {
	for i := 0; i < len(img.Pix); i += 4 {
		v := i/4 + seed
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(v*7), byte(v*13), byte(v*29), 255
	}
}

// --- general behaviour -----------------------------------------------------

func TestStrictParsing(t *testing.T) {
	rect := `{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`
	cases := []struct {
		name     string
		ops      []string
		code     string
		op       int
		fragment string
	}{
		{"unknown op", []string{`{"op":"paint"}`}, model.CodeInvalidOp, 0, `unknown op "paint"`},
		{"missing op", []string{rect, `{"x":1}`}, model.CodeInvalidOp, 1, `missing "op"`},
		{"op not a string", []string{`{"op":3}`}, model.CodeInvalidOp, 0, `"op" must be a string`},
		{"not an object", []string{rect, `[1,2]`}, model.CodeInvalidOp, 1, "JSON object"},
		{"unknown field", []string{rect, `{"op":"rect","x":0,"y":0,"w":1,"h":1,"colour":"#f00","color":"#fff"}`}, model.CodeInvalidOp, 1, `unknown field "colour"`},
		{"texture on create", []string{`{"op":"create","name":"a","texture":"t1"}`}, model.CodeInvalidOp, 0, `unknown field "texture"`},
		{"string number", []string{`{"op":"rect","x":"0","y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, `"x" must be a number`},
		{"fraction", []string{`{"op":"rect","x":0.5,"y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, "whole number"},
		{"zero width", []string{`{"op":"rect","x":0,"y":0,"w":0,"h":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, `"w" must be between 1`},
		{"missing field", []string{`{"op":"rect","x":0,"y":0,"w":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, `missing "h"`},
		{"bool type", []string{`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff","fill":"no"}`}, model.CodeInvalidOp, 0, `"fill" must be true or false`},
		{"bare hex is not a color", []string{`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"bead"}`}, model.CodeInvalidOp, 0, `unknown color "bead"`},
		{"bad hex", []string{`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#12345"}`}, model.CodeInvalidOp, 0, "invalid color"},
		{"color not a string", []string{`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":255}`}, model.CodeInvalidOp, 0, `"color" must be a string`},
		{"unknown texture", []string{rect, rect, `{"op":"rect","texture":"t9","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeNotFound, 2, `texture "t9" not found (textures: t1 stone)`},
		{"unknown alias", []string{`{"op":"rect","texture":"$x","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeNotFound, 0, "alias $x is not defined"},
		{"huge coordinate", []string{`{"op":"rect","x":100000,"y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, "between -65536 and 65536"},
		{"infinite-ish number", []string{`{"op":"rect","x":1e400,"y":0,"w":1,"h":1,"color":"#fff"}`}, model.CodeInvalidOp, 0, "finite"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := applyErr(t, blockModel(), "", c.ops...)
			wantErr(t, e, c.code, c.op, c.fragment)
		})
	}

	_, err := Apply(blockModel(), "", nil, testEnv())
	var e *model.Error
	if !errors.As(err, &e) || e.Code != model.CodeInvalidOp {
		t.Errorf("empty ops: err = %v, want INVALID_OP", err)
	}
	if _, err := Apply(nil, "", rawOps(rect), testEnv()); err == nil {
		t.Error("nil model: no error")
	}
}

func TestNoTexture(t *testing.T) {
	m := blockModel()
	m.Textures = nil
	for _, c := range m.Cubes {
		for _, f := range c.Faces {
			f.Texture = ""
		}
	}
	for _, op := range []string{
		`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`,
		`{"op":"read_region","x":0,"y":0,"w":1,"h":1}`,
		`{"op":"paint_face","cube":"c1","color":"#fff"}`,
		`{"op":"palette","set":{"a":"#fff"}}`,
	} {
		e := applyErr(t, m, "", op)
		wantErr(t, e, model.CodeNotFound, 0, `no texture; create one with {"op":"create"`)
	}
	// After a create in the same batch, ops without "texture" use it.
	r := mustApply(t, m, "",
		`{"op":"create","name":"skin"}`,
		`{"op":"rect","x":0,"y":0,"w":2,"h":2,"color":"#ff0000"}`)
	if got := texOf(t, r.Model, "t1"); pixel(got, 1, 1) != hex("#ff0000") {
		t.Errorf("rect after create did not draw on the new texture")
	}
}

func TestDefaultTexture(t *testing.T) {
	m := blockModel()
	m.Textures = append(m.Textures, newTex("t2", "overlay", 16, 16))
	r := mustApply(t, m, "t2",
		`{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#ff0000"}`,
		`{"op":"rect","texture":"t1","x":1,"y":0,"w":1,"h":1,"color":"#00ff00"}`)
	if pixel(texOf(t, r.Model, "t2"), 0, 0) != hex("#ff0000") || pixel(texOf(t, r.Model, "t1"), 1, 0) != hex("#00ff00") {
		t.Error("defaultTex / texture field not honoured")
	}
	if pixel(texOf(t, r.Model, "t1"), 0, 0) != (color.NRGBA{}) {
		t.Error("t1 painted by an op that should use the default t2")
	}
	want := []string{"t2: 1 op, 1 px changed in (0,0)-(0,0)", "t1: 1 op, 1 px changed in (1,0)-(1,0)"}
	if strings.Join(r.Lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines = %q, want %q", r.Lines, want)
	}
	e := applyErr(t, m, "t7", `{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`)
	wantErr(t, e, model.CodeNotFound, 0, `texture "t7" not found`)
}

func TestNeedImage(t *testing.T) {
	m := blockModel()
	m.Textures[0].Image = nil
	e := applyErr(t, m, "", `{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`)
	wantErr(t, e, model.CodeInvalidOp, 0, `has no pixels`)
	r := mustApply(t, m, "", `{"op":"resize","width":16,"height":16}`, `{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`)
	if img := texOf(t, r.Model, "t1"); img.Bounds().Dx() != 16 || pixel(img, 0, 0) != hex("#fff") {
		t.Error("resize did not give the texture pixels")
	}
}

func TestSummaryLinesAndWarnings(t *testing.T) {
	r := mustApply(t, blockModel(), "",
		`{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":"#ff0000"}`,
		`{"op":"rect","x":14,"y":14,"w":4,"h":4,"color":"#00ff00"}`,
		`{"op":"line","x1":0,"y1":0,"x2":3,"y2":0,"color":"#ff0000"}`)
	want := []string{
		"t1: 3 ops, 20 px changed in (0,0)-(15,15)",
		"! op 1 rect: (14,14)-(17,17) clipped to (14,14)-(15,15) (the image of t1 is 16x16)",
	}
	if strings.Join(r.Lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(r.Lines, "\n"), strings.Join(want, "\n"))
	}
	if len(r.Changed) != 1 || r.Changed[0] != (Change{Texture: "t1", Rect: image.Rect(0, 0, 16, 16), Pixels: 20}) {
		t.Errorf("changed = %+v", r.Changed)
	}
	if !r.Mutated || len(r.Replaced) != 0 || len(r.Output) != 0 || len(r.Touched) != 0 {
		t.Errorf("result = %+v", r)
	}
}

// snapshot records the pixels and metadata of a model's textures.
type snapshot struct {
	pix     [][]byte
	images  []*image.NRGBA
	palette []int
	n       int
	texW    int
	alloc   int
}

func takeSnapshot(m *model.Model) snapshot {
	s := snapshot{n: len(m.Textures), texW: m.TexW, alloc: m.Alloc.Next["t"]}
	for _, t := range m.Textures {
		s.images = append(s.images, t.Image)
		s.pix = append(s.pix, append([]byte(nil), t.Image.Pix...))
		s.palette = append(s.palette, len(t.Palette))
	}
	return s
}

func (s snapshot) check(t *testing.T, m *model.Model) {
	t.Helper()
	if len(m.Textures) != s.n || m.TexW != s.texW || m.Alloc.Next["t"] != s.alloc {
		t.Fatalf("input model changed: %d textures, TexW %d, next t %d", len(m.Textures), m.TexW, m.Alloc.Next["t"])
	}
	for i, tx := range m.Textures {
		if tx.Image != s.images[i] {
			t.Errorf("input texture %s got another image", tx.ID)
		}
		if !bytes.Equal(tx.Image.Pix, s.pix[i]) {
			t.Errorf("input texture %s pixels changed", tx.ID)
		}
		if len(tx.Palette) != s.palette[i] {
			t.Errorf("input texture %s palette changed", tx.ID)
		}
	}
}

func TestCopyOnWrite(t *testing.T) {
	m := blockModel()
	m.Textures = append(m.Textures, newTex("t2", "other", 16, 16))
	fillImage(m.Textures[0].Image, 1)
	fillImage(m.Textures[1].Image, 2)
	snap := takeSnapshot(m)

	r := mustApply(t, m, "",
		`{"op":"rect","x":2,"y":2,"w":3,"h":3,"color":"#123456"}`,
		`{"op":"palette","set":{"ink":"#000"}}`,
		`{"op":"flood_fill","x":0,"y":0,"color":"#abcdef"}`,
		`{"op":"paint_face","cube":"c1","faces":["north"],"color":"#ff0000","noise":0.5}`)
	snap.check(t, m)
	if r.Model == m || r.Model.Textures[0] == m.Textures[0] {
		t.Fatal("result shares the model or texture with the input")
	}
	if r.Model.Textures[0].Image == m.Textures[0].Image {
		t.Error("changed texture still shares the input's image")
	}
	if r.Model.Textures[1].Image != m.Textures[1].Image {
		t.Error("untouched texture t2 does not share the input's image")
	}
	if len(r.Model.Textures[0].Palette) != 1 {
		t.Error("palette not set on the result")
	}

	// Drawing and restoring the same pixels changes nothing: the image is
	// shared again and nothing is reported as changed.
	orig := model.FormatColor(pixel(m.Textures[0].Image, 5, 5))
	r = mustApply(t, m, "",
		`{"op":"rect","x":5,"y":5,"w":1,"h":1,"color":"#00ff00"}`,
		fmt.Sprintf(`{"op":"pixels","points":[[5,5,%q]]}`, orig))
	if len(r.Changed) != 0 || r.Model.Textures[0].Image != m.Textures[0].Image {
		t.Errorf("restored drawing: changed %+v, shared %v", r.Changed, r.Model.Textures[0].Image == m.Textures[0].Image)
	}
	if r.Lines[0] != "t1: 2 ops, 0 px changed" {
		t.Errorf("line = %q", r.Lines[0])
	}
	snap.check(t, m)
}

func TestAtomicity(t *testing.T) {
	m := blockModel()
	fillImage(m.Textures[0].Image, 3)
	snap := takeSnapshot(m)
	faces := m.Cubes["c1"].Faces[model.North].Texture
	e := applyErr(t, m, "",
		`{"op":"rect","x":0,"y":0,"w":16,"h":16,"color":"#ff0000"}`,
		`{"op":"palette","set":{"red":"#f00"}}`,
		`{"op":"create","name":"extra","as":"$e"}`,
		`{"op":"resize","width":32,"height":32}`,
		`{"op":"rect","texture":"$e","x":0,"y":0,"w":1,"h":1,"color":"red"}`)
	// "red" is a palette name of t1, not of the new texture.
	wantErr(t, e, model.CodeInvalidOp, 4, `unknown color "red"`)
	snap.check(t, m)
	if m.Cubes["c1"].Faces[model.North].Texture != faces {
		t.Error("input faces changed")
	}
}

func TestReadOnly(t *testing.T) {
	read := `{"op":"read_region","x":0,"y":0,"w":2,"h":2}`
	cases := []struct {
		ops  []json.RawMessage
		want bool
	}{
		{rawOps(read), true},
		{rawOps(read, read), true},
		{rawOps(read, `{"op":"rect","x":0,"y":0,"w":1,"h":1,"color":"#fff"}`), false},
		{rawOps(`{"op":"palette","set":{}}`), false},
		{rawOps(`not json`), false},
		{rawOps(`{"op":"read_region"`), false},
		{rawOps(`{"x":1}`), false},
		{nil, true},
	}
	for i, c := range cases {
		if got := ReadOnly(c.ops); got != c.want {
			t.Errorf("case %d: ReadOnly = %v, want %v", i, got, c.want)
		}
	}

	m := blockModel()
	r := mustApply(t, m, "", read, read)
	if r.Mutated || len(r.Lines) != 0 || len(r.Changed) != 0 || len(r.Output) != 2 {
		t.Errorf("read-only result = %+v", r)
	}
	if r.Model.Textures[0].Image != m.Textures[0].Image {
		t.Error("read-only apply copied the image")
	}
}

func TestConcurrentApply(t *testing.T) {
	m := entityModel()
	fillImage(m.Textures[0].Image, 4)
	snap := takeSnapshot(m)
	var wg sync.WaitGroup
	results := make([]*Result, 8)
	errs := make([]error, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// paint_face first: its box UV rects cover part of the row the
			// rects are drawn on, and a later op overwrites an earlier one.
			results[i], errs[i] = Apply(m, "", rawOps(
				`{"op":"paint_face","cube":"c1","color":"#336699","shading":"gradient","noise":0.3}`,
				fmt.Sprintf(`{"op":"rect","x":%d,"y":0,"w":4,"h":4,"color":"#ff0000"}`, i*4),
				`{"op":"read_region","x":0,"y":0,"w":8,"h":8}`,
			), testEnv())
		}(i)
	}
	wg.Wait()
	for i, r := range results {
		if errs[i] != nil {
			t.Fatalf("apply %d: %v", i, errs[i])
		}
		if pixel(r.Model.Textures[0].Image, i*4, 0) != hex("#ff0000") {
			t.Errorf("apply %d: rect missing", i)
		}
	}
	snap.check(t, m)
}
