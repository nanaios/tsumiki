// Mock images for the gradient / layering study (not part of Tsumiki).
//
//	go run . explore     -> dither variants
//	go run . final       -> gradients and blending
//	go run . angles      -> origin, angle and length
//	go run . materials   -> material presets (stone, wood, metal)
//	go run . materials2  -> more material presets
//
// Each mode writes <mode>.html (with labels) and <mode>.png (no text).
package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
)

type px = color.NRGBA

func hex(s string) px {
	var r, g, b uint8
	a := uint8(255)
	switch len(s) {
	case 7:
		fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b)
	case 9:
		fmt.Sscanf(s, "#%02x%02x%02x%02x", &r, &g, &b, &a)
	}
	return px{r, g, b, a}
}

func hexes(ss ...string) []px {
	out := make([]px, len(ss))
	for i, s := range ss {
		out[i] = hex(s)
	}
	return out
}

func lerp(a, b px, t float64) px {
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return px{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), f(a.A, b.A)}
}

// ramp: piecewise-linear ramp through evenly spaced colors, t in [0,1].
func ramp(cs []px, t float64) px {
	if t <= 0 {
		return cs[0]
	}
	if t >= 1 {
		return cs[len(cs)-1]
	}
	s := t * float64(len(cs)-1)
	i := int(s)
	return lerp(cs[i], cs[i+1], s-float64(i))
}

var bayer = [4][4]int{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

func threshold(x, y int) float64 { return (float64(bayer[y&3][x&3]) + 0.5) / 16 }

type grad struct {
	colors   []px
	fx, fy   float64 // from (pixel coords)
	tx, ty   float64 // to
	radial   bool
	steps    int     // 0 = smooth
	dither   float64 // 0 = none; width in band units around each band edge (1 = classic)
	ditherLv bool    // classic ordered dither between levels (pure only at level positions)
	blend    string  // replace, over, multiply, screen
	lockA    bool    // leave fully transparent pixels alone
	centers  bool    // from/to are in pixel-edge coordinates (0..16)
}

// cssLine returns the gradient line of a CSS-like angle (0 = up, 90 = right,
// 180 = down, clockwise) spanning a w x h area corner to corner.
func cssLine(deg, w, h float64) (fx, fy, tx, ty float64) {
	r := deg * math.Pi / 180
	dx, dy := math.Sin(r), -math.Cos(r)
	l := math.Abs(w*dx) + math.Abs(h*dy)
	cx, cy := w/2, h/2
	return cx - dx*l/2, cy - dy*l/2, cx + dx*l/2, cy + dy*l/2
}

func linear(colors []px, fx, fy, tx, ty float64) *grad {
	return &grad{colors: colors, fx: fx, fy: fy, tx: tx, ty: ty, steps: 4, dither: 1, blend: "replace", centers: true}
}

func atAngle(colors []px, deg float64) *grad {
	fx, fy, tx, ty := cssLine(deg, 16, 16)
	return linear(colors, fx, fy, tx, ty)
}

func radialAt(colors []px, cx, cy, r float64) *grad {
	return &grad{colors: colors, fx: cx, fy: cy, tx: cx + r, ty: cy, radial: true, steps: 4, dither: 1, blend: "replace", centers: true}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func (g *grad) t(x, y int) float64 {
	X, Y := float64(x), float64(y)
	if g.centers { // positions are pixel edges: sample at pixel centers
		X, Y = X+0.5, Y+0.5
	}
	dx, dy := g.tx-g.fx, g.ty-g.fy
	if g.radial {
		r := math.Hypot(dx, dy)
		if r == 0 {
			return 0
		}
		return clamp01(math.Hypot(X-g.fx, Y-g.fy) / r)
	}
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return 0
	}
	return clamp01(((X-g.fx)*dx + (Y-g.fy)*dy) / l2)
}

func (g *grad) color(x, y int) px {
	t := g.t(x, y)
	n := g.steps
	if n < 2 {
		return ramp(g.colors, t)
	}
	var k int
	switch {
	case g.ditherLv:
		k = int(math.Floor(t*float64(n-1) + threshold(x, y)))
	case g.dither > 0:
		k = int(math.Floor(t*float64(n) + (threshold(x, y)-0.5)*g.dither))
	default:
		k = int(math.Floor(t * float64(n)))
	}
	k = max(0, min(n-1, k))
	return ramp(g.colors, float64(k)/float64(n-1))
}

func mul(a, b uint8) uint8 { return uint8((int(a)*int(b) + 127) / 255) }

func mixA(d, m px, a uint8) px {
	f := func(x, y uint8) uint8 { return uint8((int(x)*(255-int(a)) + int(y)*int(a) + 127) / 255) }
	return px{f(d.R, m.R), f(d.G, m.G), f(d.B, m.B), d.A}
}

func over(d, s px) px {
	if s.A == 255 || d.A == 0 {
		return s
	}
	if s.A == 0 {
		return d
	}
	as, ad := float64(s.A)/255, float64(d.A)/255
	ao := as + ad*(1-as)
	f := func(sc, dc uint8) uint8 { return uint8(math.Round((float64(sc)*as + float64(dc)*ad*(1-as)) / ao)) }
	return px{f(s.R, d.R), f(s.G, d.G), f(s.B, d.B), uint8(math.Round(ao * 255))}
}

func blend(mode string, d, s px) px {
	switch mode {
	case "over":
		return over(d, s)
	case "multiply":
		return mixA(d, px{mul(d.R, s.R), mul(d.G, s.G), mul(d.B, s.B), d.A}, s.A)
	case "screen":
		sc := func(a, b uint8) uint8 { return 255 - mul(255-a, 255-b) }
		return mixA(d, px{sc(d.R, s.R), sc(d.G, s.G), sc(d.B, s.B), d.A}, s.A)
	}
	return s
}

func apply(img *image.NRGBA, g *grad) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			d := img.NRGBAAt(x, y)
			if g.lockA && d.A == 0 {
				continue
			}
			img.SetNRGBA(x, y, blend(g.blend, d, g.color(x, y)))
		}
	}
}

// adjust: the brightness change of paint_face (internal/paint/canvas.go).
func adjust(c px, p float64) px {
	f := func(v uint8) uint8 {
		x := float64(v)
		if p > 0 {
			x += (255 - x) * p
		} else {
			x *= 1 + p
		}
		return uint8(math.Max(0, math.Min(255, math.Round(x))))
	}
	return px{f(c.R), f(c.G), f(c.B), c.A}
}

func fill(c px) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// paintFaceGradient: today's paint_face shading "gradient" on a 16x16 face.
func paintFaceGradient(base px) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		v := 0.12 * (1 - 2*float64(y)/15)
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, adjust(base, v))
		}
	}
	return img
}

func bricks() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	mortar, brick, hi, lo := hex("#4e4b54"), hex("#8e8a94"), hex("#a8a4ae"), hex("#7b7782")
	for y := 0; y < 16; y++ {
		row, yi := y/4, y%4
		off := 0
		if row%2 == 1 {
			off = 4
		}
		for x := 0; x < 16; x++ {
			c := brick
			switch {
			case yi == 3 || (x+off)%8 == 7:
				c = mortar
			case yi == 0:
				c = hi
			case yi == 2:
				c = lo
			}
			img.SetNRGBA(x, y, c)
		}
	}
	for _, p := range [][2]int{{2, 1}, {10, 5}, {5, 9}, {13, 13}, {9, 13}} {
		img.SetNRGBA(p[0], p[1], lo)
	}
	return img
}

// gem: an item-like sprite (transparent background).
func gem() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	body, edge := hex("#9a6af0"), hex("#2a1450")
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			dx := math.Abs(float64(x) - 7.5)
			dy := math.Abs(float64(y) - 7.5)
			if v := dx/7 + dy/7.6; v <= 1 {
				img.SetNRGBA(x, y, body)
				if v > 0.80 {
					img.SetNRGBA(x, y, edge)
				}
			}
		}
	}
	return img
}

func clone(src *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(src.Rect)
	copy(out.Pix, src.Pix)
	return out
}

func down(colors []px, steps int) *grad {
	return &grad{colors: colors, fx: 0, fy: 0, tx: 0, ty: 15, steps: steps, blend: "replace"}
}

type panel struct {
	img    *image.NRGBA
	label1 string
	label2 string
}

type row struct {
	title  string
	note   string
	panels []panel
	extra  string // raw HTML appended after the panels
	// overlays[i] is SVG content drawn over panel i (viewBox 0 0 160 160).
	overlays []string
	// ramps[i] is shown as color chips under panel i.
	ramps [][]px
}

const (
	scale  = 10
	cell   = 16 * scale
	gap    = 30
	margin = 24
)

var bg = color.NRGBA{0x1e, 0x1f, 0x24, 255}

const htmlHead = `<!DOCTYPE html><html lang="ja"><head><meta charset="utf-8"><style>
body{margin:0;background:#1e1f24;color:#e6e6ea;font-family:"Yu Gothic UI","Meiryo",sans-serif}
.wrap{padding:22px 24px 8px;width:WIDTHpx}
h2{font-size:17px;font-weight:600;margin:0 0 10px}
.row{display:flex;gap:GAPpx;margin-bottom:22px}
.p{width:CELLpx}
.img{position:relative;width:CELLpx;height:CELLpx;outline:1px solid #45464f;background:repeating-conic-gradient(#3a3a40 0% 25%,#55555c 0% 50%) 0 0/20px 20px}
.img svg{position:absolute;inset:0;width:100%;height:100%;overflow:hidden}
.bar{background:#27282e;border:1px solid #3b3d45;border-radius:6px;padding:10px 12px;font-size:13px;display:flex;flex-direction:column;gap:9px;align-self:flex-start}
.bar .r{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px}
.bar .f{display:inline-flex;align-items:center;gap:5px;color:#a3a6af}
.bar .in{background:#1a1b1f;border:1px solid #3b3d45;border-radius:4px;color:#e3e4e8;padding:2px 7px;min-width:28px;text-align:right;font-variant-numeric:tabular-nums}
.bar .sel{background:#1a1b1f;border:1px solid #3b3d45;border-radius:4px;color:#e3e4e8;padding:2px 8px}
.bar .seg{display:inline-flex;border:1px solid #3b3d45;border-radius:4px;overflow:hidden}
.bar .seg span{padding:2px 9px;color:#a3a6af}
.bar .seg .on{background:#3e90ff33;color:#e3e4e8;box-shadow:inset 0 0 0 1px #3e90ff}
.bar .chk{display:inline-flex;align-items:center;gap:5px;color:#e3e4e8}
.bar .chk i{display:inline-block;width:13px;height:13px;border-radius:3px;background:#3e90ff;position:relative}
.bar .chk i::after{content:"";position:absolute;left:4px;top:1px;width:3px;height:7px;border:solid #fff;border-width:0 2px 2px 0;transform:rotate(45deg)}
.bar .btn{border:1px solid #3b3d45;border-radius:4px;padding:3px 10px;color:#e3e4e8;background:#2f3037}
.bar .btn.primary{background:#3e90ff;border-color:#3e90ff;color:#fff}
.bar .kbd{color:#a3a6af;font-size:11.5px;margin-left:4px}
.bar .cap{color:#a3a6af;font-size:12.5px;line-height:1.5;border-top:1px solid #3b3d45;padding-top:8px}
.img img{width:100%;height:100%;image-rendering:pixelated;display:block}
.ramp{display:flex;gap:2px;margin-top:6px}.ramp span{width:20px;height:9px;border-radius:2px;outline:1px solid #45464f}
.l1{font-size:14px;margin-top:8px;line-height:1.35}
.l2{font-size:12.5px;color:#a8a9b2;line-height:1.35;margin-top:2px}
.note{font-size:12.5px;color:#a8a9b2;margin:-8px 0 22px}
</style></head><body><div class="wrap">`

// render writes a composite PNG without text (for quick checks) and an
// HTML page with the labels (turned into a PNG with headless Chrome).
func render(name string, rows []row, cols int) error {
	rowH := 34 + cell + 52
	W := margin*2 + cols*cell + (cols-1)*gap
	H := margin + len(rows)*rowH
	dst := image.NewNRGBA(image.Rect(0, 0, W, H))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	var html strings.Builder
	html.WriteString(strings.NewReplacer(
		"WIDTH", fmt.Sprint(cols*cell+(cols-1)*gap),
		"GAP", fmt.Sprint(gap),
		"CELL", fmt.Sprint(cell),
	).Replace(htmlHead))
	for ri, r := range rows {
		py := margin + ri*rowH + 30
		fmt.Fprintf(&html, `<h2>%s</h2><div class="row">`, r.title)
		for pi, p := range r.panels {
			px0 := margin + pi*(cell+gap)
			iw, ih := p.img.Bounds().Dx(), p.img.Bounds().Dy()
			sc := cell / iw
			for y := 0; y < ih; y++ {
				for x := 0; x < iw; x++ {
					c := p.img.NRGBAAt(x, y)
					if c.A == 0 {
						continue
					}
					cr := image.Rect(px0+x*sc, py+y*sc, px0+(x+1)*sc, py+(y+1)*sc)
					draw.Draw(dst, cr, image.NewUniform(c), image.Point{}, draw.Over)
				}
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, p.img); err != nil {
				return err
			}
			svg := ""
			if pi < len(r.overlays) && r.overlays[pi] != "" {
				svg = `<svg viewBox="0 0 160 160">` + r.overlays[pi] + `</svg>`
			}
			chips := ""
			if pi < len(r.ramps) && r.ramps[pi] != nil {
				chips = `<div class="ramp">`
				for _, c := range r.ramps[pi] {
					chips += fmt.Sprintf(`<span style="background:#%02x%02x%02x"></span>`, c.R, c.G, c.B)
				}
				chips += `</div>`
			}
			fmt.Fprintf(&html, `<div class="p"><div class="img"><img src="data:image/png;base64,%s">%s</div>%s<div class="l1">%s</div><div class="l2">%s</div></div>`,
				base64.StdEncoding.EncodeToString(buf.Bytes()), svg, chips, p.label1, p.label2)
		}
		html.WriteString(r.extra)
		html.WriteString(`</div>`)
		if r.note != "" {
			fmt.Fprintf(&html, `<div class="note">%s</div>`, r.note)
		}
	}
	html.WriteString(`</div></body></html>`)
	if err := os.WriteFile(name+".html", []byte(html.String()), 0o644); err != nil {
		return err
	}
	out, err := os.Create(name + ".png")
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, dst)
}

func colorsCount(img *image.NRGBA) int {
	seen := map[px]bool{}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if c := img.NRGBAAt(x, y); c.A > 0 {
				seen[c] = true
			}
		}
	}
	return len(seen)
}

func on(base *image.NRGBA, gs ...*grad) *image.NRGBA {
	img := clone(base)
	for _, g := range gs {
		apply(img, g)
	}
	return img
}

func main() {
	mode := "explore"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	black := fill(hex("#000000"))
	crystal := hexes("#c9fbff", "#5b1fb8")
	var rows []row
	cols := 5
	switch mode {
	case "explore":
		smooth := on(black, down(crystal, 0))
		band4 := on(black, down(crystal, 4))
		dl := down(crystal, 4)
		dl.ditherLv = true
		d1 := down(crystal, 4)
		d1.dither = 1
		d5 := down(crystal, 4)
		d5.dither = 0.5
		imgs := []*image.NRGBA{smooth, band4, on(black, dl), on(black, d1), on(black, d5)}
		names := []string{"smooth", "4 bands", "ordered (levels)", "ordered (bands, w=1)", "edges only (w=0.5)"}
		var ps []panel
		for i, img := range imgs {
			ps = append(ps, panel{img, names[i], fmt.Sprintf("%d colors", colorsCount(img))})
		}
		rows = []row{{title: "dither variants (16x16, 4 steps)", panels: ps}}
	case "final":
		cnt := func(img *image.NRGBA) string { return fmt.Sprintf("（%d色）", colorsCount(img)) }
		// Row 1: gradients on a crystal face.
		pf := paintFaceGradient(hex("#8a5ae6"))
		smooth := on(black, down(crystal, 0))
		band4 := on(black, down(crystal, 4))
		dith := down(crystal, 4)
		dith.dither = 1
		d4 := on(black, dith)
		rad := &grad{colors: hexes("#e9fdff", "#4a1a9e"), fx: 7.5, fy: 7.5, tx: 7.5, ty: -0.5, radial: true, steps: 4, dither: 1, blend: "replace"}
		radial := on(black, rad)
		// Row 2: layering on stone bricks.
		base := bricks()
		repl := down(hexes("#8e8a94", "#5a8f2e"), 4)
		repl.dither = 1
		shadow := &grad{colors: hexes("#ffffff", "#5c5c78"), fx: 0, fy: 0, tx: 0, ty: 15, steps: 4, dither: 1, blend: "multiply"}
		moss := &grad{colors: hexes("#5a8f2e00", "#5a8f2ed8"), fx: 0, fy: 6, tx: 0, ty: 15, steps: 3, dither: 1, blend: "over"}
		// Row 3: an item sprite.
		g0 := gem()
		gemGrad := func() *grad {
			return &grad{colors: hexes("#eadcff", "#5726b0"), fx: 3, fy: 3, tx: 12, ty: 12, steps: 4, dither: 1, blend: "replace"}
		}
		whole := on(g0, gemGrad())
		only := clone(g0)
		{
			g := gemGrad()
			body := hex("#9a6af0")
			for y := 0; y < 16; y++ {
				for x := 0; x < 16; x++ {
					if only.NRGBAAt(x, y) == body {
						only.SetNRGBA(x, y, g.color(x, y))
					}
				}
			}
		}
		rows = []row{
			{
				title: "1. 色が変わるグラデーション（16×16 の面を10倍で表示）",
				panels: []panel{
					{pf, "今：paint_face の gradient", "1色の明るさが ±12% 変わるだけ" + cnt(pf)},
					{smooth, "2色・なめらか", "1行ごとに色が変わる" + cnt(smooth)},
					{band4, "2色・4段", "ドット絵らしくくっきり" + cnt(band4)},
					{d4, "2色・4段＋ディザ", "段の境目を市松模様でなじませる" + cnt(d4)},
					{radial, "放射・4段＋ディザ", "中心から外へ（光る石、ランプ）"},
				},
			},
			{
				title: "2. 質感を重ねる（石レンガの上に描く）",
				panels: []panel{
					{base, "下地", "今の操作で描いた石レンガ"},
					{on(base, repl), "置き換え（今の動き）", "石→苔の色。模様が消える"},
					{on(base, shadow), "乗算で影を重ねる", "下ほど暗く。模様は残る"},
					{on(base, moss), "半透明の苔色を重ねる", "下ほど苔むす（3段＋ディザ）"},
					{on(base, shadow, moss), "影と苔を両方重ねる", "重ねた順に効く"},
				},
			},
			{
				title: "3. アイテム：塗る範囲を絞る",
				panels: []panel{
					{g0, "下地", "宝石（まわりは透明）"},
					{whole, "範囲いっぱいに塗る", "透明なところまで塗ってしまう"},
					{only, "同じ色の範囲だけ塗る", "縁と透明なところは残る"},
				},
			},
		}
	case "materials2":
		rows = materialRows2()
	case "materials":
		rows = materialRows()
	case "angles":
		rc := hexes("#e9fdff", "#4a1a9e")
		// Row 1: linear gradients, CSS-like angles, origin and length.
		lowered := linear(crystal, 8, 6.4, 8, 16) // origin moved to 40%
		short := linear(crystal, 8, 0, 8, 5.6)    // length 35%
		// Row 2: radial.
		mossUp := linear(hexes("#5a8f2ed8", "#5a8f2e00"), 8, 16, 8, 7)
		mossUp.steps = 3
		mossUp.blend = "over"
		// Row 3: handles (positions in pixel-edge coordinates x10 in the overlay).
		lin := linear(crystal, 3.2, 3.2, 12.8, 12.8)
		rad := radialAt(rc, 5.12, 4.8, 9.92)
		const shadow = `stroke="#000" stroke-opacity=".45"`
		linOverlay := `<line x1="32" y1="32" x2="128" y2="128" ` + shadow + ` stroke-width="5"/>` +
			`<line x1="32" y1="32" x2="128" y2="128" stroke="#fff" stroke-width="2"/>` +
			`<circle cx="32" cy="32" r="7" fill="#fff" stroke="#1e1f24" stroke-width="2"/>` +
			`<circle cx="128" cy="128" r="7" fill="#1e1f24" fill-opacity=".35" stroke="#fff" stroke-width="2.5"/>` +
			`<rect x="76" y="52" width="46" height="20" rx="4" fill="#27282e" stroke="#3b3d45"/>` +
			`<text x="99" y="66.5" fill="#e3e4e8" font-size="13" text-anchor="middle" font-family="Yu Gothic UI">135°</text>`
		radOverlay := `<circle cx="51.2" cy="48" r="99.2" fill="none" ` + shadow + ` stroke-width="4"/>` +
			`<circle cx="51.2" cy="48" r="99.2" fill="none" stroke="#fff" stroke-width="1.6" stroke-dasharray="5 4"/>` +
			`<line x1="51.2" y1="48" x2="150.4" y2="48" ` + shadow + ` stroke-width="4"/>` +
			`<line x1="51.2" y1="48" x2="150.4" y2="48" stroke="#fff" stroke-width="1.6" stroke-dasharray="3 3"/>` +
			`<circle cx="51.2" cy="48" r="7" fill="#fff" stroke="#1e1f24" stroke-width="2"/>` +
			`<circle cx="150.4" cy="48" r="7" fill="#1e1f24" fill-opacity=".35" stroke="#fff" stroke-width="2.5"/>` +
			`<rect x="72" y="56" width="62" height="20" rx="4" fill="#27282e" stroke="#3b3d45"/>` +
			`<text x="103" y="70.5" fill="#e3e4e8" font-size="13" text-anchor="middle" font-family="Yu Gothic UI">半径 62%</text>`
		bar := fmt.Sprintf(`<div class="bar" style="width:%dpx;box-sizing:border-box">`, 3*cell+2*gap) +
			`<div class="r"><span class="f">形 <span class="seg"><span class="on">直線</span><span>放射</span></span></span>` +
			`<span class="f">角度 <span class="in">135</span>°</span>` +
			`<span class="f">段数 <span class="in">4</span></span>` +
			`<span class="chk"><i></i>ディザ</span></div>` +
			`<div class="r"><span class="f">範囲 <span class="sel">同じ色の範囲 ▾</span></span>` +
			`<span class="f">重ね方 <span class="sel">置き換え ▾</span></span></div>` +
			`<div class="r"><span class="btn primary">確定<span class="kbd" style="color:#dbe9ff">Enter</span></span>` +
			`<span class="btn">取消<span class="kbd">Esc</span></span></div>` +
			`<div class="cap">ドラッグで作ったあと、確定するまでは ● 起点と ○ 終点（放射なら中心と半径の点）を動かせて、その場で表示が変わります。角度は数字でも入れられます。Shift を押しながら動かすと 45° 刻み。確定した時点で1回の取り消しの単位になります。</div></div>`
		rows = []row{
			{
				title: "1. 角度と起点を変える（同じ2色・4段＋ディザ）",
				panels: []panel{
					{img: on(black, atAngle(crystal, 180)), label1: "角度 180°（既定）", label2: "上から下へ"},
					{img: on(black, atAngle(crystal, 135)), label1: "角度 135°", label2: "左上から右下へ"},
					{img: on(black, atAngle(crystal, 60)), label1: "角度 60°", label2: "左下から右上へ"},
					{img: on(black, lowered), label1: "起点を 40% に下げる", label2: "そこまでは1色目のまま"},
					{img: on(black, short), label1: "長さを 35% に縮める", label2: "上の縁だけ明るくなる"},
				},
			},
			{
				title: "2. 放射：中心と半径を動かす",
				panels: []panel{
					{img: on(black, radialAt(rc, 8, 8, 8)), label1: "中心（既定）", label2: "半径は面の半分"},
					{img: on(black, radialAt(rc, 5, 4.5, 11)), label1: "中心を左上へ", label2: "宝石のハイライト"},
					{img: on(black, radialAt(rc, 8, 8, 12.5)), label1: "半径を大きく", label2: "ぼんやり光る"},
					{img: on(black, radialAt(rc, -2, -2, 24)), label1: "中心を面の外へ", label2: "角の外から光が当たる"},
					{img: on(bricks(), mossUp), label1: "起点を下・角度 0°＋重ねる", label2: "苔が下から這い上がる"},
				},
			},
			{
				title: "3. エディタでの調整（イメージ）",
				panels: []panel{
					{img: on(black, lin), label1: "直線：起点と終点", label2: "ドラッグで作り、点を動かして直す"},
					{img: on(black, rad), label1: "放射：中心と半径", label2: "中心の点と円の点を動かす"},
				},
				extra:    bar,
				overlays: []string{linOverlay, radOverlay},
			},
		}
	default:
		fmt.Println("unknown mode", mode)
		os.Exit(2)
	}
	if err := render(mode, rows, cols); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
