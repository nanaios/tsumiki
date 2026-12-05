package paint

import (
	"fmt"
	"image"
	"image/color"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/nanaios/tsumiki/internal/model"
)

// maxPaletteName is the longest palette name.
const maxPaletteName = 32

// opCreate adds a new texture to the model.
func (s *state) opCreate(a *args) error {
	name, err := a.reqStr("name")
	if err != nil {
		return err
	}
	if err := model.ValidResourceName(name); err != nil {
		return a.wrap(err)
	}
	w, err := a.optInt("width", clampSize(s.m.TexW), 1, maxTexSize)
	if err != nil {
		return err
	}
	h, err := a.optInt("height", clampSize(s.m.TexH), 1, maxTexSize)
	if err != nil {
		return err
	}
	fill := color.NRGBA{}
	if a.has("fill") {
		v, err := a.str("fill")
		if err != nil {
			return err
		}
		if fill, err = parseColor(v, nil); err != nil {
			return a.errf(`"fill": %v`, err)
		}
	}
	alias, err := s.aliasField(a)
	if err != nil {
		return err
	}
	p, err := s.newTexturePath(a, name)
	if err != nil {
		return err
	}

	id, uuid := s.m.NewTextureID()
	t := &model.Texture{ID: id, UUID: uuid, Name: name, Path: p, Image: newImage(w, h, fill)}
	s.m.Textures = append(s.m.Textures, t)
	s.canvas(t).replace(t.Image)
	s.addReplaced(id)
	if alias != "" {
		s.aliases[alias] = id
	}
	s.lines = append(s.lines, fmt.Sprintf("+ %s %s %dx%d at %s", id, name, w, h, p))

	switch {
	case s.m.UVMode == model.UVPerFace:
		// Faces that show nothing get the new texture.
		faces, cubes := 0, 0
		for _, c := range s.m.Cubes {
			n := 0
			for _, d := range model.AllDirs {
				if f := c.Faces[d]; f != nil && f.Enabled && f.Texture == "" {
					f.Texture = id
					n++
				}
			}
			if n > 0 {
				faces += n
				cubes++
			}
		}
		if faces > 0 {
			s.lines = append(s.lines, fmt.Sprintf("~ %d %s (%d %s) without a texture now use %s",
				faces, plural(faces, "face", "faces"), cubes, plural(cubes, "cube", "cubes"), id))
		}
	case s.m.Kind == model.KindEntity && len(s.m.Textures) > 1:
		first := s.m.Textures[0]
		s.warnf(a, "entity models show only their first texture (%s %s); %s is not shown on the model", first.ID, first.Name, id)
	}
	return nil
}

// newTexturePath returns the cleaned "path" of a create op, or the
// workspace's default path for the name, after checking that no other
// texture uses it and that no file exists there.
func (s *state) newTexturePath(a *args, name string) (string, error) {
	var p string
	if a.has("path") {
		raw, err := a.str("path")
		if err != nil {
			return "", err
		}
		if p, err = cleanTexturePath(raw); err != nil {
			return "", a.wrap(err)
		}
	} else {
		if s.env.TexturePath == nil {
			return "", a.errf(`no default path for new textures here; give "path" (workspace-relative, ending in .png)`)
		}
		raw := s.env.TexturePath(s.m, name)
		var err error
		if p, err = cleanTexturePath(raw); err != nil {
			return "", a.errf(`the default path %q is not usable (%s); give "path"`, raw, errMessage(err))
		}
	}
	for _, t := range s.m.Textures {
		if t.Path != "" && samePath(t.Path, p) {
			return "", a.errf(`texture %s %s already uses %s; give another "name" or "path"`, t.ID, t.Name, p)
		}
	}
	if s.env.Exists != nil && s.env.Exists(p) {
		return "", a.errf(`%s already exists; give another "name" or "path" (create never takes over an existing file)`, p)
	}
	return p, nil
}

// cleanTexturePath checks a workspace-relative PNG path and returns it
// cleaned, with forward slashes. Absolute paths and paths that leave the
// workspace are OUT_OF_WORKSPACE; other problems are INVALID_OP.
func cleanTexturePath(raw string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if p == "" {
		return "", model.Errf(model.CodeInvalidOp, "empty path")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, ":") {
		return "", model.Errf(model.CodeOutOfWorkspace, "path %q must be relative to the workspace root", raw)
	}
	for _, r := range p {
		if unicode.IsControl(r) || strings.ContainsRune(`*?"<>|`, r) {
			return "", model.Errf(model.CodeInvalidOp, "invalid character %q in path %q", r, raw)
		}
	}
	p = path.Clean(p)
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", model.Errf(model.CodeOutOfWorkspace, "path %q leaves the workspace", raw)
	}
	if !strings.EqualFold(path.Ext(p), ".png") || len(path.Base(p)) <= len(".png") {
		return "", model.Errf(model.CodeInvalidOp, "path %q must name a .png file", raw)
	}
	return p, nil
}

// samePath compares workspace-relative paths, ignoring case (Windows and
// macOS file systems usually do).
func samePath(a, b string) bool { return strings.EqualFold(path.Clean(a), path.Clean(b)) }

// aliasField decodes the optional "as" field of a create op.
func (s *state) aliasField(a *args) (string, error) {
	if !a.has("as") {
		return "", nil
	}
	v, err := a.str("as")
	if err != nil {
		return "", err
	}
	if !validAlias(v) {
		return "", a.errf(`"as" must look like "$name" (a "$" followed by letters, digits, "_" or "-"), got %q`, v)
	}
	if id, dup := s.aliases[v]; dup {
		return "", a.errf("alias %s is already defined in this call (it is %s)", v, id)
	}
	return v, nil
}

// validAlias reports whether v is "$" followed by letters, digits, "_" or
// "-" (at most 64 characters).
func validAlias(v string) bool {
	if len(v) < 2 || len(v) > 64 || v[0] != '$' {
		return false
	}
	for _, r := range v[1:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// opResize changes a texture's size.
func (s *state) opResize(a *args) error {
	t, err := s.texture(a)
	if err != nil {
		return err
	}
	if !a.has("width") && !a.has("height") {
		return a.errf(`give "width" and/or "height" (1..%d)`, maxTexSize)
	}
	oldW, oldH := t.Width(), t.Height()
	if oldW == 0 || oldH == 0 {
		if !a.has("width") || !a.has("height") {
			return a.errf(`texture %s has no pixels; give both "width" and "height"`, t.ID)
		}
	}
	w, err := a.optInt("width", oldW, 1, maxTexSize)
	if err != nil {
		return err
	}
	h, err := a.optInt("height", oldH, 1, maxTexSize)
	if err != nil {
		return err
	}
	mode, err := a.optStr("mode", "canvas")
	if err != nil {
		return err
	}
	if mode != "canvas" && mode != "scale" {
		return a.errf(`"mode" must be "canvas" (keep pixels at the top-left, crop or extend with transparent) or "scale" (nearest neighbour), got %q`, mode)
	}
	space := oldW == s.m.TexW && oldH == s.m.TexH
	setSpace, err := a.optBool("texture_size", mode == "canvas" && space)
	if err != nil {
		return err
	}

	var line string
	if w != oldW || h != oldH {
		var img *image.NRGBA
		switch {
		case oldW == 0 || oldH == 0:
			img = newImage(w, h, color.NRGBA{})
		case mode == "scale":
			img = scaleNearest(t.Image, w, h)
		default:
			img = resizeCanvas(t.Image, w, h)
		}
		s.canvas(t).replace(img)
		s.addReplaced(t.ID)
		line = fmt.Sprintf("~ %s %s resized %s -> %s (%s)", t.ID, t.Name, sizeString(oldW, oldH), sizeString(w, h), mode)
	} else {
		line = fmt.Sprintf("~ %s %s already %s", t.ID, t.Name, sizeString(w, h))
	}
	if setSpace && (s.m.TexW != w || s.m.TexH != h) {
		oldSpace := sizeString(s.m.TexW, s.m.TexH)
		line += fmt.Sprintf(", texture space %s -> %s", oldSpace, sizeString(w, h))
		for _, o := range s.m.Textures {
			if o != t && o.Width() == s.m.TexW && o.Height() == s.m.TexH {
				s.warnf(a, "%s %s stays %s while the texture space is now %s (its UVs are scaled to it)",
					o.ID, o.Name, sizeString(o.Width(), o.Height()), sizeString(w, h))
			}
		}
		s.m.TexW, s.m.TexH = w, h
	}
	s.lines = append(s.lines, line)
	return nil
}

// resizeCanvas returns a w x h copy of img with its pixels at the top-left,
// cropped or extended with transparent pixels.
func resizeCanvas(img *image.NRGBA, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	b := img.Bounds()
	cw, ch := min(w, b.Dx()), min(h, b.Dy())
	for y := 0; y < ch; y++ {
		src := img.PixOffset(b.Min.X, b.Min.Y+y)
		copy(out.Pix[y*out.Stride:y*out.Stride+cw*4], img.Pix[src:src+cw*4])
	}
	return out
}

// scaleNearest returns img scaled to w x h with nearest-neighbour sampling
// (each new pixel takes the old pixel under its center).
func scaleNearest(img *image.NRGBA, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	b := img.Bounds()
	ow, oh := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		sy := min(oh-1, (2*y+1)*oh/(2*h))
		for x := 0; x < w; x++ {
			sx := min(ow-1, (2*x+1)*ow/(2*w))
			put(out, x, y, pixel(img, sx, sy))
		}
	}
	return out
}

// opPalette sets and removes named colors of a texture.
func (s *state) opPalette(a *args) error {
	t, err := s.texture(a)
	if err != nil {
		return err
	}
	if !a.has("set") && !a.has("remove") {
		return a.errf(`give "set" {name: color} and/or "remove" [names]`)
	}
	var sets []keyValue
	if a.has("set") {
		if sets, err = a.object("set"); err != nil {
			return err
		}
	}
	var removes []string
	if a.has("remove") {
		if removes, err = a.strList("remove"); err != nil {
			return err
		}
	}
	inSet := map[string]bool{}
	for _, kv := range sets {
		if err := checkPaletteName(kv.key); err != nil {
			return a.errf("set: %v", err)
		}
		inSet[kv.key] = true
	}

	pal := slices.Clone(t.Palette)
	var parts []string
	for _, n := range removes {
		if inSet[n] {
			return a.errf("%q is both in \"set\" and in \"remove\"", n)
		}
		i := paletteIndex(pal, n)
		if i < 0 {
			if len(pal) == 0 {
				return a.notFoundf("%s has no palette, so it has no %q", t.ID, n)
			}
			names := make([]string, len(pal))
			for k, p := range pal {
				names[k] = p.Name
			}
			return a.notFoundf("the palette of %s has no %q (palette: %s)", t.ID, n, strings.Join(names, ", "))
		}
		pal = slices.Delete(pal, i, i+1)
		parts = append(parts, "-"+n)
	}
	for _, kv := range sets {
		v, ok := stringValue(kv.value)
		if !ok {
			return a.errf("set.%s must be a color string", kv.key)
		}
		// Palette names in values refer to the palette as updated so far.
		c, err := parsePaletteColor(v, t.ID, pal)
		if err != nil {
			return a.errf("set.%s: %v", kv.key, err)
		}
		cs := model.FormatColor(c)
		switch i := paletteIndex(pal, kv.key); {
		case i < 0:
			pal = append(pal, model.PaletteColor{Name: kv.key, Color: cs})
			parts = append(parts, "+"+kv.key+"="+cs)
		case pal[i].Color != cs:
			pal[i].Color = cs
			parts = append(parts, "~"+kv.key+"="+cs)
		}
	}
	t.Palette = pal
	if len(parts) == 0 {
		s.lines = append(s.lines, fmt.Sprintf("~ %s palette unchanged", t.ID))
	} else {
		s.lines = append(s.lines, fmt.Sprintf("~ %s palette: %s", t.ID, strings.Join(parts, " ")))
	}
	return nil
}

// checkPaletteName checks a palette name: ^[a-z][a-z0-9_]*$, at most 32
// characters, not "transparent".
func checkPaletteName(n string) error {
	if n == "" || len(n) > maxPaletteName {
		return fmt.Errorf("palette names have 1 to %d characters, got %q", maxPaletteName, n)
	}
	for i, r := range n {
		if !(r >= 'a' && r <= 'z' || i > 0 && (r >= '0' && r <= '9' || r == '_')) {
			return fmt.Errorf("invalid palette name %q: use a lowercase letter followed by lowercase letters, digits or \"_\"", n)
		}
	}
	if n == "transparent" {
		return fmt.Errorf(`"transparent" is a color keyword, not a palette name`)
	}
	return nil
}

// paletteIndex returns the index of the palette entry called name, or -1.
func paletteIndex(pal []model.PaletteColor, name string) int {
	return slices.IndexFunc(pal, func(p model.PaletteColor) bool { return p.Name == name })
}

// plural returns one or many depending on n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
