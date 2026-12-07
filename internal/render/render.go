// Package render draws a model into a PNG with a software rasterizer, for
// the MCP render tool.
//
// Shows "model" and "texture" draw the visible cubes in 3D: an orthographic
// camera fitted to the bounding sphere of the visible cubes (so every view
// of a model has the same scale), a z-buffer, back-face culling, flat
// shading by face normal (none for cubes whose "shade" flag is false) and
// nearest-neighbour texture sampling. The view "sheet" puts four views into
// one image. Show "uv" draws the 2D texture sheet with the UV rectangles of
// the cubes.
//
// Render only reads the model. It may run concurrently with other readers;
// the caller makes sure nobody modifies the model meanwhile.
package render

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Image sizes in pixels (the image is square).
const (
	// MaxSize is the largest allowed size.
	MaxSize = 768
	// MinSize is the smallest allowed size; the sheet needs MinSheetSize.
	MinSize      = 16
	MinSheetSize = 64
	// DefaultSize is the size when Options.Size is 0; the sheet uses
	// DefaultSheetSize.
	DefaultSize      = 512
	DefaultSheetSize = 768
)

// ViewSheet is the view that draws the four SheetViews into one image.
const ViewSheet = "sheet"

// Show modes (Options.Show).
const (
	ShowModel   = "model"
	ShowTexture = "texture"
	ShowUV      = "uv"
)

// Options control Render.
type Options struct {
	// View is one of "front", "back", "left", "right", "top", "bottom",
	// "iso" ("" = "iso"). Ignored when Yaw or Pitch is set.
	//
	// Camera convention (model faces -Z / north): front = camera at -Z
	// looking toward +Z; back = camera at +Z; left = camera at -X (west);
	// right = camera at +X (east); top = above, north at the top of the
	// image; bottom = below, south at the top of the image; iso = yaw 45,
	// pitch 30. In the six axis views the face toward the camera appears
	// exactly like its UV rectangle on the texture (the corner
	// model.FaceCorners calls top-left is at the top left), so top and
	// bottom are yaw 180 with pitch 90 and -90.
	//
	// ViewSheet ("sheet") draws the four SheetViews of the model's kind in a
	// 2x2 grid, each cell labeled with its view name. Show "uv" ignores the
	// view.
	View string
	// Yaw and Pitch (degrees) place the camera explicitly: the camera
	// direction from the model center is
	// (sin(yaw)cos(pitch), sin(pitch), -cos(yaw)cos(pitch)), so yaw 0 is the
	// front, yaw 90 the right side, pitch 90 straight above. When only one
	// of them is set the other is 0. Pitch must be within -90..90. The top
	// of the image is the way the camera moves when the pitch grows (+Y at
	// pitch 0).
	Yaw   *float64
	Pitch *float64
	// Size is the width and height in pixels, MinSize..MaxSize (the sheet:
	// MinSheetSize..MaxSize); 0 = DefaultSize (the sheet: DefaultSheetSize).
	Size int
	// Highlight lists part IDs to draw highlighted: tinted orange and
	// outlined (the outline also shows where a highlighted cube is hidden
	// behind others). A group highlights all its descendants.
	Highlight []string
	// Show is "model" (flat colors per top-level part with shading and dark
	// outlines, no texture), "texture" (textured and shaded; faces without
	// a texture are neutral gray), or "uv" (the 2D texture sheet with every
	// cube's UV rectangles outlined and labeled; the area outside the UV
	// space is hatched). "" means "texture" when the model has a texture,
	// otherwise "model".
	Show string
	// Texture selects the texture for Show "uv" by ID (or name); "" = the
	// first texture.
	Texture string
}

// viewNames lists the named views in documentation order.
var viewNames = []string{"front", "back", "left", "right", "top", "bottom", "iso", ViewSheet}

// viewAngles maps a view name to its (yaw, pitch) in degrees.
var viewAngles = map[string][2]float64{
	"front":  {0, 0},
	"back":   {180, 0},
	"left":   {-90, 0},
	"right":  {90, 0},
	"top":    {180, 90},
	"bottom": {180, -90},
	"iso":    {45, 30},
}

// Render draws m and returns the PNG bytes. Errors are *model.Error:
// model.CodeInvalidOp for an invalid view, show, size or angle,
// model.CodeNotFound for an unknown highlight or texture ID.
func Render(m *model.Model, o Options) ([]byte, error) {
	img, err := RenderImage(m, o)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, model.Errf(model.CodeInternal, "render: encode PNG: %v", err)
	}
	return buf.Bytes(), nil
}

// RenderImage is Render without the PNG encoding. The image is opaque and
// o.Size (or the default size) pixels square.
func RenderImage(m *model.Model, o Options) (*image.NRGBA, error) {
	o, err := Normalize(m, o)
	if err != nil {
		return nil, err
	}
	high := highlightSet(m, o.Highlight)
	if o.Show == ShowUV {
		return drawUV(m, o, high), nil
	}
	if o.View == ViewSheet {
		return drawViewSheet(m, o.Size, o.Show == ShowModel, high), nil
	}
	yaw, pitch := angles(o)
	return drawScene(m, o.Size, newCamera(yaw, pitch), o.Show == ShowModel, high), nil
}

// Normalize checks o against m and returns it with the defaults filled in,
// as Render uses it: Size is MinSize..MaxSize (MinSheetSize..MaxSize for the
// sheet); Show is ShowModel, ShowTexture or ShowUV; either View is a view
// name (or ViewSheet) and Yaw and Pitch are nil, or (explicit angles) View
// is "" and both Yaw and Pitch are set. Errors are the same as Render's
// (with zero Options).
func Normalize(m *model.Model, o Options) (Options, error) {
	if m == nil {
		return Options{}, model.Errf(model.CodeInternal, "render: no model")
	}
	if o.View == "" {
		o.View = "iso"
	}
	if _, ok := viewAngles[o.View]; !ok && o.View != ViewSheet {
		return Options{}, model.Errf(model.CodeInvalidOp, "unknown view %q (use %s, or yaw and pitch)", o.View, strings.Join(viewNames, ", "))
	}
	sheet := o.View == ViewSheet && o.Yaw == nil && o.Pitch == nil && o.Show != ShowUV
	switch {
	case o.Size == 0 && sheet:
		o.Size = DefaultSheetSize
	case o.Size == 0:
		o.Size = DefaultSize
	case o.Size < MinSize || o.Size > MaxSize:
		return Options{}, model.Errf(model.CodeInvalidOp, "size %d is out of range (%d..%d; 0 = %d, or %d for the sheet)", o.Size, MinSize, MaxSize, DefaultSize, DefaultSheetSize)
	case sheet && o.Size < MinSheetSize:
		return Options{}, model.Errf(model.CodeInvalidOp, "size %d is too small for the sheet (%d..%d)", o.Size, MinSheetSize, MaxSize)
	}
	if o.Yaw != nil || o.Pitch != nil {
		var yaw, pitch float64
		if o.Yaw != nil {
			yaw = *o.Yaw
		}
		if o.Pitch != nil {
			pitch = *o.Pitch
		}
		if math.IsNaN(yaw) || math.IsInf(yaw, 0) {
			return Options{}, model.Errf(model.CodeInvalidOp, "yaw must be a finite number of degrees")
		}
		if math.IsNaN(pitch) || pitch < -90 || pitch > 90 {
			return Options{}, model.Errf(model.CodeInvalidOp, "pitch %s is out of range (-90..90)", strconv.FormatFloat(pitch, 'g', -1, 64))
		}
		o.View, o.Yaw, o.Pitch = "", &yaw, &pitch
	}
	switch o.Show {
	case "":
		o.Show = ShowModel
		if len(m.Textures) > 0 {
			o.Show = ShowTexture
		}
	case ShowModel, ShowTexture, ShowUV:
	default:
		return Options{}, model.Errf(model.CodeInvalidOp, "unknown show %q (use %s, %s or %s)", o.Show, ShowModel, ShowTexture, ShowUV)
	}
	if o.Texture != "" && findTexture(m, o.Texture) == nil {
		return Options{}, model.Errf(model.CodeNotFound, "texture %q not found (%s)", o.Texture, textureList(m))
	}
	var missing []string
	for _, id := range o.Highlight {
		if !m.Exists(id) {
			missing = append(missing, strconv.Quote(id))
		}
	}
	if len(missing) > 0 {
		return Options{}, model.Errf(model.CodeNotFound, "highlight: no group or cube %s", strings.Join(missing, ", "))
	}
	return o, nil
}

// angles returns the camera angles of normalized options.
func angles(o Options) (yaw, pitch float64) {
	if o.Yaw != nil || o.Pitch != nil {
		if o.Yaw != nil {
			yaw = *o.Yaw
		}
		if o.Pitch != nil {
			pitch = *o.Pitch
		}
		return yaw, pitch
	}
	a := viewAngles[o.View]
	return a[0], a[1]
}

// Camera returns the camera angles in degrees (see Options) of options
// normalized for a model of kind k: the view's angles, the explicit yaw and
// pitch, or for the sheet the angles of its first view (iso). ok is false
// for show "uv", which draws no 3D view.
func Camera(k model.Kind, o Options) (yaw, pitch float64, ok bool) {
	switch {
	case o.Show == ShowUV:
		return 0, 0, false
	case o.View == ViewSheet:
		v := SheetViews(k)[0]
		return v.Yaw, v.Pitch, true
	}
	yaw, pitch = angles(o)
	return yaw, pitch, true
}

// findTexture returns the texture with the given ID, else the first one
// with that name, or nil.
func findTexture(m *model.Model, ref string) *model.Texture {
	if t := m.Texture(ref); t != nil {
		return t
	}
	for _, t := range m.Textures {
		if t.Name == ref {
			return t
		}
	}
	return nil
}

// textureList describes the model's textures for error messages.
func textureList(m *model.Model) string {
	if len(m.Textures) == 0 {
		return "the model has no textures"
	}
	parts := make([]string, len(m.Textures))
	for i, t := range m.Textures {
		parts[i] = t.ID + " " + t.Name
	}
	return "textures: " + strings.Join(parts, ", ")
}

// highlightSet returns the IDs of the cubes to highlight: the listed cubes
// and every cube below the listed groups.
func highlightSet(m *model.Model, ids []string) map[string]bool {
	set := make(map[string]bool)
	for _, id := range ids {
		if m.Cubes[id] != nil {
			set[id] = true
			continue
		}
		for _, d := range m.Descendants(id) {
			if m.Cubes[d] != nil {
				set[d] = true
			}
		}
	}
	return set
}
