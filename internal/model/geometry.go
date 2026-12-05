package model

import "math"

// Mat3 is a 3x3 row-major matrix.
type Mat3 [3][3]float64

// Identity3 is the identity matrix.
var Identity3 = Mat3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}

// Mul returns a*b.
func (a Mat3) Mul(b Mat3) Mat3 {
	var r Mat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i][j] = a[i][0]*b[0][j] + a[i][1]*b[1][j] + a[i][2]*b[2][j]
		}
	}
	return r
}

// Apply returns a*v.
func (a Mat3) Apply(v Vec3) Vec3 {
	return Vec3{
		a[0][0]*v[0] + a[0][1]*v[1] + a[0][2]*v[2],
		a[1][0]*v[0] + a[1][1]*v[1] + a[1][2]*v[2],
		a[2][0]*v[0] + a[2][1]*v[1] + a[2][2]*v[2],
	}
}

// RotationMatrix returns the rotation for Euler angles in degrees, in the
// order Blockbench and Minecraft's ModelPart use: R = Rz * Ry * Rx (a point
// is turned around X first, then Y, then Z). Positive angles turn
// counter-clockwise when looking from the positive axis toward the origin.
func RotationMatrix(rot Vec3) Mat3 {
	rx, ry, rz := rot[0]*math.Pi/180, rot[1]*math.Pi/180, rot[2]*math.Pi/180
	cx, sx := math.Cos(rx), math.Sin(rx)
	cy, sy := math.Cos(ry), math.Sin(ry)
	cz, sz := math.Cos(rz), math.Sin(rz)
	X := Mat3{{1, 0, 0}, {0, cx, -sx}, {0, sx, cx}}
	Y := Mat3{{cy, 0, sy}, {0, 1, 0}, {-sy, 0, cy}}
	Z := Mat3{{cz, -sz, 0}, {sz, cz, 0}, {0, 0, 1}}
	return Z.Mul(Y).Mul(X)
}

// Affine is the transform p -> M*p + T.
type Affine struct {
	M Mat3
	T Vec3
}

// IdentityAffine is the identity transform.
var IdentityAffine = Affine{M: Identity3}

// Apply transforms a point.
func (a Affine) Apply(p Vec3) Vec3 { return a.M.Apply(p).Add(a.T) }

// ApplyDir transforms a direction (no translation).
func (a Affine) ApplyDir(v Vec3) Vec3 { return a.M.Apply(v) }

// Then returns the transform that applies a first and then b.
func (a Affine) Then(b Affine) Affine {
	return Affine{M: b.M.Mul(a.M), T: b.M.Apply(a.T).Add(b.T)}
}

// PivotRotation returns the transform that turns points by rot around pivot:
// p -> R*(p - pivot) + pivot.
func PivotRotation(rot, pivot Vec3) Affine {
	if rot.IsZero() {
		return IdentityAffine
	}
	R := RotationMatrix(rot)
	return Affine{M: R, T: pivot.Sub(R.Apply(pivot))}
}

// WorldTransform returns the transform from a node's own space to model
// space: the node's own rotation (for cubes) followed by the rotations of
// its ancestor groups from the innermost to the outermost. For a group it
// includes the group's own rotation.
func (m *Model) WorldTransform(id string) Affine {
	t := IdentityAffine
	if c := m.Cubes[id]; c != nil {
		t = PivotRotation(c.Rotation, c.Origin)
	} else if g := m.Groups[id]; g != nil {
		t = PivotRotation(g.Rotation, g.Origin)
	}
	for _, a := range m.Ancestors(id) {
		g := m.Groups[a]
		if g == nil {
			continue
		}
		t = t.Then(PivotRotation(g.Rotation, g.Origin))
	}
	return t
}

// CubeCorners returns the 8 corners of a cube in model space (after inflate,
// the cube's rotation and all ancestor group rotations). Corner i has
// x = max when i&1, y = max when i&2, z = max when i&4.
func (m *Model) CubeCorners(id string) [8]Vec3 {
	var out [8]Vec3
	c := m.Cubes[id]
	if c == nil {
		return out
	}
	lo := c.From.Sub(Vec3{c.Inflate, c.Inflate, c.Inflate})
	hi := c.To().Add(Vec3{c.Inflate, c.Inflate, c.Inflate})
	t := m.WorldTransform(id)
	for i := 0; i < 8; i++ {
		p := lo
		if i&1 != 0 {
			p[0] = hi[0]
		}
		if i&2 != 0 {
			p[1] = hi[1]
		}
		if i&4 != 0 {
			p[2] = hi[2]
		}
		out[i] = t.Apply(p)
	}
	return out
}

// FaceCorners returns the corner indexes (into CubeCorners) of a face, in the
// order top-left, top-right, bottom-right, bottom-left as seen from outside
// the cube. These corners get the UV corners [x1,y1], [x2,y1], [x2,y2],
// [x1,y2] (before UV rotation; see FaceUVCorners). The orientation matches
// Minecraft's default face UVs (up: top edge toward north; down: top edge
// toward south):
//
//	north (-Z): viewed from -Z, left is +X:  TL=(x1,y1,z0) TR=(x0,y1,z0) BR=(x0,y0,z0) BL=(x1,y0,z0)
//	south (+Z): viewed from +Z, left is -X:  TL=(x0,y1,z1) TR=(x1,y1,z1) BR=(x1,y0,z1) BL=(x0,y0,z1)
//	east  (+X): viewed from +X, left is +Z:  TL=(x1,y1,z1) TR=(x1,y1,z0) BR=(x1,y0,z0) BL=(x1,y0,z1)
//	west  (-X): viewed from -X, left is -Z:  TL=(x0,y1,z0) TR=(x0,y1,z1) BR=(x0,y0,z1) BL=(x0,y0,z0)
//	up    (+Y): viewed from above, top edge at -Z: TL=(x0,y1,z0) TR=(x1,y1,z0) BR=(x1,y1,z1) BL=(x0,y1,z1)
//	down  (-Y): viewed from below, top edge at +Z: TL=(x0,y0,z1) TR=(x1,y0,z1) BR=(x1,y0,z0) BL=(x0,y0,z0)
//
// (x0 = min, x1 = max, and so on.)
func FaceCorners(d Dir) [4]int {
	idx := func(x, y, z int) int { return x | y<<1 | z<<2 }
	switch d {
	case North:
		return [4]int{idx(1, 1, 0), idx(0, 1, 0), idx(0, 0, 0), idx(1, 0, 0)}
	case South:
		return [4]int{idx(0, 1, 1), idx(1, 1, 1), idx(1, 0, 1), idx(0, 0, 1)}
	case East:
		return [4]int{idx(1, 1, 1), idx(1, 1, 0), idx(1, 0, 0), idx(1, 0, 1)}
	case West:
		return [4]int{idx(0, 1, 0), idx(0, 1, 1), idx(0, 0, 1), idx(0, 0, 0)}
	case Up:
		return [4]int{idx(0, 1, 0), idx(1, 1, 0), idx(1, 1, 1), idx(0, 1, 1)}
	case Down:
		return [4]int{idx(0, 0, 1), idx(1, 0, 1), idx(1, 0, 0), idx(0, 0, 0)}
	}
	return [4]int{}
}

// FaceUVCorners returns the UV coordinates for the four corners returned by
// FaceCorners (TL, TR, BR, BL), taking the face's UV rectangle and its UV
// rotation (0/90/180/270, clockwise) into account.
func FaceUVCorners(f *Face) [4][2]float64 {
	x1, y1, x2, y2 := f.UV[0], f.UV[1], f.UV[2], f.UV[3]
	c := [4][2]float64{{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2}}
	steps := ((f.Rotation/90)%4 + 4) % 4
	// Rotating the texture clockwise on the face means each corner takes
	// the UV of the corner before it.
	for s := 0; s < steps; s++ {
		c = [4][2]float64{c[3], c[0], c[1], c[2]}
	}
	return c
}

// Bounds returns the axis-aligned bounding box (min, max) of all visible
// cubes in model space. ok is false when there are no visible cubes.
func (m *Model) Bounds() (lo, hi Vec3, ok bool) {
	lo = Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi = Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for id := range m.Cubes {
		if !m.EffectiveVisible(id) {
			continue
		}
		for _, p := range m.CubeCorners(id) {
			for k := 0; k < 3; k++ {
				lo[k] = math.Min(lo[k], p[k])
				hi[k] = math.Max(hi[k], p[k])
			}
		}
		ok = true
	}
	return lo, hi, ok
}
