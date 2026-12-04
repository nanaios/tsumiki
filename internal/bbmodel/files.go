package bbmodel

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
)

// Limits for texture images read from files or data URLs. They protect the
// process from absurd images (a 100000x100000 PNG would need 40 GB).
const (
	maxTextureSide = 8192
	maxPNGBytes    = 256 << 20
)

// WriteFileAtomic writes data to path through a temporary file in the same
// folder and a rename, so that readers never see a half-written file. The
// parent folders are created. An existing file keeps its permission bits.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create folder %s: %w", dir, err)
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		if fi.IsDir() {
			return fmt.Errorf("write %s: it is a folder", path)
		}
		mode = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmp := f.Name()
	done := false
	defer func() {
		if !done {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := renameReplace(tmp, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	done = true
	return nil
}

// renameReplace renames from to to, replacing an existing file. On Windows
// os.Rename replaces existing files (MoveFileEx with
// MOVEFILE_REPLACE_EXISTING) but fails while another program (a virus
// scanner, an image viewer) briefly holds the target open, so it is retried
// for a short while there.
func renameReplace(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || runtime.GOOS != "windows" {
		return err
	}
	for wait := 10 * time.Millisecond; wait <= 160*time.Millisecond; wait *= 2 {
		time.Sleep(wait)
		if err = os.Rename(from, to); err == nil {
			return nil
		}
	}
	return err
}

// writeIfChanged writes data atomically unless the file already holds
// exactly these bytes. It reports whether the file was written.
func writeIfChanged(path string, data []byte) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return false, nil
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return false, err
	}
	return true, nil
}

// EncodePNG encodes an image as PNG. The output is deterministic.
func EncodePNG(img *image.NRGBA) ([]byte, error) {
	if img == nil {
		return nil, errors.New("no image")
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DecodePNG decodes PNG data into an NRGBA image with its origin at (0,0).
// Images larger than 8192 pixels on a side are rejected.
func DecodePNG(data []byte) (*image.NRGBA, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxTextureSide || cfg.Height > maxTextureSide {
		return nil, fmt.Errorf("unsupported image size %dx%d (1..%d pixels per side)", cfg.Width, cfg.Height, maxTextureSide)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return toNRGBA(img), nil
}

// toNRGBA converts any image to non-premultiplied RGBA with its origin at
// (0,0), without losing the color of transparent pixels when the source is
// already NRGBA (as PNG files with alpha are).
func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		b := n.Bounds()
		if b.Min == (image.Point{}) && n.Stride == 4*b.Dx() {
			return n
		}
		return model.CloneImage(n)
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c.R, c.G, c.B, c.A
		}
	}
	return out
}

// readPNGFile reads and decodes a PNG file.
func readPNGFile(path string) (*image.NRGBA, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, errors.New("is a folder")
	}
	if fi.Size() > maxPNGBytes {
		return nil, fmt.Errorf("file too large (%d bytes)", fi.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodePNG(data)
}

// sameImage reports whether two images have the same size and pixels.
func sameImage(a, b *image.NRGBA) bool {
	if a == nil || b == nil {
		return a == b
	}
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		return false
	}
	w := ab.Dx() * 4
	for y := 0; y < ab.Dy(); y++ {
		ra := a.Pix[a.PixOffset(ab.Min.X, ab.Min.Y+y):][:w]
		rb := b.Pix[b.PixOffset(bb.Min.X, bb.Min.Y+y):][:w]
		if !bytes.Equal(ra, rb) {
			return false
		}
	}
	return true
}

// transparent reports whether every pixel of img is fully transparent.
func transparent(img *image.NRGBA) bool {
	if img == nil {
		return true
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[img.PixOffset(b.Min.X, y):][:b.Dx()*4]
		for i := 3; i < len(row); i += 4 {
			if row[i] != 0 {
				return false
			}
		}
	}
	return true
}

// writePNGIfChanged writes a texture PNG unless the file already holds the
// same bytes or the same pixels (a PNG written by another program with
// another compression is left alone, so saving does not create spurious
// changes). It reports whether the file was written.
func writePNGIfChanged(path string, img *image.NRGBA) (bool, error) {
	data, err := EncodePNG(img)
	if err != nil {
		return false, err
	}
	if old, err := os.ReadFile(path); err == nil {
		if bytes.Equal(old, data) {
			return false, nil
		}
		if prev, err := DecodePNG(old); err == nil && sameImage(prev, img) {
			return false, nil
		}
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return false, err
	}
	return true, nil
}

// decodeDataURL decodes the payload of a data URL ("data:image/png;base64,...")
// and returns it with its media type.
func decodeDataURL(s string) (data []byte, mediaType string, err error) {
	if !strings.HasPrefix(s, "data:") {
		return nil, "", errors.New("not a data URL")
	}
	header, payload, ok := strings.Cut(s[len("data:"):], ",")
	if !ok {
		return nil, "", errors.New("malformed data URL")
	}
	params := strings.Split(header, ";")
	mediaType = strings.ToLower(strings.TrimSpace(params[0]))
	isBase64 := false
	for _, p := range params[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			isBase64 = true
		}
	}
	if !isBase64 {
		text, err := url.PathUnescape(payload)
		if err != nil {
			return nil, mediaType, err
		}
		return []byte(text), mediaType, nil
	}
	payload = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, payload)
	if data, err = base64.StdEncoding.DecodeString(payload); err == nil {
		return data, mediaType, nil
	}
	if data, err2 := base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "=")); err2 == nil {
		return data, mediaType, nil
	}
	return nil, mediaType, err
}
