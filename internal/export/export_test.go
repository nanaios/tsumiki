package export

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/nanaios/tsumiki/internal/model"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

const assets = "src/main/resources/assets"

func texPath(rel string) string { return assets + "/mymod/textures/" + rel }

// target returns a Target for mod "mymod" in which the given files exist.
func target(existing ...string) Target {
	set := map[string]bool{}
	for _, p := range existing {
		set[p] = true
	}
	return Target{ModID: "mymod", AssetsDir: assets, Exists: func(rel string) bool { return set[rel] }}
}

func addTexture(m *model.Model, name, p string) *model.Texture {
	id, uuid := m.NewTextureID()
	t := &model.Texture{ID: id, UUID: uuid, Name: name, Path: p}
	m.Textures = append(m.Textures, t)
	return t
}

func addGroup(m *model.Model, parent, name string) *model.Group {
	id, uuid := m.NewGroupID()
	g := &model.Group{ID: id, UUID: uuid, Name: name, Visible: true}
	m.Groups[id] = g
	m.Attach(id, parent, -1)
	return g
}

// addCube adds a visible cube whose six faces use tex and the whole UV space.
func addCube(m *model.Model, parent, name string, from, size model.Vec3, tex string) *model.Cube {
	id, uuid := m.NewCubeID()
	c := &model.Cube{ID: id, UUID: uuid, Name: name, From: from, Size: size, Origin: from.Add(size.Scale(0.5)), Visible: true}
	c.EnsureFaces()
	for _, d := range model.AllDirs {
		c.Faces[d].Texture = tex
		c.Faces[d].UV = [4]float64{0, 0, float64(m.TexW), float64(m.TexH)}
	}
	m.Cubes[id] = c
	m.Attach(id, parent, -1)
	return c
}

// lamp is a small block: a base cube and, inside a group, a shade turned
// 22.5 degrees around Y; two used textures and an unused one.
func lamp() *model.Model {
	m := model.New("block/lamp", "lamp", model.KindBlock)
	base := addTexture(m, "lamp_base", texPath("block/lamp_base.png"))
	shade := addTexture(m, "lamp_shade", texPath("block/lamp_shade.png"))
	addTexture(m, "unused", "elsewhere/unused.png") // not used, so not checked
	b := addCube(m, "", "base", model.Vec3{2, 0, 2}, model.Vec3{12, 2, 12}, base.ID)
	b.Faces[model.North].UV = [4]float64{2, 14, 14, 16}
	b.Faces[model.Up].UV = [4]float64{2, 2, 14, 14}
	b.Faces[model.Up].Rotation = 90
	b.Faces[model.Down].Cullface = "down"
	g := addGroup(m, "", "top")
	s := addCube(m, g.ID, "shade", model.Vec3{4, 2, 4}, model.Vec3{8, 8, 8}, shade.ID)
	s.Rotation = model.Vec3{0, 22.5, 0}
	s.Origin = model.Vec3{8, 8, 8}
	s.Faces[model.Up].TintIndex = 0
	s.Faces[model.Down].Enabled = false
	m.Extra = map[string]json.RawMessage{
		"ambientocclusion": json.RawMessage(`false`),
		"display":          json.RawMessage(`{"gui":{"rotation":[30,225,0],"translation":[0,0,0],"scale":[0.625,0.625,0.625]},"fixed":{"scale":[0.5,0.5,0.5]}}`),
	}
	return m
}

func run(t *testing.T, m *model.Model, tg Target) ([]File, []string) {
	t.Helper()
	files, warnings, err := JSONModel(m, tg)
	if err != nil {
		t.Fatalf("JSONModel: %v", err)
	}
	for _, f := range files {
		if !json.Valid(f.Data) {
			t.Fatalf("%s is not valid JSON:\n%s", f.Path, f.Data)
		}
	}
	return files, warnings
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode: %v\n%s", err, data)
	}
	return v
}

// get walks a decoded JSON value by object keys and array indexes.
func get(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, p := range path {
		switch k := p.(type) {
		case string:
			o, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("not an object at %q: %v", k, v)
			}
			if v, ok = o[k]; !ok {
				t.Fatalf("missing key %q in %v", k, o)
			}
		case int:
			a, ok := v.([]any)
			if !ok || k >= len(a) {
				t.Fatalf("no index %d in %v", k, v)
			}
			v = a[k]
		}
	}
	return v
}

func has(v any, key string) bool {
	o, _ := v.(map[string]any)
	_, ok := o[key]
	return ok
}

func nums(v ...float64) []any {
	out := make([]any, len(v))
	for i, x := range v {
		out[i] = x
	}
	return out
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func expectCode(t *testing.T, files []File, err error, code string, mention ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a %s error, got none", code)
	}
	if got := model.CodeOf(err); got != code {
		t.Fatalf("code = %s, want %s (%v)", got, code, err)
	}
	if files != nil {
		t.Errorf("files returned with an error: %v", files)
	}
	for _, s := range mention {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not mention %q", err, s)
		}
	}
}

func roles(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Role)
	}
	return out
}

func warned(warnings []string, parts ...string) bool {
	for _, w := range warnings {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(w, p)
		}
		if all {
			return true
		}
	}
	return false
}

func TestBlockWithRotatedCubeAndTwoTextures(t *testing.T) {
	files, warnings := run(t, lamp(), target())
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
	f := files[0]
	check(t, "path", f.Path, assets+"/mymod/models/block/lamp.json")
	check(t, "role", f.Role, RoleModel)
	doc := decode(t, f.Data)
	check(t, "credit", doc["credit"], Credit)
	check(t, "parent", doc["parent"], "minecraft:block/block")
	check(t, "ambientocclusion", doc["ambientocclusion"], false)
	check(t, "textures", doc["textures"], map[string]any{
		"0":        "mymod:block/lamp_base",
		"1":        "mymod:block/lamp_shade",
		"particle": "mymod:block/lamp_base",
	})
	check(t, "elements", len(get(t, doc, "elements").([]any)), 2)
	base := get(t, doc, "elements", 0)
	check(t, "base name", get(t, base, "name"), "base")
	check(t, "base from", get(t, base, "from"), nums(2, 0, 2))
	check(t, "base to", get(t, base, "to"), nums(14, 2, 14))
	check(t, "base rotated", has(base, "rotation"), false)
	check(t, "base faces", len(get(t, base, "faces").(map[string]any)), 6)
	check(t, "north", get(t, base, "faces", "north"), map[string]any{"uv": nums(2, 14, 14, 16), "texture": "#0"})
	check(t, "up", get(t, base, "faces", "up"), map[string]any{"uv": nums(2, 2, 14, 14), "texture": "#0", "rotation": 90.0})
	check(t, "down", get(t, base, "faces", "down"), map[string]any{"uv": nums(0, 0, 16, 16), "texture": "#0", "cullface": "down"})
	shade := get(t, doc, "elements", 1)
	check(t, "shade rotation", get(t, shade, "rotation"), map[string]any{"origin": nums(8, 8, 8), "axis": "y", "angle": 22.5})
	check(t, "shade faces", len(get(t, shade, "faces").(map[string]any)), 5) // down is disabled
	check(t, "shade up", get(t, shade, "faces", "up"), map[string]any{"uv": nums(0, 0, 16, 16), "texture": "#1", "tintindex": 0.0})
	check(t, "display", get(t, doc, "display", "gui", "scale"), nums(0.625, 0.625, 0.625))
}

func TestGoldenBlock(t *testing.T) {
	files, _ := run(t, lamp(), target())
	got := files[0].Data
	golden := filepath.Join("testdata", "lamp.json")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")) // git autocrlf
	if !bytes.Equal(got, want) {
		t.Errorf("output differs from %s (go test -update rewrites it):\n%s", golden, got)
	}
}

func TestItem(t *testing.T) {
	m := model.New("item/wand", "wand", model.KindItem)
	tex := addTexture(m, "wand", texPath("item/wand.png"))
	addCube(m, "", "stick", model.Vec3{7, 0, 7}, model.Vec3{2, 12, 2}, tex.ID)
	files, warnings := run(t, m, target())
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
	check(t, "roles", roles(files), []string{RoleModel, RoleItemDefinition})
	check(t, "model path", files[0].Path, assets+"/mymod/models/item/wand.json")
	check(t, "definition path", files[1].Path, assets+"/mymod/items/wand.json")
	check(t, "definition", string(files[1].Data), `{
  "model": {
    "type": "minecraft:model",
    "model": "mymod:item/wand"
  }
}
`)
	doc := decode(t, files[0].Data)
	check(t, "parent", doc["parent"], DefaultParent)
	check(t, "textures", doc["textures"], map[string]any{"0": "mymod:item/wand", "particle": "mymod:item/wand"})
	check(t, "to", get(t, doc, "elements", 0, "to"), nums(9, 12, 9))
}

func TestUVScaling(t *testing.T) {
	cases := []struct {
		w, h int
		uv   [4]float64
		want string
	}{
		{16, 16, [4]float64{4, 8, 12, 16}, `[4, 8, 12, 16]`},
		{16, 16, [4]float64{16, 0, 0, 16}, `[16, 0, 0, 16]`}, // flipped on x
		{32, 32, [4]float64{8, 16, 24, 32}, `[4, 8, 12, 16]`},
		{32, 32, [4]float64{3, 5, 11, 9}, `[1.5, 2.5, 5.5, 4.5]`},
		{32, 32, [4]float64{32, 31, 0, 0}, `[16, 15.5, 0, 0]`}, // flipped on both
		{64, 32, [4]float64{16, 8, 33, 16}, `[4, 4, 8.25, 8]`},
	}
	for _, c := range cases {
		m := model.New("block/uv", "uv", model.KindBlock)
		m.TexW, m.TexH = c.w, c.h
		tex := addTexture(m, "uv", texPath("block/uv.png"))
		cube := addCube(m, "", "cube", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16}, tex.ID)
		cube.Faces[model.North].UV = c.uv
		files, _ := run(t, m, target())
		if want := `"uv": ` + c.want; !bytes.Contains(files[0].Data, []byte(want)) {
			t.Errorf("%dx%d %v: no %s in\n%s", c.w, c.h, c.uv, want, files[0].Data)
		}
		// The other faces use the whole UV space, which is always 0..16.
		check(t, "south uv", get(t, decode(t, files[0].Data), "elements", 0, "faces", "south", "uv"), nums(0, 0, 16, 16))
	}
}

func TestAuxiliaryFilesOnlyWhenMissing(t *testing.T) {
	base := assets + "/mymod/"
	blockstate, itemDef, itemModel := base+"blockstates/lamp.json", base+"items/lamp.json", base+"models/item/lamp.json"

	// Nothing exists (nil Exists): everything is written.
	files, _ := run(t, lamp(), Target{ModID: "mymod", AssetsDir: assets})
	check(t, "roles", roles(files), []string{RoleModel, RoleBlockstate, RoleItemDefinition, RoleItemModel})
	check(t, "paths", []string{files[1].Path, files[2].Path, files[3].Path}, []string{blockstate, itemDef, itemModel})
	check(t, "blockstate", string(files[1].Data), `{
  "variants": {
    "": {
      "model": "mymod:block/lamp"
    }
  }
}
`)
	check(t, "item definition", string(files[2].Data), `{
  "model": {
    "type": "minecraft:model",
    "model": "mymod:block/lamp"
  }
}
`)
	check(t, "item model", string(files[3].Data), `{
  "parent": "mymod:block/lamp"
}
`)

	// Some exist: those are skipped; Exists is asked once per auxiliary file.
	var asked []string
	tg := Target{ModID: "mymod", AssetsDir: assets, Exists: func(rel string) bool {
		asked = append(asked, rel)
		return rel == blockstate || rel == itemModel
	}}
	files, _ = run(t, lamp(), tg)
	check(t, "roles", roles(files), []string{RoleModel, RoleItemDefinition})
	check(t, "asked", asked, []string{blockstate, itemDef, itemModel})

	// All exist: only the model (it is always overwritten).
	files, _ = run(t, lamp(), target(blockstate, itemDef, itemModel, base+"models/block/lamp.json"))
	check(t, "roles", roles(files), []string{RoleModel})

	// Exists is not consulted when the export fails.
	asked = nil
	m := lamp()
	m.Cubes["c1"].Rotation = model.Vec3{0, 30, 0}
	if _, _, err := JSONModel(m, tg); err == nil || asked != nil {
		t.Errorf("err = %v, asked = %q", err, asked)
	}
}

func TestEntityModelFails(t *testing.T) {
	m := model.New("entity/wolf", "wolf", model.KindEntity)
	tex := addTexture(m, "wolf", texPath("entity/wolf.png"))
	addCube(m, "", "body", model.Vec3{-4, 0, -4}, model.Vec3{8, 8, 8}, tex.ID)
	files, _, err := JSONModel(m, target())
	expectCode(t, files, err, model.CodeInvalidOp, "entity/wolf", "entity")

	files, _, err = JSONModel(nil, target())
	expectCode(t, files, err, model.CodeInvalidOp)
}

func TestTextureOutsideTexturesFolder(t *testing.T) {
	bad := []struct{ path, mention string }{
		{"textures/block/lamp.png", "not under"},
		{assets + "/othermod/textures/block/lamp.png", "not under"},
		{assets + "/mymod/textures/../models/block/lamp.png", "not under"},
		{"C:/Users/me/lamp.png", "not under"},
		{texPath("block/lamp.jpg"), ".png"},
		{texPath("block/Lamp Base.png"), "resource location"},
		{"", "no file path"},
	}
	for _, c := range bad {
		m := model.New("block/lamp", "lamp", model.KindBlock)
		tex := addTexture(m, "lamp", c.path)
		addCube(m, "", "cube", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16}, tex.ID)
		files, _, err := JSONModel(m, target())
		expectCode(t, files, err, model.CodeInvalidOp, "texture t1 lamp", c.mention)
	}

	// Backslashes and "." segments are fine.
	m := model.New("block/lamp", "lamp", model.KindBlock)
	tex := addTexture(m, "lamp", `src\main\resources\assets\mymod\textures\.\block\lamp.png`)
	addCube(m, "", "cube", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16}, tex.ID)
	files, _ := run(t, m, target())
	check(t, "ref", get(t, decode(t, files[0].Data), "textures", "0"), "mymod:block/lamp")

	// A particle texture is exported even when no face uses it, so it is checked.
	flagged := addTexture(m, "flag", "outside/flag.png")
	flagged.Extra = map[string]json.RawMessage{"particle": json.RawMessage("true")}
	files, _, err := JSONModel(m, target())
	expectCode(t, files, err, model.CodeInvalidOp, "texture t2 flag")
}

func TestInvalidRotation(t *testing.T) {
	for _, rot := range []model.Vec3{{0, 30, 0}, {22.5, 0, 22.5}, {0, 0, 90}} {
		m := lamp()
		m.Cubes["c2"].Rotation = rot
		files, _, err := JSONModel(m, target())
		expectCode(t, files, err, model.CodeInvalidOp, "cube c2 shade", "one axis")
	}

	m := lamp()
	m.Groups["g1"].Rotation = model.Vec3{0, 45, 0}
	files, _, err := JSONModel(m, target())
	expectCode(t, files, err, model.CodeInvalidOp, "group g1 top")

	m = lamp()
	m.Cubes["c1"].Faces[model.West].Rotation = 45
	files, _, err = JSONModel(m, target())
	expectCode(t, files, err, model.CodeInvalidOp, "cube c1 base", "west")

	// Allowed: -45 on x, and face rotations are normalized.
	m = lamp()
	m.Cubes["c2"].Rotation = model.Vec3{-45, 0, 0}
	m.Cubes["c1"].Faces[model.West].Rotation = -90
	files, _ = run(t, m, target())
	doc := decode(t, files[0].Data)
	check(t, "axis", get(t, doc, "elements", 1, "rotation", "axis"), "x")
	check(t, "angle", get(t, doc, "elements", 1, "rotation", "angle"), -45.0)
	check(t, "face rotation", get(t, doc, "elements", 0, "faces", "west", "rotation"), 270.0)
}

func TestHiddenCubesAreExported(t *testing.T) {
	m := lamp()
	m.Cubes["c1"].Visible = false
	m.Groups["g1"].Visible = false
	files, warnings := run(t, m, target())
	check(t, "elements", len(get(t, decode(t, files[0].Data), "elements").([]any)), 2)
	if !warned(warnings, "hidden", "c1 base", "c2 shade") {
		t.Errorf("no hidden-cube warning in %q", warnings)
	}
}

func TestTextureVariablesAndParticle(t *testing.T) {
	m := model.New("block/box", "box", model.KindBlock)
	unused := addTexture(m, "unused", texPath("block/unused.png"))
	side := addTexture(m, "side", texPath("block/side.png"))
	top := addTexture(m, "top", texPath("block/top.png"))
	c := addCube(m, "", "cube", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16}, side.ID)
	c.Faces[model.Up].Texture = top.ID
	files, _ := run(t, m, target())
	doc := decode(t, files[0].Data)
	// Variables are numbered over the used textures only.
	check(t, "textures", doc["textures"], map[string]any{"0": "mymod:block/side", "1": "mymod:block/top", "particle": "mymod:block/side"})
	check(t, "up texture", get(t, doc, "elements", 0, "faces", "up", "texture"), "#1")
	check(t, "north texture", get(t, doc, "elements", 0, "faces", "north", "texture"), "#0")

	// The .bbmodel particle flag picks the particle texture, used or not.
	top.Extra = map[string]json.RawMessage{"particle": json.RawMessage("true")}
	files, _ = run(t, m, target())
	check(t, "particle", get(t, decode(t, files[0].Data), "textures", "particle"), "mymod:block/top")
	top.Extra = nil
	unused.Extra = map[string]json.RawMessage{"particle": json.RawMessage("true")}
	files, _ = run(t, m, target())
	check(t, "textures", decode(t, files[0].Data)["textures"], map[string]any{"0": "mymod:block/side", "1": "mymod:block/top", "particle": "mymod:block/unused"})
}

func TestLeftOutPartsAndWarnings(t *testing.T) {
	m := model.New("block/parts", "parts", model.KindBlock)
	tex := addTexture(m, "stone", texPath("block/stone.png"))
	other := addTexture(m, "mob", texPath("entity/mob.png"))
	ok := addCube(m, "", "ok", model.Vec3{0, 0, 0}, model.Vec3{16, 16, 16}, tex.ID)
	ok.Faces[model.East].Texture = ""
	ok.Faces[model.West].Texture = ""
	ok.Faces[model.South].Texture = "t99"
	ok.Faces[model.North].Cullface = "sideways"
	ok.Faces[model.Up].Texture = other.ID
	none := addCube(m, "", "none", model.Vec3{0, 0, 0}, model.Vec3{1, 1, 1}, tex.ID)
	for _, f := range none.Faces {
		f.Enabled = false
	}
	addCube(m, "", "bare", model.Vec3{0, 0, 0}, model.Vec3{1, 1, 1}, "")
	helper := addCube(m, "", "helper", model.Vec3{0, 0, 0}, model.Vec3{1, 1, 1}, tex.ID)
	helper.Extra = map[string]json.RawMessage{"export": json.RawMessage("false")}
	addCube(m, "", "tall", model.Vec3{0, 0, 0}, model.Vec3{1, 40, 1}, tex.ID)

	files, warnings := run(t, m, target())
	doc := decode(t, files[0].Data)
	elems := get(t, doc, "elements").([]any)
	check(t, "elements", len(elems), 2) // ok and tall
	faces := get(t, elems[0], "faces").(map[string]any)
	check(t, "ok faces", len(faces), 3) // north, up, down
	check(t, "cullface left out", has(get(t, faces, "north"), "cullface"), false)
	for _, w := range [][]string{
		{"faces without a texture", "c1 ok (east, west)"},
		{"c1 ok", "south", `"t99"`},
		{"c1 ok", "north", `"sideways"`},
		{"left out", "c2 none", "c3 bare"},
		{`"export": false`, "c4 helper"},
		{"-16..32", "c5 tall"},
		{"t2 mob", "textures/block/"},
	} {
		if !warned(warnings, w...) {
			t.Errorf("no warning with %q in %q", w, warnings)
		}
	}

	// Nothing exportable: an empty model and a warning.
	e := model.New("block/empty", "empty", model.KindBlock)
	files, warnings = run(t, e, target())
	check(t, "empty textures", decode(t, files[0].Data)["textures"], map[string]any{})
	check(t, "empty elements", decode(t, files[0].Data)["elements"], []any{})
	if !warned(warnings, "no elements") {
		t.Errorf("no empty-model warning in %q", warnings)
	}
}

func TestBlockbenchKeys(t *testing.T) {
	m := lamp()
	m.Extra["parent"] = json.RawMessage(`"minecraft:block/cube_all"`)
	shade := m.Cubes["c2"]
	shade.Extra = map[string]json.RawMessage{
		"rescale":        json.RawMessage("true"),
		"shade":          json.RawMessage("false"),
		"light_emission": json.RawMessage("7"),
		"locked":         json.RawMessage("true"),
	}
	base := m.Cubes["c1"]
	base.Inflate = 0.5
	base.Extra = map[string]json.RawMessage{"rescale": json.RawMessage("true"), "shade": json.RawMessage("true")}
	files, _ := run(t, m, target())
	doc := decode(t, files[0].Data)
	check(t, "parent", doc["parent"], "minecraft:block/cube_all")
	s := get(t, doc, "elements", 1)
	check(t, "rescale", get(t, s, "rotation", "rescale"), true)
	check(t, "shade", get(t, s, "shade"), false)
	check(t, "light_emission", get(t, s, "light_emission"), 7.0)
	check(t, "locked", has(s, "locked"), false)
	b := get(t, doc, "elements", 0)
	check(t, "unrotated", has(b, "rotation"), false)
	check(t, "default shade", has(b, "shade"), false)
	check(t, "inflated from", get(t, b, "from"), nums(1.5, -0.5, 1.5))
	check(t, "inflated to", get(t, b, "to"), nums(14.5, 2.5, 14.5))

	// Values of the wrong type are left out with a warning.
	m.Extra = map[string]json.RawMessage{
		"parent":           json.RawMessage(`42`),
		"ambientocclusion": json.RawMessage(`"no"`),
		"display":          json.RawMessage(`[1, 2]`),
	}
	files, warnings := run(t, m, target())
	doc = decode(t, files[0].Data)
	check(t, "fallback parent", doc["parent"], DefaultParent)
	check(t, "ambientocclusion", has(doc, "ambientocclusion"), false)
	check(t, "display", has(doc, "display"), false)
	for _, k := range []string{`"parent"`, `"ambientocclusion"`, `"display"`} {
		if !warned(warnings, k) {
			t.Errorf("no warning about %s in %q", k, warnings)
		}
	}

	// Empty or null values count as unset.
	m.Extra = map[string]json.RawMessage{"parent": json.RawMessage(`""`), "display": json.RawMessage(`null`)}
	files, warnings = run(t, m, target())
	check(t, "empty parent", decode(t, files[0].Data)["parent"], DefaultParent)
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
}

func TestDisplayAndGUILight(t *testing.T) {
	m := lamp()
	m.SetDisplay("gui", &model.DisplayTransform{Rotation: model.Vec3{30, 225, 0}, Scale: model.Vec3{0.625, 0.625, 0.625}})
	m.SetDisplay("thirdperson_righthand", &model.DisplayTransform{Translation: model.Vec3{0, 2.5, 0}, Scale: model.Vec3{0.375, 0.375, 0.375}})
	m.SetFrontGUILight(true)
	files, warnings := run(t, m, target())
	if len(warnings) != 0 {
		t.Errorf("warnings: %q", warnings)
	}
	doc := decode(t, files[0].Data)
	check(t, "gui_light", doc["gui_light"], "front")
	check(t, "gui rotation", get(t, doc, "display", "gui", "rotation"), nums(30, 225, 0))
	check(t, "gui translation", get(t, doc, "display", "gui", "translation"), nums(0, 0, 0))
	check(t, "hand scale", get(t, doc, "display", "thirdperson_righthand", "scale"), nums(0.375, 0.375, 0.375))
	data := string(files[0].Data)
	if i, j := strings.Index(data, `"thirdperson_righthand"`), strings.Index(data, `"gui"`); i < 0 || j < 0 || i > j {
		t.Errorf("slots out of order:\n%s", data)
	}
	m.SetFrontGUILight(false)
	files, _ = run(t, m, target())
	check(t, "side light", has(decode(t, files[0].Data), "gui_light"), false)
}

func TestTargetAndNameErrors(t *testing.T) {
	cases := []struct {
		id    string
		tg    Target
		code  string
		about string
	}{
		{"block/lamp", Target{AssetsDir: assets}, model.CodeInvalidOp, "mod ID"},
		{"block/lamp", Target{ModID: "My Mod", AssetsDir: assets}, model.CodeInvalidOp, "My Mod"},
		{"block/lamp", Target{ModID: "mymod", AssetsDir: "../assets"}, model.CodeOutOfWorkspace, "../assets"},
		{"block/lamp", Target{ModID: "mymod", AssetsDir: "C:/assets"}, model.CodeOutOfWorkspace, "C:/assets"},
		{"block/Lamp", target(), model.CodeInvalidOp, "Lamp"},
	}
	for _, c := range cases {
		m := lamp()
		m.ID = c.id
		files, _, err := JSONModel(m, c.tg)
		expectCode(t, files, err, c.code, c.about)
	}

	m := lamp()
	m.TexW = 0
	files, _, err := JSONModel(m, target())
	expectCode(t, files, err, model.CodeInvalidOp, "texture space")

	// The assets folder is normalized; the name is the last ID segment.
	m = lamp()
	m.ID = "block/deco/lamp"
	files, _ = run(t, m, Target{ModID: "mymod", AssetsDir: `.\src\main\resources\assets\`})
	check(t, "path", files[0].Path, assets+"/mymod/models/block/lamp.json")
	check(t, "blockstate", files[1].Path, assets+"/mymod/blockstates/lamp.json")

	// An empty assets folder is the workspace root.
	m = lamp()
	for _, tex := range m.Textures {
		tex.Path = strings.TrimPrefix(tex.Path, assets+"/")
	}
	files, _ = run(t, m, Target{ModID: "mymod"})
	check(t, "root path", files[0].Path, "mymod/models/block/lamp.json")
	check(t, "root ref", get(t, decode(t, files[0].Data), "textures", "0"), "mymod:block/lamp_base")
}

func TestConcurrentExportIsDeterministic(t *testing.T) {
	m := lamp()
	want, _ := run(t, m, target())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, _, err := JSONModel(m, target())
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("concurrent export differs (err %v)", err)
			}
		}()
	}
	wg.Wait()
}
