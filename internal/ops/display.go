package ops

import (
	"math"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// setDisplay implements set_display: the display transform of one slot of
// a block or item model (model/display.go). A slot the model does not set
// yet starts from the identity (rotation 0, translation 0, scale 1), not
// from the parent model's values; "reset": true removes the slot so that
// the parent's transform applies again.
func (b *batch) setDisplay(a *args) error {
	if err := a.allow("slot", "rotation", "translation", "scale", "reset"); err != nil {
		return err
	}
	m := b.m
	if m.Kind == model.KindEntity {
		return a.errf("entity models have no display settings (block and item models do)")
	}
	slots := strings.Join(model.DisplaySlots, ", ")
	slot, ok, err := a.str("slot")
	if err != nil {
		return err
	}
	if !ok {
		return a.errf(`missing "slot" (%s)`, slots)
	}
	if !model.ValidDisplaySlot(slot) {
		return a.errf("unknown slot %q (%s)", slot, slots)
	}
	reset, _, err := a.boolean("reset")
	if err != nil {
		return err
	}
	values := a.has("rotation") || a.has("translation") || a.has("scale")
	switch {
	case reset && values:
		return a.errf(`"reset" removes the slot: give it without "rotation", "translation" and "scale"`)
	case reset:
		m.SetDisplay(slot, nil)
	case !values:
		return a.errf(`nothing to change: give "rotation", "translation" and/or "scale" (or "reset": true)`)
	default:
		t, ok := m.Display()[slot]
		if !ok {
			t = model.IdentityDisplay
		}
		for _, f := range []struct {
			name  string
			v     *model.Vec3
			limit float64
		}{
			{"rotation", &t.Rotation, 0},
			{"translation", &t.Translation, model.MaxDisplayTranslation},
			{"scale", &t.Scale, model.MaxDisplayScale},
		} {
			p, ok, err := a.patch(f.name)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			*f.v = p.apply(*f.v)
			for _, x := range f.v {
				if f.limit > 0 && math.Abs(x) > f.limit {
					return a.errf("%q must be within -%s..%s (Minecraft clamps it), got %s", a.name(f.name), FormatNum(f.limit), FormatNum(f.limit), fmtVec(*f.v))
				}
			}
		}
		m.SetDisplay(slot, &t)
	}
	b.entries = append(b.entries, entry{kind: entryDisplay, id: slot})
	return nil
}

// displayLine returns the result line of a slot set_display changed ("" when
// it ends as it was).
func displayLine(before, after map[string]model.DisplayTransform, slot string) string {
	old, had := before[slot]
	t, has := after[slot]
	switch {
	case !has && had:
		return "~ display " + slot + " reset (the parent model's transform applies)"
	case has && (!had || old != t):
		return "~ display " + slot + " rotation" + fmtVec(t.Rotation) + " translation" + fmtVec(t.Translation) + " scale" + fmtVec(t.Scale)
	}
	return ""
}
