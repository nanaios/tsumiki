package model

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
)

// Block and item models have display transforms: how the game turns, moves
// and scales the model in each place it shows it as an item (the "display"
// object of Minecraft's model JSON). Tsumiki keeps them among the model's
// preserved .bbmodel keys (Model.Extra["display"]), where Blockbench stores
// them too, so files round-trip unchanged; the accessors below read and
// write them. Two more preserved keys belong with them:
//   - "front_gui_light": true lights the model from the front in the GUI
//     ("gui_light": "front" in the exported JSON; the default is "side");
//   - "parent": the parent model, whose transforms apply to the slots the
//     model does not set (Tsumiki exports minecraft:block/block when unset).

// DisplaySlots lists the display contexts in the order the editor and the
// exported JSON use. Minecraft 1.21.9 and later also read on_shelf.
var DisplaySlots = []string{
	"thirdperson_righthand", "thirdperson_lefthand",
	"firstperson_righthand", "firstperson_lefthand",
	"head", "gui", "ground", "fixed", "on_shelf",
}

// Limits of display values: Minecraft clamps translations to ±80 pixels and
// scales to ±4.
const (
	MaxDisplayTranslation = 80
	MaxDisplayScale       = 4
)

// DisplayTransform is the transform of one display slot. The game moves the
// model's center (8,8,8) to the origin, scales it, turns it (around X, then
// Y, then Z of the turned frame: R = Rx·Ry·Rz) and moves it by Translation.
type DisplayTransform struct {
	Rotation    Vec3 `json:"rotation"`    // degrees
	Translation Vec3 `json:"translation"` // pixels
	Scale       Vec3 `json:"scale"`
}

// IdentityDisplay is a slot without values: no turn, no move, scale 1.
var IdentityDisplay = DisplayTransform{Scale: Vec3{1, 1, 1}}

// ValidDisplaySlot reports whether s is one of DisplaySlots.
func ValidDisplaySlot(s string) bool { return slices.Contains(DisplaySlots, s) }

// Display returns the transforms of the slots the model sets. A missing or
// unreadable value of a slot counts as the identity's (rotation 0,
// translation 0, scale 1), as in the game; slots that are not objects and
// unknown slot names are left out.
func (m *Model) Display() map[string]DisplayTransform {
	out := map[string]DisplayTransform{}
	for _, f := range objectFields(m.Extra["display"]) {
		if !ValidDisplaySlot(f.key) {
			continue
		}
		fields := objectFields(f.val)
		if fields == nil {
			continue
		}
		t := IdentityDisplay
		for _, v := range fields {
			switch v.key {
			case "rotation":
				readVec3(v.val, &t.Rotation)
			case "translation":
				readVec3(v.val, &t.Translation)
			case "scale":
				readVec3(v.val, &t.Scale)
			}
		}
		out[f.key] = t
	}
	return out
}

// SetDisplay sets the transform of one slot, or with nil removes the slot
// (the parent model's transform applies again). The slots are written in
// DisplaySlots order with unknown slots after them; other keys of a slot's
// object (such as Blockbench's pivots) are kept. Removing the last slot
// removes the "display" key.
func (m *Model) SetDisplay(slot string, t *DisplayTransform) {
	slots := objectFields(m.Extra["display"])
	i := slices.IndexFunc(slots, func(f rawField) bool { return f.key == slot })
	switch {
	case t == nil && i >= 0:
		slots = slices.Delete(slots, i, i+1)
	case t != nil:
		val := []rawField{{"rotation", vec3JSON(t.Rotation)}, {"translation", vec3JSON(t.Translation)}, {"scale", vec3JSON(t.Scale)}}
		if i >= 0 {
			for _, f := range objectFields(slots[i].val) {
				if f.key != "rotation" && f.key != "translation" && f.key != "scale" {
					val = append(val, f)
				}
			}
			slots[i].val = encodeObject(val)
		} else {
			slots = append(slots, rawField{slot, encodeObject(val)})
		}
	}
	slices.SortStableFunc(slots, func(a, b rawField) int { return slotRank(a.key) - slotRank(b.key) })
	if len(slots) == 0 {
		delete(m.Extra, "display")
		return
	}
	m.setExtra("display", encodeObject(slots))
}

// slotRank orders DisplaySlots first, unknown slots after them.
func slotRank(slot string) int {
	if i := slices.Index(DisplaySlots, slot); i >= 0 {
		return i
	}
	return len(DisplaySlots)
}

// FrontGUILight reports whether the model is lit from the front in the GUI
// (the preserved "front_gui_light" is true).
func (m *Model) FrontGUILight() bool {
	return string(bytes.TrimSpace(m.Extra["front_gui_light"])) == "true"
}

// SetFrontGUILight sets "front_gui_light". false (the default, side light)
// removes the key.
func (m *Model) SetFrontGUILight(v bool) {
	if !v {
		delete(m.Extra, "front_gui_light")
		return
	}
	m.setExtra("front_gui_light", json.RawMessage("true"))
}

// ParentModel returns the preserved "parent" model ("" when it is unset or
// not a string).
func (m *Model) ParentModel() string {
	var s string
	if json.Unmarshal(m.Extra["parent"], &s) != nil {
		return ""
	}
	return s
}

func (m *Model) setExtra(key string, v json.RawMessage) {
	if m.Extra == nil {
		m.Extra = map[string]json.RawMessage{}
	}
	m.Extra[key] = v
}

// rawField is one field of a JSON object.
type rawField struct {
	key string
	val json.RawMessage
}

// objectFields returns the fields of a JSON object in their order, or nil
// when raw is not an object.
func objectFields(raw json.RawMessage) []rawField {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	out := []rawField{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, _ := tok.(string)
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil
		}
		if i := slices.IndexFunc(out, func(f rawField) bool { return f.key == key }); i >= 0 {
			out[i].val = val // a repeated key: the last value wins, as in encoding/json
			continue
		}
		out = append(out, rawField{key, val})
	}
	return out
}

// encodeObject writes fields as a compact JSON object.
func encodeObject(fields []rawField) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(f.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(f.val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// readVec3 reads an array of three finite numbers into v (unchanged when raw
// is anything else).
func readVec3(raw json.RawMessage, v *Vec3) {
	var a []float64
	if json.Unmarshal(raw, &a) != nil || len(a) != 3 {
		return
	}
	*v = Vec3{a[0], a[1], a[2]}
}

// vec3JSON writes a vector as a JSON array of the shortest numbers.
func vec3JSON(v Vec3) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('[')
	for k, x := range v {
		if k > 0 {
			b.WriteByte(',')
		}
		if x == 0 || math.IsNaN(x) || math.IsInf(x, 0) {
			x = 0 // no -0, and JSON has no NaN or infinity
		}
		b.WriteString(strconv.FormatFloat(x, 'f', -1, 64))
	}
	b.WriteByte(']')
	return b.Bytes()
}
