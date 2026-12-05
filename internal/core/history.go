package core

import (
	"image"

	"github.com/nanaios/tsumiki/internal/model"
)

// History caps (variables so that tests can lower them).
var (
	maxHistoryEntries       = 200
	maxHistoryBytes   int64 = 256 << 20
)

// histEntry is one undo step: the structure before and after (models
// without texture images) and the texture changes.
type histEntry struct {
	rev     int // the revision the change created
	label   string
	before  *model.Model
	after   *model.Model
	changes []texChange
	touched []string
	deleted []string
	size    int64 // bytes of pixel data held by changes
}

// texChange is the pixel change of one texture in a history entry: either
// a rectangle (rect true; before/after pixels of the rectangle) or the
// whole image (created, resized or deleted textures; a nil image means the
// texture did not exist on that side).
type texChange struct {
	id        string
	rect      bool
	r         image.Rectangle
	beforePix []byte
	afterPix  []byte
	before    *image.NRGBA
	after     *image.NRGBA
}

// patch returns the rectangle's pixels as a TexPatch (before or after).
func (c texChange) patch(before bool) TexPatch {
	pix := c.afterPix
	if before {
		pix = c.beforePix
	}
	return TexPatch{Texture: c.id, X: c.r.Min.X, Y: c.r.Min.Y, W: c.r.Dx(), H: c.r.Dy(), RGBA: pix}
}

// history is the linear undo/redo stack of a document.
type history struct {
	undo  []*histEntry
	redo  []*histEntry
	bytes int64 // pixel bytes held by both stacks
}

// push adds a new change: the redo stack is cleared and the oldest entries
// are dropped beyond the caps (the newest entry is always kept).
func (h *history) push(e *histEntry) {
	for _, r := range h.redo {
		h.bytes -= r.size
	}
	clear(h.redo)
	h.redo = h.redo[:0]
	h.undo = append(h.undo, e)
	h.bytes += e.size
	for len(h.undo) > 1 && (len(h.undo) > maxHistoryEntries || h.bytes > maxHistoryBytes) {
		h.bytes -= h.undo[0].size
		h.undo[0] = nil
		h.undo = h.undo[1:]
	}
}

// peek returns the entry the next undo (or redo) would apply, or nil.
func (h *history) peek(undo bool) *histEntry {
	s := h.redo
	if undo {
		s = h.undo
	}
	if len(s) == 0 {
		return nil
	}
	return s[len(s)-1]
}

// move moves the top entry from the undo stack to the redo stack (undo) or
// back (redo).
func (h *history) move(undo bool) {
	from, to := &h.redo, &h.undo
	if undo {
		from, to = &h.undo, &h.redo
	}
	n := len(*from)
	if n == 0 {
		return
	}
	e := (*from)[n-1]
	(*from)[n-1] = nil
	*from = (*from)[:n-1]
	*to = append(*to, e)
}

// state returns the public HistoryState.
func (h *history) state() HistoryState {
	s := HistoryState{CanUndo: len(h.undo) > 0, CanRedo: len(h.redo) > 0}
	if s.CanUndo {
		s.UndoLabel = h.undo[len(h.undo)-1].label
	}
	if s.CanRedo {
		s.RedoLabel = h.redo[len(h.redo)-1].label
	}
	return s
}

// stripImages returns a deep copy of m's structure without texture images,
// for the history (the images are kept as patches instead).
func stripImages(m *model.Model) *model.Model {
	c := m.Clone()
	for _, t := range c.Textures {
		t.Image = nil
	}
	return c
}

// diffTextures returns the pixel changes from before to after. Images are
// copy-on-write, so a texture whose image pointer is unchanged did not
// change. rects gives the changed rectangle of textures whose pixels
// changed in place (same size); every other change keeps whole images.
func diffTextures(before, after *model.Model, rects map[string]image.Rectangle) []texChange {
	var out []texChange
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		bi, ai := imageOf(before, id), imageOf(after, id)
		if bi == ai {
			return
		}
		if r, ok := rects[id]; ok && bi != nil && ai != nil && bi.Bounds() == ai.Bounds() && r.In(ai.Bounds()) && !r.Empty() {
			out = append(out, texChange{id: id, rect: true, r: r, beforePix: subPixels(bi, r), afterPix: subPixels(ai, r)})
			return
		}
		out = append(out, texChange{id: id, before: bi, after: ai})
	}
	for _, t := range before.Textures {
		add(t.ID)
	}
	for _, t := range after.Textures {
		add(t.ID)
	}
	return out
}

// imageOf returns the image of a texture, or nil.
func imageOf(m *model.Model, id string) *image.NRGBA {
	if t := m.Texture(id); t != nil {
		return t.Image
	}
	return nil
}

// changesSize returns the bytes of pixel data held by changes.
func changesSize(changes []texChange) int64 {
	var n int64
	for _, c := range changes {
		n += int64(len(c.beforePix) + len(c.afterPix))
		if c.before != nil {
			n += int64(len(c.before.Pix))
		}
		if c.after != nil {
			n += int64(len(c.after.Pix))
		}
	}
	return n
}

// subPixels copies the pixels of r (inside img's bounds) row by row.
func subPixels(img *image.NRGBA, r image.Rectangle) []byte {
	w := r.Dx() * 4
	out := make([]byte, 0, w*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := img.PixOffset(r.Min.X, y)
		out = append(out, img.Pix[i:i+w]...)
	}
	return out
}

// putPixels writes pixels (as returned by subPixels) into r of img.
func putPixels(img *image.NRGBA, r image.Rectangle, pix []byte) {
	w := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := img.PixOffset(r.Min.X, y)
		o := (y - r.Min.Y) * w
		copy(img.Pix[i:i+w], pix[o:o+w])
	}
}

// fullImage is a whole texture to send in an event (PNG-encoded at
// delivery).
type fullImage struct {
	id  string
	img *image.NRGBA
}

// restore builds the model of an undo (or redo): the target structure with
// the current images, then the before (or after) side of every texture
// change. It returns the model and the restored pixels for the event.
func restore(target, cur *model.Model, changes []texChange, undo bool) (*model.Model, []TexPatch, []fullImage) {
	next := target.Clone()
	for _, t := range next.Textures {
		t.Image = imageOf(cur, t.ID)
	}
	var patches []TexPatch
	var fulls []fullImage
	for _, c := range changes {
		t := next.Texture(c.id)
		if t == nil {
			continue // the texture does not exist on this side
		}
		if c.rect {
			if t.Image == nil || !c.r.In(t.Image.Bounds()) {
				continue // cannot happen with a linear history
			}
			p := c.patch(undo)
			img := model.CloneImage(t.Image)
			putPixels(img, c.r, p.RGBA)
			t.Image = img
			patches = append(patches, p)
			continue
		}
		img := c.after
		if undo {
			img = c.before
		}
		t.Image = img
		if img != nil {
			fulls = append(fulls, fullImage{id: c.id, img: img})
		}
	}
	return next, patches, fulls
}
