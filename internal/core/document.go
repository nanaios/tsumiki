package core

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/ops"
	"github.com/nanaios/tsumiki/internal/paint"
)

// maxLog is the number of operation log entries a document keeps.
const maxLog = 500

// recentCount is the number of log entries in Info.Recent.
const recentCount = 5

// Document is one open model.
type Document struct {
	mgr *Manager
	id  string
	// gen tells this load of the model apart from earlier and later ones
	// (revisions start again at 0 when a model is loaded again).
	gen string

	mu sync.Mutex // the state lock; guards everything below
	// m is the current model. It is never modified in place: every change
	// replaces it with a new model (texture images are copy-on-write).
	m *model.Model
	// snap is m without texture images, shared with the history.
	snap      *model.Model
	rev       int
	savedRev  int
	lock      lockData
	hist      history
	oplog     []LogEntry
	selection []string
	// lost maps a Claude connection key whose lock the human took to the
	// revision at that moment (see ClaimLockLost).
	lost     map[string]int
	viewers  int
	access   time.Time
	closed   bool
	warnings []string
	listed   listState // the list-visible state last reported to the manager
	pending  []queued  // events waiting for delivery, in order
	subs     []*subscriber

	deliverMu sync.Mutex // serializes event delivery
	saveMu    sync.Mutex // serializes saves and exports
}

// listState is what the model list shows of a loaded document.
type listState struct {
	name    string
	holder  string
	viewers int
	saved   bool
}

func newDocument(mgr *Manager, m *model.Model, warnings []string) *Document {
	now := mgr.now()
	d := &Document{
		mgr:      mgr,
		id:       m.ID,
		gen:      rand.Text()[:10],
		m:        m,
		snap:     stripImages(m),
		lock:     lockData{holder: HolderFree},
		lost:     map[string]int{},
		access:   now,
		warnings: slices.Clone(warnings),
	}
	d.listed = d.listStateLocked()
	mgr.recordActivity(now)
	return d
}

// ID returns the model ID.
func (d *Document) ID() string { return d.id }

// Read runs fn with the document's state lock held. fn must only read m and
// must not keep references to it after returning.
func (d *Document) Read(fn func(m *model.Model)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn(d.m)
}

// Model returns the current model. The document never modifies a model it
// has handed out (each change replaces the model, and texture images are
// copy-on-write), so the result may be read without a lock, for example to
// render it; it must not be modified.
func (d *Document) Model() *model.Model {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.m
}

// LoadWarnings returns the warnings reported when the model was loaded
// (missing texture files, unsupported elements, ...).
func (d *Document) LoadWarnings() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.warnings)
}

// Generation tells this load of the model apart from the others: the
// revisions start again at 0 when a model is closed and loaded again, so a
// revision alone does not name a state. Generation and Rev together do.
func (d *Document) Generation() string { return d.gen }

// Rev returns the current revision (incremented by every change).
func (d *Document) Rev() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rev
}

// Saved reports whether there are no unsaved changes.
func (d *Document) Saved() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.savedLocked()
}

func (d *Document) savedLocked() bool { return d.rev == d.savedRev }

// Viewers returns the number of editor tabs looking at the document.
func (d *Document) Viewers() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.viewers
}

// Info returns the summary for the MCP model tool, from the point of view
// of actor a.
func (d *Document) Info(a Actor) Info {
	d.mu.Lock()
	now := d.mgr.now()
	d.expireLocked(now)
	m := d.m
	info := Info{
		ID:        d.id,
		Name:      m.Name,
		Kind:      m.Kind,
		UVMode:    m.UVMode,
		TexW:      m.TexW,
		TexH:      m.TexH,
		Groups:    len(m.Groups),
		Cubes:     len(m.Cubes),
		Textures:  m.Doc().Textures,
		Lock:      d.lockStateLocked(now),
		LockMine:  d.holdsLocked(a),
		Selection: []string{},
		Saved:     d.savedLocked(),
		Rev:       d.rev,
		Recent:    slices.Clone(d.oplog[max(0, len(d.oplog)-recentCount):]),
	}
	for _, id := range d.selectionLocked() {
		info.Selection = append(info.Selection, id+" "+partName(m, id))
	}
	d.mu.Unlock()
	d.after()
	return info
}

// partName returns the name of a group or cube.
func partName(m *model.Model, id string) string {
	if g := m.Groups[id]; g != nil {
		return g.Name
	}
	if c := m.Cubes[id]; c != nil {
		return c.Name
	}
	return ""
}

// Snapshot returns the full state for an editor that connects.
func (d *Document) Snapshot() Snapshot {
	d.mu.Lock()
	s, m := d.snapshotLocked()
	d.mu.Unlock()
	d.after()
	return finishSnapshot(s, m)
}

// SubscribeSnapshot registers fn like Subscribe and returns the state at
// the same moment: fn receives exactly the events of the changes made after
// the snapshot, so an editor can send the snapshot first and then the
// events without gaps or duplicates.
func (d *Document) SubscribeSnapshot(fn func(Event)) (Snapshot, func()) {
	d.mu.Lock()
	s, m := d.snapshotLocked()
	cancel := d.subscribeLocked(fn)
	d.mu.Unlock()
	d.after()
	return finishSnapshot(s, m), cancel
}

// snapshotLocked fills the cheap fields of a snapshot; finishSnapshot
// encodes the document and the textures without the lock.
func (d *Document) snapshotLocked() (Snapshot, *model.Model) {
	now := d.mgr.now()
	d.expireLocked(now)
	return Snapshot{
		Rev:       d.rev,
		Lock:      d.lockStateLocked(now),
		History:   d.hist.state(),
		Saved:     d.savedLocked(),
		Selection: d.selectionLocked(),
	}, d.m
}

func finishSnapshot(s Snapshot, m *model.Model) Snapshot {
	s.Doc = m.Doc()
	s.Textures = make(map[string][]byte, len(m.Textures))
	for _, t := range m.Textures {
		if t.Image == nil {
			continue
		}
		if data, err := encodePNG(t.Image); err == nil {
			s.Textures[t.ID] = data
		}
	}
	return s
}

// Edit applies edit operations (see package ops) as actor a. It checks the
// lock first: Claude acquires a free lock automatically (with label as the
// lock label) and extends its own lock; a human acquires a free lock and
// extends the human lock. Errors: LOCK_LOST (once, for a Claude connection
// whose lock was taken by the human; the message summarizes the changes
// made since), LOCKED_BY_HUMAN, LOCKED_BY_OTHER_CLAUDE, LOCKED_BY_CLAUDE
// (human while Claude holds), and the ops errors. One successful call is
// one undo step and one EventUpdate.
//
// A batch that changes nothing (no result lines) creates no revision, no
// history entry and no event.
func (d *Document) Edit(a Actor, ops []json.RawMessage, label string) (*EditResult, error) {
	d.mu.Lock()
	res, err := d.editLocked(a, ops, label)
	d.mu.Unlock()
	d.after()
	return res, err
}

func (d *Document) editLocked(a Actor, list []json.RawMessage, label string) (*EditResult, error) {
	if err := d.usableLocked(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, model.Errf(model.CodeInvalidOp, "no operations: ops must list at least one edit operation")
	}
	now := d.mgr.now()
	d.expireLocked(now)
	d.markAccessLocked(now)
	if err := d.claimLocked(a, label, func() string { return opsLabel(list, "edit") }, now); err != nil {
		return nil, err
	}
	res, err := ops.Apply(d.m, list)
	if err != nil {
		return nil, err
	}
	out := &EditResult{
		Rev:     d.rev,
		Lines:   res.Lines,
		Touched: res.Touched,
		Deleted: res.Deleted,
		Aliases: res.Aliases,
	}
	if len(res.Lines) == 0 {
		return out, nil // nothing changed
	}
	if label == "" {
		label = opsLabel(list, "edit")
	}
	changes := diffTextures(d.m, res.Model, nil)
	d.commitLocked(commit{
		actor:   a,
		label:   label,
		summary: linesSummary(res.Lines),
		next:    res.Model,
		changes: changes,
		touched: res.Touched,
		deleted: res.Deleted,
	}, now)
	out.Rev = d.rev
	return out, nil
}

// Paint applies texture operations (see package paint) as actor a, with
// the same lock rules as Edit. Read-only batches (only read_region) need no
// lock, create no history entry and send no event.
//
// texture is the default texture of the ops ("" = the model's first).
func (d *Document) Paint(a Actor, texture string, ops []json.RawMessage, label string) (*PaintResult, error) {
	d.mu.Lock()
	res, err := d.paintLocked(a, texture, ops, label)
	d.mu.Unlock()
	d.after()
	return res, err
}

func (d *Document) paintLocked(a Actor, texture string, list []json.RawMessage, label string) (*PaintResult, error) {
	if err := d.usableLocked(); err != nil {
		return nil, err
	}
	now := d.mgr.now()
	d.expireLocked(now)
	d.markAccessLocked(now)
	if !paint.ReadOnly(list) {
		if err := d.claimLocked(a, label, func() string { return opsLabel(list, "texture") }, now); err != nil {
			return nil, err
		}
	}
	ws := d.mgr.ws
	res, err := paint.Apply(d.m, texture, list, paint.Env{TexturePath: d.mgr.texturePath, Exists: ws.Exists})
	if err != nil {
		return nil, err
	}
	out := &PaintResult{
		Rev:      d.rev,
		Lines:    res.Lines,
		Output:   res.Output,
		Aliases:  res.Aliases,
		Mutated:  res.Mutated,
		Replaced: res.Replaced,
	}
	for _, c := range res.Changed {
		out.Changed += c.Pixels
	}
	if !res.Mutated {
		return out, nil
	}
	rects := make(map[string]image.Rectangle, len(res.Changed))
	for _, c := range res.Changed {
		rects[c.Texture] = c.Rect
	}
	changes := diffTextures(d.m, res.Model, rects)
	if len(changes) == 0 && sameTextureMeta(d.m, res.Model) && d.m.TexW == res.Model.TexW && d.m.TexH == res.Model.TexH {
		return out, nil // nothing changed (e.g. painted the same color)
	}
	if label == "" {
		label = opsLabel(list, "texture")
	}
	d.commitLocked(commit{
		actor:   a,
		label:   label,
		summary: paintSummary(out),
		next:    res.Model,
		changes: changes,
		touched: res.Touched,
	}, now)
	out.Rev = d.rev
	return out, nil
}

// sameTextureMeta reports whether two models have the same textures (IDs,
// names, paths, palettes) in the same order and the same face textures.
func sameTextureMeta(a, b *model.Model) bool {
	if len(a.Textures) != len(b.Textures) {
		return false
	}
	for i, t := range a.Textures {
		u := b.Textures[i]
		if t.ID != u.ID || t.Name != u.Name || t.Path != u.Path || !slices.Equal(t.Palette, u.Palette) {
			return false
		}
	}
	for id, c := range a.Cubes {
		o := b.Cubes[id]
		if o == nil {
			return false
		}
		for dir, f := range c.Faces {
			if g := o.Faces[dir]; g == nil || g.Texture != f.Texture {
				return false
			}
		}
	}
	return len(a.Cubes) == len(b.Cubes)
}

// Undo reverts the last change (whoever made it). It needs the lock like an
// edit. NOTHING_TO_UNDO when the stack is empty.
func (d *Document) Undo(a Actor) error {
	d.mu.Lock()
	err := d.stepLocked(a, true)
	d.mu.Unlock()
	d.after()
	return err
}

// Redo re-applies the last undone change. NOTHING_TO_REDO when none.
func (d *Document) Redo(a Actor) error {
	d.mu.Lock()
	err := d.stepLocked(a, false)
	d.mu.Unlock()
	d.after()
	return err
}

// stepLocked undoes (undo true) or redoes the top history entry.
func (d *Document) stepLocked(a Actor, undo bool) error {
	if err := d.usableLocked(); err != nil {
		return err
	}
	now := d.mgr.now()
	d.expireLocked(now)
	d.markAccessLocked(now)
	verb := "redo"
	if undo {
		verb = "undo"
	}
	e := d.hist.peek(undo)
	if e == nil {
		if undo {
			return model.Errf(model.CodeNothingToUndo, "nothing to undo")
		}
		return model.Errf(model.CodeNothingToRedo, "nothing to redo")
	}
	if err := d.claimLocked(a, "", func() string { return verb }, now); err != nil {
		return err
	}
	d.hist.move(undo)
	target := e.after
	if undo {
		target = e.before
	}
	next, patches, fulls := restore(target, d.m, e.changes, undo)
	touched := []string{}
	for _, id := range append(slices.Clone(e.touched), e.deleted...) {
		if next.Exists(id) && !slices.Contains(touched, id) {
			touched = append(touched, id)
		}
	}
	model.SortIDs(touched)

	d.m = next
	d.snap = target
	d.rev++
	title := "Undo"
	if !undo {
		title = "Redo"
	}
	label := title + ": " + e.label
	d.appendLogLocked(LogEntry{Rev: d.rev, Time: now, Actor: a, Label: label, Summary: fmt.Sprintf("%s of rev %d", verb, e.rev)})
	d.queueLocked(Event{Type: EventUpdate, Actor: a, Label: label, Touched: touched, Patches: patches}, now, next, fulls)
	return nil
}

// commit is a change to record and publish.
type commit struct {
	actor   Actor
	label   string
	summary string
	next    *model.Model
	changes []texChange
	touched []string
	deleted []string
}

// commitLocked makes c.next the current model: history entry, revision, op
// log and EventUpdate.
func (d *Document) commitLocked(c commit, now time.Time) {
	after := stripImages(c.next)
	e := &histEntry{
		label:   c.label,
		before:  d.snap,
		after:   after,
		changes: c.changes,
		touched: slices.Clone(c.touched),
		deleted: slices.Clone(c.deleted),
	}
	d.m = c.next
	d.snap = after
	d.rev++
	e.rev = d.rev
	e.size = changesSize(c.changes)
	d.hist.push(e)
	d.appendLogLocked(LogEntry{Rev: d.rev, Time: now, Actor: c.actor, Label: c.label, Summary: c.summary})

	var patches []TexPatch
	var fulls []fullImage
	for _, ch := range c.changes {
		switch {
		case ch.rect:
			patches = append(patches, ch.patch(false))
		case ch.after != nil:
			fulls = append(fulls, fullImage{id: ch.id, img: ch.after})
		}
	}
	touched := c.touched
	if touched == nil {
		touched = []string{}
	}
	d.queueLocked(Event{Type: EventUpdate, Actor: c.actor, Label: c.label, Touched: touched, Patches: patches}, now, c.next, fulls)
}

// appendLogLocked adds an op log entry, keeping the last maxLog.
func (d *Document) appendLogLocked(e LogEntry) {
	d.oplog = append(d.oplog, e)
	if n := len(d.oplog) - maxLog; n > 0 {
		d.oplog = slices.Delete(d.oplog, 0, n)
	}
}

// Log returns the operation log entries with Rev > since, oldest first.
func (d *Document) Log(since int) []LogEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []LogEntry{}
	for _, e := range d.oplog {
		if e.Rev > since {
			out = append(out, e)
		}
	}
	return out
}

// SetSelection stores the human selection (sent by the editor) and sends
// EventSelection. Unknown IDs are dropped.
func (d *Document) SetSelection(a Actor, ids []string) {
	d.mu.Lock()
	now := d.mgr.now()
	d.markAccessLocked(now)
	sel := []string{}
	for _, id := range ids {
		if d.m.Exists(id) && !slices.Contains(sel, id) {
			sel = append(sel, id)
		}
	}
	d.selection = sel
	d.queueLocked(Event{Type: EventSelection, Actor: a, Selection: slices.Clone(sel)}, now, nil, nil)
	d.mu.Unlock()
	d.after()
}

// Rendered tells the editors that a rendered the model with the camera v
// (EventRender). It changes nothing.
func (d *Document) Rendered(a Actor, v RenderView) {
	d.mu.Lock()
	d.queueLocked(Event{Type: EventRender, Actor: a, Render: v}, d.mgr.now(), nil, nil)
	d.mu.Unlock()
	d.after()
}

// Selection returns the last human selection.
func (d *Document) Selection() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.selectionLocked()
}

// selectionLocked returns the selection without parts deleted since.
func (d *Document) selectionLocked() []string {
	out := []string{}
	for _, id := range d.selection {
		if d.m.Exists(id) {
			out = append(out, id)
		}
	}
	return out
}

// AddViewer counts an editor tab looking at the document (it is not
// unloaded while viewed). Call the returned function when the tab leaves.
func (d *Document) AddViewer() (release func()) {
	d.mu.Lock()
	d.viewers++
	d.markAccessLocked(d.mgr.now())
	d.mu.Unlock()
	d.after()
	var once sync.Once
	return func() {
		once.Do(func() {
			d.mu.Lock()
			d.viewers--
			d.markAccessLocked(d.mgr.now())
			d.mu.Unlock()
			d.after()
		})
	}
}

// markAccess records an access (Manager.Get).
func (d *Document) markAccess(now time.Time) {
	d.mu.Lock()
	d.markAccessLocked(now)
	d.mu.Unlock()
}

func (d *Document) markAccessLocked(now time.Time) {
	if now.After(d.access) {
		d.access = now
	}
	d.mgr.recordActivity(now)
}

// idle reports whether the document may be unloaded: nobody views it, the
// lock is free and nobody accessed it for the given time.
func (d *Document) idle(now time.Time, after time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.idleLocked(now, after)
}

// Manager.Tick expires the locks before it looks for idle documents.
func (d *Document) idleLocked(now time.Time, after time.Duration) bool {
	return !d.closed && d.viewers == 0 && d.lock.holder == HolderFree && now.Sub(d.access) >= after
}

// closeIfIdle marks an idle, saved document closed and queues EventClosed.
// The manager calls it with its own mutex held, so no Get can return the
// document in between.
func (d *Document) closeIfIdle(now time.Time, after time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.idleLocked(now, after) || !d.savedLocked() {
		return false
	}
	d.closed = true
	d.queueLocked(Event{Type: EventClosed}, now, nil, nil)
	return true
}

// close saves the document if needed, marks it closed and sends EventClosed
// (Manager.Close).
func (d *Document) close() error {
	var err error
	if !d.Saved() {
		err = d.save()
	}
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		d.queueLocked(Event{Type: EventClosed}, d.mgr.now(), nil, nil)
	}
	d.mu.Unlock()
	d.flush()
	return err
}

// usableLocked fails for a document that was unloaded.
func (d *Document) usableLocked() error {
	if d.closed {
		return model.Errf(model.CodeInternal, "model %s was closed; open it again", d.id)
	}
	return nil
}

// listInfo returns the list entry of a loaded document.
func (d *Document) listInfo() ModelInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	return ModelInfo{
		ID:      d.id,
		Name:    d.m.Name,
		Kind:    d.m.Kind,
		Loaded:  true,
		Viewers: d.viewers,
		Lock:    d.lock.holder,
		Saved:   d.savedLocked(),
	}
}

func (d *Document) listStateLocked() listState {
	return listState{name: d.m.Name, holder: d.lock.holder, viewers: d.viewers, saved: d.savedLocked()}
}

// after runs after every state change, without the state lock: it delivers
// the queued events and tells the manager when the list-visible state
// changed.
func (d *Document) after() {
	d.mu.Lock()
	s := d.listStateLocked()
	changed := s != d.listed
	d.listed = s
	d.mu.Unlock()
	d.flush()
	if changed {
		d.mgr.notifyList()
	}
}

// opsLabel generates a label from the op names of a batch, e.g.
// "add_cube ×2, set" (fallback when no op name can be read).
func opsLabel(list []json.RawMessage, fallback string) string {
	type count struct {
		op string
		n  int
	}
	var counts []count
	for _, raw := range list {
		var o struct {
			Op string `json:"op"`
		}
		if json.Unmarshal(raw, &o) != nil || o.Op == "" {
			continue
		}
		i := slices.IndexFunc(counts, func(c count) bool { return c.op == o.Op })
		if i < 0 {
			counts = append(counts, count{op: o.Op, n: 1})
		} else {
			counts[i].n++
		}
	}
	if len(counts) == 0 {
		return fallback
	}
	parts := make([]string, 0, 3)
	for i, c := range counts {
		if i == 3 {
			parts = append(parts, "…")
			break
		}
		if c.n > 1 {
			parts = append(parts, fmt.Sprintf("%s ×%d", clip(c.op, 32), c.n))
		} else {
			parts = append(parts, clip(c.op, 32))
		}
	}
	return strings.Join(parts, ", ")
}

// linesSummary condenses result lines for the op log: the first line and
// how many more there are.
func linesSummary(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	s := clip(lines[0], 160)
	if len(lines) > 1 {
		s += fmt.Sprintf(" (+%d more)", len(lines)-1)
	}
	return s
}

// paintSummary condenses a texture change for the op log: "5 px" plus
// created/resized textures.
func paintSummary(r *PaintResult) string {
	var parts []string
	if r.Changed > 0 {
		parts = append(parts, fmt.Sprintf("%d px", r.Changed))
	}
	if len(r.Replaced) > 0 {
		parts = append(parts, "replaced "+strings.Join(r.Replaced, " "))
	}
	if len(parts) == 0 {
		return linesSummary(r.Lines)
	}
	return strings.Join(parts, ", ")
}

// clip shortens s to at most n runes, ending with "…" when cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
