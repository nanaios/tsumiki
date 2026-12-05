package model

import (
	"crypto/rand"
	"fmt"
	"math"
)

// BoxUVRects returns the six face UV rectangles ([x1,y1,x2,y2]) of a cube in
// Box UV mode, the same way Blockbench lays them out for the Modded Entity
// format (sizes are used as floats, inflate is ignored).
//
// With uv_offset (u,v) and size (W,H,D) = (x,y,z) the layout is:
//
//	row v .. v+D:     up at u+D (W wide, flipped on both axes),
//	                  down at u+D+W (W wide, flipped on x)
//	row v+D .. v+D+H: east [u, u+D], north [u+D, u+D+W],
//	                  west [u+D+W, u+2D+W], south [u+2D+W, u+2D+2W]
//
// With mirror every rectangle is flipped on x and east/west swap columns.
func BoxUVRects(size Vec3, offset [2]float64, mirror bool) map[Dir][4]float64 {
	W, H, D := math.Abs(size[0]), math.Abs(size[1]), math.Abs(size[2])
	u, v := offset[0], offset[1]
	type ent struct{ fx, fy, sx, sy float64 }
	tab := map[Dir]ent{
		East:  {0, D, D, H},
		West:  {D + W, D, D, H},
		Up:    {D + W, D, -W, -D},
		Down:  {D + 2*W, 0, -W, D},
		South: {2*D + W, D, W, H},
		North: {D, D, W, H},
	}
	if mirror {
		for d, e := range tab {
			e.fx += e.sx
			e.sx = -e.sx
			tab[d] = e
		}
		tab[East], tab[West] = tab[West], tab[East]
	}
	out := make(map[Dir][4]float64, 6)
	for d, e := range tab {
		out[d] = [4]float64{u + e.fx, v + e.fy, u + e.fx + e.sx, v + e.fy + e.sy}
	}
	return out
}

// BoxUVFootprint returns the width and height of the area a Box UV cube
// occupies on the texture: (2D+2W) x (D+H).
func BoxUVFootprint(size Vec3) (w, h float64) {
	W, H, D := math.Abs(size[0]), math.Abs(size[1]), math.Abs(size[2])
	return 2*D + 2*W, D + H
}

// NormRect returns a UV rectangle with x1<=x2 and y1<=y2.
func NormRect(r [4]float64) [4]float64 {
	if r[0] > r[2] {
		r[0], r[2] = r[2], r[0]
	}
	if r[1] > r[3] {
		r[1], r[3] = r[3], r[1]
	}
	return r
}

// NewUUID returns a random version 4 UUID string.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
