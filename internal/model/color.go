package model

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
)

// ParseColor parses "#rgb", "#rgba", "#rrggbb", "#rrggbbaa" (the leading "#"
// is optional) or "transparent".
func ParseColor(s string) (color.NRGBA, error) {
	t := strings.TrimSpace(strings.ToLower(s))
	if t == "transparent" || t == "clear" {
		return color.NRGBA{}, nil
	}
	t = strings.TrimPrefix(t, "#")
	expand := func(c byte) string { return string([]byte{c, c}) }
	switch len(t) {
	case 3:
		t = expand(t[0]) + expand(t[1]) + expand(t[2]) + "ff"
	case 4:
		t = expand(t[0]) + expand(t[1]) + expand(t[2]) + expand(t[3])
	case 6:
		t += "ff"
	case 8:
	default:
		return color.NRGBA{}, fmt.Errorf("invalid color %q (use #rrggbb, #rrggbbaa or a palette name)", s)
	}
	v, err := strconv.ParseUint(t, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("invalid color %q (use #rrggbb, #rrggbbaa or a palette name)", s)
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, nil
}

// FormatColor formats a color as "#rrggbb", or "#rrggbbaa" when it is not
// fully opaque. A fully transparent color is "#00000000".
func FormatColor(c color.NRGBA) string {
	if c.A == 0 {
		return "#00000000"
	}
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

// ResolveColor parses a color that may also be the name of a palette entry.
func ResolveColor(s string, palette []PaletteColor) (color.NRGBA, error) {
	for _, p := range palette {
		if p.Name == s {
			return ParseColor(p.Color)
		}
	}
	return ParseColor(s)
}
