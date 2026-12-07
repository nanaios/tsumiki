package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestDisplayRead(t *testing.T) {
	m := New("item/wand", "wand", KindItem)
	if len(m.Display()) != 0 {
		t.Fatalf("no display: %v", m.Display())
	}
	// Blockbench leaves out default values; bad values and unknown slots are skipped.
	m.Extra = map[string]json.RawMessage{"display": json.RawMessage(`{
		"gui": {"rotation": [30, 225, 0], "scale": [0.625, 0.625, 0.625]},
		"head": {},
		"fixed": {"rotation": "x", "translation": [1, 2], "scale": [2, 2, 2]},
		"ground": 5,
		"hand": {"scale": [3, 3, 3]}
	}`)}
	want := map[string]DisplayTransform{
		"gui":   {Rotation: Vec3{30, 225, 0}, Scale: Vec3{0.625, 0.625, 0.625}},
		"head":  IdentityDisplay,
		"fixed": {Scale: Vec3{2, 2, 2}},
	}
	if got := m.Display(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Display = %v, want %v", got, want)
	}
	m.Extra["display"] = json.RawMessage(`[1,2]`)
	if len(m.Display()) != 0 {
		t.Fatal("a display that is not an object counts as none")
	}
}

func TestSetDisplayKeepsOtherKeys(t *testing.T) {
	m := New("block/lamp", "lamp", KindBlock)
	m.Extra = map[string]json.RawMessage{"display": json.RawMessage(`{"custom":{"a":1},"gui":{"scale":[2,2,2],"rotation_pivot":[0,1,0]},"head":{"scale":[1,1,1]}}`)}
	m.SetDisplay("gui", &DisplayTransform{Rotation: Vec3{0, -0.0, 45}, Translation: Vec3{1.5, 0, 0}, Scale: Vec3{1, 1, 1}})
	m.SetDisplay("thirdperson_righthand", &IdentityDisplay)
	m.SetDisplay("head", nil)
	m.SetDisplay("ground", nil) // not set: nothing happens
	want := `{"thirdperson_righthand":{"rotation":[0,0,0],"translation":[0,0,0],"scale":[1,1,1]},` +
		`"gui":{"rotation":[0,0,45],"translation":[1.5,0,0],"scale":[1,1,1],"rotation_pivot":[0,1,0]},"custom":{"a":1}}`
	if got := string(m.Extra["display"]); got != want {
		t.Fatalf("display =\n %s\nwant\n %s", got, want)
	}
	m.SetDisplay("gui", nil)
	m.SetDisplay("thirdperson_righthand", nil)
	if got := string(m.Extra["display"]); got != `{"custom":{"a":1}}` {
		t.Fatalf("unknown slots stay: %s", got)
	}
	n := New("block/x", "x", KindBlock) // Extra nil
	n.SetDisplay("gui", &IdentityDisplay)
	n.SetDisplay("gui", nil)
	if _, ok := n.Extra["display"]; ok {
		t.Fatal("removing the last slot removes the key")
	}
}

func TestDisplayInDoc(t *testing.T) {
	m := New("item/wand", "wand", KindItem)
	if d := m.Doc(); d.Display != nil || d.ParentModel != "" || d.GUILight != "" {
		t.Fatalf("empty item doc: %+v", d)
	}
	m.SetDisplay("gui", &IdentityDisplay)
	m.SetFrontGUILight(true)
	m.Extra["parent"] = json.RawMessage(`"minecraft:item/handheld"`)
	d := m.Doc()
	if !reflect.DeepEqual(d.Display, map[string]DisplayTransform{"gui": IdentityDisplay}) || d.ParentModel != "minecraft:item/handheld" || d.GUILight != "front" {
		t.Fatalf("item doc: %+v", d)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	_ = json.Unmarshal(data, &back)
	if _, ok := back["display"].(map[string]any)["gui"].(map[string]any)["scale"]; !ok {
		t.Fatalf("doc JSON: %s", data)
	}
	m.SetFrontGUILight(false)
	if m.FrontGUILight() || m.Extra["front_gui_light"] != nil {
		t.Fatal("side light removes the key")
	}
	e := New("entity/wolf", "wolf", KindEntity)
	e.Extra = map[string]json.RawMessage{"display": json.RawMessage(`{"gui":{}}`)}
	if d := e.Doc(); d.Display != nil {
		t.Fatalf("entity docs have no display: %+v", d.Display)
	}
}
