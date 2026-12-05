package bbmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
)

// testPaths confines paths to a workspace root (like workspace.Workspace,
// without the symlink checks).
type testPaths struct{ root string }

func (p testPaths) Resolve(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", model.Errf(model.CodeOutOfWorkspace, "%s is outside the workspace", rel)
	}
	abs := filepath.Join(p.root, filepath.FromSlash(rel))
	if _, err := p.Rel(abs); err != nil {
		return "", err
	}
	return abs, nil
}

func (p testPaths) Rel(abs string) (string, error) {
	r, err := filepath.Rel(p.root, filepath.Clean(abs))
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", model.Errf(model.CodeOutOfWorkspace, "%s is outside the workspace", abs)
	}
	return filepath.ToSlash(r), nil
}

const texDir = "src/main/resources/assets/testmod/textures/"

// ws is a temporary workspace.
type ws struct {
	t    *testing.T
	root string
}

func newWS(t *testing.T) *ws {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return &ws{t: t, root: root}
}

func (w *ws) abs(rel string) string { return filepath.Join(w.root, filepath.FromSlash(rel)) }

func (w *ws) write(rel string, data []byte) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.abs(rel)), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(w.abs(rel), data, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *ws) read(rel string) []byte {
	w.t.Helper()
	data, err := os.ReadFile(w.abs(rel))
	if err != nil {
		w.t.Fatal(err)
	}
	return data
}

func (w *ws) addPNG(rel string, width, height, seed int) {
	w.t.Helper()
	data, err := EncodePNG(pattern(width, height, seed))
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(rel, data)
}

func (w *ws) modelFile(id string) string { return "models/" + id + ".bbmodel" }

func (w *ws) loadOptions(id string) LoadOptions {
	return LoadOptions{
		ID:       id,
		File:     w.abs(w.modelFile(id)),
		SideFile: w.abs(".tsumiki/models/" + id + ".json"),
		Paths:    testPaths{w.root},
		TexturePath: func(m *model.Model, name string) string {
			return texDir + string(m.Kind) + "/" + name + ".png"
		},
	}
}

func (w *ws) saveOptions(id string) SaveOptions {
	return SaveOptions{
		File:          w.abs(w.modelFile(id)),
		SideFile:      w.abs(".tsumiki/models/" + id + ".json"),
		Paths:         testPaths{w.root},
		WriteTextures: true,
	}
}

func (w *ws) load(id string) (*model.Model, []string) {
	w.t.Helper()
	m, warns, err := Load(w.loadOptions(id))
	if err != nil {
		w.t.Fatalf("Load %s: %v", id, err)
	}
	return m, warns
}

// save saves m and returns the .bbmodel bytes.
func (w *ws) save(m *model.Model) []byte {
	w.t.Helper()
	if err := Save(m, w.saveOptions(m.ID)); err != nil {
		w.t.Fatalf("Save %s: %v", m.ID, err)
	}
	return w.read(w.modelFile(m.ID))
}

// pattern is a test image with varying color and alpha.
func pattern(w, h, seed int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x*40 + seed*7), G: uint8(y*40 + seed*13), B: uint8(seed * 50), A: uint8(255 - x - y)})
		}
	}
	return img
}

type fixture struct {
	file, id string
	pngs     map[string][3]int // workspace path -> width, height, seed
}

var fixtures = []fixture{
	{"entity5.bbmodel", "entity/wolf", map[string][3]int{texDir + "entity/wolf.png": {64, 32, 3}}},
	{"legacy4.bbmodel", "entity/golem", nil},
	{"block.bbmodel", "block/lamp", map[string][3]int{texDir + "block/lamp_side.png": {16, 16, 4}, texDir + "block/lamp_top.png": {16, 16, 5}}},
	{"mesh.bbmodel", "block/statue", nil},
	{"escape.bbmodel", "escape", nil},
}

func setup(t *testing.T, f fixture) *ws {
	t.Helper()
	w := newWS(t)
	data, err := os.ReadFile(filepath.Join("testdata", f.file))
	if err != nil {
		t.Fatal(err)
	}
	w.write(w.modelFile(f.id), data)
	for rel, p := range f.pngs {
		w.addPNG(rel, p[0], p[1], p[2])
	}
	return w
}

// parseDoc parses saved JSON generically.
func parseDoc(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("saved file is not valid JSON: %v", err)
	}
	return doc
}

// get walks a generic JSON value by object keys and array indexes.
func get(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, p := range path {
		switch k := p.(type) {
		case string:
			o, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("%v: not an object at %q", path, k)
			}
			v = o[k]
		case int:
			a, ok := v.([]any)
			if !ok || k >= len(a) {
				t.Fatalf("%v: no element %d", path, k)
			}
			v = a[k]
		}
	}
	return v
}

func has(v any, key string) bool {
	o, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, ok = o[key]
	return ok
}

func nums(v ...float64) []any {
	out := make([]any, len(v))
	for i, f := range v {
		out[i] = f
	}
	return out
}

func checkEq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func raw(m map[string]json.RawMessage, k string) string { return string(m[k]) }

func containsWarning(warns []string, sub string) int {
	n := 0
	for _, w := range warns {
		if strings.Contains(w, sub) {
			n++
		}
	}
	return n
}

// diffValues lists where two values differ (for readable test failures).
func diffValues(path string, a, b reflect.Value, out *[]string) {
	if len(*out) >= 20 {
		return
	}
	if a.IsValid() != b.IsValid() {
		*out = append(*out, path+": missing on one side")
		return
	}
	if !a.IsValid() {
		return
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				*out = append(*out, path+": nil on one side")
			}
			return
		}
		diffValues(path, a.Elem(), b.Elem(), out)
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			diffValues(path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i), out)
		}
	case reflect.Map:
		keys := map[string]reflect.Value{}
		for _, k := range append(a.MapKeys(), b.MapKeys()...) {
			keys[fmt.Sprint(k.Interface())] = k
		}
		names := make([]string, 0, len(keys))
		for n := range keys {
			names = append(names, n)
		}
		sort.Strings(names)
		if a.IsNil() != b.IsNil() && len(names) == 0 {
			*out = append(*out, path+": nil vs empty map")
		}
		for _, n := range names {
			diffValues(path+"["+n+"]", a.MapIndex(keys[n]), b.MapIndex(keys[n]), out)
		}
	case reflect.Slice:
		if a.Type().Elem().Kind() == reflect.Uint8 {
			if !bytes.Equal(a.Bytes(), b.Bytes()) {
				*out = append(*out, fmt.Sprintf("%s: %.80q vs %.80q", path, a.Bytes(), b.Bytes()))
			}
			return
		}
		if a.Len() != b.Len() || a.IsNil() != b.IsNil() {
			*out = append(*out, fmt.Sprintf("%s: %v vs %v", path, a.Interface(), b.Interface()))
			return
		}
		for i := 0; i < a.Len(); i++ {
			diffValues(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i), out)
		}
	default:
		if !reflect.DeepEqual(a.Interface(), b.Interface()) {
			*out = append(*out, fmt.Sprintf("%s: %v vs %v", path, a.Interface(), b.Interface()))
		}
	}
}

// sameModel fails when two loads of a model differ. The meta keys Tsumiki
// derives on save (format_version, ...) are ignored.
func sameModel(t *testing.T, a, b *model.Model) {
	t.Helper()
	a, b = a.Clone(), b.Clone()
	for k := range metaDerived {
		delete(a.Meta, k)
		delete(b.Meta, k)
	}
	var diffs []string
	diffValues("Model", reflect.ValueOf(a), reflect.ValueOf(b), &diffs)
	if len(diffs) > 0 || !reflect.DeepEqual(a, b) {
		t.Errorf("models differ after a round trip:\n%s", strings.Join(diffs, "\n"))
	}
}

func TestLoadEntity5(t *testing.T) {
	w := setup(t, fixtures[0])
	m, warns := w.load("entity/wolf")
	if len(warns) != 0 {
		t.Errorf("warnings: %q", warns)
	}
	checkEq(t, "kind", m.Kind, model.KindEntity)
	checkEq(t, "uv mode", m.UVMode, model.UVBox)
	checkEq(t, "name", m.Name, "wolf")
	checkEq(t, "resolution", [2]int{m.TexW, m.TexH}, [2]int{64, 32})

	// groups array + outliner references, nested groups
	checkEq(t, "root", m.Root, []string{"g1", "g2", "c4"})
	checkEq(t, "g1 children", m.Groups["g1"].Children, []string{"c1"})
	checkEq(t, "g2 children", m.Groups["g2"].Children, []string{"c2", "g3"})
	checkEq(t, "g3 children", m.Groups["g3"].Children, []string{"c3"})
	checkEq(t, "g3 parent", m.Groups["g3"].Parent, "g2")
	checkEq(t, "c3 parent", m.Cubes["c3"].Parent, "g3")
	g1, g2, g3 := m.Groups["g1"], m.Groups["g2"], m.Groups["g3"]
	checkEq(t, "g1", [3]any{g1.Name, g1.Origin, g1.Rotation}, [3]any{"body", model.Vec3{0, 14, 2}, model.Vec3{90, 0, 0}})
	checkEq(t, "g1 extra", len(g1.Extra), 0) // only default values
	checkEq(t, "g2 uuid", g2.UUID, "aaaaaaaa-0000-4000-8000-000000000002")
	checkEq(t, "g2 bedrock_binding", raw(g2.Extra, "bedrock_binding"), `"q.head"`)
	checkEq(t, "g2 isOpen", raw(g2.Extra, "isOpen"), "false")
	checkEq(t, "g3", [3]any{g3.Name, g3.Visible, g3.Rotation}, [3]any{"ears", false, model.Vec3{0, 0, 22.5}})

	body, head, ear, tail := m.Cubes["c1"], m.Cubes["c2"], m.Cubes["c3"], m.Cubes["c4"]
	checkEq(t, "body", [4]any{body.Name, body.From, body.Size, body.UVOffset}, [4]any{"body", model.Vec3{-3, 10, -2}, model.Vec3{6, 6, 9}, [2]float64{18, 14}})
	checkEq(t, "body uuid", body.UUID, "cccccccc-0000-4000-8000-000000000001")
	checkEq(t, "body color", raw(body.Extra, "color"), "2")
	checkEq(t, "body rescale", raw(body.Extra, "rescale"), "false")
	checkEq(t, "head", [3]any{head.Inflate, head.Mirror, head.Size}, [3]any{0.25, true, model.Vec3{6, 6, 4}})
	checkEq(t, "head extra", len(head.Extra), 0)
	checkEq(t, "ear visible", ear.Visible, false)
	checkEq(t, "ear down enabled", ear.Faces[model.Down].Enabled, false)
	checkEq(t, "tail", [2]any{tail.From, tail.Size}, [2]any{model.Vec3{-1.5, 8, 8.5}, model.Vec3{2, 8, 2}})
	for id, c := range m.Cubes {
		rects := model.BoxUVRects(c.Size, c.UVOffset, c.Mirror)
		for _, d := range model.AllDirs {
			f := c.Faces[d]
			if f.UV != rects[d] {
				t.Errorf("%s %s uv = %v, want the Box UV rect %v", id, d, f.UV, rects[d])
			}
			want := "t1"
			if !f.Enabled {
				want = ""
			}
			checkEq(t, id+" "+string(d)+" texture", f.Texture, want)
		}
	}

	// relative_path texture
	if len(m.Textures) != 1 {
		t.Fatalf("%d textures", len(m.Textures))
	}
	tex := m.Textures[0]
	checkEq(t, "texture", [4]string{tex.ID, tex.UUID, tex.Name, tex.Path}, [4]string{"t1", "dddddddd-0000-4000-8000-000000000001", "wolf.png", texDir + "entity/wolf.png"})
	if !sameImage(tex.Image, pattern(64, 32, 3)) {
		t.Error("texture pixels differ from the PNG file")
	}
	checkEq(t, "texture render_sides", raw(tex.Extra, "render_sides"), `"auto"`)
	for _, k := range []string{"path", "particle", "relative_path", keyUnloaded} {
		if _, ok := tex.Extra[k]; ok {
			t.Errorf("texture Extra has %q", k)
		}
	}

	// preserved top-level data
	checkEq(t, "model_identifier", raw(m.Extra, "model_identifier"), `"wolf"`)
	checkEq(t, "visible_box", raw(m.Extra, "visible_box"), "[1,1,0]")
	checkEq(t, "animations", len(m.Animations), 1)
	checkEq(t, "format_version", raw(m.Meta, "format_version"), `"5.0"`)
}

func TestSaveEntity5(t *testing.T) {
	w := setup(t, fixtures[0])
	m, _ := w.load("entity/wolf")
	data := w.save(m)
	if !strings.HasPrefix(string(data), "{\n\t\"meta\": {\n\t\t\"format_version\": \"5.0\",\n") {
		t.Errorf("unexpected layout:\n%.200s", data)
	}
	if !strings.Contains(string(data), `"from": [-3, 10, -2],`) {
		t.Error("short number arrays are not written on one line")
	}
	doc := parseDoc(t, data)
	checkEq(t, "meta", doc["meta"], map[string]any{"format_version": "5.0", "model_format": "modded_entity", "box_uv": true})
	checkEq(t, "resolution", doc["resolution"], map[string]any{"width": 64.0, "height": 32.0})
	for _, k := range []string{"model_identifier", "visible_box", "modded_entity_version", "animations", "timeline_setups"} {
		if !has(doc, k) {
			t.Errorf("top-level key %q was not preserved", k)
		}
	}

	tex := get(t, doc, "textures", 0)
	checkEq(t, "relative_path", get(t, tex, "relative_path"), "../../"+texDir+"entity/wolf.png")
	checkEq(t, "namespace/folder/id", [3]any{get(t, tex, "namespace"), get(t, tex, "folder"), get(t, tex, "id")}, [3]any{"testmod", "entity", "0"})
	checkEq(t, "texture sizes", [4]any{get(t, tex, "width"), get(t, tex, "height"), get(t, tex, "uv_width"), get(t, tex, "uv_height")}, [4]any{64.0, 32.0, 64.0, 32.0})
	checkEq(t, "texture uuid", get(t, tex, "uuid"), "dddddddd-0000-4000-8000-000000000001")
	checkEq(t, "texture render_sides", get(t, tex, "render_sides"), "auto")
	checkEq(t, "texture particle", get(t, tex, "particle"), false)
	for _, k := range []string{"path", "source"} {
		if has(tex, k) {
			t.Errorf("texture has %q", k)
		}
	}

	els := get(t, doc, "elements").([]any)
	var names []any
	for _, e := range els {
		names = append(names, get(t, e, "name"))
	}
	checkEq(t, "element order", names, []any{"body", "head", "ear", "tail"})
	body, head, ear := els[0], els[1], els[2]
	checkEq(t, "body box_uv", get(t, body, "box_uv"), true)
	checkEq(t, "body to", get(t, body, "to"), nums(3, 16, 7))
	checkEq(t, "body color", get(t, body, "color"), 2.0)
	checkEq(t, "body uv_offset", get(t, body, "uv_offset"), nums(18, 14))
	checkEq(t, "body type", get(t, body, "type"), "cube")
	for _, k := range []string{"rotation", "inflate", "mirror_uv", "visibility"} {
		if has(body, k) {
			t.Errorf("body has default key %q", k)
		}
	}
	checkEq(t, "head inflate/mirror", [2]any{get(t, head, "inflate"), get(t, head, "mirror_uv")}, [2]any{0.25, true})
	if has(head, "uv_offset") {
		t.Error("head has uv_offset [0, 0]")
	}
	checkEq(t, "ear visibility", get(t, ear, "visibility"), false)
	if v := get(t, ear, "faces", "down"); !has(v, "texture") || get(t, v, "texture") != nil {
		t.Errorf("disabled face = %v, want texture null", v)
	}
	checkEq(t, "ear north texture", get(t, ear, "faces", "north", "texture"), 0.0)
	r := model.BoxUVRects(model.Vec3{6, 6, 9}, [2]float64{18, 14}, false)[model.Up]
	checkEq(t, "body up uv", get(t, body, "faces", "up", "uv"), nums(r[0], r[1], r[2], r[3]))

	groups := get(t, doc, "groups").([]any)
	checkEq(t, "groups", len(groups), 3)
	g := groups[0]
	checkEq(t, "group keys", [6]any{get(t, g, "name"), get(t, g, "rotation"), get(t, g, "export"), get(t, g, "isOpen"), get(t, g, "children"), get(t, g, "autouv")},
		[6]any{"body", nums(90, 0, 0), true, true, []any{}, 0.0})
	checkEq(t, "head group", [2]any{get(t, groups[1], "isOpen"), get(t, groups[1], "bedrock_binding")}, [2]any{false, "q.head"})
	checkEq(t, "ears visibility", get(t, groups[2], "visibility"), false)

	wantOutliner := []any{
		map[string]any{"uuid": "aaaaaaaa-0000-4000-8000-000000000001", "isOpen": true, "children": []any{"cccccccc-0000-4000-8000-000000000001"}},
		map[string]any{"uuid": "aaaaaaaa-0000-4000-8000-000000000002", "isOpen": false, "children": []any{
			"cccccccc-0000-4000-8000-000000000002",
			map[string]any{"uuid": "aaaaaaaa-0000-4000-8000-000000000003", "isOpen": true, "children": []any{"cccccccc-0000-4000-8000-000000000003"}},
		}},
		"cccccccc-0000-4000-8000-000000000004",
	}
	checkEq(t, "outliner", doc["outliner"], wantOutliner)
	checkEq(t, "animation name", get(t, doc, "animations", 0, "name"), "animation.wolf.idle")
}

func TestLegacy4AndEmbeddedTexture(t *testing.T) {
	w := setup(t, fixtures[1])
	m, warns := w.load("entity/golem")
	if containsWarning(warns, "embedded image will be saved") != 1 {
		t.Errorf("warnings: %q", warns)
	}
	checkEq(t, "root", m.Root, []string{"g1"})
	checkEq(t, "g1", [2]any{m.Groups["g1"].Name, m.Groups["g1"].Children}, [2]any{"torso_bone", []string{"c1", "g2"}})
	g2 := m.Groups["g2"]
	// inline outliner values override the groups array; other keys stay
	checkEq(t, "g2", [4]any{g2.Name, g2.Origin, g2.Rotation, g2.Parent}, [4]any{"arm_bone", model.Vec3{5, 8, 0}, model.Vec3{-30, 0, 0}, "g1"})
	checkEq(t, "g2 extra", [2]string{raw(g2.Extra, "shade"), raw(g2.Extra, "isOpen")}, [2]string{"false", "false"})
	checkEq(t, "g1 extra", len(m.Groups["g1"].Extra), 0)
	arm := m.Cubes["c2"]
	checkEq(t, "arm (size)", [3]any{arm.Name, arm.From, arm.Size}, [3]any{"arm", model.Vec3{4, 2, -1}, model.Vec3{2, 6, 2}})
	checkEq(t, "arm parent", arm.Parent, "g2")

	tex := m.Textures[0]
	checkEq(t, "embedded texture path", tex.Path, texDir+"entity/golem_skin.png")
	if !sameImage(tex.Image, pattern(4, 4, 1)) {
		t.Error("embedded pixels were not decoded")
	}
	checkEq(t, "texture mode", raw(tex.Extra, "mode"), `"bitmap"`)

	data := w.save(m)
	img, err := readPNGFile(w.abs(tex.Path))
	if err != nil {
		t.Fatalf("embedded texture was not written as PNG: %v", err)
	}
	if !sameImage(img, pattern(4, 4, 1)) {
		t.Error("written PNG differs from the embedded image")
	}
	doc := parseDoc(t, data)
	checkEq(t, "format_version", get(t, doc, "meta", "format_version"), "5.0")
	checkEq(t, "relative_path", get(t, doc, "textures", 0, "relative_path"), "../../"+texDir+"entity/golem_skin.png")
	if has(get(t, doc, "textures", 0), "source") {
		t.Error("source written for a texture saved as PNG")
	}
	checkEq(t, "groups", len(get(t, doc, "groups").([]any)), 2)
	node := get(t, doc, "outliner", 0).(map[string]any)
	if len(node) != 3 || !has(node, "uuid") || !has(node, "isOpen") || !has(node, "children") {
		t.Errorf("5.0 outliner node has keys %v", node)
	}
	checkEq(t, "arm to", get(t, doc, "elements", 1, "to"), nums(6, 8, 1))

	m2, warns2 := w.load("entity/golem")
	if len(warns2) != 0 {
		t.Errorf("warnings after saving: %q", warns2)
	}
	sameModel(t, m, m2)
}

func TestJavaBlock(t *testing.T) {
	w := setup(t, fixtures[2])
	m, warns := w.load("block/lamp")
	if len(warns) != 0 {
		t.Errorf("warnings: %q", warns)
	}
	checkEq(t, "kind", [2]any{m.Kind, m.UVMode}, [2]any{model.KindBlock, model.UVPerFace})
	base, post := m.Cubes["c1"], m.Cubes["c2"]
	f := base.Faces
	checkEq(t, "north", *f[model.North], model.Face{UV: [4]float64{0, 8, 16, 16}, Texture: "t1", Cullface: "north", TintIndex: 0, Enabled: true})
	checkEq(t, "east", [3]any{f[model.East].Rotation, f[model.East].Cullface, f[model.East].TintIndex}, [3]any{90, "east", -1})
	checkEq(t, "south (tintindex, mirrored uv)", [2]any{f[model.South].TintIndex, f[model.South].UV}, [2]any{1, [4]float64{16, 8, 0, 16}})
	checkEq(t, "west disabled", f[model.West].Enabled, false)
	checkEq(t, "up", [2]any{f[model.Up].Texture, f[model.Up].Rotation}, [2]any{"t2", 180})
	checkEq(t, "down", [3]any{f[model.Down].Texture, f[model.Down].Enabled, raw(f[model.Down].Extra, "x_custom")}, [3]any{"", true, `"kept"`})
	checkEq(t, "base extra", [3]string{raw(base.Extra, "light_emission"), raw(base.Extra, "shade"), raw(base.Extra, "color")}, [3]string{"7", "false", "5"})
	checkEq(t, "post rotation", post.Rotation, model.Vec3{0, 22.5, 0})
	checkEq(t, "post up (uuid ref)", post.Faces[model.Up].Texture, "t2")
	checkEq(t, "post down (absent)", [2]any{post.Faces[model.Down].Enabled, post.Faces[model.Down].Texture}, [2]any{true, ""})
	checkEq(t, "post extra", len(post.Extra), 0)
	checkEq(t, "particle", raw(m.Textures[1].Extra, "particle"), "true")
	checkEq(t, "parent", raw(m.Extra, "parent"), `"block/block"`)
	checkEq(t, "ambientocclusion", raw(m.Extra, "ambientocclusion"), "false")

	doc := parseDoc(t, w.save(m))
	checkEq(t, "meta", doc["meta"], map[string]any{"format_version": "5.0", "model_format": "java_block", "box_uv": false})
	faces := get(t, doc, "elements", 0, "faces")
	checkEq(t, "north", get(t, faces, "north"), map[string]any{"uv": nums(0, 8, 16, 16), "texture": 0.0, "cullface": "north", "tint": 0.0})
	checkEq(t, "east", get(t, faces, "east"), map[string]any{"uv": nums(0, 8, 16, 16), "rotation": 90.0, "texture": 0.0, "cullface": "east"})
	checkEq(t, "south", get(t, faces, "south"), map[string]any{"uv": nums(16, 8, 0, 16), "texture": 0.0, "tint": 1.0})
	checkEq(t, "west", get(t, faces, "west"), map[string]any{"uv": nums(0, 8, 16, 16), "texture": nil})
	checkEq(t, "up", get(t, faces, "up"), map[string]any{"uv": nums(0, 0, 16, 16), "rotation": 180.0, "texture": 1.0})
	checkEq(t, "down", get(t, faces, "down"), map[string]any{"uv": nums(0, 0, 16, 16), "x_custom": "kept"})
	checkEq(t, "base", [3]any{get(t, doc, "elements", 0, "box_uv"), get(t, doc, "elements", 0, "color"), get(t, doc, "elements", 0, "light_emission")}, [3]any{false, 5.0, 7.0})
	checkEq(t, "post rotation", get(t, doc, "elements", 1, "rotation"), nums(0, 22.5, 0))
	checkEq(t, "post up", get(t, doc, "elements", 1, "faces", "up", "texture"), 1.0)
	checkEq(t, "top texture", [3]any{get(t, doc, "textures", 1, "particle"), get(t, doc, "textures", 1, "folder"), get(t, doc, "textures", 1, "id")}, [3]any{true, "block", "1"})
	checkEq(t, "display", get(t, doc, "display", "gui", "scale"), nums(0.625, 0.625, 0.625))
	checkEq(t, "parent", doc["parent"], "block/block")
}

func TestUnsupportedElements(t *testing.T) {
	w := setup(t, fixtures[3])
	m, warns := w.load("block/statue")
	if n := containsWarning(warns, "not supported"); n != 3 {
		t.Errorf("%d unsupported-element warnings, want 3: %q", n, warns)
	}
	checkEq(t, "cubes", len(m.Cubes), 3)
	checkEq(t, "root", m.Root, []string{"g1", "c3"})
	checkEq(t, "g1 children", m.Groups["g1"].Children, []string{"c1", "c2"})

	const (
		group = "aaaaaaaa-0000-4000-8000-000000000031"
		a     = "cccccccc-0000-4000-8000-000000000031"
		b     = "cccccccc-0000-4000-8000-000000000032"
		c     = "cccccccc-0000-4000-8000-000000000033"
		blob  = "eeeeeeee-0000-4000-8000-000000000031"
		mark  = "eeeeeeee-0000-4000-8000-000000000032"
	)
	elementNames := func(doc map[string]any) []any {
		var out []any
		for _, e := range get(t, doc, "elements").([]any) {
			out = append(out, get(t, e, "name"))
		}
		return out
	}
	data := w.save(m)
	doc := parseDoc(t, data)
	checkEq(t, "outliner", doc["outliner"], []any{
		map[string]any{"uuid": group, "isOpen": true, "children": []any{a, blob, b}},
		mark, c,
	})
	checkEq(t, "elements", elementNames(doc), []any{"a", "blob", "b", "marker", "c", "loose"})
	checkEq(t, "mesh vertices", get(t, doc, "elements", 1, "vertices", "v2"), nums(1.5, 0, 0))
	checkEq(t, "mesh type", get(t, doc, "elements", 1, "type"), "mesh")
	checkEq(t, "mesh face", get(t, doc, "elements", 1, "faces", "f1", "vertices"), []any{"v1", "v2", "v3"})
	if !strings.Contains(string(data), `"v3": [0, 2.25, 0]`) {
		t.Error("mesh number literals were not kept")
	}
	if strings.Contains(string(data), internalPrefix) {
		t.Error("internal keys were written")
	}

	// The neighbour of the mesh is deleted: the mesh stays in its group.
	m.RemoveNode("c1")
	doc = parseDoc(t, w.save(m))
	checkEq(t, "group children", get(t, doc, "outliner", 0, "children"), []any{b, blob})
	// The group is deleted: the mesh moves to the top level.
	m.RemoveNode("g1")
	doc = parseDoc(t, w.save(m))
	checkEq(t, "outliner without group", doc["outliner"], []any{c, blob, mark})
	checkEq(t, "elements without group", elementNames(doc), []any{"c", "blob", "marker", "loose"})
}

func TestPathEscapesRejected(t *testing.T) {
	w := setup(t, fixtures[4])
	parent := filepath.Dir(w.root)
	outside := filepath.Join(parent, "outside.png")
	outsideData, err := EncodePNG(pattern(4, 4, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, outsideData, 0o644); err != nil {
		t.Fatal(err)
	}

	m, warns := w.load("escape")
	if n := containsWarning(warns, "outside the workspace"); n != 3 {
		t.Errorf("%d out-of-workspace warnings, want 3: %q", n, warns)
	}
	t1, t2 := m.Textures[0], m.Textures[1]
	if !sameImage(t1.Image, pattern(2, 2, 2)) {
		t.Error("texture pixels were not taken from the embedded source (the file outside the workspace must not be read)")
	}
	checkEq(t, "t1 path", t1.Path, texDir+"block/outside.png")
	checkEq(t, "t2 path", t2.Path, texDir+"block/gone.png")
	checkEq(t, "t2 size", [2]int{t2.Width(), t2.Height()}, [2]int{8, 8})
	if _, ok := t2.Extra[keyUnloaded]; !ok || !transparent(t2.Image) {
		t.Error("t2 should have a blank placeholder image")
	}

	doc := parseDoc(t, w.save(m))
	checkEq(t, "t1 relative_path", get(t, doc, "textures", 0, "relative_path"), "../"+texDir+"block/outside.png")
	if got, _ := os.ReadFile(outside); !bytes.Equal(got, outsideData) {
		t.Error("the file outside the workspace was changed")
	}
	if _, err := os.Stat(w.abs(t1.Path)); err != nil {
		t.Errorf("t1 was not saved in the workspace: %v", err)
	}
	if _, err := os.Stat(w.abs(t2.Path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a blank placeholder was written: %v", err)
	}

	// Texture paths that leave the workspace are refused when saving.
	bad := m.Clone()
	bad.Textures[0].Path = "../evil.png"
	if err := Save(bad, w.saveOptions("escape")); model.CodeOf(err) != model.CodeOutOfWorkspace {
		t.Errorf("Save with an escaping texture path: %v", err)
	}
	if _, err := Encode(bad, w.abs(w.modelFile("escape")), testPaths{w.root}); model.CodeOf(err) != model.CodeOutOfWorkspace {
		t.Errorf("Encode with an escaping texture path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "evil.png")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a file was written outside the workspace")
	}

	// Painting on the placeholder makes it a real file.
	img := model.CloneImage(t2.Image)
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	t2.Image = img
	w.save(m)
	got, err := readPNGFile(w.abs(t2.Path))
	if err != nil || !sameImage(got, img) {
		t.Errorf("painted placeholder was not saved: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, f := range fixtures {
		t.Run(f.file, func(t *testing.T) {
			w := setup(t, f)
			m1, _ := w.load(f.id)
			b1 := w.save(m1)
			file := w.abs(w.modelFile(f.id))

			// Saving again changes nothing, and does not even touch the file.
			old := time.Now().Add(-time.Hour).Truncate(time.Second)
			if err := os.Chtimes(file, old, old); err != nil {
				t.Fatal(err)
			}
			if b := w.save(m1); !bytes.Equal(b, b1) {
				t.Error("Save -> Save is not byte-identical")
			}
			if fi, err := os.Stat(file); err != nil || !fi.ModTime().Equal(old) {
				t.Error("an unchanged file was rewritten")
			}

			m2, _ := w.load(f.id)
			sameModel(t, m1, m2)
			b2 := w.save(m2)
			if !bytes.Equal(b1, b2) {
				l1, l2 := strings.Split(string(b1), "\n"), strings.Split(string(b2), "\n")
				for i := 0; i < len(l1) && i < len(l2); i++ {
					if l1[i] != l2[i] {
						t.Errorf("Load -> Save -> Load -> Save differs at line %d:\n%s\n%s", i+1, l1[i], l2[i])
						break
					}
				}
			}
			enc, err := Encode(m2, file, testPaths{w.root})
			if err != nil || !bytes.Equal(enc, b2) {
				t.Errorf("Encode differs from the saved file (%v)", err)
			}
			if !json.Valid(b2) {
				t.Error("invalid JSON")
			}
		})
	}
}

func TestShortIDsStable(t *testing.T) {
	w := setup(t, fixtures[0])
	m1, _ := w.load("entity/wolf")
	uuidOf := map[string]string{}
	for id, c := range m1.Cubes {
		uuidOf[id] = c.UUID
	}
	for id, g := range m1.Groups {
		uuidOf[id] = g.UUID
	}
	for i := 1; i <= 4; i++ {
		checkEq(t, fmt.Sprintf("c%d", i), uuidOf[fmt.Sprintf("c%d", i)], fmt.Sprintf("cccccccc-0000-4000-8000-00000000000%d", i))
	}
	for i := 1; i <= 3; i++ {
		checkEq(t, fmt.Sprintf("g%d", i), uuidOf[fmt.Sprintf("g%d", i)], fmt.Sprintf("aaaaaaaa-0000-4000-8000-00000000000%d", i))
	}
	m1.Textures[0].Palette = []model.PaletteColor{{Name: "fur", Color: "#aabbcc"}}
	w.save(m1)

	side, err := ReadSide(w.abs(".tsumiki/models/entity/wolf.json"))
	if err != nil {
		t.Fatal(err)
	}
	checkEq(t, "side kind", side.Kind, model.KindEntity)
	checkEq(t, "side next", side.Alloc.Next, map[string]int{"c": 5, "g": 4, "t": 2})
	checkEq(t, "side palette", side.Palettes["dddddddd-0000-4000-8000-000000000001"], m1.Textures[0].Palette)

	// Stable across reloads.
	m2, _ := w.load("entity/wolf")
	sameModel(t, m1, m2)

	// Blockbench removes the tail and adds a cube to the ears group.
	var doc map[string]any
	if err := json.Unmarshal(w.read(w.modelFile("entity/wolf")), &doc); err != nil {
		t.Fatal(err)
	}
	const newUUID = "cccccccc-0000-4000-8000-000000000005"
	var els []any
	for _, e := range doc["elements"].([]any) {
		if get(t, e, "uuid") != uuidOf["c4"] {
			els = append(els, e)
		}
	}
	doc["elements"] = append(els, map[string]any{"name": "snout", "from": []any{0, 0, 0}, "to": []any{1, 1, 1}, "uv_offset": []any{0, 0}, "type": "cube", "uuid": newUUID})
	outliner := doc["outliner"].([]any)[:2]
	ears := get(t, outliner, 1, "children", 1).(map[string]any)
	ears["children"] = append(ears["children"].([]any), newUUID)
	doc["outliner"] = outliner
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	w.write(w.modelFile("entity/wolf"), data)

	m3, warns := w.load("entity/wolf")
	if len(warns) != 0 {
		t.Errorf("warnings: %q", warns)
	}
	for _, id := range []string{"c1", "c2", "c3", "g1", "g2", "g3"} {
		got := ""
		if c := m3.Cubes[id]; c != nil {
			got = c.UUID
		} else if g := m3.Groups[id]; g != nil {
			got = g.UUID
		}
		checkEq(t, id+" after the edit", got, uuidOf[id])
	}
	if c := m3.Cubes["c5"]; c == nil || c.UUID != newUUID || c.Parent != "g3" {
		t.Errorf("new cube = %+v, want c5 in g3", c)
	}
	if m3.Cubes["c4"] != nil {
		t.Error("c4 was reused")
	}
	checkEq(t, "vanished uuid keeps its ID", m3.Alloc.ByUUID[uuidOf["c4"]], "c4")
	checkEq(t, "palette", m3.Textures[0].Palette, m1.Textures[0].Palette)
	if id, _ := m3.NewCubeID(); id != "c6" {
		t.Errorf("next cube ID = %s, want c6", id)
	}
}

func TestDetectKind(t *testing.T) {
	meta := func(f string) map[string]json.RawMessage {
		return map[string]json.RawMessage{"model_format": json.RawMessage(`"` + f + `"`)}
	}
	tests := []struct {
		side *Side
		meta map[string]json.RawMessage
		id   string
		want model.Kind
	}{
		{&Side{Kind: model.KindItem}, meta("modded_entity"), "entity/x", model.KindItem},
		{nil, meta("modded_entity"), "block/x", model.KindEntity},
		{nil, meta("java_block"), "item/x", model.KindItem},
		{nil, meta("java_block"), "block/x", model.KindBlock},
		{nil, nil, "entity/x", model.KindBlock},
		{nil, nil, "misc", model.KindBlock},
	}
	for _, tc := range tests {
		if got := detectKind(tc.side, tc.meta, tc.id); got != tc.want {
			t.Errorf("detectKind(%v, %s) = %s, want %s", tc.side, tc.id, got, tc.want)
		}
	}
}

func TestDecodeErrors(t *testing.T) {
	for _, data := range []string{"", "{", "[]", "null", `{"elements": 1} x`} {
		if _, _, err := Decode([]byte(data), LoadOptions{ID: "block/x"}); err == nil {
			t.Errorf("Decode(%q) succeeded", data)
		}
	}
	_, _, err := Load(LoadOptions{ID: "block/x", File: filepath.Join(t.TempDir(), "missing.bbmodel")})
	if model.CodeOf(err) != model.CodeNotFound {
		t.Errorf("Load of a missing file: %v", err)
	}
	// Broken parts are repaired with warnings instead of failing.
	m, warns, err := Decode([]byte(`{"elements": [{"name": "x", "from": [0, 0], "faces": {"up": {"texture": 7}}}, 5], "outliner": ["nope"]}`), LoadOptions{ID: "block/x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Cubes) != 1 || len(warns) == 0 {
		t.Errorf("cubes %d, warnings %q", len(m.Cubes), warns)
	}
}

func TestEncodeWithoutPathsEmbedsTextures(t *testing.T) {
	m := model.New("block/x", "x", model.KindBlock)
	id, uuid := m.NewTextureID()
	m.Textures = append(m.Textures, &model.Texture{ID: id, UUID: uuid, Name: "x", Path: texDir + "block/x.png", Image: pattern(2, 2, 2)})
	data, err := Encode(m, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := parseDoc(t, data)
	tex := get(t, doc, "textures", 0)
	src, _ := get(t, tex, "source").(string)
	img, err := decodeSource(src)
	if err != nil || !sameImage(img, pattern(2, 2, 2)) {
		t.Errorf("embedded source does not decode to the image: %v", err)
	}
	checkEq(t, "internal", get(t, tex, "internal"), true)
	if has(tex, "relative_path") {
		t.Error("relative_path written without a file location")
	}
	checkEq(t, "elements/groups/outliner", [3]any{doc["elements"], doc["groups"], doc["outliner"]}, [3]any{[]any{}, []any{}, []any{}})
}

func TestTextureFolder(t *testing.T) {
	tests := []struct{ path, ns, folder string }{
		{"src/main/resources/assets/mymod/textures/entity/wolf.png", "mymod", "entity"},
		{"assets/a/textures/b/c/d.png", "a", "b/c"},
		{"assets/a/textures/x.png", "a", ""},
		{"textures/x.png", "", ""},
		{"assets/a/textures/x.jpg", "", ""},
		{"x/assets/a/models/x.png", "", ""},
		{"", "", ""},
	}
	for _, tc := range tests {
		ns, folder := textureFolder(tc.path)
		if ns != tc.ns || folder != tc.folder {
			t.Errorf("textureFolder(%q) = %q, %q; want %q, %q", tc.path, ns, folder, tc.ns, tc.folder)
		}
	}
}

func TestJSONWriter(t *testing.T) {
	o := newObject()
	o.set("s", "a"+string(rune(0x2028))+"b\x01\"\\é")
	o.set("n", []any{math.Copysign(0, -1), 0.1, 1e21, 3, jNumber("1.50")})
	o.set("e", []any{})
	o.set("o", newObject())
	o.set("raw", json.RawMessage(`{"b": 1.50, "a": [1, 2]}`))
	o.set("long", []any{"a-very-long-string", 1})
	o.set("null", json.RawMessage(nil))
	data, err := marshalPretty(o)
	if err != nil {
		t.Fatal(err)
	}
	bs := `\`
	want := "{\n" +
		"\t\"s\": \"a" + bs + "u2028b" + bs + "u0001" + bs + "\"" + bs + bs + "é\",\n" +
		"\t\"n\": [0, 0.1, 1000000000000000000000, 3, 1.50],\n" +
		"\t\"e\": [],\n" +
		"\t\"o\": {},\n" +
		"\t\"raw\": {\n\t\t\"b\": 1.50,\n\t\t\"a\": [1, 2]\n\t},\n" +
		"\t\"long\": [\n\t\t\"a-very-long-string\",\n\t\t1\n\t],\n" +
		"\t\"null\": null\n" +
		"}\n"
	if string(data) != want {
		t.Errorf("got:\n%s\nwant:\n%s", data, want)
	}
	if !json.Valid(data) {
		t.Error("invalid JSON")
	}
	if _, err := marshalPretty([]any{1.0, math.NaN()}); err == nil {
		t.Error("NaN was written")
	}
}

func TestSideFileRoundTrip(t *testing.T) {
	s := &Side{
		Version: SideVersion,
		Kind:    model.KindBlock,
		Alloc: model.IDAlloc{
			Next:   map[string]int{"g": 3, "c": 11, "t": 2},
			ByUUID: map[string]string{"u-c10": "c10", "u-c2": "c2", "u-g1": "g1", "u-t1": "t1"},
		},
		Palettes: map[string][]model.PaletteColor{"u-t1": {{Name: "a", Color: "#000000"}, {Name: "b", Color: "#ffffff80"}}},
	}
	data, err := EncodeSide(s)
	if err != nil {
		t.Fatal(err)
	}
	if i, j := bytes.Index(data, []byte(`"u-c2"`)), bytes.Index(data, []byte(`"u-c10"`)); i < 0 || j < 0 || i > j {
		t.Errorf("ids are not sorted by short ID:\n%s", data)
	}
	back, err := DecodeSide(data)
	if err != nil {
		t.Fatal(err)
	}
	checkEq(t, "side", back, s)
	again, _ := EncodeSide(back)
	if !bytes.Equal(again, data) {
		t.Error("side file encoding is not stable")
	}
}
