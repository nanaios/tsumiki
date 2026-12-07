package render

import (
	"image"
	"image/draw"

	"github.com/nanaios/tsumiki/internal/model"
)

// sheetGap is the width in pixels of the lines between the cells of the
// view sheet.
const sheetGap = 2

// sheetLine is the color of the lines between the cells.
var sheetLine = rgb{28, 28, 28}

// SheetView is one cell of the view sheet: its label and camera angles.
type SheetView struct {
	Name       string
	Yaw, Pitch float64
}

// SheetViews returns the four views of the sheet in reading order (top
// left, top right, bottom left, bottom right): "iso" (front right, from
// above), "iso back" (back left, from above), "front", and "top" for block
// and item models or "right" (the profile) for entity models.
func SheetViews(k model.Kind) []SheetView {
	last := SheetView{"top", 180, 90}
	if k == model.KindEntity {
		last = SheetView{"right", 90, 0}
	}
	return []SheetView{{"iso", 45, 30}, {"iso back", 225, 30}, {"front", 0, 0}, last}
}

// drawViewSheet draws the SheetViews of m into one image of size pixels: a
// 2x2 grid of square cells separated by sheetGap px lines, each labeled with
// its view name in the top-left corner. The cells share the scale (see
// drawScene). An odd pixel left over goes to the lines at the right and
// bottom edges.
func drawViewSheet(m *model.Model, size int, flat bool, high map[string]bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fill(img, sheetLine)
	cell := (size - sheetGap) / 2
	for i, v := range SheetViews(m.Kind) {
		x0 := (i % 2) * (cell + sheetGap)
		y0 := (i / 2) * (cell + sheetGap)
		sub := drawScene(m, cell, newCamera(v.Yaw, v.Pitch), flat, high)
		draw.Draw(img, image.Rect(x0, y0, x0+cell, y0+cell), sub, image.Point{}, draw.Src)
		newLabel(v.Name).draw(img, x0+4, y0+4, textColor, textShadow)
	}
	return img
}
