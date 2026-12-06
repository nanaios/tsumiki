// More material generators for the study (not part of Tsumiki). These
// return images directly: some use two ramps or transparent pixels.
package main

import (
	"image"
	"math"
)

var clear0 = px{}

func newImg() *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, mw, mw)) }

func put(img *image.NRGBA, x, y int, c px) { img.SetNRGBA(wrapI(x, mw), wrapI(y, mw), c) }

type vsite struct{ x, y, w float64 }

// voronoi returns the cell of each pixel (-1 in a gap of width gap) and
// the sites (jittered n x n grid, weighted, wrapped at 16 px).
func voronoi(seed int64, n int, gap float64) ([]int, []vsite) {
	cs := float64(mw) / float64(n)
	var sites []vsite
	for gy := 0; gy < n; gy++ {
		for gx := 0; gx < n; gx++ {
			sites = append(sites, vsite{
				x: (float64(gx) + 0.15 + 0.7*rnd(seed, gx, gy, 1)) * cs,
				y: (float64(gy) + 0.15 + 0.7*rnd(seed, gx, gy, 2)) * cs,
				w: 0.78 + 0.44*rnd(seed, gx, gy, 3),
			})
		}
	}
	cell := make([]int, mw*mw)
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			X, Y := float64(x)+0.5, float64(y)+0.5
			d1, d2, best := math.Inf(1), math.Inf(1), -1
			for i, s := range sites {
				d := math.Hypot(wrapD(X-s.x, mw), wrapD(Y-s.y, mw)) / s.w
				if d < d1 {
					d2, d1, best = d1, d, i
				} else if d < d2 {
					d2 = d
				}
			}
			if d2-d1 < gap {
				best = -1
			}
			cell[y*mw+x] = best
		}
	}
	return cell, sites
}

func cellAt(cell []int, x, y int) int { return cell[wrapI(y, mw)*mw+wrapI(x, mw)] }

// dome returns the shade of pixel (x, y) of a cell lit from the top left.
func dome(s vsite, n int, x, y int, base, light float64) float64 {
	cs := float64(mw) / float64(n)
	dx := wrapD(float64(x)+0.5-s.x, mw)
	dy := wrapD(float64(y)+0.5-s.y, mw)
	return base - light*(dx+dy)/(math.Sqrt2*cs*0.5*s.w)
}

func shadeOf(v float64, lo, hi int) int { return clampI(int(math.Floor(v+0.5)), lo, hi) }

// crack is a random walk of 8-connected pixels.
func crack(seed int64, ch, x0, y0, steps int, dir float64) [][2]int {
	pts := [][2]int{{x0, y0}}
	x, y, a := x0, y0, dir
	for i := 0; i < steps; i++ {
		a += (rnd(seed, ch, i, 31) - 0.5) * 2.0
		step := func(v float64) int {
			if math.Abs(v) < 0.38 {
				return 0
			}
			if v < 0 {
				return -1
			}
			return 1
		}
		dx, dy := step(math.Cos(a)), step(math.Sin(a))
		if dx == 0 && dy == 0 {
			dx = 1
		}
		x, y = x+dx, y+dy
		pts = append(pts, [2]int{wrapI(x, mw), wrapI(y, mw)})
	}
	return pts
}

// ---- stone and earth --------------------------------------------------------

func bricksImg(brick, mortar []px, seed int64) *image.NRGBA {
	const bh, bw = 4, 8
	img := newImg()
	for y := 0; y < mw; y++ {
		row, yi := y/bh, y%bh
		off := (row % 2) * (bw / 2)
		for x := 0; x < mw; x++ {
			xi := wrapI(x+off, bw)
			bi := wrapI((x+off)/bw, mw/bw)
			if yi == bh-1 || xi == bw-1 {
				put(img, x, y, mortar[2])
				continue
			}
			s := 2 + int(2*rnd(seed, bi, row, 1))
			switch {
			case yi == 0:
				s++
			case xi == bw-2 || yi == bh-2:
				s--
			}
			if rnd(seed, x, y, 5) < 0.12 {
				s--
			}
			put(img, x, y, brick[clampI(s, 0, 4)])
		}
	}
	return img
}

func stoneBricksImg(r []px, seed int64) *image.NRGBA {
	const bh, bw = 8, 8
	m := newMap()
	for y := 0; y < mw; y++ {
		row, yi := y/bh, y%bh
		off := (row % 2) * (bw / 2)
		for x := 0; x < mw; x++ {
			xi := wrapI(x+off, bw)
			switch {
			case yi == bh-1 || xi == bw-1:
				m.set(x, y, 0)
			case yi == 0 || xi == 0:
				m.set(x, y, 3)
			case yi == bh-2 || xi == bw-2:
				m.set(x, y, 1)
			default:
				s := 2
				if n := vnoise(seed, 20, float64(x), float64(y), 4, 4); n > 0.68 {
					s = 3
				} else if n < 0.25 {
					s = 1
				}
				m.set(x, y, s)
			}
		}
	}
	// a crack in one brick: dark pixels, lit on their right
	path := crack(seed, 1, 10, 1, 5, 1.25)
	on := map[[2]int]bool{}
	for _, p := range path {
		if m.at(p[0], p[1]) != 0 {
			on[p] = true
		}
	}
	for p := range on {
		m.set(p[0], p[1], 0)
	}
	for p := range on {
		q := [2]int{wrapI(p[0]+1, mw), p[1]}
		if !on[q] && m.at(q[0], q[1]) >= 1 {
			m.set(q[0], q[1], 3)
		}
	}
	return m.colorize(r)
}

func gravelImg(gray, brown []px, seed int64) *image.NRGBA {
	const n = 5
	cell, sites := voronoi(seed, n, 0.5)
	img := newImg()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := cellAt(cell, x, y)
			if c < 0 {
				put(img, x, y, gray[0])
				continue
			}
			r := gray
			if rnd(seed, c, 0, 8) < 0.3 {
				r = brown
			}
			v := dome(sites[c], n, x, y, 2.1+1.2*rnd(seed, c, 0, 4), 1.3)
			if cellAt(cell, x, y+1) != c || cellAt(cell, x+1, y) != c {
				v -= 0.7
			}
			put(img, x, y, r[shadeOf(v, 1, 4)])
		}
	}
	return img
}

func dirtMap(seed int64) *idxMap {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			X, Y := float64(x)+0.5, float64(y)+0.5
			v := vnoise(seed, 50, X, Y, 2, 2) + 0.35*vnoise(seed, 51, X, Y, 4, 4)
			s := 2
			switch {
			case v > 0.98:
				s = 3
			case v < 0.5:
				s = 1
			}
			switch r := rnd(seed, x, y, 52); {
			case r < 0.05:
				s = 0
			case r < 0.09:
				s = 4
			}
			m.set(x, y, s)
		}
	}
	return m
}

func sandImg(r []px, seed int64) *image.NRGBA {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			n := vnoise(seed, 60, float64(x)+0.5, float64(y)+0.5, 2, 2)
			s := 2
			switch {
			case n > 0.74:
				s = 3
			case n < 0.24:
				s = 1
			}
			if rnd(seed, x, y, 61) < 0.04 {
				s = 4
			}
			m.set(x, y, s)
		}
	}
	return m.colorize(r)
}

// ---- nature ---------------------------------------------------------------------

func grassSideImg(dirt, grass []px, seed int64) *image.NRGBA {
	img := dirtMap(seed).colorize(dirt)
	for x := 0; x < mw; x++ {
		f := 2 + int(3*rnd(seed, x, 0, 70))
		if rnd(seed, x, 0, 71) < 0.12 {
			f = 5
		}
		for y := 0; y < f; y++ {
			s := 2
			switch {
			case y == 0:
				s = 3
			case y == f-1:
				s = 1
			case rnd(seed, x, y, 72) < 0.15:
				s = 3
			}
			put(img, x, y, grass[s])
		}
		put(img, x, f, dirt[0])
	}
	return img
}

func leavesImg(r []px, seed int64) *image.NRGBA {
	const n = 4
	cell, sites := voronoi(seed, n, 0.75)
	img := newImg()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := cellAt(cell, x, y)
			if c < 0 {
				if rnd(seed, x, y, 9) < 0.6 {
					put(img, x, y, clear0)
				} else {
					put(img, x, y, r[0])
				}
				continue
			}
			v := dome(sites[c], n, x, y, 2.3+0.6*rnd(seed, c, 0, 4), 1.3)
			if cellAt(cell, x, y+1) != c || cellAt(cell, x+1, y) != c {
				v -= 0.8
			}
			put(img, x, y, r[shadeOf(v, 1, 4)])
		}
	}
	return img
}

func woolImg(r []px, seed int64) *image.NRGBA {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			X, Y := float64(x)+0.5, float64(y)+0.5
			v := 0.5*vnoise(seed, 80, X, Y, 2, 2) + 0.5*rnd(seed, x, y, 83)
			s := 2
			switch {
			case v > 0.66:
				s = 3
			case v < 0.3:
				s = 1
			}
			if rnd(seed, x, y, 82) < 0.05 {
				s = 1 + 2*(y%2)
			}
			m.set(x, y, s)
		}
	}
	return m.colorize(r)
}

func stoneMap(seed int64) *idxMap {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			n := vnoise(seed, 90, float64(x)+0.5, float64(y)+0.5, 4, 4)
			s := 2
			switch {
			case n > 0.74:
				s = 3
			case n < 0.26:
				s = 1
			}
			if rnd(seed, x, y, 91) < 0.06 {
				s = 1
			}
			m.set(x, y, s)
		}
	}
	return m
}

func oreImg(stone, ore []px, seed int64) *image.NRGBA {
	img := stoneMap(seed).colorize(stone)
	offs := [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}, {2, 1}, {1, 2}, {-1, 1}, {2, 0}}
	isOre := map[[2]int]int{}
	for k := 0; k < 4; k++ {
		cx := (k%2)*8 + 1 + int(rnd(seed, k, 0, 93)*5)
		cy := (k/2)*8 + 1 + int(rnd(seed, k, 0, 94)*5)
		cnt := 4 + int(3*rnd(seed, k, 0, 95))
		for i := 0; i < cnt; i++ {
			o := offs[i]
			p := [2]int{wrapI(cx+o[0], mw), wrapI(cy+o[1], mw)}
			isOre[p] = clampI(4-o[0]-o[1], 1, 4)
		}
	}
	for p, s := range isOre {
		put(img, p[0], p[1], ore[s])
	}
	for p := range isOre {
		for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {-1, 0}, {0, -1}} {
			q := [2]int{wrapI(p[0]+d[0], mw), wrapI(p[1]+d[1], mw)}
			if _, ok := isOre[q]; !ok && (d[0]+d[1] > 0 || rnd(seed, q[0], q[1], 96) < 0.3) {
				put(img, q[0], q[1], stone[0])
			}
		}
	}
	return img
}

func iceImg(r []px, seed int64) *image.NRGBA {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			s := 3
			if vnoise(seed, 100, float64(x)+0.5, float64(y)+0.5, 8, 8) < 0.35 {
				s = 2
			}
			u := wrapI(x+y, mw)
			if (u == 6 && x >= 1 && x <= 6) || (u == 7 && x >= 3 && x <= 5) || (u == 22-mw && x >= 10 && x <= 14) {
				s = 4
			}
			m.set(x, y, s)
		}
	}
	for _, p := range crack(seed, 2, 9, 9, 7, 1.2) {
		m.set(p[0], p[1], 1)
	}
	return m.colorize(r)
}

// ---- magic and special --------------------------------------------------------------

func crystalImg(r []px, seed int64) *image.NRGBA {
	cell, _ := voronoi(seed, 3, 0)
	img := newImg()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := cellAt(cell, x, y)
			s := 1 + int(3*rnd(seed, c, 0, 110))
			switch {
			case cellAt(cell, x, y-1) != c || cellAt(cell, x-1, y) != c:
				s = 4
			case cellAt(cell, x, y+1) != c || cellAt(cell, x+1, y) != c:
				s = 0
			case rnd(seed, x, y, 111) < 0.03:
				s = 4
			}
			put(img, x, y, r[s])
		}
	}
	return img
}

func obsidianImg(r []px, seed int64) *image.NRGBA {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			n := vnoise(seed, 120, float64(x)+0.5, float64(y)+0.5, 4, 4)
			v := 1 - math.Abs(2*n-1)
			s := 1
			switch {
			case v > 0.92:
				s = 4
			case v > 0.82:
				s = 3
			case v > 0.7:
				s = 2
			}
			if s == 1 && rnd(seed, x, y, 121) < 0.08 {
				s = 0
			}
			m.set(x, y, s)
		}
	}
	return m.colorize(r)
}

func glassImg(r []px) *image.NRGBA {
	img := newImg()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			switch {
			case x == 0 || y == 0:
				put(img, x, y, r[4])
			case x == mw-1 || y == mw-1:
				put(img, x, y, r[2])
			}
		}
	}
	for _, p := range [][2]int{{3, 4}, {4, 3}, {5, 2}, {3, 5}, {2, 6}, {10, 12}, {11, 11}, {12, 10}, {2, 2}} {
		put(img, p[0], p[1], r[4])
	}
	put(img, 6, 2, r[3])
	put(img, 13, 10, r[3])
	return img
}

func glowstoneImg(r []px, seed int64) *image.NRGBA {
	const n = 3
	cell, sites := voronoi(seed, n, 0.7)
	cs := float64(mw) / n
	img := newImg()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := cellAt(cell, x, y)
			if c < 0 {
				put(img, x, y, r[0])
				continue
			}
			s := sites[c]
			d := math.Hypot(wrapD(float64(x)+0.5-s.x, mw), wrapD(float64(y)+0.5-s.y, mw)) / (cs * 0.5 * s.w)
			v := 1
			switch {
			case d < 0.4:
				v = 4
			case d < 0.75:
				v = 3
			case d < 1.05:
				v = 2
			}
			put(img, x, y, r[v])
		}
	}
	return img
}

func veinsImg(stone, glow []px, seed int64) *image.NRGBA {
	base := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			s := 2
			if n := vnoise(seed, 130, float64(x)+0.5, float64(y)+0.5, 4, 4); n > 0.78 {
				s = 3
			} else if n < 0.3 {
				s = 1
			}
			base.set(x, y, s)
		}
	}
	img := base.colorize(stone)
	on := map[[2]int]bool{}
	for k, start := range [][3]float64{{1, 3, 0.4}, {9, 1, 1.9}, {6, 12, -0.3}} {
		for _, p := range crack(seed, 10+k, int(start[0]), int(start[1]), 9, start[2]) {
			on[p] = true
		}
	}
	for p := range on {
		for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			q := [2]int{wrapI(p[0]+d[0], mw), wrapI(p[1]+d[1], mw)}
			if !on[q] {
				put(img, q[0], q[1], stone[0])
			}
		}
	}
	for p := range on {
		s := 4
		if rnd(seed, p[0], p[1], 131) < 0.4 {
			s = 3
		}
		put(img, p[0], p[1], glow[s])
	}
	return img
}
