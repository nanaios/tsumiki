package ops

import (
	"encoding/json"
	"errors"
	"image"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

// ---- helpers ------------------------------------------------------------------

func rawOps(t *testing.T, s string) []json.RawMessage {
	t.Helper()
	var ops []json.RawMessage
	if err := json.Unmarshal([]byte(s), &ops); err != nil {
		t.Fatalf("bad test ops %s: %v", s, err)
	}
	return ops
}

// snapshot serializes everything an Apply may change.
func snapshot(t *testing.T, m *model.Model) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Doc   *model.Doc
		Alloc model.IDAlloc
	}{m.Doc(), m.Alloc})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// run applies ops that must succeed and checks the input is untouched.
func run(t *testing.T, m *model.Model, s string) *Result {
	t.Helper()
	before := snapshot(t, m)
	res, err := Apply(m, rawOps(t, s))
	if err != nil {
		t.Fatalf("Apply(%s): %v", s, err)
	}
	if err := res.Model.Check(); err != nil {
		t.Fatalf("result model is inconsistent: %v", err)
	}
	if snapshot(t, m) != before {
		t.Fatalf("Apply changed its input model")
	}
	return res
}

// runErr applies ops that must fail and checks the input is unchanged
// (atomicity).
func runErr(t *testing.T, m *model.Model, s string) *model.Error {
	t.Helper()
	before := snapshot(t, m)
	res, err := Apply(m, rawOps(t, s))
	if err == nil {
		t.Fatalf("Apply(%s) succeeded with %q; want an error", s, res.Lines)
	}
	var e *model.Error
	if !errors.As(err, &e) {
		t.Fatalf("Apply(%s): %v is not a *model.Error", s, err)
	}
	if snapshot(t, m) != before {
		t.Fatalf("failed Apply(%s) changed the input model", s)
	}
	return e
}

func wantErr(t *testing.T, m *model.Model, s, code string, index int, substr string) {
	t.Helper()
	e := runErr(t, m, s)
	if e.Code != code || e.OpIndex != index || !strings.Contains(e.Message, substr) {
		t.Errorf("Apply(%s) = %v; want %s at op %d containing %q", s, e, code, index, substr)
	}
}

func wantLines(t *testing.T, res *Result, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("lines:\n got %q\nwant %q", res.Lines, want)
	}
}

func wantEq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v; want %v", what, got, want)
	}
}

const entityOps = `[
 {"op":"add_group","name":"body","origin":[0,24,0],"as":"$body"},
 {"op":"add_cube","name":"torso","parent":"$body","from":[-4,12,-2],"size":[8,12,4]},
 {"op":"add_group","name":"head","parent":"$body","origin":[0,24,-2],"as":"$head"},
 {"op":"add_cube","name":"skull","parent":"$head","from":[-4,24,-6],"size":[8,8,8]},
 {"op":"add_cube","name":"ear_l","parent":"$head","from":[-4,32,-3],"size":[2,3,1]}
]`

func emptyEntity() *model.Model {
	m := model.New("entity/wolf", "wolf", model.KindEntity)
	m.Textures = []*model.Texture{{ID: "t1", Name: "wolf", Image: image.NewNRGBA(image.Rect(0, 0, 64, 64))}}
	return m
}

// newEntity returns g1 body{c1 torso, g2 head{c2 skull, c3 ear_l}}.
func newEntity(t *testing.T) *model.Model { return run(t, emptyEntity(), entityOps).Model }

func newBlock() *model.Model {
	m := model.New("block/lamp", "lamp", model.KindBlock)
	m.Textures = []*model.Texture{{ID: "t1", Name: "lamp"}, {ID: "t2", Name: "glow"}}
	return m
}

// ---- add_group / add_cube -----------------------------------------------------

func TestAddEntity(t *testing.T) {
	res := run(t, emptyEntity(), entityOps)
	wantLines(t, res,
		"+ g1 body pivot(0,24,0) in root",
		"+ c1 torso 8x12x4 at(-4,12,-2) in g1 uv(0,0)",
		"+ g2 head pivot(0,24,-2) in g1",
		"+ c2 skull 8x8x8 at(-4,24,-6) in g2 uv(24,0)",
		"+ c3 ear_l 2x3x1 at(-4,32,-3) in g2 uv(56,0)",
	)
	wantEq(t, "aliases", res.Aliases, map[string]string{"$body": "g1", "$head": "g2"})
	wantEq(t, "touched", res.Touched, []string{"c1", "c2", "c3", "g1", "g2"})
	wantEq(t, "deleted", res.Deleted, []string{})
	m := res.Model
	c1 := m.Cubes["c1"]
	wantEq(t, "entity cube origin (parent's)", c1.Origin, model.Vec3{0, 24, 0})
	wantEq(t, "synced north UV", c1.Faces[model.North].UV, [4]float64{4, 4, 12, 16})
	wantEq(t, "face texture", c1.Faces[model.Up].Texture, "t1")

	res = run(t, m, `[
	 {"op":"add_group","name":"neck","parent":"g1","rotation":[10,0,0],"visible":false,"index":0},
	 {"op":"add_cube","name":"tail","from":[-1,10,6],"size":[2,8,2],"uv_offset":[10,20],"mirror":true,"inflate":0.25}]`)
	wantLines(t, res,
		"+ g3 neck pivot(0,24,0) in g1 rot(10,0,0) hidden",
		"+ c4 tail 2x8x2 at(-1,10,6) in root uv(10,20) inflate(0.25) mirror",
	)
	wantEq(t, "index 0", res.Model.Groups["g1"].Children[0], "g3")
	wantEq(t, "root origin", res.Model.Cubes["c4"].Origin, model.Vec3{})
}

func TestAddCubeBlockDefaults(t *testing.T) {
	res := run(t, newBlock(), `[
	 {"op":"add_cube","name":"base","from":[0,0,0],"size":[16,4,16]},
	 {"op":"add_cube","from":[4,4,4],"size":[8,8,8],"faces":{"all":{"texture":"t2"},
	   "north":{"uv":[0,0,4,4],"rotation":90,"cullface":"north","tintindex":0},"down":{"enabled":false}}}]`)
	wantLines(t, res, "+ c1 base 16x4x16 at(0,0,0) in root", "+ c2 cube 8x8x8 at(4,4,4) in root")
	c1, c2 := res.Model.Cubes["c1"], res.Model.Cubes["c2"]
	wantEq(t, "block origin (center)", c1.Origin, model.Vec3{8, 2, 8})
	for d, uv := range map[model.Dir][4]float64{
		model.Down: {0, 0, 16, 16}, model.Up: {0, 0, 16, 16}, model.North: {0, 12, 16, 16},
		model.South: {0, 12, 16, 16}, model.West: {0, 12, 16, 16}, model.East: {0, 12, 16, 16},
	} {
		f := c1.Faces[d]
		if f.UV != uv || f.Texture != "t1" || f.TintIndex != -1 || !f.Enabled {
			t.Errorf("c1 %s face = %+v; want default UV %v, texture t1", d, f, uv)
		}
	}
	n := c2.Faces[model.North]
	wantEq(t, "north", [5]any{n.UV, n.Rotation, n.Cullface, n.TintIndex, n.Texture}, [5]any{[4]float64{0, 0, 4, 4}, 90, "north", 0, "t2"})
	wantEq(t, "down enabled", c2.Faces[model.Down].Enabled, false)
	wantEq(t, "east texture from all", c2.Faces[model.East].Texture, "t2")
}

func TestDefaultFaceUVs(t *testing.T) {
	uv := DefaultFaceUVs(model.Vec3{2, 0, 4}, model.Vec3{4, 8, 2}, 32, 32)
	wantEq(t, "north x2", uv[model.North], [4]float64{20, 16, 28, 32})
	wantEq(t, "down x2", uv[model.Down], [4]float64{4, 20, 12, 24})
	wantEq(t, "east x2", uv[model.East], [4]float64{20, 16, 24, 32})
	uv = DefaultFaceUVs(model.Vec3{-4, 0, 0}, model.Vec3{8, 1, 1}, 16, 16)
	wantEq(t, "clamped up", uv[model.Up], [4]float64{0, 0, 4, 1})
}

func TestAddCubeNoBoxSpace(t *testing.T) {
	m := model.New("entity/x", "x", model.KindEntity)
	m.TexW, m.TexH = 16, 16
	res := run(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[8,8,8]}]`)
	wantLines(t, res,
		"+ c1 cube 8x8x8 at(0,0,0) in root uv(0,0)",
		"! c1 cube: no free box UV space in 16x16 (needs at least 32x16); left at uv(0,0)",
	)
}

func TestAddErrors(t *testing.T) {
	m := newEntity(t)
	wantErr(t, m, `[{"op":"add_group"}]`, model.CodeInvalidOp, 0, `missing "name"`)
	wantErr(t, m, `[{"op":"add_group","name":""}]`, model.CodeInvalidOp, 0, "empty")
	wantErr(t, m, `[{"op":"add_group","name":"x","parent":"g9"}]`, model.CodeNotFound, 0, "g9")
	wantErr(t, m, `[{"op":"add_group","name":"x","parent":"c1"}]`, model.CodeInvalidOp, 0, "is a cube")
	wantErr(t, m, `[{"op":"add_cube","size":[1,1,1]}]`, model.CodeInvalidOp, 0, `missing "from"`)
	wantErr(t, m, `[{"op":"add_cube","from":[0,0,0]}]`, model.CodeInvalidOp, 0, `missing "size"`)
	wantErr(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[1,-1,1]}]`, model.CodeInvalidOp, 0, ">= 0")
	wantErr(t, m, `[{"op":"add_cube","from":[0,0],"size":[1,1,1]}]`, model.CodeInvalidOp, 0, "3 numbers")
	wantErr(t, m, `[{"op":"add_cube","from":[0,"a",0],"size":[1,1,1]}]`, model.CodeInvalidOp, 0, "3 numbers")
	wantErr(t, m, `[{"op":"add_cube","from":[1e999,0,0],"size":[1,1,1]}]`, model.CodeInvalidOp, 0, "3 numbers")
	wantErr(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"faces":{"all":{"enabled":false}}}]`, model.CodeInvalidOp, 0, "uv_offset")
	b := newBlock()
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"mirror":true}]`, model.CodeInvalidOp, 0, "box UV")
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"uv_offset":[0,0]}]`, model.CodeInvalidOp, 0, "box UV")
	for _, faces := range []string{`{"front":{}}`, `{"north":{"rotation":45}}`, `{"north":{"cullface":"top"}}`, `{"north":{"uvs":[0,0,1,1]}}`, `{"north":5}`, `{}`, `{"north":{"tintindex":-2}}`} {
		wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"faces":`+faces+`}]`, model.CodeInvalidOp, 0, "faces")
	}
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"faces":{"north":{"texture":"t9"}}}]`, model.CodeNotFound, 0, "t9")
}

// ---- delete -------------------------------------------------------------------

func TestDelete(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"delete","ids":["g2","c3"]}]`)
	wantLines(t, res, "- g2 head (+2 children)")
	wantEq(t, "deleted", res.Deleted, []string{"c2", "c3", "g2"})
	wantEq(t, "touched", res.Touched, []string{})

	res = run(t, m, `[{"op":"delete","ids":["c3"]},{"op":"delete","ids":"c1"}]`)
	wantLines(t, res, "- c3 ear_l", "- c1 torso")

	res = run(t, m, `[{"op":"delete","ids":["t1"]}]`)
	wantLines(t, res, "- t1 wolf (was used by 3 cubes)")
	wantEq(t, "textures", len(res.Model.Textures), 0)
	wantEq(t, "face texture cleared", res.Model.Cubes["c1"].Faces[model.North].Texture, "")
	wantEq(t, "deleted", res.Deleted, []string{"t1"})

	// A part added and deleted in the same batch leaves nothing behind.
	res = run(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"as":"$x"},{"op":"delete","ids":["$x"]}]`)
	wantLines(t, res)
	wantEq(t, "aliases", res.Aliases, map[string]string{})

	wantErr(t, m, `[{"op":"delete","ids":["c9"]}]`, model.CodeNotFound, 0, "c9")
	wantErr(t, m, `[{"op":"delete","ids":[]}]`, model.CodeInvalidOp, 0, "empty")
	wantErr(t, m, `[{"op":"delete","ids":["c1","c1"]}]`, model.CodeInvalidOp, 0, "twice")
	wantErr(t, m, `[{"op":"delete"}]`, model.CodeInvalidOp, 0, `missing "ids"`)
}

func TestDeleteTexturePerFace(t *testing.T) {
	m := run(t, newBlock(), `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"faces":{"north":{"texture":"t2"}}},
		{"op":"add_cube","from":[0,0,0],"size":[1,1,1]}]`).Model
	res := run(t, m, `[{"op":"delete","ids":["t2"]}]`)
	wantLines(t, res, "- t2 glow (was used by 1 cube)")
	wantEq(t, "cleared", res.Model.Cubes["c1"].Faces[model.North].Texture, "")
	wantEq(t, "kept", res.Model.Cubes["c1"].Faces[model.South].Texture, "t1")
}

// ---- duplicate ----------------------------------------------------------------

func TestDuplicate(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"duplicate","ids":["c3"],"offset":[6,0,0],"as":"$ear2"}]`)
	wantLines(t, res, "+ c4 ear_l 2x3x1 at(2,32,-3) in g2 uv(56,0)")
	wantEq(t, "aliases", res.Aliases, map[string]string{"$ear2": "c4"})
	wantEq(t, "children", res.Model.Groups["g2"].Children, []string{"c2", "c3", "c4"})
	if c3, c4 := res.Model.Cubes["c3"], res.Model.Cubes["c4"]; c3.UUID == c4.UUID || c4.Origin != c3.Origin.Add(model.Vec3{6, 0, 0}) {
		t.Errorf("copy UUID/origin wrong: %+v", c4)
	}

	res = run(t, m, `[{"op":"duplicate","ids":["g2"],"parent":""}]`)
	wantLines(t, res,
		"+ g3 head pivot(0,24,-2) in root",
		"+ c4 skull 8x8x8 at(-4,24,-6) in g3 uv(24,0)",
		"+ c5 ear_l 2x3x1 at(-4,32,-3) in g3 uv(56,0)",
	)
	wantEq(t, "root", res.Model.Root, []string{"g1", "g3"})

	res = run(t, m, `[{"op":"duplicate","ids":["c1","c2"],"as":["$a","$b"]}]`)
	wantEq(t, "aliases", res.Aliases, map[string]string{"$a": "c4", "$b": "c5"})
	wantEq(t, "g1", res.Model.Groups["g1"].Children, []string{"c1", "c4", "g2"})
	wantEq(t, "g2", res.Model.Groups["g2"].Children, []string{"c2", "c5", "c3"})

	// Copying a group into its own subtree copies the subtree as it was.
	res = run(t, m, `[{"op":"duplicate","ids":["g1"],"parent":"g2"}]`)
	wantEq(t, "new lines", len(res.Lines), 5)
	wantEq(t, "g2", res.Model.Groups["g2"].Children, []string{"c2", "c3", "g3"})

	wantErr(t, m, `[{"op":"duplicate","ids":["c1","c2"],"as":"$a"}]`, model.CodeInvalidOp, 0, "array")
	wantErr(t, m, `[{"op":"duplicate","ids":["c1","c2"],"as":["$a"]}]`, model.CodeInvalidOp, 0, "aliases")
	wantErr(t, m, `[{"op":"duplicate","ids":["c1"],"parent":"c2"}]`, model.CodeInvalidOp, 0, "is a cube")
}

// ---- set ----------------------------------------------------------------------

func TestSet(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"set","id":"c2","size":[8,8,7],"from":[null,null,-4]}]`)
	wantLines(t, res, "~ c2 skull size(8,8,7) from(-4,24,-4)")
	wantEq(t, "resynced box UV", res.Model.Cubes["c2"].Faces[model.North].UV, [4]float64{31, 7, 39, 15})

	res = run(t, m, `[{"op":"set","id":"g2","move":[1,0,0]}]`)
	wantLines(t, res, "~ g2 head origin(1,24,-2) (+2 children moved)")
	wantEq(t, "moved child", res.Model.Cubes["c3"].From, model.Vec3{-3, 32, -3})
	wantEq(t, "touched", res.Touched, []string{"c2", "c3", "g2"})

	// A listed child inside a listed group moves once.
	res = run(t, m, `[{"op":"set","ids":["g2","c2"],"move":[0,1,null]}]`)
	wantLines(t, res, "~ g2 head origin(0,25,-2) (+1 child moved)", "~ c2 skull from(-4,25,-6) origin(0,25,-2)")

	res = run(t, m, `[{"op":"set","id":"c3","mirror":true,"uv_offset":[null,20]},{"op":"set","ids":["g2"],"name":"face","visible":false}]`)
	wantLines(t, res, "~ c3 ear_l mirror(true) uv_offset(56,20)", "~ g2 face name(face) visible(false)")

	res = run(t, m, `[{"op":"set","id":"c1","name":"torso","rotation":[0,0,0]}]`)
	wantLines(t, res)
	wantEq(t, "touched", res.Touched, []string{})

	wantErr(t, m, `[{"op":"set","ids":["g2"],"size":[1,1,1]}]`, model.CodeInvalidOp, 0, "groups take only")
	wantErr(t, m, `[{"op":"set","id":"c1","faces":{"north":{"uv":[0,0,1,1]}}}]`, model.CodeInvalidOp, 0, "uv_offset")
	wantErr(t, m, `[{"op":"set","id":"c1","ids":["c2"],"name":"x"}]`, model.CodeInvalidOp, 0, "not both")
	wantErr(t, m, `[{"op":"set","id":"c1"}]`, model.CodeInvalidOp, 0, "nothing to set")
	wantErr(t, m, `[{"op":"set","name":"x"}]`, model.CodeInvalidOp, 0, `missing "ids"`)
	wantErr(t, m, `[{"op":"set","id":"c1","size":[null,-1,null]}]`, model.CodeInvalidOp, 0, ">= 0")
	wantErr(t, m, `[{"op":"set","id":"c9","name":"x"}]`, model.CodeNotFound, 0, "c9")
	wantErr(t, m, `[{"op":"set","id":"t1","name":"x"}]`, model.CodeInvalidOp, 0, "texture")
}

func TestSetPerFace(t *testing.T) {
	m := run(t, newBlock(), `[{"op":"add_cube","name":"base","from":[0,0,0],"size":[16,4,16]}]`).Model
	res := run(t, m, `[{"op":"set","id":"c1","faces":{"all":{"tintindex":1},"north":{"uv":[null,0,null,4],"texture":""}}}]`)
	wantLines(t, res, "~ c1 base faces(all)")
	n := res.Model.Cubes["c1"].Faces[model.North]
	wantEq(t, "north", [3]any{n.UV, n.Texture, n.TintIndex}, [3]any{[4]float64{0, 0, 16, 4}, "", 1})

	res = run(t, m, `[{"op":"set","id":"c1","faces":{"up":{"enabled":false}},"from":[0,1,0]}]`)
	wantLines(t, res, "~ c1 base from(0,1,0) faces(up)")

	wantErr(t, m, `[{"op":"set","id":"c1","mirror":false}]`, model.CodeInvalidOp, 0, "box UV")
	wantErr(t, m, `[{"op":"set","id":"c1","uv_offset":[0,0]}]`, model.CodeInvalidOp, 0, "box UV")
}

// TestElementFlags covers shade and light_emission: stored in Cube.Extra,
// reported in the lines, copied by duplicate, rejected for entity models,
// groups and bad values.
func TestElementFlags(t *testing.T) {
	m := run(t, newBlock(), `[{"op":"add_group","name":"top"},{"op":"add_cube","name":"base","from":[0,0,0],"size":[16,4,16]}]`).Model
	res := run(t, m, `[{"op":"add_cube","name":"flame","from":[7,4,7],"size":[2,3,2],"shade":false,"light_emission":12}]`)
	wantLines(t, res, "+ c2 flame 2x3x2 at(7,4,7) in root shade(false) light_emission(12)")
	c := res.Model.Cubes["c2"]
	wantEq(t, "flags", [2]any{c.Shade(), c.LightEmission()}, [2]any{false, 12})
	wantEq(t, "extra", [2]string{string(c.Extra["shade"]), string(c.Extra["light_emission"])}, [2]string{"false", "12"})
	if m.Cubes["c2"] != nil || m.Cubes["c1"].Extra != nil {
		t.Fatal("Apply changed its input model")
	}

	m = res.Model
	res = run(t, m, `[{"op":"set","ids":["c1","c2"],"shade":false,"light_emission":3}]`)
	wantLines(t, res, "~ c1 base shade(false) light_emission(3)", "~ c2 flame light_emission(3)")
	wantEq(t, "input kept", m.Cubes["c2"].LightEmission(), 12)

	// Defaults remove the keys; setting the current values changes nothing.
	res = run(t, m, `[{"op":"set","id":"c2","shade":true,"light_emission":0}]`)
	wantLines(t, res, "~ c2 flame shade(true) light_emission(0)")
	wantEq(t, "cleared", len(res.Model.Cubes["c2"].Extra), 0)
	wantLines(t, run(t, m, `[{"op":"set","id":"c2","shade":false,"light_emission":12}]`))

	res = run(t, m, `[{"op":"duplicate","ids":["c2"],"offset":[2,0,0]}]`)
	wantLines(t, res, "+ c3 flame 2x3x2 at(9,4,7) in root shade(false) light_emission(12)")

	wantErr(t, m, `[{"op":"set","id":"c2","light_emission":16}]`, model.CodeInvalidOp, 0, "0 to 15")
	wantErr(t, m, `[{"op":"set","id":"c2","light_emission":2.5}]`, model.CodeInvalidOp, 0, "whole number")
	wantErr(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"shade":"no"}]`, model.CodeInvalidOp, 0, "true or false")
	wantErr(t, m, `[{"op":"set","id":"g1","shade":false}]`, model.CodeInvalidOp, 0, "groups take only")

	e := newEntity(t)
	wantErr(t, e, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"light_emission":5}]`, model.CodeInvalidOp, 0, "block and item models only")
	wantErr(t, e, `[{"op":"set","id":"c1","shade":false}]`, model.CodeInvalidOp, 0, "block and item models only")
}

// ---- reparent -----------------------------------------------------------------

func TestReparent(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"reparent","ids":["c3"],"parent":"g1"}]`)
	wantLines(t, res, "~ c3 ear_l parent g1")
	wantEq(t, "g1", res.Model.Groups["g1"].Children, []string{"c1", "g2", "c3"})
	wantEq(t, "coordinates kept", res.Model.Cubes["c3"].From, m.Cubes["c3"].From)

	res = run(t, m, `[{"op":"reparent","ids":["g2"],"parent":"g1","index":0}]`)
	wantLines(t, res, "~ g2 head index 0")
	wantEq(t, "g1", res.Model.Groups["g1"].Children, []string{"g2", "c1"})

	res = run(t, m, `[{"op":"reparent","ids":["c1","c3"],"parent":""}]`)
	wantLines(t, res, "~ c1 torso parent root", "~ c3 ear_l parent root")
	wantEq(t, "root", res.Model.Root, []string{"g1", "c1", "c3"})

	wantLines(t, run(t, m, `[{"op":"reparent","ids":["c1"],"parent":"g1"}]`))

	wantErr(t, m, `[{"op":"reparent","ids":["g1"],"parent":"g2"}]`, model.CodeInvalidOp, 0, "cycle")
	wantErr(t, m, `[{"op":"reparent","ids":["g2"],"parent":"g2"}]`, model.CodeInvalidOp, 0, "itself")
	wantErr(t, m, `[{"op":"reparent","ids":["c1"]}]`, model.CodeInvalidOp, 0, `missing "parent"`)
	wantErr(t, m, `[{"op":"reparent","ids":["c1"],"parent":"g7"}]`, model.CodeNotFound, 0, "g7")
}

// ---- mirror_copy --------------------------------------------------------------

func TestMirrorCopyEntity(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"mirror_copy","ids":["c3"],"as":"$ear_r"}]`)
	wantLines(t, res, "+ c4 ear_r 2x3x1 at(2,32,-3) in g2 uv(56,0) mirror")
	c4 := res.Model.Cubes["c4"]
	wantEq(t, "origin", c4.Origin, model.Vec3{0, 24, -2})
	wantEq(t, "mirrored box UV", c4.Faces[model.East].UV, model.BoxUVRects(c4.Size, c4.UVOffset, true)[model.East])
	wantEq(t, "g2", res.Model.Groups["g2"].Children, []string{"c2", "c3", "c4"})
	wantEq(t, "aliases", res.Aliases, map[string]string{"$ear_r": "c4"})

	res = run(t, m, `[{"op":"set","id":"g2","rotation":[10,20,30],"origin":[2,24,-2]},{"op":"mirror_copy","ids":["g2"]}]`)
	wantLines(t, res,
		"~ g2 head origin(2,24,-2) rotation(10,20,30)",
		"+ g3 head_mirror pivot(-2,24,-2) in g1 rot(10,-20,-30)",
		"+ c4 skull 8x8x8 at(-4,24,-6) in g3 uv(24,0) mirror",
		"+ c5 ear_r 2x3x1 at(2,32,-3) in g3 uv(56,0) mirror",
	)
	wantEq(t, "g1", res.Model.Groups["g1"].Children, []string{"c1", "g2", "g3"})

	res = run(t, m, `[{"op":"mirror_copy","ids":["c3"],"axis":"z","center":2,"rename":false}]`)
	wantLines(t, res, "+ c4 ear_l 2x3x1 at(-4,32,6) in g2 uv(56,0) mirror")
	wantEq(t, "z origin", res.Model.Cubes["c4"].Origin, model.Vec3{0, 24, 6})

	wantEq(t, "rot x", mirrorRotation(model.Vec3{10, 20, 30}, 0), model.Vec3{10, -20, -30})
	wantEq(t, "rot y", mirrorRotation(model.Vec3{10, 20, 30}, 1), model.Vec3{-10, 20, -30})
	wantEq(t, "rot z", mirrorRotation(model.Vec3{10, 20, 30}, 2), model.Vec3{-10, -20, 30})

	wantErr(t, m, `[{"op":"mirror_copy","ids":["c3"],"axis":"w"}]`, model.CodeInvalidOp, 0, "axis")
	wantErr(t, m, `[{"op":"mirror_copy"}]`, model.CodeInvalidOp, 0, `missing "ids"`)
}

func TestMirrorCopyPerFace(t *testing.T) {
	m := run(t, newBlock(), `[{"op":"add_cube","name":"wall_l","from":[0,0,0],"size":[4,8,16],
	  "faces":{"east":{"uv":[1,2,3,4],"cullface":"east","tintindex":0},"north":{"rotation":90}}}]`).Model
	res := run(t, m, `[{"op":"mirror_copy","ids":["c1"],"center":8}]`)
	wantLines(t, res, "+ c2 wall_r 4x8x16 at(12,0,0) in root")
	c2 := res.Model.Cubes["c2"]
	wantEq(t, "origin", c2.Origin, model.Vec3{14, 4, 8})
	w := c2.Faces[model.West]
	wantEq(t, "west (was east)", [3]any{w.UV, w.Cullface, w.TintIndex}, [3]any{[4]float64{3, 2, 1, 4}, "west", 0})
	if e := res.Model.Cubes["c1"].Faces[model.East]; e.UV != [4]float64{1, 2, 3, 4} || e.Cullface != "east" {
		t.Errorf("original face changed: %+v", e)
	}
	for _, tc := range []struct {
		axis string
		want map[model.Dir][4]float64
	}{
		{"x", map[model.Dir][4]float64{model.East: {16, 8, 0, 16}, model.North: {12, 16, 16, 8}, model.South: {4, 8, 0, 16}, model.Up: {4, 0, 0, 16}, model.Down: {4, 0, 0, 16}}},
		{"y", map[model.Dir][4]float64{model.East: {1, 4, 3, 2}, model.North: {16, 8, 12, 16}, model.Up: {0, 16, 4, 0}, model.Down: {0, 16, 4, 0}}},
		{"z", map[model.Dir][4]float64{model.East: {3, 2, 1, 4}, model.North: {4, 8, 0, 16}, model.South: {12, 16, 16, 8}, model.Up: {0, 16, 4, 0}}},
	} {
		res := run(t, m, `[{"op":"mirror_copy","ids":["c1"],"axis":"`+tc.axis+`","center":8}]`)
		c := res.Model.Cubes["c2"]
		for d, uv := range tc.want {
			if c.Faces[d].UV != uv {
				t.Errorf("axis %s: %s UV = %v; want %v", tc.axis, d, c.Faces[d].UV, uv)
			}
		}
		if tc.axis != "x" && c.Faces[model.East].Cullface != "east" {
			t.Errorf("axis %s: east cullface = %q", tc.axis, c.Faces[model.East].Cullface)
		}
	}
	// Block bounds are checked on the copy.
	wantErr(t, m, `[{"op":"mirror_copy","ids":["c1"],"center":-14}]`, model.CodeInvalidOp, 0, "-16..32")
}

func TestMirrorName(t *testing.T) {
	long := strings.Repeat("a", 64)
	for _, tc := range []struct {
		in   string
		top  bool
		want string
	}{
		{"ear_l", true, "ear_r"}, {"left_leg", true, "right_leg"}, {"LeftArm", true, "RightArm"},
		{"ARM_LEFT", true, "ARM_RIGHT"}, {"l_arm", true, "r_arm"}, {"leg_r_2", true, "leg_l_2"},
		{"arm_R", true, "arm_L"}, {"right", true, "left"}, {"leftover", true, "leftover_mirror"},
		{"body", true, "body_mirror"}, {"body", false, "body"}, {"armL", true, "armL_mirror"},
		{"left.right", false, "right.left"}, {long, true, long[:57] + "_mirror"},
	} {
		if got := mirrorName(tc.in, tc.top); got != tc.want {
			t.Errorf("mirrorName(%q, %v) = %q; want %q", tc.in, tc.top, got, tc.want)
		}
	}
}

// ---- auto_uv / PackBoxUV --------------------------------------------------------

const packOps = `[
 {"op":"add_cube","name":"a","from":[0,0,0],"size":[8,8,8],"uv_offset":[0,0]},
 {"op":"add_cube","name":"b","from":[0,0,0],"size":[4,12,4],"uv_offset":[0,0]},
 {"op":"add_cube","name":"c","from":[0,0,0],"size":[2,2,2],"uv_offset":[0,0]},
 {"op":"add_cube","name":"d","from":[0,0,0],"size":[6,1,3],"uv_offset":[0,0]},
 {"op":"add_cube","name":"e","from":[0,0,0],"size":[0,5,0],"uv_offset":[0,0]}
]`

func offsets(m *model.Model) map[string][2]float64 {
	out := map[string][2]float64{}
	for id, c := range m.Cubes {
		out[id] = c.UVOffset
	}
	return out
}

func TestPackBoxUV(t *testing.T) {
	m := run(t, model.New("entity/p", "p", model.KindEntity), packOps).Model
	m1, m2 := m.Clone(), m.Clone()
	if err := PackBoxUV(m1, nil); err != nil {
		t.Fatal(err)
	}
	if err := PackBoxUV(m2, []string{}); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]float64{"c1": {0, 0}, "c2": {32, 0}, "c3": {48, 0}, "c4": {0, 16}, "c5": {0, 0}}
	wantEq(t, "offsets", offsets(m1), want)
	wantEq(t, "deterministic", offsets(m2), want)
	for id, c := range m1.Cubes {
		r := footRect(c)
		if r.x1 < 0 || r.y1 < 0 || r.x2 > m1.TexW || r.y2 > m1.TexH {
			t.Errorf("%s outside: %+v", id, r)
		}
		for id2, c2 := range m1.Cubes {
			if id < id2 && r.overlaps(footRect(c2)) {
				t.Errorf("%s overlaps %s", id, id2)
			}
		}
		wantEq(t, id+" synced", c.Faces[model.North].UV, model.BoxUVRects(c.Size, c.UVOffset, c.Mirror)[model.North])
	}

	// Only listed cubes move; the others are obstacles.
	m3 := m.Clone()
	if err := PackBoxUV(m3, []string{"c3"}); err != nil {
		t.Fatal(err)
	}
	wantEq(t, "listed only", offsets(m3), map[string][2]float64{"c1": {0, 0}, "c2": {0, 0}, "c3": {32, 0}, "c4": {0, 0}, "c5": {0, 0}})

	small := model.New("entity/s", "s", model.KindEntity)
	small.TexW, small.TexH = 16, 16
	small = run(t, small, `[{"op":"add_cube","from":[0,0,0],"size":[8,8,8],"uv_offset":[0,0]}]`).Model
	err := PackBoxUV(small, nil)
	if model.CodeOf(err) != model.CodeInvalidOp || !strings.Contains(err.Error(), "needs at least 32x16") {
		t.Errorf("PackBoxUV too small = %v", err)
	}
	if model.CodeOf(PackBoxUV(newBlock(), nil)) != model.CodeInvalidOp {
		t.Error("PackBoxUV on a per-face model should fail")
	}
	if model.CodeOf(PackBoxUV(m.Clone(), []string{"c99"})) != model.CodeNotFound {
		t.Error("PackBoxUV with an unknown ID should fail with NOT_FOUND")
	}
	wantErr(t, small, `[{"op":"auto_uv"}]`, model.CodeInvalidOp, 0, "needs at least 32x16 (set_model texture_size, then auto_uv)")
}

func TestAutoUV(t *testing.T) {
	m := run(t, model.New("entity/p", "p", model.KindEntity), packOps).Model
	res := run(t, m, `[{"op":"auto_uv"}]`)
	wantLines(t, res, "~ c2 b uv_offset(32,0)", "~ c3 c uv_offset(48,0)", "~ c4 d uv_offset(0,16)")

	b := run(t, newBlock(), `[{"op":"add_cube","name":"base","from":[0,0,0],"size":[16,4,16],"faces":{"north":{"uv":[1,1,2,2]}}}]`).Model
	res = run(t, b, `[{"op":"auto_uv","ids":["c1"]}]`)
	wantLines(t, res, "~ c1 base faces(north)")
	wantEq(t, "reset", res.Model.Cubes["c1"].Faces[model.North].UV, [4]float64{0, 12, 16, 16})
}

// ---- set_model ----------------------------------------------------------------

func TestSetModel(t *testing.T) {
	m := newEntity(t)
	res := run(t, m, `[{"op":"set_model","name":"dog","texture_size":[128,64]}]`)
	wantLines(t, res, "~ model name(dog) texture_size(128,64)")
	wantEq(t, "size", [2]int{res.Model.TexW, res.Model.TexH}, [2]int{128, 64})

	res = run(t, m, `[{"op":"set_model","texture_size":[16,16]}]`)
	wantLines(t, res, "~ model texture_size(16,16)", "! 3 cubes have UVs outside the 16x16 texture space (query uv_layout to see them)")

	wantLines(t, run(t, m, `[{"op":"set_model","name":"wolf","texture_size":[64,64]}]`))
	for _, s := range []string{`[0,64]`, `[64.5,64]`, `[4097,64]`, `[64]`, `"64x64"`} {
		wantErr(t, m, `[{"op":"set_model","texture_size":`+s+`}]`, model.CodeInvalidOp, 0, "texture_size")
	}
	wantErr(t, m, `[{"op":"set_model"}]`, model.CodeInvalidOp, 0, "nothing to change")
	wantErr(t, m, `[{"op":"set_model","name":""}]`, model.CodeInvalidOp, 0, "empty")
	wantErr(t, m, `[{"op":"set_model","gui_light":"front"}]`, model.CodeInvalidOp, 0, "block and item models")

	b := newBlock()
	res = run(t, b, `[{"op":"set_model","gui_light":"front"}]`)
	wantLines(t, res, "~ model gui_light(front)")
	wantEq(t, "front", res.Model.FrontGUILight(), true)
	wantLines(t, run(t, res.Model, `[{"op":"set_model","gui_light":"side"}]`), "~ model gui_light(side)")
	wantLines(t, run(t, b, `[{"op":"set_model","gui_light":"side"}]`))
	wantErr(t, b, `[{"op":"set_model","gui_light":"up"}]`, model.CodeInvalidOp, 0, `"side"`)
}

// ---- set_display --------------------------------------------------------------

func TestSetDisplay(t *testing.T) {
	m := newBlock()
	res := run(t, m, `[{"op":"set_display","slot":"gui","rotation":[30,225,0],"translation":[0,0,0],"scale":[0.625,0.625,0.625]},
		{"op":"set_display","slot":"head","translation":[0,13,7]}]`)
	wantLines(t, res,
		"~ display gui rotation(30,225,0) translation(0,0,0) scale(0.625,0.625,0.625)",
		"~ display head rotation(0,0,0) translation(0,13,7) scale(1,1,1)") // a new slot starts from the identity
	wantEq(t, "touched", res.Touched, []string{})
	disp := res.Model.Display()
	wantEq(t, "gui", disp["gui"], model.DisplayTransform{Rotation: model.Vec3{30, 225, 0}, Scale: model.Vec3{0.625, 0.625, 0.625}})
	wantEq(t, "json", string(res.Model.Extra["display"]),
		`{"head":{"rotation":[0,0,0],"translation":[0,13,7],"scale":[1,1,1]},"gui":{"rotation":[30,225,0],"translation":[0,0,0],"scale":[0.625,0.625,0.625]}}`)

	// null keeps a component; one line per slot even when several ops change it.
	m = res.Model
	res = run(t, m, `[{"op":"set_display","slot":"gui","rotation":[null,45,null]},{"op":"set_display","slot":"gui","scale":[0.5,0.5,0.5]}]`)
	wantLines(t, res, "~ display gui rotation(30,45,0) translation(0,0,0) scale(0.5,0.5,0.5)")
	wantLines(t, run(t, m, `[{"op":"set_display","slot":"gui","scale":[0.625,0.625,0.625]}]`)) // no change

	// reset removes the slot; the last one removes the key.
	res = run(t, m, `[{"op":"set_display","slot":"head","reset":true},{"op":"set_display","slot":"fixed","reset":true}]`)
	wantLines(t, res, "~ display head reset (the parent model's transform applies)")
	res = run(t, res.Model, `[{"op":"set_display","slot":"gui","reset":true}]`)
	wantEq(t, "no display key", res.Model.Extra["display"] == nil, true)

	wantErr(t, m, `[{"op":"set_display","slot":"hand","scale":[1,1,1]}]`, model.CodeInvalidOp, 0, `unknown slot "hand"`)
	wantErr(t, m, `[{"op":"set_display","scale":[1,1,1]}]`, model.CodeInvalidOp, 0, `missing "slot"`)
	wantErr(t, m, `[{"op":"set_display","slot":"gui"}]`, model.CodeInvalidOp, 0, "nothing to change")
	wantErr(t, m, `[{"op":"set_display","slot":"gui","reset":true,"scale":[1,1,1]}]`, model.CodeInvalidOp, 0, `"reset" removes the slot`)
	wantErr(t, m, `[{"op":"set_display","slot":"gui","translation":[0,81,0]}]`, model.CodeInvalidOp, 0, "within -80..80")
	wantErr(t, m, `[{"op":"set_display","slot":"gui","scale":[-4.5,1,1]}]`, model.CodeInvalidOp, 0, "within -4..4")
	wantErr(t, m, `[{"op":"set_display","slot":"gui","rotation":[0,0]}]`, model.CodeInvalidOp, 0, "rotation")
	wantErr(t, m, `[{"op":"set_display","slot":"gui","pivot":[0,0,0]}]`, model.CodeInvalidOp, 0, "pivot")
	wantErr(t, newEntity(t), `[{"op":"set_display","slot":"gui","scale":[1,1,1]}]`, model.CodeInvalidOp, 0, "entity models have no display settings")
}

// ---- batch rules --------------------------------------------------------------

func TestAtomicity(t *testing.T) {
	m := newEntity(t)
	// runErr checks that the input model is unchanged after each failure.
	wantErr(t, m, `[{"op":"set","id":"c1","name":"x"},{"op":"add_cube","from":[0,0,0],"size":[1,1,1]},
		{"op":"delete","ids":["g2"]},{"op":"set","id":"c99","name":"y"}]`, model.CodeNotFound, 3, "c99")
	wantErr(t, m, `[{"op":"delete","ids":["t1"]},{"op":"set_model","texture_size":[8,8]},
		{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"rotation":[0,0,5]}]`, model.CodeInvalidOp, 2, "entity cubes can't rotate; rotate a group instead")
}

func TestKindRules(t *testing.T) {
	b := newBlock()
	wantErr(t, b, `[{"op":"add_group","name":"g","rotation":[0,45,0]}]`, model.CodeInvalidOp, 0, "can't rotate")
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"inflate":0.5}]`, model.CodeInvalidOp, 0, "inflate")
	wantErr(t, b, `[{"op":"add_cube","from":[-20,0,0],"size":[1,1,1]}]`, model.CodeInvalidOp, 0, "-16..32")
	wantErr(t, b, `[{"op":"add_cube","from":[30,0,0],"size":[4,1,1]}]`, model.CodeInvalidOp, 0, "-16..32")
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"rotation":[22.5,45,0]}]`, model.CodeInvalidOp, 0, "one axis")
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"rotation":[0,30,0]}]`, model.CodeInvalidOp, 0, "one axis")
	run(t, b, `[{"op":"add_cube","from":[-16,0,0],"size":[48,1,1],"rotation":[0,-22.5,0]}]`)
	// Intermediate states may break the rules; the op that broke a rule is blamed.
	run(t, b, `[{"op":"add_cube","from":[30,0,0],"size":[4,1,1],"as":"$c"},{"op":"set","id":"$c","from":[0,null,null]}]`)
	wantErr(t, b, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"as":"$c"},{"op":"set","id":"$c","inflate":1},
		{"op":"set","id":"$c","name":"x"}]`, model.CodeInvalidOp, 1, "inflate")
	gb := run(t, b, `[{"op":"add_group","name":"g"},{"op":"add_cube","parent":"g1","from":[0,0,0],"size":[1,1,1]}]`).Model
	wantErr(t, gb, `[{"op":"set","id":"g1","move":[40,0,0]}]`, model.CodeInvalidOp, 0, "-16..32")

	e := newEntity(t)
	wantErr(t, e, `[{"op":"set","id":"c1","rotation":[0,0,10]}]`, model.CodeInvalidOp, 0, "entity cubes can't rotate; rotate a group instead")
	run(t, e, `[{"op":"set","id":"g1","rotation":[0,0,10]}]`)
}

func TestStrictAndAliases(t *testing.T) {
	m := newEntity(t)
	wantErr(t, m, `[{"op":"add_cubes"}]`, model.CodeInvalidOp, 0, "unknown op")
	wantErr(t, m, `[{"op":"add_cube","from":[0,0,0],"size":[1,1,1],"nmae":"x"}]`, model.CodeInvalidOp, 0, `unknown field "nmae"`)
	wantErr(t, m, `[{"op":"set","id":"c1","name":"x"},42]`, model.CodeInvalidOp, 1, "JSON object")
	wantErr(t, m, `[{"name":"x"}]`, model.CodeInvalidOp, 0, `missing "op"`)
	wantErr(t, m, `[{"op":"add_group","name":"x","as":"x"}]`, model.CodeInvalidOp, 0, "alias")
	wantErr(t, m, `[{"op":"set","id":"$nope","name":"x"}]`, model.CodeInvalidOp, 0, "not defined")
	wantErr(t, m, `[{"op":"add_group","name":"x","as":"$x"},{"op":"add_group","name":"y","as":"$x"}]`, model.CodeInvalidOp, 1, "already defined")
	res := run(t, m, `[{"op":"add_group","name":"arm","as":"$arm"},{"op":"add_cube","parent":"$arm","from":[0,0,0],"size":[1,1,1],"as":"$c"},
		{"op":"set","id":"$c","name":"hand"}]`)
	wantEq(t, "aliases", res.Aliases, map[string]string{"$arm": "g3", "$c": "c4"})
	wantLines(t, res, "+ g3 arm pivot(0,0,0) in root", "+ c4 hand 1x1x1 at(0,0,0) in g3 uv(56,4)")
	wantLines(t, run(t, m, `[]`))
}

func TestValidate(t *testing.T) {
	e := newEntity(t)
	if err := Validate(e); err != nil {
		t.Fatalf("Validate(valid) = %v", err)
	}
	for name, edit := range map[string]func(m *model.Model){
		"cube rotation": func(m *model.Model) { m.Cubes["c2"].Rotation = model.Vec3{0, 5, 0} },
		"negative size": func(m *model.Model) { m.Cubes["c2"].Size[1] = -1 },
		"empty name":    func(m *model.Model) { m.Groups["g2"].Name = "" },
		"long name":     func(m *model.Model) { m.Groups["g2"].Name = strings.Repeat("x", 65) },
		"NaN":           func(m *model.Model) { m.Cubes["c1"].From[0] = math.NaN() },
		"texture size":  func(m *model.Model) { m.TexW = 0 },
		"texture big":   func(m *model.Model) { m.TexH = 4097 },
		"cycle":         func(m *model.Model) { m.Groups["g1"].Parent = "g2" },
	} {
		m := e.Clone()
		edit(m)
		if err := Validate(m); model.CodeOf(err) != model.CodeInvalidOp {
			t.Errorf("%s: Validate = %v; want INVALID_OP", name, err)
		}
	}
	b := run(t, newBlock(), `[{"op":"add_group","name":"g"},{"op":"add_cube","from":[0,0,0],"size":[1,1,1]}]`).Model
	if err := Validate(b); err != nil {
		t.Fatalf("Validate(valid block) = %v", err)
	}
	for name, edit := range map[string]func(m *model.Model){
		"group rotation": func(m *model.Model) { m.Groups["g1"].Rotation[1] = 22.5 },
		"inflate":        func(m *model.Model) { m.Cubes["c1"].Inflate = 1 },
		"bounds":         func(m *model.Model) { m.Cubes["c1"].Size[2] = 40 },
		"angle":          func(m *model.Model) { m.Cubes["c1"].Rotation[0] = 10 },
		"two axes":       func(m *model.Model) { m.Cubes["c1"].Rotation = model.Vec3{45, 45, 0} },
	} {
		m := b.Clone()
		edit(m)
		if err := Validate(m); model.CodeOf(err) != model.CodeInvalidOp {
			t.Errorf("block %s: Validate = %v; want INVALID_OP", name, err)
		}
	}
}

func TestFormatNum(t *testing.T) {
	for f, want := range map[float64]string{
		8: "8", -2.5: "-2.5", 1.0 / 3: "0.3333", 0.1 + 0.2: "0.3", math.Copysign(0, -1): "0", 12.34567: "12.3457", -1e-7: "0",
	} {
		if got := FormatNum(f); got != want {
			t.Errorf("FormatNum(%v) = %q; want %q", f, got, want)
		}
	}
}
