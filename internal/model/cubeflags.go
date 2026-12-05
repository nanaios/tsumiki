package model

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// Minecraft block and item model elements have two flags that Tsumiki keeps
// among the cube's preserved .bbmodel keys (Cube.Extra), where Blockbench
// stores them too:
//   - "shade": false draws the cube's faces without the game's directional
//     shading (glowing parts such as flames and crystals);
//   - "light_emission": 1..15, the light level the cube's faces are drawn
//     with (read by recent Minecraft versions; 0 or missing = none).
//
// The accessors below read and write them; entity models do not use them.

// MaxLightEmission is the largest light_emission value.
const MaxLightEmission = 15

// Shade reports whether the cube gets directional shading: false only when
// its preserved "shade" key is false.
func (c *Cube) Shade() bool {
	return string(bytes.TrimSpace(c.Extra["shade"])) != "false"
}

// SetShade sets the "shade" flag. true (the default) removes the key.
func (c *Cube) SetShade(v bool) {
	if v {
		delete(c.Extra, "shade")
		return
	}
	c.setExtra("shade", json.RawMessage("false"))
}

// LightEmission returns the cube's "light_emission": a whole number from 1
// to MaxLightEmission, else 0 (missing or not a valid level).
func (c *Cube) LightEmission() int {
	raw, ok := c.Extra["light_emission"]
	if !ok {
		return 0
	}
	var v float64
	if json.Unmarshal(raw, &v) != nil || v < 1 || v > MaxLightEmission || v != math.Trunc(v) {
		return 0
	}
	return int(v)
}

// SetLightEmission sets "light_emission", clamped to 0..MaxLightEmission.
// 0 removes the key.
func (c *Cube) SetLightEmission(n int) {
	if n <= 0 {
		delete(c.Extra, "light_emission")
		return
	}
	c.setExtra("light_emission", json.RawMessage(strconv.Itoa(min(n, MaxLightEmission))))
}

func (c *Cube) setExtra(key string, v json.RawMessage) {
	if c.Extra == nil {
		c.Extra = map[string]json.RawMessage{}
	}
	c.Extra[key] = v
}
