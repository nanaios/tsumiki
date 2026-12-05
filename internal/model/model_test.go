package model

import (
	"encoding/json"
	"math"
	"testing"
)

func TestBoxUVRects(t *testing.T) {
	r := BoxUVRects(Vec3{8, 8, 8}, [2]float64{0, 0}, false)
	want := map[Dir][4]float64{
		East:  {0, 8, 8, 16},
		North: {8, 8, 16, 16},
		West:  {16, 8, 24, 16},
		South: {24, 8, 32, 16},
		Up:    {16, 8, 8, 0},
		Down:  {24, 0, 16, 8},
	}
	for d, w := range want {
		if r[d] != w {
			t.Errorf("%s: got %v want %v", d, r[d], w)
		}
	}
	// A 4x6x2 cube at offset (10, 20).
	r = BoxUVRects(Vec3{4, 6, 2}, [2]float64{10, 20}, false)
	if got, w := r[North], [4]float64{12, 22, 16, 28}; got != w {
		t.Errorf("north: got %v want %v", got, w)
	}
	if got, w := r[Down], [4]float64{20, 20, 16, 22}; got != w {
		t.Errorf("down: got %v want %v", got, w)
	}
	m := BoxUVRects(Vec3{8, 8, 8}, [2]float64{0, 0}, true)
	wantM := map[Dir][4]float64{
		East:  {24, 8, 16, 16},
		West:  {8, 8, 0, 16},
		North: {16, 8, 8, 16},
		South: {32, 8, 24, 16},
		Up:    {8, 8, 16, 0},
		Down:  {16, 0, 24, 8},
	}
	for d, w := range wantM {
		if m[d] != w {
			t.Errorf("mirror %s: got %v want %v", d, m[d], w)
		}
	}
	if w, h := BoxUVFootprint(Vec3{8, 12, 4}); w != 24 || h != 16 {
		t.Errorf("footprint %v %v", w, h)
	}
}

func TestRotationMatrix(t *testing.T) {
	near := func(a, b Vec3) bool {
		for i := range a {
			if math.Abs(a[i]-b[i]) > 1e-9 {
				return false
			}
		}
		return true
	}
	// 90 degrees around Y turns +X into -Z.
	if got := RotationMatrix(Vec3{0, 90, 0}).Apply(Vec3{1, 0, 0}); !near(got, Vec3{0, 0, -1}) {
		t.Errorf("Y90: %v", got)
	}
	// 90 around X turns +Y into +Z.
	if got := RotationMatrix(Vec3{90, 0, 0}).Apply(Vec3{0, 1, 0}); !near(got, Vec3{0, 0, 1}) {
		t.Errorf("X90: %v", got)
	}
	// Order: X first, then Z. (0,1,0) -X90-> (0,0,1) -Z90-> (0,0,1).
	if got := RotationMatrix(Vec3{90, 0, 90}).Apply(Vec3{0, 1, 0}); !near(got, Vec3{0, 0, 1}) {
		t.Errorf("XZ: %v", got)
	}
	p := PivotRotation(Vec3{0, 0, 90}, Vec3{1, 1, 0})
	if got := p.Apply(Vec3{2, 1, 0}); !near(got, Vec3{1, 2, 0}) {
		t.Errorf("pivot: %v", got)
	}
}

func buildTree(t *testing.T) *Model {
	t.Helper()
	m := New("entity/test", "test", KindEntity)
	g1, _ := m.NewGroupID()
	m.Groups[g1] = &Group{ID: g1, Name: "body", Visible: true}
	m.Attach(g1, "", -1)
	g2, _ := m.NewGroupID()
	m.Groups[g2] = &Group{ID: g2, Name: "head", Visible: true}
	m.Attach(g2, g1, -1)
	c1, _ := m.NewCubeID()
	c := &Cube{ID: c1, Name: "skull", Size: Vec3{8, 8, 8}, Visible: true}
	c.EnsureFaces()
	m.Cubes[c1] = c
	m.Attach(c1, g2, -1)
	c2, _ := m.NewCubeID()
	cc := &Cube{ID: c2, Name: "torso", Size: Vec3{8, 12, 4}, Visible: true}
	cc.EnsureFaces()
	m.Cubes[c2] = cc
	m.Attach(c2, g1, 0)
	if err := m.Check(); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTree(t *testing.T) {
	m := buildTree(t)
	if got := m.Children("g1"); len(got) != 2 || got[0] != "c2" || got[1] != "g2" {
		t.Fatalf("children: %v", got)
	}
	if !m.IsAncestor("g1", "c1") || m.IsAncestor("g2", "c2") {
		t.Fatal("IsAncestor")
	}
	var order []string
	m.Walk(func(id string, depth int) bool { order = append(order, id); return true })
	if len(order) != 4 || order[0] != "g1" || order[1] != "c2" || order[2] != "g2" || order[3] != "c1" {
		t.Fatalf("walk: %v", order)
	}
	n := m.Clone()
	n.RemoveNode("g2")
	if n.Cubes["c1"] != nil || n.Groups["g2"] != nil {
		t.Fatal("RemoveNode left descendants")
	}
	if err := n.Check(); err != nil {
		t.Fatal(err)
	}
	if m.Cubes["c1"] == nil {
		t.Fatal("Clone shared maps")
	}
	// IDs are never reused.
	id, _ := n.NewCubeID()
	if id != "c3" {
		t.Fatalf("new id %s", id)
	}
}

func TestIDAllocAssign(t *testing.T) {
	a := NewIDAlloc()
	if id := a.Assign("c", "u1", nil); id != "c1" {
		t.Fatal(id)
	}
	if id := a.Assign("c", "u2", nil); id != "c2" {
		t.Fatal(id)
	}
	if id := a.Assign("c", "u1", nil); id != "c1" {
		t.Fatal(id)
	}
	// u1 is now a group: it gets a fresh group ID.
	if id := a.Assign("g", "u1", nil); id != "g1" {
		t.Fatal(id)
	}
	// Round trip through JSON.
	b, _ := json.Marshal(a)
	var back IDAlloc
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if id := back.Assign("c", "u3", nil); id != "c3" {
		t.Fatal(id)
	}
}

func TestColors(t *testing.T) {
	for in, want := range map[string]string{
		"#fff":        "#ffffff",
		"#8b5a2b":     "#8b5a2b",
		"8B5A2B80":    "#8b5a2b80",
		"transparent": "#00000000",
		"#1234":       "#11223344",
	} {
		c, err := ParseColor(in)
		if err != nil {
			t.Fatal(in, err)
		}
		if got := FormatColor(c); got != want {
			t.Errorf("%s: %s want %s", in, got, want)
		}
	}
	if _, err := ParseColor("#12"); err == nil {
		t.Error("expected error")
	}
	c, err := ResolveColor("fur", []PaletteColor{{Name: "fur", Color: "#010203"}})
	if err != nil || c.R != 1 || c.G != 2 || c.B != 3 || c.A != 255 {
		t.Error(c, err)
	}
}

func TestFaceUVCorners(t *testing.T) {
	f := &Face{UV: [4]float64{0, 0, 4, 2}}
	c := FaceUVCorners(f)
	if c[0] != [2]float64{0, 0} || c[2] != [2]float64{4, 2} {
		t.Fatal(c)
	}
	f.Rotation = 90
	c = FaceUVCorners(f)
	// The face's top-right corner now shows the texture's top-left.
	if c[1] != [2]float64{0, 0} || c[0] != [2]float64{0, 2} {
		t.Fatal(c)
	}
}

func TestValidModelID(t *testing.T) {
	for _, ok := range []string{"entity/wolf", "wolf", "block/ruby_ore", "Entity/Big Wolf"} {
		if err := ValidModelID(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "../x", "a/../b", "/abs", "c:/x", `a\b`, "a//b", "a/.", "a/b."} {
		if err := ValidModelID(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
	if ValidResourceName("Wolf") == nil || ValidResourceName("wolf_2") != nil {
		t.Error("ValidResourceName")
	}
}

func TestWorldTransformAndBounds(t *testing.T) {
	m := buildTree(t)
	c := m.Cubes["c1"]
	c.From = Vec3{-4, 24, -4}
	g := m.Groups["g2"]
	g.Origin = Vec3{0, 24, 0}
	g.Rotation = Vec3{0, 90, 0}
	corners := m.CubeCorners("c1")
	// Rotating the box [-4,4]x[24,32]x[-4,4] by 90 degrees around Y at the
	// origin leaves its bounds unchanged.
	lo, hi := corners[0], corners[0]
	for _, p := range corners {
		for k := 0; k < 3; k++ {
			lo[k] = math.Min(lo[k], p[k])
			hi[k] = math.Max(hi[k], p[k])
		}
	}
	if math.Abs(lo[0]+4) > 1e-9 || math.Abs(hi[1]-32) > 1e-9 {
		t.Fatal(lo, hi)
	}
	if _, _, ok := m.Bounds(); !ok {
		t.Fatal("bounds")
	}
	d := m.Doc()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	cubes := back["cubes"].(map[string]any)
	faces := cubes["c1"].(map[string]any)["faces"].(map[string]any)
	if _, ok := faces["north"]; !ok {
		t.Fatal("faces not keyed by direction")
	}
}

func TestElementFlags(t *testing.T) {
	c := &Cube{ID: "c1"}
	if !c.Shade() || c.LightEmission() != 0 {
		t.Fatalf("defaults: shade %v, light %d", c.Shade(), c.LightEmission())
	}
	for raw, want := range map[string]int{"7": 7, "7.0": 7, "15": 15, "0": 0, "16": 0, "2.5": 0, `"7"`: 0, "null": 0} {
		c.Extra = map[string]json.RawMessage{"light_emission": json.RawMessage(raw), "shade": json.RawMessage("true")}
		if got := c.LightEmission(); got != want || !c.Shade() {
			t.Errorf("light_emission %s: got %d (shade %v), want %d", raw, got, c.Shade(), want)
		}
	}
	c.Extra = nil
	c.SetShade(false)
	c.SetLightEmission(30)
	if c.Shade() || c.LightEmission() != MaxLightEmission || string(c.Extra["light_emission"]) != "15" {
		t.Fatalf("set: shade %v, extra %s", c.Shade(), c.Extra)
	}
	n := c.Clone()
	n.SetShade(true)
	n.SetLightEmission(0)
	if len(n.Extra) != 0 || c.Shade() || c.LightEmission() != 15 {
		t.Fatalf("clone: %s, original %s", n.Extra, c.Extra)
	}
}
