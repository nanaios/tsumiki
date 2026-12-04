package bbmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/nanaios/tsumiki/internal/model"
)

// SideVersion is the version written to side files.
const SideVersion = 1

// SideOf returns the side file contents for m: its kind, its short-ID table
// and the palettes of its textures (keyed by texture uuid; textures without
// a palette are left out).
func SideOf(m *model.Model) *Side {
	s := &Side{
		Version:  SideVersion,
		Kind:     m.Kind,
		Alloc:    m.Alloc.Clone(),
		Palettes: map[string][]model.PaletteColor{},
	}
	for _, t := range m.Textures {
		if len(t.Palette) > 0 && t.UUID != "" {
			s.Palettes[t.UUID] = append([]model.PaletteColor(nil), t.Palette...)
		}
	}
	return s
}

// ReadSide reads a side file. A missing file is reported with an error that
// satisfies errors.Is(err, fs.ErrNotExist).
func ReadSide(path string) (*Side, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodeSide(data)
}

// DecodeSide parses side file data. Missing maps are created, so the result
// can be used directly.
func DecodeSide(data []byte) (*Side, error) {
	data = bytes.TrimPrefix(data, utf8BOM)
	var s Side
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.Alloc.Next == nil {
		s.Alloc.Next = map[string]int{}
	}
	if s.Alloc.ByUUID == nil {
		s.Alloc.ByUUID = map[string]string{}
	}
	if s.Palettes == nil {
		s.Palettes = map[string][]model.PaletteColor{}
	}
	return &s, nil
}

// EncodeSide returns the side file JSON in the same stable layout as the
// .bbmodel: "next" sorted by prefix, "ids" sorted by short ID (then uuid),
// palettes sorted by texture uuid with their colors in order.
func EncodeSide(s *Side) ([]byte, error) {
	if s == nil {
		return nil, errors.New("no side file data")
	}
	root := newObject()
	root.set("version", s.Version)
	root.set("kind", string(s.Kind))

	alloc := newObject()
	next := newObject()
	prefixes := make([]string, 0, len(s.Alloc.Next))
	for p := range s.Alloc.Next {
		prefixes = append(prefixes, p)
	}
	sort.Strings(prefixes)
	for _, p := range prefixes {
		next.set(p, s.Alloc.Next[p])
	}
	alloc.set("next", next)

	uuids := make([]string, 0, len(s.Alloc.ByUUID))
	for u := range s.Alloc.ByUUID {
		uuids = append(uuids, u)
	}
	sort.Slice(uuids, func(i, j int) bool {
		a, b := s.Alloc.ByUUID[uuids[i]], s.Alloc.ByUUID[uuids[j]]
		if a != b {
			return model.LessID(a, b)
		}
		return uuids[i] < uuids[j]
	})
	ids := newObject()
	for _, u := range uuids {
		ids.set(u, s.Alloc.ByUUID[u])
	}
	alloc.set("ids", ids)
	root.set("alloc", alloc)

	pal := newObject()
	texUUIDs := make([]string, 0, len(s.Palettes))
	for u := range s.Palettes {
		texUUIDs = append(texUUIDs, u)
	}
	sort.Strings(texUUIDs)
	for _, u := range texUUIDs {
		list := []any{}
		for _, c := range s.Palettes[u] {
			e := newObject()
			e.set("name", c.Name)
			e.set("color", c.Color)
			list = append(list, e)
		}
		pal.set(u, list)
	}
	root.set("palettes", pal)

	data, err := marshalPretty(root)
	if err != nil {
		return nil, fmt.Errorf("encode side file: %w", err)
	}
	return data, nil
}

// utf8BOM is stripped from the start of files written by some editors.
var utf8BOM = []byte("\xef\xbb\xbf")
