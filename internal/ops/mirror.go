package ops

import (
	"strings"
	"unicode/utf8"

	"github.com/nanaios/tsumiki/internal/model"
)

// mirrorCopy implements mirror_copy: every listed part is copied (groups
// with their subtree) and the copy is mirrored across the plane
// axis = center. The copy is inserted right after the original.
func (b *batch) mirrorCopy(a *args) error {
	if err := a.allow("ids", "axis", "center", "rename", "as"); err != nil {
		return err
	}
	ids, err := b.partList(a, "ids")
	if err != nil {
		return err
	}
	axis := 0
	s, ok, err := a.str("axis")
	if err != nil {
		return err
	}
	if ok {
		switch s {
		case "x":
		case "y":
			axis = 1
		case "z":
			axis = 2
		default:
			return a.errf(`"axis" must be "x", "y" or "z", got %q`, s)
		}
	}
	center, err := a.numberOr("center", 0)
	if err != nil {
		return err
	}
	rename, err := a.boolOr("rename", true)
	if err != nil {
		return err
	}
	aliases, err := b.aliasList(a, len(ids))
	if err != nil {
		return err
	}
	if err := b.checkGrowth(a, ids); err != nil {
		return err
	}
	box := b.m.UVMode == model.UVBox
	mirrorGroup := func(g *model.Group, top bool) {
		g.Origin[axis] = 2*center - g.Origin[axis]
		g.Rotation = mirrorRotation(g.Rotation, axis)
		if rename {
			g.Name = mirrorName(g.Name, top)
		}
	}
	mirrorCube := func(c *model.Cube, top bool) {
		c.From[axis] = 2*center - (c.From[axis] + c.Size[axis])
		c.Origin[axis] = 2*center - c.Origin[axis]
		c.Rotation = mirrorRotation(c.Rotation, axis)
		if box {
			c.Mirror = !c.Mirror
		} else {
			mirrorFaces(c, axis)
		}
		if rename {
			c.Name = mirrorName(c.Name, top)
		}
	}
	for k, id := range ids {
		nid := b.copyTree(id, b.m.ParentOf(id), b.m.IndexInParent(id)+1, mirrorGroup, mirrorCube)
		if aliases != nil {
			if err := b.defineAlias(a, aliases[k], nid); err != nil {
				return err
			}
		}
	}
	return nil
}

// mirrorRotation returns the rotation of a part mirrored on axis: the
// components of the other two axes change sign.
func mirrorRotation(r model.Vec3, axis int) model.Vec3 {
	for k := range r {
		if k != axis && r[k] != 0 {
			r[k] = -r[k]
		}
	}
	return r
}

// mirrorPairs are the faces that trade places in a mirror on x, y and z.
var mirrorPairs = [3][2]model.Dir{{model.East, model.West}, {model.Up, model.Down}, {model.North, model.South}}

// mirrorDir returns the direction d becomes in a mirror on axis.
func mirrorDir(d model.Dir, axis int) model.Dir {
	switch p := mirrorPairs[axis]; d {
	case p[0]:
		return p[1]
	case p[1]:
		return p[0]
	}
	return d
}

// mirrorFaces mirrors the faces of a per-face cube on axis: the two faces
// on that axis trade places (with their cullface directions), and every
// face image is flipped. On x every face flips left-right as seen on the
// face; on y every face flips top-bottom; on z the side faces flip
// left-right and up/down top-bottom. For faces with a UV rotation of 90 or
// 270 degrees that is the other UV axis.
func mirrorFaces(c *model.Cube, axis int) {
	c.EnsureFaces()
	p := mirrorPairs[axis]
	c.Faces[p[0]], c.Faces[p[1]] = c.Faces[p[1]], c.Faces[p[0]]
	for _, d := range model.AllDirs {
		f := c.Faces[d]
		across := axis == 0 || axis == 2 && d != model.Up && d != model.Down
		quarter := ((f.Rotation/90)%4+4)%4%2 == 1
		if across != quarter {
			f.UV[0], f.UV[2] = f.UV[2], f.UV[0]
		} else {
			f.UV[1], f.UV[3] = f.UV[3], f.UV[1]
		}
		if cd, ok := model.ParseDir(f.Cullface); ok {
			f.Cullface = string(mirrorDir(cd, axis))
		}
	}
}

// mirrorSuffix is appended to the name of a mirrored copy without a side
// token.
const mirrorSuffix = "_mirror"

// mirrorName returns the name of a mirrored copy: left/right tokens swapped
// (see swapSides); without any token, the copy of a listed part (top) gets
// "_mirror" and parts inside a copied group keep their name.
func mirrorName(name string, top bool) string {
	if out, n := swapSides(name); n > 0 {
		return clipRunes(out, maxNameLen)
	}
	if !top {
		return name
	}
	return clipRunes(name, maxNameLen-len(mirrorSuffix)) + mirrorSuffix
}

// sideSwaps maps side tokens to their opposite. Single letters only count
// next to an underscore ("ear_l", "l_ear").
var sideSwaps = map[string]string{
	"left": "right", "right": "left",
	"Left": "Right", "Right": "Left",
	"LEFT": "RIGHT", "RIGHT": "LEFT",
	"l": "r", "r": "l", "L": "R", "R": "L",
}

// swapSides swaps whole left/right tokens in a name and returns the number
// of swaps. Words are runs of ASCII letters, also split at camelCase
// boundaries: "left_leg" -> "right_leg", "ear_l" -> "ear_r",
// "LeftArm" -> "RightArm"; "leftover" is left alone.
func swapSides(s string) (string, int) {
	var out strings.Builder
	n := 0
	for i := 0; i < len(s); {
		if !isLetter(s[i]) {
			out.WriteByte(s[i])
			i++
			continue
		}
		j := wordEnd(s, i)
		w := s[i:j]
		r, ok := sideSwaps[w]
		if ok && len(w) == 1 {
			ok = i > 0 && s[i-1] == '_' || j < len(s) && s[j] == '_'
		}
		if ok {
			out.WriteString(r)
			n++
		} else {
			out.WriteString(w)
		}
		i = j
	}
	return out.String(), n
}

// wordEnd returns the end of the word starting at s[i] (an ASCII letter).
func wordEnd(s string, i int) int {
	j := i + 1
	for ; j < len(s) && isLetter(s[j]); j++ {
		if isLower(s[j-1]) && isUpper(s[j]) {
			break // leftArm
		}
		if isUpper(s[j-1]) && isUpper(s[j]) && j+1 < len(s) && isLower(s[j+1]) {
			break // LEFTArm
		}
	}
	return j
}

func isLower(c byte) bool  { return c >= 'a' && c <= 'z' }
func isUpper(c byte) bool  { return c >= 'A' && c <= 'Z' }
func isLetter(c byte) bool { return isLower(c) || isUpper(c) }

// clipRunes shortens s to at most n characters.
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
