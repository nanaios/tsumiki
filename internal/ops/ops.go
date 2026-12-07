// Package ops applies edit operations (the MCP edit tool and the editor's
// shape changes) to a model. A batch of operations is atomic: either all of
// them apply or the model is unchanged.
//
// The operations, their fields and the result lines are specified in
// doc/contract.md (section 3). In short:
//
//   - add_group, add_cube, delete, duplicate, set, reparent, mirror_copy,
//     auto_uv, set_model and set_display, each a JSON object with "op";
//   - unknown ops or fields are INVALID_OP (strict, to catch typos);
//   - IDs are short IDs ("c3") or "$aliases" defined with "as" by an
//     earlier op of the same batch;
//   - kind constraints (see Validate) are checked after the whole batch for
//     the parts it changed;
//   - Result.Lines describes every changed part once, after the change.
package ops

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// Result is the outcome of a successful Apply.
type Result struct {
	// Model is the changed copy of the input model. The caller commits it.
	Model *model.Model
	// Lines describes each changed part after the change, one line each:
	// "+ c13 ear_l 2x3x1 at(-3,32,-1) in g1 uv(0,14)" for added parts,
	// "~ c1 skull size(8,8,7)" with only the changed fields for modified
	// parts, "- c5 tail" for deleted ones.
	Lines []string
	// Touched lists added or modified part IDs (not deleted ones), sorted.
	Touched []string
	// Deleted lists deleted part and texture IDs, sorted.
	Deleted []string
	// Aliases maps "$alias" names given with "as" to the new IDs.
	Aliases map[string]string
}

// opNames lists the operations (for error messages).
var opNames = []string{"add_group", "add_cube", "delete", "duplicate", "set", "reparent", "mirror_copy", "auto_uv", "set_model", "set_display"}

// MaxParts is the largest number of groups plus cubes a batch may leave in
// a model. It keeps a runaway duplicate or mirror_copy from exhausting
// memory; real models have a few hundred parts at most.
const MaxParts = 20000

// Apply validates and applies a JSON array of edit operations to a copy of
// m. On failure it returns a *model.Error (model.CodeInvalidOp or
// model.CodeNotFound) with OpIndex set to the failing operation, and m is
// unchanged.
func Apply(m *model.Model, ops []json.RawMessage) (*Result, error) {
	if m == nil {
		return nil, model.Errf(model.CodeInternal, "ops.Apply: nil model")
	}
	b := newBatch(m)
	for i, raw := range ops {
		b.i = i
		b.opTouched = b.opTouched[:0]
		a, err := parseOp(i, raw)
		if err != nil {
			return nil, err
		}
		b.ops = append(b.ops, a.op)
		before := len(b.m.Groups) + len(b.m.Cubes)
		if err := b.run(a); err != nil {
			return nil, opError(a, err)
		}
		if n := len(b.m.Groups) + len(b.m.Cubes); n > before && n > MaxParts {
			return nil, a.errf("the model would have %d parts; the limit is %d", n, MaxParts)
		}
		b.checkTouched()
	}
	return b.finish()
}

// opError makes sure err is a *model.Error of operation a.
func opError(a *args, err error) error {
	var e *model.Error
	if errors.As(err, &e) {
		if e.OpIndex >= 0 {
			return e
		}
		return model.OpErrf(a.i, e.Code, "%s: %s", a.op, e.Message)
	}
	return model.OpErrf(a.i, model.CodeInvalidOp, "%s: %v", a.op, err)
}

// run dispatches one operation.
func (b *batch) run(a *args) error {
	switch a.op {
	case "add_group":
		return b.addGroup(a)
	case "add_cube":
		return b.addCube(a)
	case "delete":
		return b.deleteParts(a)
	case "duplicate":
		return b.duplicate(a)
	case "set":
		return b.set(a)
	case "reparent":
		return b.reparent(a)
	case "mirror_copy":
		return b.mirrorCopy(a)
	case "auto_uv":
		return b.autoUV(a)
	case "set_model":
		return b.setModel(a)
	case "set_display":
		return b.setDisplay(a)
	}
	return model.OpErrf(a.i, model.CodeInvalidOp, "unknown op %q (ops: %s)", a.op, strings.Join(opNames, ", "))
}

// entryKind is the kind of a result entry.
type entryKind int

const (
	entryPart     entryKind = iota // a part an op created or explicitly targeted
	entryDeletion                  // a subtree removed by delete
	entryTexture                   // a texture removed by delete
	entryModel                     // set_model
	entryDisplay                   // set_display (id = the slot)
	entryWarning                   // a fixed warning text
	entryNoSpace                   // add_cube found no free box UV space (checked again at the end)
)

// entry is one item of the ordered result log; Lines are produced from the
// entries in order once the batch has run.
type entry struct {
	kind  entryKind
	id    string    // part or texture ID
	name  string    // texture name (entryTexture)
	users int       // cubes that drew with the texture (entryTexture)
	del   *deletion // entryDeletion
	text  string    // entryWarning
}

// deletion records a removed subtree as it was when it was removed.
type deletion struct {
	nodes []delNode // the root first, then its descendants in pre-order
}

type delNode struct{ id, parent string }

// batch is the state of one Apply call.
type batch struct {
	orig *model.Model // the input model (read only)
	m    *model.Model // the working copy
	i    int          // index of the running op
	ops  []string     // op names by index

	aliases map[string]string // "$name" -> ID

	entries    []entry
	mentioned  map[string]bool // parts with an entryPart
	implicit   map[string]bool // parts moved along with a moved ancestor group
	texCleared map[string]bool // cubes whose faces lost a deleted texture
	reparented map[string]bool // parts placed explicitly by reparent

	opTouched    []string       // parts changed by the running op
	invalidSince map[string]int // currently invalid parts -> op that made them so

	texSizeChanged bool
}

func newBatch(m *model.Model) *batch {
	return &batch{
		orig:         m,
		m:            m.Clone(),
		aliases:      map[string]string{},
		mentioned:    map[string]bool{},
		implicit:     map[string]bool{},
		texCleared:   map[string]bool{},
		reparented:   map[string]bool{},
		invalidSince: map[string]int{},
	}
}

// mention records that the running op created or explicitly changed a part:
// it gets a result line (if it differs at the end) and is validated.
func (b *batch) mention(id string) {
	b.entries = append(b.entries, entry{kind: entryPart, id: id})
	b.mentioned[id] = true
	b.touch(id)
}

// touch records that the running op changed a part (for validation).
func (b *batch) touch(id string) { b.opTouched = append(b.opTouched, id) }

// warn adds a warning line ("! text").
func (b *batch) warn(text string) {
	b.entries = append(b.entries, entry{kind: entryWarning, text: text})
}

// checkTouched validates the parts the running op changed. A part that is
// invalid stays charged to the op that first made it invalid until an op
// makes it valid again; whatever is still invalid after the last op fails
// the batch (so intermediate states may break the rules).
func (b *batch) checkTouched() {
	for _, id := range b.opTouched {
		if !b.m.Exists(id) {
			delete(b.invalidSince, id)
			continue
		}
		if validatePart(b.m, id) != nil {
			if _, ok := b.invalidSince[id]; !ok {
				b.invalidSince[id] = b.i
			}
		} else {
			delete(b.invalidSince, id)
		}
	}
}

// finish checks the result and builds the Result.
func (b *batch) finish() (*Result, error) {
	m := b.m
	if m.UVMode == model.UVBox {
		m.SyncAllBoxUV()
	}
	bestID, best := "", -1
	var bestErr *model.Error
	for id, i := range b.invalidSince {
		e := validatePart(m, id)
		if e == nil {
			continue
		}
		if best < 0 || i < best || i == best && model.LessID(id, bestID) {
			bestID, best, bestErr = id, i, e
		}
	}
	if bestErr != nil {
		return nil, model.OpErrf(best, bestErr.Code, "%s: %s", b.ops[best], bestErr.Message)
	}

	res := &Result{Model: m, Lines: []string{}, Touched: []string{}, Deleted: []string{}, Aliases: map[string]string{}}
	for k, v := range b.aliases {
		if m.Exists(v) { // not for parts deleted later in the batch
			res.Aliases[k] = v
		}
	}

	// Parts that are new or differ from the input.
	changed := map[string]bool{}
	m.Walk(func(id string, _ int) bool {
		if b.partTokens(id) != nil {
			changed[id] = true
			res.Touched = append(res.Touched, id)
		}
		return true
	})
	model.SortIDs(res.Touched)

	for id := range b.orig.Groups {
		if m.Groups[id] == nil {
			res.Deleted = append(res.Deleted, id)
		}
	}
	for id := range b.orig.Cubes {
		if m.Cubes[id] == nil {
			res.Deleted = append(res.Deleted, id)
		}
	}
	for _, t := range b.orig.Textures {
		if m.Texture(t.ID) == nil {
			res.Deleted = append(res.Deleted, t.ID)
		}
	}
	model.SortIDs(res.Deleted)

	// Parts changed only as a side effect are summarized on the line of the
	// group they moved with; anything else unexplained gets its own line.
	fold := map[string]int{}
	var fallback []string
	m.Walk(func(id string, _ int) bool {
		if !changed[id] || b.mentioned[id] {
			return true
		}
		if b.implicit[id] {
			for _, a := range m.Ancestors(id) {
				if b.mentioned[a] && changed[a] && b.orig.Exists(a) {
					fold[a]++
					return true
				}
			}
		} else if b.texCleared[id] {
			return true // reported on the texture's "-" line
		}
		fallback = append(fallback, id)
		return true
	})

	emitted := map[string]bool{}
	modelDone := false
	var dispBefore, dispAfter map[string]model.DisplayTransform
	dispDone := map[string]bool{}
	for _, e := range b.entries {
		switch e.kind {
		case entryPart:
			if emitted[e.id] {
				continue
			}
			emitted[e.id] = true
			if line := b.partLine(e.id, fold[e.id]); line != "" {
				res.Lines = append(res.Lines, line)
			}
		case entryDeletion:
			res.Lines = append(res.Lines, b.deletionLines(e.del)...)
		case entryTexture:
			if b.orig.Texture(e.id) == nil {
				continue
			}
			line := "- " + e.id + " " + e.name
			if e.users > 0 {
				line += " (was used by " + plural(e.users, "cube") + ")"
			}
			res.Lines = append(res.Lines, line)
		case entryModel:
			if modelDone {
				continue
			}
			modelDone = true
			if t := modelChanges(b.orig, m); len(t) > 0 {
				res.Lines = append(res.Lines, "~ model "+strings.Join(t, " "))
			}
		case entryDisplay:
			if dispDone[e.id] {
				continue
			}
			dispDone[e.id] = true
			if dispBefore == nil {
				dispBefore, dispAfter = b.orig.Display(), m.Display()
			}
			if line := displayLine(dispBefore, dispAfter, e.id); line != "" {
				res.Lines = append(res.Lines, line)
			}
		case entryWarning:
			res.Lines = append(res.Lines, "! "+e.text)
		case entryNoSpace:
			if w := b.noSpaceWarning(e.id); w != "" {
				res.Lines = append(res.Lines, "! "+w)
			}
		}
	}
	for _, id := range fallback {
		if line := b.partLine(id, 0); line != "" {
			res.Lines = append(res.Lines, line)
		}
	}
	if b.texSizeChanged && (m.TexW != b.orig.TexW || m.TexH != b.orig.TexH) {
		if w := outsideWarning(m); w != "" {
			res.Lines = append(res.Lines, "! "+w)
		}
	}
	return res, nil
}

// partTokens returns the change tokens of a part compared with the input
// model: nil when it is unchanged (or gone), an empty non-nil slice for a
// new part.
func (b *batch) partTokens(id string) []string {
	m := b.m
	reordered := false
	if b.reparented[id] && b.orig.Exists(id) && b.orig.ParentOf(id) == m.ParentOf(id) {
		reordered = b.orig.IndexInParent(id) != m.IndexInParent(id)
	}
	if g := m.Groups[id]; g != nil {
		og := b.orig.Groups[id]
		if og == nil {
			return []string{}
		}
		if t := groupChanges(og, g, reordered, m.IndexInParent(id)); len(t) > 0 {
			return t
		}
		return nil
	}
	if c := m.Cubes[id]; c != nil {
		oc := b.orig.Cubes[id]
		if oc == nil {
			return []string{}
		}
		if t := cubeChanges(m, oc, c, reordered, m.IndexInParent(id)); len(t) > 0 {
			return t
		}
	}
	return nil
}

// partLine returns the result line of a part ("" when it is unchanged or
// gone). fold is the number of descendants that moved along with it.
func (b *batch) partLine(id string, fold int) string {
	m := b.m
	if !m.Exists(id) {
		return ""
	}
	if !b.orig.Exists(id) {
		if g := m.Groups[id]; g != nil {
			return addedGroupLine(g)
		}
		return addedCubeLine(m, m.Cubes[id])
	}
	t := b.partTokens(id)
	if fold > 0 {
		if fold == 1 {
			t = append(t, "(+1 child moved)")
		} else {
			t = append(t, "(+"+itoa(fold)+" children moved)")
		}
	}
	if len(t) == 0 {
		return ""
	}
	name := ""
	if g := m.Groups[id]; g != nil {
		name = g.Name
	} else {
		name = m.Cubes[id].Name
	}
	return "~ " + id + " " + name + " " + strings.Join(t, " ")
}

// deletionLines returns the "-" lines of a removed subtree, counting only
// parts that existed before the batch: "- g2 head (+3 children)".
func (b *batch) deletionLines(d *deletion) []string {
	inDel := map[string]bool{}
	parent := map[string]string{}
	for _, n := range d.nodes {
		inDel[n.id] = true
		parent[n.id] = n.parent
	}
	var roots []string
	count := map[string]int{}
	for _, n := range d.nodes {
		if !b.orig.Exists(n.id) {
			continue
		}
		top := ""
		for p := parent[n.id]; inDel[p]; p = parent[p] {
			if b.orig.Exists(p) {
				top = p
			}
		}
		if top == "" {
			roots = append(roots, n.id)
		} else {
			count[top]++
		}
	}
	lines := make([]string, 0, len(roots))
	for _, id := range roots {
		name := ""
		if g := b.orig.Groups[id]; g != nil {
			name = g.Name
		} else {
			name = b.orig.Cubes[id].Name
		}
		line := "- " + id + " " + name
		switch n := count[id]; {
		case n == 1:
			line += " (+1 child)"
		case n > 1:
			line += " (+" + itoa(n) + " children)"
		}
		lines = append(lines, line)
	}
	return lines
}

// ---- references ---------------------------------------------------------------

// defineAlias binds "$name" to a new ID.
func (b *batch) defineAlias(a *args, alias, id string) error {
	if _, dup := b.aliases[alias]; dup {
		return a.errf("alias %q is already defined in this batch", alias)
	}
	b.aliases[alias] = id
	return nil
}

// checkAlias validates an alias name given with "as".
func checkAlias(a *args, field, s string) error {
	if len(s) < 2 || s[0] != '$' {
		return a.errf(`%q must be an alias starting with "$", like "$ear_l", got %q`, a.name(field), s)
	}
	if len([]rune(s)) > maxNameLen {
		return a.errf("alias %q is longer than 64 characters", s)
	}
	for _, r := range s[1:] {
		if r <= ' ' || r == 0x7f || strings.ContainsRune(`"\`, r) {
			return a.errf("alias %q must not contain spaces, quotes or control characters", s)
		}
	}
	return nil
}

// aliasOne reads the "as" field of an op that creates one part.
func (b *batch) aliasOne(a *args) (string, error) {
	s, ok, err := a.str("as")
	if err != nil || !ok {
		return "", err
	}
	if err := checkAlias(a, "as", s); err != nil {
		return "", err
	}
	if _, dup := b.aliases[s]; dup {
		return "", a.errf("alias %q is already defined in this batch", s)
	}
	return s, nil
}

// aliasList reads the "as" field of an op over n parts: a string when n is
// 1, or an array of n aliases. The result has n entries ("" = none) or is
// nil when "as" is absent.
func (b *batch) aliasList(a *args, n int) ([]string, error) {
	if !a.has("as") {
		return nil, nil
	}
	var list []string
	if s, ok := decodeString(a.raw("as")); ok {
		if n != 1 {
			return nil, a.errf(`"as" must be an array of %d aliases (one per ID in "ids"), not a single string`, n)
		}
		list = []string{s}
	} else {
		r := a.raw("as")
		if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &list) != nil {
			return nil, a.errf(`"as" must be an alias like "$copy" or an array of aliases`)
		}
		if len(list) != n {
			return nil, a.errf(`"as" has %d aliases but "ids" has %d IDs`, len(list), n)
		}
	}
	seen := map[string]bool{}
	for _, s := range list {
		if err := checkAlias(a, "as", s); err != nil {
			return nil, err
		}
		if _, dup := b.aliases[s]; dup || seen[s] {
			return nil, a.errf("alias %q is already defined in this batch", s)
		}
		seen[s] = true
	}
	return list, nil
}

// resolve turns an alias into its ID; other strings are returned as is.
func (b *batch) resolve(a *args, field, s string) (string, error) {
	if strings.HasPrefix(s, "$") {
		id, ok := b.aliases[s]
		if !ok {
			return "", a.errf(`%q: alias %q is not defined by an earlier op of this batch (define it with "as")`, a.name(field), s)
		}
		return id, nil
	}
	return s, nil
}

// describeRef names a reference for messages: "c13" or "c13 ($ear)".
func describeRef(raw, id string) string {
	if raw != id {
		return id + " (" + raw + ")"
	}
	return id
}

// part resolves a group or cube reference.
func (b *batch) part(a *args, field, s string) (string, error) {
	id, err := b.resolve(a, field, s)
	if err != nil {
		return "", err
	}
	if b.m.Exists(id) {
		return id, nil
	}
	if b.m.Texture(id) != nil {
		return "", a.errf("%s is a texture; %q takes group and cube IDs", id, a.name(field))
	}
	if id == "" {
		return "", a.errf("%q contains an empty ID", a.name(field))
	}
	return "", a.notFoundf("no group or cube %s", describeRef(s, id))
}

// group resolves a parent reference: "" is the root.
func (b *batch) group(a *args, field, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	id, err := b.resolve(a, field, s)
	if err != nil {
		return "", err
	}
	if b.m.Groups[id] != nil {
		return id, nil
	}
	if b.m.Cubes[id] != nil {
		return "", a.errf(`%q must be a group ("" for the root); %s is a cube`, a.name(field), id)
	}
	return "", a.notFoundf("no group %s", describeRef(s, id))
}

// texture resolves a texture reference: "" means no texture.
func (b *batch) texture(a *args, field, s string) (string, error) {
	if s == "" {
		return "", nil
	}
	id, err := b.resolve(a, field, s)
	if err != nil {
		return "", err
	}
	if b.m.Texture(id) != nil {
		return id, nil
	}
	return "", a.notFoundf("no texture %s", describeRef(s, id))
}

// partList reads a required list of group and cube IDs without repeats.
func (b *batch) partList(a *args, field string) ([]string, error) {
	raw, ok, err := a.idList(field)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, a.errf("missing %q", a.name(field))
	}
	if len(raw) == 0 {
		return nil, a.errf("%q is empty", a.name(field))
	}
	ids := make([]string, 0, len(raw))
	for _, s := range raw {
		id, err := b.part(a, field, s)
		if err != nil {
			return nil, err
		}
		if slices.Contains(ids, id) {
			return nil, a.errf("%s is listed twice in %q", id, a.name(field))
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parentField reads an optional parent field (default root).
func (b *batch) parentField(a *args, field string) (string, error) {
	s, ok, err := a.str(field)
	if err != nil || !ok {
		return "", err
	}
	return b.group(a, field, s)
}

// indexField reads an optional child index (-1 = append).
func indexField(a *args) (int, error) {
	n, ok, err := a.integer("index", 0, 1<<30)
	if err != nil {
		return 0, err
	}
	if !ok {
		return -1, nil
	}
	return n, nil
}

// itoa formats an int.
func itoa(n int) string { return FormatNum(float64(n)) }
