// Package export writes models in Minecraft formats: JSON block and item
// models (phase 4). Java entity code (LayerDefinition) is a later phase.
//
// JSONModel turns a block or item model into the files Minecraft 1.21.x
// reads, all below <AssetsDir>/<ModID>/:
//
//   - models/<block|item>/<name>.json, the model itself (always written);
//   - for a block: blockstates/<name>.json, items/<name>.json (the item
//     model definition read since 1.21.4) and models/item/<name>.json (the
//     block item model read before 1.21.4);
//   - for an item: items/<name>.json.
//
// <name> is the last segment of the model ID. The auxiliary files are only
// produced when they do not exist yet, so files a modder has edited are
// never overwritten.
//
// The output is deterministic: keys in a fixed order (credit, parent,
// ambientocclusion, gui_light, textures, elements, display), two-space indentation,
// arrays of numbers on one line and numbers in their shortest decimal form.
// Face UVs are scaled from the model's UV space to Minecraft's 0..16, so no
// "texture_size" is written. Texture variables are "0", "1", ... for the
// textures the exported faces use, in the model's texture order, plus
// "particle" (the texture whose .bbmodel "particle" flag is set, else the
// first used texture).
//
// Keys the .bbmodel keeps for Minecraft are carried over: the model's
// "parent" (default minecraft:block/block), "ambientocclusion", "display"
// (set with the set_display op) and "front_gui_light" (as "gui_light":
// "front"), and the cube keys "shade" (false), "light_emission" (1..15) and
// "rescale" (on rotated cubes). Cubes marked "export": false are left out.
package export

import (
	"path"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Target describes where the files go.
type Target struct {
	ModID string
	// AssetsDir is the workspace-relative assets folder, e.g.
	// "src/main/resources/assets".
	AssetsDir string
	// Exists reports whether a workspace-relative file exists. Auxiliary
	// files (blockstate, item definition, block item model) are only
	// produced when they do not exist yet. May be nil (= nothing exists).
	//
	// JSONModel calls Exists once for each auxiliary file, in the order the
	// files are listed in the package documentation, and only after the
	// model has been converted successfully, so a caller can wrap it to
	// collect the paths that were skipped.
	Exists func(rel string) bool
}

// File is one file to write.
type File struct {
	Path string // workspace-relative, forward slashes
	Data []byte
	// Role is "model", "blockstate", "item_definition" or "item_model".
	Role string
}

// File roles.
const (
	RoleModel          = "model"           // models/<block|item>/<name>.json
	RoleBlockstate     = "blockstate"      // blockstates/<name>.json
	RoleItemDefinition = "item_definition" // items/<name>.json (1.21.4+)
	RoleItemModel      = "item_model"      // models/item/<name>.json for a block (before 1.21.4)
)

// Credit is the "credit" value written at the top of every model file.
const Credit = "Made with Tsumiki"

// DefaultParent is the parent of a model whose .bbmodel does not set one.
const DefaultParent = "minecraft:block/block"

// JSONModel converts a block or item model into Minecraft JSON files. The
// main model file is always produced; auxiliary files only when missing.
// Entity models fail with a *model.Error (model.CodeInvalidOp). Texture
// references are derived from each texture's Path, which must lie under
// <AssetsDir>/<ModID>/textures/ (otherwise INVALID_OP).
//
// Cube rotations must be on one axis by -45, -22.5, 0, 22.5 or 45 degrees
// and groups must not be rotated (INVALID_OP naming the part). The second
// result lists warnings: hidden cubes (exported anyway), cubes and faces
// left out, cubes outside -16..32 and the like. m is only read.
func JSONModel(m *model.Model, t Target) ([]File, []string, error) {
	if m == nil {
		return nil, nil, model.Errf(model.CodeInvalidOp, "no model to export")
	}
	var folder string
	switch m.Kind {
	case model.KindBlock:
		folder = "block"
	case model.KindItem:
		folder = "item"
	case model.KindEntity:
		return nil, nil, model.Errf(model.CodeInvalidOp, "%s is an entity model; JSON export is only for block and item models", m.ID)
	default:
		return nil, nil, model.Errf(model.CodeInvalidOp, "%s has an unknown model kind %q", m.ID, m.Kind)
	}
	if t.ModID == "" {
		return nil, nil, model.Errf(model.CodeInvalidOp, "no mod ID is configured (set modid in .tsumiki/workspace.json)")
	}
	if !validSegment(t.ModID) {
		return nil, nil, model.Errf(model.CodeInvalidOp, "mod ID %q is not a valid Minecraft namespace (use lowercase letters, digits, '_', '-' and '.')", t.ModID)
	}
	assets, ok := cleanRel(t.AssetsDir)
	if !ok {
		return nil, nil, model.Errf(model.CodeOutOfWorkspace, "assets folder %q is not inside the workspace", t.AssetsDir)
	}
	name := m.ID[strings.LastIndex(m.ID, "/")+1:]
	if !validSegment(name) {
		return nil, nil, model.Errf(model.CodeInvalidOp, "model %s: %q can't be a Minecraft resource name (use lowercase letters, digits, '_', '-' and '.')", m.ID, name)
	}
	if m.TexW <= 0 || m.TexH <= 0 {
		return nil, nil, model.Errf(model.CodeInvalidOp, "model %s: the texture space %dx%d must be positive", m.ID, m.TexW, m.TexH)
	}

	base := path.Join(assets, t.ModID)
	e := &exporter{
		m:       m,
		ns:      t.ModID,
		texRoot: path.Join(base, "textures") + "/",
		refs:    map[*model.Texture]string{},
	}
	doc, err := e.model()
	if err != nil {
		return nil, nil, err
	}
	data, err := encode(doc)
	if err != nil {
		return nil, nil, model.Errf(model.CodeInvalidOp, "model %s: %v", m.ID, err)
	}
	files := []File{{Path: path.Join(base, "models", folder, name+".json"), Data: data, Role: RoleModel}}
	for _, a := range auxFiles(folder, name, t.ModID+":"+folder+"/"+name) {
		rel := path.Join(base, a.rel)
		if t.Exists != nil && t.Exists(rel) {
			continue
		}
		data, err := encode(a.doc)
		if err != nil {
			return nil, nil, model.Errf(model.CodeInternal, "encode %s: %v", rel, err)
		}
		files = append(files, File{Path: rel, Data: data, Role: a.role})
	}
	return files, e.warnings, nil
}

// auxFile is an auxiliary file, relative to <AssetsDir>/<ModID>/.
type auxFile struct {
	rel  string
	role string
	doc  obj
}

// auxFiles returns the auxiliary files of a model whose own resource
// location is ref ("mymod:block/lamp"), in the order they are checked.
func auxFiles(folder, name, ref string) []auxFile {
	itemDef := auxFile{"items/" + name + ".json", RoleItemDefinition,
		obj{{"model", obj{{"type", "minecraft:model"}, {"model", ref}}}}}
	if folder == "item" {
		return []auxFile{itemDef}
	}
	return []auxFile{
		{"blockstates/" + name + ".json", RoleBlockstate, obj{{"variants", obj{{"", obj{{"model", ref}}}}}}},
		itemDef,
		{"models/item/" + name + ".json", RoleItemModel, obj{{"parent", ref}}},
	}
}

// cleanRel normalizes a workspace-relative folder (backslashes, "./",
// trailing slashes); "" and "." become "". ok is false when the folder is
// absolute or leaves the workspace.
func cleanRel(p string) (string, bool) {
	p = path.Clean(strings.ReplaceAll(p, `\`, "/"))
	switch {
	case p == ".":
		return "", true
	case path.IsAbs(p), p == "..", strings.HasPrefix(p, "../"), strings.Contains(p, ":"):
		return "", false
	}
	return p, true
}

// validSegment reports whether s is a valid segment of a Minecraft
// resource location: lowercase letters, digits, '_', '-' and '.', and not
// "." or "..".
func validSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}
