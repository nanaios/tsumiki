// Material generators for the study (not part of Tsumiki): each pattern is
// an index map (0 = darkest .. 4 = lightest) that a 5-shade ramp colors.
// Everything wraps at 16 px so a block face tiles without seams.
package main

import (
	"image"
	"math"
)

const mw = 16 // face size of the samples

func mix(z uint64) uint64 {
	z += 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// rnd returns a deterministic value in [0,1) for a seed and three integers.
func rnd(seed int64, a, b, c int) float64 {
	h := mix(uint64(seed) ^ mix(uint64(int64(a))^mix(uint64(int64(b))^mix(uint64(int64(c))))))
	return float64(h>>11) / (1 << 53)
}

func wrapI(v, n int) int { return ((v % n) + n) % n }

func wrapD(d, n float64) float64 {
	d = math.Mod(d, n)
	if d > n/2 {
		d -= n
	} else if d < -n/2 {
		d += n
	}
	return d
}

func clampI(v, lo, hi int) int { return max(lo, min(hi, v)) }

// vnoise is tileable 2D value noise with lattice spacing cx x cy (both
// dividing the period 16).
func vnoise(seed int64, ch int, x, y float64, cx, cy int) float64 {
	nx, ny := mw/cx, mw/cy
	fx, fy := x/float64(cx), y/float64(cy)
	ix, iy := int(math.Floor(fx)), int(math.Floor(fy))
	tx, ty := fx-float64(ix), fy-float64(iy)
	sx, sy := tx*tx*(3-2*tx), ty*ty*(3-2*ty)
	v := func(i, j int) float64 { return rnd(seed, ch, wrapI(i, nx), wrapI(j, ny)) }
	a := v(ix, iy) + (v(ix+1, iy)-v(ix, iy))*sx
	b := v(ix, iy+1) + (v(ix+1, iy+1)-v(ix, iy+1))*sx
	return a + (b-a)*sy
}

// ---- colors ----------------------------------------------------------------

func toHSV(c px) (h, s, v float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v, d := mx, mx-mn
	if mx > 0 {
		s = d / mx
	}
	if d == 0 {
		return 0, s, v
	}
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, v
}

func fromHSV(h, s, v float64) px {
	s, v = clamp01(s), clamp01(v)
	c := v * s
	hp := math.Mod(math.Mod(h, 360)+360, 360) / 60
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch int(hp) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := v - c
	f := func(u float64) uint8 { return uint8(math.Round((u + m) * 255)) }
	return px{f(r), f(g), f(b), 255}
}

// shiftHue moves h toward target along the shorter way by at most amt degrees.
func shiftHue(h, target, amt float64) float64 {
	d := math.Mod(target-h+540, 360) - 180
	if math.Abs(d) <= amt {
		return target
	}
	return math.Mod(h+math.Copysign(amt, d)+360, 360)
}

// autoRamp makes 5 shades from one base color (index 2): shadows darker,
// a little more saturated and cooler; lights brighter, less saturated and
// warmer (the usual pixel-art hue shift).
func autoRamp(base px) []px {
	h, s, v := toHSV(base)
	gray := s < 0.08
	out := make([]px, 5)
	for i := range out {
		k := float64(i - 2)
		hh, ss, vv := h, s, v
		switch {
		case k < 0:
			vv = v * (1 + 0.21*k)
			if gray {
				hh, ss = 230, s+0.045*-k
			} else {
				hh, ss = shiftHue(h, 230, 7*-k), s+0.07*-k
			}
		case k > 0:
			vv = v + (1-v)*0.30*k
			if gray {
				hh, ss = 50, s+0.03*k
			} else {
				hh, ss = shiftHue(h, 55, 6*k), s-0.08*k
			}
		}
		out[i] = fromHSV(hh, ss, vv)
	}
	return out
}

// ---- index maps -------------------------------------------------------------

type idxMap struct {
	w, h int
	v    []int
}

func newMap() *idxMap { return &idxMap{w: mw, h: mw, v: make([]int, mw*mw)} }

func (m *idxMap) at(x, y int) int { return m.v[wrapI(y, m.h)*m.w+wrapI(x, m.w)] }
func (m *idxMap) set(x, y, s int) { m.v[y*m.w+x] = clampI(s, 0, 4) }
func (m *idxMap) colorize(r []px) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, m.w, m.h))
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			img.SetNRGBA(x, y, r[m.at(x, y)])
		}
	}
	return img
}

func (m *idxMap) transpose() *idxMap {
	out := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			out.v[y*mw+x] = m.v[x*mw+y]
		}
	}
	return out
}

// recolor paints the masked pixels with another ramp at the same shade, so
// the light and shadow of the base stay (moss, patina, rust).
func recolor(img *image.NRGBA, m *idxMap, r []px, mask func(x, y int) bool) {
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			if mask(x, y) {
				img.SetNRGBA(x, y, r[m.at(x, y)])
			}
		}
	}
}

func tile2(img *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, 2*mw, 2*mw))
	for y := 0; y < 2*mw; y++ {
		for x := 0; x < 2*mw; x++ {
			out.SetNRGBA(x, y, img.NRGBAAt(x%mw, y%mw))
		}
	}
	return out
}

// ---- generators ---------------------------------------------------------------

// cobbleMap: rounded stones (weighted Voronoi cells on a jittered n x n
// grid, wrapped), dark gaps, top/left edges lit, bottom/right in shadow.
func cobbleMap(seed int64, n int, gap float64) *idxMap {
	type site struct {
		x, y, w float64
		shade   int
	}
	cs := float64(mw) / float64(n)
	var sites []site
	for gy := 0; gy < n; gy++ {
		for gx := 0; gx < n; gx++ {
			sites = append(sites, site{
				x:     (float64(gx) + 0.15 + 0.7*rnd(seed, gx, gy, 1)) * cs,
				y:     (float64(gy) + 0.15 + 0.7*rnd(seed, gx, gy, 2)) * cs,
				w:     0.78 + 0.44*rnd(seed, gx, gy, 3),
				shade: 2 + int(2*rnd(seed, gx, gy, 4)),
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
	at := func(x, y int) int { return cell[wrapI(y, mw)*mw+wrapI(x, mw)] }
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := at(x, y)
			if c < 0 {
				m.set(x, y, 0)
				continue
			}
			s := sites[c].shade
			lit := at(x, y-1) != c || at(x-1, y) != c
			dark := at(x, y+1) != c || at(x+1, y) != c
			switch {
			case lit && !dark:
				s++
			case dark && !lit:
				s--
			case !lit && !dark && rnd(seed, x, y, 9) < 0.12:
				s--
			}
			m.set(x, y, clampI(s, 1, 4))
		}
	}
	return m
}

// planksMap: boards of boardH rows (last row = seam), one end joint per
// board, a lit top row and grain streaks.
func planksMap(seed int64, boardH int) *idxMap {
	m := newMap()
	for y := 0; y < mw; y++ {
		b, yi := y/boardH, y%boardH
		bs := 2 + int(2*rnd(seed, b, 0, 1))
		joint := int(rnd(seed, b, 0, 2) * mw)
		for x := 0; x < mw; x++ {
			var s int
			switch {
			case yi == boardH-1:
				s = 0
			case x == joint:
				s = 1
			case yi == 0:
				s = bs + 1
			default:
				s = bs
				g := vnoise(seed, 100+y, float64(x), 0, 4, 16)
				if g > 0.64 {
					s = bs - 1
				} else if g < 0.18 && bs < 3 {
					s = bs + 1
				}
			}
			m.set(x, y, s)
		}
	}
	return m
}

// logTopMap: rings around a center (the "origin"), a bark border.
func logTopMap(seed int64, cx, cy float64) *idxMap {
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			X, Y := float64(x)+0.5, float64(y)+0.5
			if math.Max(math.Abs(X-8), math.Abs(Y-8)) > 7 {
				m.set(x, y, 0) // bark border (colored with the bark ramp)
				continue
			}
			d := 0.5*math.Hypot(X-cx, Y-cy) + 0.5*math.Max(math.Abs(X-cx), math.Abs(Y-cy))
			d += 0.9 * (vnoise(seed, 7, X, Y, 4, 4) - 0.5)
			switch ring := int(d / 1.45); {
			case d < 0.9:
				m.set(x, y, 1)
			case ring%2 == 0:
				m.set(x, y, 3)
			default:
				m.set(x, y, 2)
			}
		}
	}
	return m
}

// barkMap: vertical fissures with bridges, lit on their right side.
func barkMap(seed int64) *idxMap {
	m := newMap()
	fiss := map[int]bool{}
	for k := 0; k < 4; k++ {
		fiss[wrapI(4*k+int(2*rnd(seed, k, 0, 1)), mw)] = true
	}
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			n := vnoise(seed, 200+x, 0, float64(y), 16, 4)
			switch {
			case fiss[x]:
				if n > 0.72 {
					m.set(x, y, 2)
				} else {
					m.set(x, y, 0)
				}
			case fiss[wrapI(x-1, mw)]:
				m.set(x, y, 3)
			case fiss[wrapI(x+1, mw)]:
				m.set(x, y, 1)
			case n > 0.66:
				m.set(x, y, 3)
			case n < 0.22:
				m.set(x, y, 1)
			default:
				m.set(x, y, 2)
			}
		}
	}
	return m
}

type metalOpts struct {
	panels  int
	rivets  bool
	sheen   bool // diagonal band of light (angle 135)
	brushed bool // fine horizontal streaks
}

// metalMap: beveled plates (lit top/left edge, dark seam bottom/right),
// optional rivets, sheen and brushed streaks.
func metalMap(seed int64, o metalOpts) *idxMap {
	m := newMap()
	cs := mw / o.panels
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			cx, cy := x%cs, y%cs
			var s int
			switch {
			case cx == cs-1 || cy == cs-1:
				s = 0
			case cx == 0 || cy == 0:
				s = 4
			case cx == cs-2 || cy == cs-2:
				s = 1
			default:
				s = 2
				if o.sheen {
					u := (float64(cx) + 0.5 + float64(cy) + 0.5) / float64(2*cs)
					if (u > 0.26 && u < 0.42) || (u > 0.5 && u < 0.56) {
						s = 3
					}
				}
				if o.brushed {
					n := vnoise(seed, 300+y, float64(x), 0, 4, 16)
					if n > 0.7 {
						s = min(4, s+1)
					} else if n < 0.16 {
						s = max(1, s-1)
					}
				}
			}
			m.set(x, y, s)
		}
	}
	if o.rivets && cs >= 12 {
		for py := 0; py < o.panels; py++ {
			for pxl := 0; pxl < o.panels; pxl++ {
				for _, r := range [][2]int{{2, 2}, {cs - 4, 2}, {2, cs - 4}, {cs - 4, cs - 4}} {
					x, y := pxl*cs+r[0], py*cs+r[1]
					m.set(x, y, 4)
					m.set(x+1, y+1, 0)
					m.set(x+1, y, 3)
					m.set(x, y+1, 3)
				}
			}
		}
	}
	return m
}

// cobbleDome: like cobbleMap, but each stone is shaded as a dome lit from
// the top left (rounder stones), with a dark rim on its bottom/right edge.
func cobbleDome(seed int64, n int, gap, light float64) *idxMap {
	type site struct {
		x, y, w float64
		shade   float64
	}
	cs := float64(mw) / float64(n)
	var sites []site
	for gy := 0; gy < n; gy++ {
		for gx := 0; gx < n; gx++ {
			sites = append(sites, site{
				x:     (float64(gx) + 0.15 + 0.7*rnd(seed, gx, gy, 1)) * cs,
				y:     (float64(gy) + 0.15 + 0.7*rnd(seed, gx, gy, 2)) * cs,
				w:     0.78 + 0.44*rnd(seed, gx, gy, 3),
				shade: 2.2 + 0.9*rnd(seed, gx, gy, 4),
			})
		}
	}
	cell := make([]int, mw*mw)
	edge := make([]float64, mw*mw) // (d2-d1): distance-like value to the cell border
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
			edge[y*mw+x] = d2 - d1
			if d2-d1 < gap {
				best = -1
			}
			cell[y*mw+x] = best
		}
	}
	at := func(x, y int) int { return cell[wrapI(y, mw)*mw+wrapI(x, mw)] }
	m := newMap()
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			c := at(x, y)
			if c < 0 {
				m.set(x, y, 0)
				continue
			}
			s := sites[c]
			dx := wrapD(float64(x)+0.5-s.x, mw)
			dy := wrapD(float64(y)+0.5-s.y, mw)
			v := s.shade - light*(dx+dy)/(math.Sqrt2*cs*0.5*s.w)
			if at(x, y+1) != c || at(x+1, y) != c {
				v -= 0.8 // dark rim at the bottom/right
			}
			m.set(x, y, clampI(int(math.Floor(v+0.5)), 1, 4))
		}
	}
	return m
}

// hairline: thin long streaks (odd rows lighter, even rows darker).
func hairlineMap(seed int64) *idxMap {
	m := metalMap(seed, metalOpts{panels: 1})
	for y := 2; y < mw-2; y++ {
		for x := 1; x < mw-2; x++ {
			n := vnoise(seed, 400+y, float64(x), 0, 8, 16)
			switch {
			case y%2 == 1 && n > 0.7:
				m.set(x, y, 3)
			case y%2 == 0 && n < 0.25:
				m.set(x, y, 1)
			}
		}
	}
	return m
}
