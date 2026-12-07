// Package core is the "operation desk" of the resident process: it holds
// the open models, and every edit from Claude (MCP) or a human (WebSocket)
// goes through a Document here. A Document checks the lock, validates and
// applies the operations atomically, records undo history and an operation
// log, and notifies subscribers (the WebSocket clients) of the result.
//
// Concurrency: a Manager guards its map of documents with its own mutex;
// each Document has one state mutex. Committed models are never modified
// in place (every change builds a new model, and texture images are
// copy-on-write), so a model obtained from Document.Model may be read
// without holding any lock. Events are queued while the state mutex is
// held and delivered, in order, after it is released.
package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nanaios/tsumiki/internal/bbmodel"
	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/ops"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// ActorKind tells Claude and humans apart.
type ActorKind string

const (
	Claude ActorKind = "claude"
	Human  ActorKind = "human"
)

// Actor is who performs an action. For Claude, ID is the MCP connection key
// (one per Claude Code session); for a human, ID is the editor client ID
// (one per browser tab). All human clients count as the same lock holder.
type Actor struct {
	Kind ActorKind
	ID   string
}

// Holder values of LockState.
const (
	HolderFree   = "free"
	HolderClaude = "claude"
	HolderHuman  = "human"
)

// LockState is the public state of a model's lock.
type LockState struct {
	Holder string `json:"holder"` // HolderFree, HolderClaude or HolderHuman
	// Owner is the Claude connection key when Holder is HolderClaude. It is
	// not sent to the browser (the server layer clears it).
	Owner string `json:"owner,omitempty"`
	// Label says what the holder is doing (Claude's last edit/texture label
	// or lock_acquire label). Shown in the editor's lock band.
	Label string `json:"label"`
	// ExpiresAt is when the lock is released if the holder stays idle.
	ExpiresAt time.Time `json:"-"`
	// ExpiresIn is the number of seconds left (computed when the state is
	// read; 0 when free).
	ExpiresIn float64 `json:"expires_in"`
	// Requested is true while a Claude lock_request is pending (the human
	// holds the lock and Claude asked for it). RequestNote is its message.
	Requested   bool   `json:"requested"`
	RequestNote string `json:"request_note"`
}

// HistoryState describes the undo stack.
type HistoryState struct {
	CanUndo   bool   `json:"can_undo"`
	CanRedo   bool   `json:"can_redo"`
	UndoLabel string `json:"undo_label"`
	RedoLabel string `json:"redo_label"`
}

// TexPatch is a rectangle of new texture pixels.
type TexPatch struct {
	Texture string
	X, Y    int
	W, H    int
	RGBA    []byte // W*H*4 bytes, non-premultiplied, row-major
}

// TexFull is a whole texture image (after create, resize, undo of those).
type TexFull struct {
	Texture string
	W, H    int
	PNG     []byte
}

// Event types.
const (
	EventUpdate    = "update"    // the model changed (edit, texture, undo, redo)
	EventLock      = "lock"      // the lock state changed (including requests)
	EventSaved     = "saved"     // the saved flag changed
	EventSelection = "selection" // the human selection changed
	EventRender    = "render"    // Claude rendered the model (nothing changed)
	EventClosed    = "closed"    // the document was unloaded (or the process stops)
)

// RenderView is the camera of an image Claude rendered (EventRender). The
// editor turns its 3D view the same way ("Follow Claude").
type RenderView struct {
	// View is the view name ("iso", "front", ..., "sheet"), "" for explicit
	// angles.
	View string
	// Yaw and Pitch are the camera angles in degrees, as the render tool
	// counts them (the sheet: its first view's, iso).
	Yaw, Pitch float64
}

// Event is delivered to subscribers after each change of a Document.
//
// An Event is shared by all subscribers: its slices, Doc and pixel data
// must be treated as read-only.
type Event struct {
	Type    string
	Rev     int
	Actor   Actor      // who caused it (EventUpdate)
	Label   string     // the operation label (EventUpdate)
	Touched []string   // part IDs changed or added (EventUpdate), for highlighting
	Doc     *model.Doc // structure after the change (EventUpdate)
	Patches []TexPatch // pixel changes (EventUpdate)
	Full    []TexFull  // replaced textures (EventUpdate)
	History HistoryState
	Lock    LockState // EventLock (and current state on other events)
	Saved   bool      // EventSaved, EventUpdate
	// Selection is the human selection (EventSelection).
	Selection []string
	// Render is the camera of Claude's render (EventRender).
	Render RenderView
}

// Snapshot is the full state sent to an editor when it connects.
type Snapshot struct {
	Rev       int
	Doc       *model.Doc
	Textures  map[string][]byte // texture ID -> PNG
	Lock      LockState
	History   HistoryState
	Saved     bool
	Selection []string
}

// ModelInfo is one entry of the model list.
type ModelInfo struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    model.Kind `json:"kind"`
	Loaded  bool       `json:"loaded"`
	Viewers int        `json:"viewers"`
	Lock    string     `json:"lock"` // holder, "free" when not loaded
	Saved   bool       `json:"saved"`
}

// CreateOptions are the options of Manager.Create.
type CreateOptions struct {
	Name        string // display name ("" = last segment of the ID)
	TextureSize [2]int // UV space; zero = default for the kind
}

// EditResult is returned by Document.Edit.
type EditResult struct {
	Rev     int
	Lines   []string
	Touched []string
	Deleted []string
	Aliases map[string]string
}

// PaintResult is returned by Document.Paint.
type PaintResult struct {
	Rev      int // unchanged when the ops were read-only
	Lines    []string
	Output   []string
	Aliases  map[string]string
	Mutated  bool
	Changed  int // total changed pixels
	Replaced []string
}

// LogEntry is one entry of a document's operation log.
type LogEntry struct {
	Rev     int
	Time    time.Time
	Actor   Actor
	Label   string
	Summary string // one line
}

// Info is the data behind the MCP "model info" summary.
type Info struct {
	ID         string
	Name       string
	Kind       model.Kind
	UVMode     model.UVMode
	TexW, TexH int
	Groups     int
	Cubes      int
	Textures   []model.DocTexture
	Lock       LockState
	// LockMine is true when the asking actor holds the lock.
	LockMine  bool
	Selection []string // human selection with names, e.g. "c3 torso"
	Saved     bool
	Rev       int
	Recent    []LogEntry // the last few operations, newest last
}

// listRefreshInterval is how often Tick re-reads the model list from disk
// while someone subscribes to it, so that models added or removed outside
// Tsumiki (for example by Blockbench) show up.
const listRefreshInterval = 5 * time.Second

// Manager owns the open documents of one workspace.
type Manager struct {
	ws  *workspace.Workspace
	log *slog.Logger

	clock atomic.Pointer[func() time.Time]
	// lastAct is the time of the last document access, in Unix nanoseconds.
	lastAct atomic.Int64

	mu      sync.Mutex
	docs    map[string]*Document
	loading map[string]*loadCall
	closed  bool

	// Background goroutines (the ticker and list notifications).
	bgMu     sync.Mutex
	bgClosed bool
	bg       sync.WaitGroup
	stop     chan struct{}
	stopOnce sync.Once

	listMu      sync.Mutex
	listSubs    map[int]func([]ModelInfo)
	listNext    int
	listDirty   bool
	listRunning bool
	lastList    []ModelInfo
	lastRefresh time.Time

	cacheMu sync.Mutex
	cache   map[string]diskEntry
}

// loadCall is a load or create of a model in progress. Other callers of Get
// for the same ID wait for done.
type loadCall struct {
	done chan struct{}
	err  error
	// retry tells waiting callers to look again instead of failing with err
	// (a create that did not happen leaves the file on disk to be loaded).
	retry bool
}

// NewManager returns a manager for the workspace. Call Start to run the
// timers (lock expiry and unloading) and Close when done.
func NewManager(ws *workspace.Workspace, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	m := &Manager{
		ws:       ws,
		log:      log,
		docs:     map[string]*Document{},
		loading:  map[string]*loadCall{},
		stop:     make(chan struct{}),
		listSubs: map[int]func([]ModelInfo){},
		cache:    map[string]diskEntry{},
	}
	now := time.Now
	m.clock.Store(&now)
	m.lastAct.Store(time.Now().UnixNano())
	return m
}

// Workspace returns the workspace.
func (m *Manager) Workspace() *workspace.Workspace { return m.ws }

// now returns the current time of the manager's clock.
func (m *Manager) now() time.Time { return (*m.clock.Load())() }

// Start runs the background ticker (once per second it calls Tick) until ctx
// is done or the manager is closed. It returns at once.
func (m *Manager) Start(ctx context.Context) {
	if !m.goBackground() {
		return
	}
	go func() {
		defer m.bg.Done()
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stop:
				return
			case <-t.C:
				m.Tick(m.now())
			}
		}
	}()
}

// goBackground registers a background goroutine; false after Close.
func (m *Manager) goBackground() bool {
	m.bgMu.Lock()
	defer m.bgMu.Unlock()
	if m.bgClosed {
		return false
	}
	m.bg.Add(1)
	return true
}

// Tick expires locks (sending EventLock) and saves and unloads documents
// nobody has looked at for UnloadMinutes (no viewers and no access). It is
// exported so tests can drive time.
func (m *Manager) Tick(now time.Time) {
	docs := m.loaded()
	for _, d := range docs {
		d.expireLock(now)
	}
	m.unloadIdle(now, docs)

	m.listMu.Lock()
	refresh := len(m.listSubs) > 0 && now.Sub(m.lastRefresh) >= listRefreshInterval
	if refresh {
		m.lastRefresh = now
	}
	m.listMu.Unlock()
	if refresh {
		m.notifyList()
	}
}

// loaded returns the loaded documents sorted by ID.
func (m *Manager) loaded() []*Document {
	m.mu.Lock()
	docs := make([]*Document, 0, len(m.docs))
	for _, d := range m.docs {
		docs = append(docs, d)
	}
	m.mu.Unlock()
	slices.SortFunc(docs, func(a, b *Document) int { return strings.Compare(a.id, b.id) })
	return docs
}

// unloadIdle saves and unloads the documents that have been idle for the
// configured time. A document is saved first and only removed when it is
// still idle and saved afterwards, so a Get that comes in meanwhile either
// keeps it loaded or loads the saved file.
func (m *Manager) unloadIdle(now time.Time, docs []*Document) {
	minutes := m.ws.Config.UnloadMinutes
	if minutes <= 0 {
		return
	}
	after := time.Duration(minutes) * time.Minute
	for _, d := range docs {
		if d.idle(now, after) && !d.Saved() {
			if err := d.save(); err != nil {
				m.log.Error("saving an idle model failed; it stays loaded", "model", d.id, "error", err)
			}
		}
	}
	var gone []*Document
	m.mu.Lock()
	for _, d := range docs {
		if m.docs[d.id] == d && d.closeIfIdle(now, after) {
			delete(m.docs, d.id)
			gone = append(gone, d)
		}
	}
	m.mu.Unlock()
	for _, d := range gone {
		m.log.Info("model unloaded after being idle", "model", d.id)
		d.flush()
	}
	if len(gone) > 0 {
		m.notifyList()
	}
}

// SetClock replaces the time source (tests). The last activity time starts
// over at the new clock's current time.
func (m *Manager) SetClock(now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	m.clock.Store(&now)
	m.lastAct.Store(now().UnixNano())
}

// List returns all models on disk plus their loaded state, sorted by ID.
func (m *Manager) List() ([]ModelInfo, error) {
	ids, err := m.ws.ListModels()
	if err != nil {
		return nil, wrapErr(err, "listing models")
	}
	byID := make(map[string]ModelInfo, len(ids))
	for _, id := range ids {
		byID[id] = m.diskInfo(id)
	}
	for _, d := range m.loaded() {
		byID[d.id] = d.listInfo()
	}
	out := make([]ModelInfo, 0, len(byID))
	for _, info := range byID {
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// SubscribeList calls fn (with the new list) whenever the model list or a
// list-visible state changes (created, loaded, unloaded, lock holder,
// viewers, saved). fn must not block. It returns a cancel function.
func (m *Manager) SubscribeList(fn func([]ModelInfo)) (cancel func()) {
	m.listMu.Lock()
	id := m.listNext
	m.listNext++
	m.listSubs[id] = fn
	// The newcomer has not seen lastList: never suppress the next change.
	m.lastList = nil
	m.listMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.listMu.Lock()
			delete(m.listSubs, id)
			m.listMu.Unlock()
		})
	}
}

// notifyList schedules a list notification. Notifications are coalesced and
// sent from a background goroutine, only when the list differs from the
// last one sent.
func (m *Manager) notifyList() {
	m.listMu.Lock()
	if len(m.listSubs) == 0 {
		m.listMu.Unlock()
		return
	}
	m.listDirty = true
	if m.listRunning {
		m.listMu.Unlock()
		return
	}
	if !m.goBackground() {
		m.listMu.Unlock()
		return
	}
	m.listRunning = true
	m.listMu.Unlock()
	go m.runListNotifier()
}

func (m *Manager) runListNotifier() {
	defer m.bg.Done()
	for {
		m.listMu.Lock()
		if !m.listDirty || len(m.listSubs) == 0 {
			m.listRunning = false
			m.listMu.Unlock()
			return
		}
		m.listDirty = false
		m.listMu.Unlock()

		list, err := m.List()
		if err != nil {
			m.log.Warn("listing models failed", "error", err)
			continue
		}

		m.listMu.Lock()
		if m.lastList != nil && slices.Equal(list, m.lastList) {
			m.listMu.Unlock()
			continue
		}
		m.lastList = list
		ids := make([]int, 0, len(m.listSubs))
		for id := range m.listSubs {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		subs := make([]func([]ModelInfo), len(ids))
		for i, id := range ids {
			subs[i] = m.listSubs[id]
		}
		m.listMu.Unlock()
		for _, fn := range subs {
			fn(slices.Clone(list))
		}
	}
}

// Get returns the document of a model, loading it from disk if needed. It
// fails with NOT_FOUND when the file does not exist and with INVALID_OP for
// a bad ID.
func (m *Manager) Get(id string) (*Document, error) {
	if err := model.ValidModelID(id); err != nil {
		return nil, err
	}
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, errClosed()
		}
		if d := m.lookup(id); d != nil {
			d.markAccess(m.now())
			m.mu.Unlock()
			return d, nil
		}
		if c := m.loading[id]; c != nil {
			m.mu.Unlock()
			<-c.done
			if c.err != nil && !c.retry {
				return nil, c.err
			}
			continue
		}
		c := &loadCall{done: make(chan struct{})}
		m.loading[id] = c
		m.mu.Unlock()

		d, err := m.load(id)

		m.mu.Lock()
		delete(m.loading, id)
		if err == nil && m.closed {
			err = errClosed()
		}
		if err == nil {
			m.docs[id] = d
		}
		c.err = err
		close(c.done)
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		m.log.Info("model loaded", "model", id)
		m.notifyList()
		return d, nil
	}
}

// lookup finds a loaded document. On systems whose file names ignore case
// (Windows, macOS) "Entity/Wolf" names the same file as "entity/wolf", so
// the loaded document is found by a case-insensitive comparison too.
// m.mu must be held.
func (m *Manager) lookup(id string) *Document {
	if d := m.docs[id]; d != nil {
		return d
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		for other, d := range m.docs {
			if strings.EqualFold(other, id) {
				return d
			}
		}
	}
	return nil
}

// load reads a model from disk.
func (m *Manager) load(id string) (*Document, error) {
	file, err := m.ws.ModelPath(id)
	if err != nil {
		return nil, err
	}
	side, err := m.ws.SidePath(id)
	if err != nil {
		return nil, err
	}
	mdl, warnings, err := bbmodel.Load(bbmodel.LoadOptions{
		ID:          id,
		File:        file,
		SideFile:    side,
		Paths:       m.ws,
		TexturePath: m.texturePath,
	})
	if err != nil {
		if model.CodeOf(err) == model.CodeNotFound {
			return nil, model.Errf(model.CodeNotFound, "model %s does not exist (%v)", id, messageOf(err))
		}
		return nil, wrapErr(err, "loading model "+id)
	}
	for _, w := range warnings {
		m.log.Warn("model loaded with a warning", "model", id, "warning", w)
	}
	return newDocument(m, mdl, warnings), nil
}

// texturePath is the default workspace-relative path of a new texture.
func (m *Manager) texturePath(mdl *model.Model, name string) string {
	return m.ws.TexturePath(mdl.Kind, name)
}

// Create makes a new empty model, saves it immediately and returns its
// document. It fails with ALREADY_EXISTS when the file exists.
//
// kind "" takes the kind from the ID's first segment ("entity/...",
// "block/...", "item/..."), else block. The display name defaults to the
// last segment of the ID.
func (m *Manager) Create(id string, kind model.Kind, opt CreateOptions) (*Document, error) {
	if err := model.ValidModelID(id); err != nil {
		return nil, err
	}
	if kind == "" {
		if k, ok := model.KindFromID(id); ok {
			kind = k
		} else {
			kind = model.KindBlock
		}
	}
	if !kind.Valid() {
		return nil, model.Errf(model.CodeInvalidOp, "unknown model kind %q (use entity, block or item)", kind)
	}
	name := opt.Name
	if name == "" {
		name = id[strings.LastIndex(id, "/")+1:]
	}
	if w, h := opt.TextureSize[0], opt.TextureSize[1]; w != 0 || h != 0 {
		if w < 1 || h < 1 || w > ops.MaxTextureSize || h > ops.MaxTextureSize {
			return nil, model.Errf(model.CodeInvalidOp, "texture size %dx%d is out of range (1..%d)", w, h, ops.MaxTextureSize)
		}
	}
	file, err := m.ws.ModelPath(id)
	if err != nil {
		return nil, err
	}
	side, err := m.ws.SidePath(id)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	switch {
	case m.closed:
		m.mu.Unlock()
		return nil, errClosed()
	case m.lookup(id) != nil, m.loading[id] != nil:
		m.mu.Unlock()
		return nil, alreadyExists(id)
	}
	c := &loadCall{done: make(chan struct{})}
	m.loading[id] = c
	m.mu.Unlock()

	d, err := m.create(id, kind, name, opt.TextureSize, file, side)

	m.mu.Lock()
	delete(m.loading, id)
	if err == nil && m.closed {
		err = errClosed()
	}
	if err == nil {
		m.docs[id] = d
	} else {
		c.retry = true // Get loads whatever is on disk
	}
	c.err = err
	close(c.done)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	m.log.Info("model created", "model", id, "kind", kind)
	m.notifyList()
	return d, nil
}

// create writes the file of a new model and returns its document.
func (m *Manager) create(id string, kind model.Kind, name string, size [2]int, file, side string) (*Document, error) {
	if _, err := os.Stat(file); err == nil {
		return nil, alreadyExists(id)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, wrapErr(err, "checking "+id)
	}
	mdl := model.New(id, name, kind)
	if size[0] > 0 && size[1] > 0 {
		mdl.TexW, mdl.TexH = size[0], size[1]
	}
	if err := bbmodel.Save(mdl, bbmodel.SaveOptions{File: file, SideFile: side, Paths: m.ws, WriteTextures: true}); err != nil {
		return nil, wrapErr(err, "saving new model "+id)
	}
	return newDocument(m, mdl, nil), nil
}

func alreadyExists(id string) error {
	return model.Errf(model.CodeAlreadyExists, "model %s already exists; select it instead", id)
}

func errClosed() error {
	return model.Errf(model.CodeInternal, "Tsumiki is shutting down")
}

// SaveAll saves every loaded document that has unsaved changes.
func (m *Manager) SaveAll() error {
	var errs []error
	for _, d := range m.loaded() {
		if d.Saved() {
			continue
		}
		if err := d.save(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Close saves all documents, sends EventClosed to their subscribers and
// stops the timers.
func (m *Manager) Close() error {
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	docs := make([]*Document, 0, len(m.docs))
	for _, d := range m.docs {
		docs = append(docs, d)
	}
	m.docs = map[string]*Document{}
	m.mu.Unlock()
	slices.SortFunc(docs, func(a, b *Document) int { return strings.Compare(a.id, b.id) })

	var errs []error
	for _, d := range docs {
		if err := d.close(); err != nil {
			m.log.Error("saving a model on shutdown failed", "model", d.id, "error", err)
			errs = append(errs, err)
		}
	}

	m.bgMu.Lock()
	m.bgClosed = true
	m.bgMu.Unlock()
	m.bg.Wait()
	return errors.Join(errs...)
}

// LastActivity returns when any document was last accessed or edited, and
// the total number of viewers (for the idle shutdown).
func (m *Manager) LastActivity() (time.Time, int) {
	viewers := 0
	for _, d := range m.loaded() {
		viewers += d.Viewers()
	}
	return time.Unix(0, m.lastAct.Load()), viewers
}

// recordActivity notes an access at t.
func (m *Manager) recordActivity(t time.Time) {
	n := t.UnixNano()
	for {
		old := m.lastAct.Load()
		if n <= old || m.lastAct.CompareAndSwap(old, n) {
			return
		}
	}
}

// diskEntry caches what the list shows for a model that is not loaded.
type diskEntry struct {
	modTime time.Time
	size    int64
	sideMod time.Time
	name    string
	kind    model.Kind
}

// diskInfo returns the list entry of a model that is not loaded: its name
// and kind read from the file (cached by modification time).
func (m *Manager) diskInfo(id string) ModelInfo {
	info := ModelInfo{ID: id, Name: id[strings.LastIndex(id, "/")+1:], Kind: model.KindBlock, Lock: HolderFree, Saved: true}
	file, err := m.ws.ModelPath(id)
	if err != nil {
		return info
	}
	fi, err := os.Stat(file)
	if err != nil {
		return info
	}
	side, _ := m.ws.SidePath(id)
	var sideMod time.Time
	if side != "" {
		if si, err := os.Stat(side); err == nil {
			sideMod = si.ModTime()
		}
	}

	m.cacheMu.Lock()
	e, ok := m.cache[id]
	m.cacheMu.Unlock()
	if !ok || !e.modTime.Equal(fi.ModTime()) || e.size != fi.Size() || !e.sideMod.Equal(sideMod) {
		e = diskEntry{modTime: fi.ModTime(), size: fi.Size(), sideMod: sideMod}
		e.name, e.kind = readListFields(id, file, side)
		m.cacheMu.Lock()
		m.cache[id] = e
		m.cacheMu.Unlock()
	}
	if e.name != "" {
		info.Name = e.name
	}
	info.Kind = e.kind
	return info
}

// readListFields reads a model's name and kind without loading it: the kind
// comes from the side file, else the Modded Entity format, else the ID
// prefix (block/... or item/...), else block — like package bbmodel.
func readListFields(id, file, side string) (string, model.Kind) {
	var top struct {
		Name string `json:"name"`
		Meta struct {
			ModelFormat string `json:"model_format"`
		} `json:"meta"`
	}
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &top)
	}
	if side != "" {
		if s, err := bbmodel.ReadSide(side); err == nil && s.Kind.Valid() {
			return top.Name, s.Kind
		}
	}
	if top.Meta.ModelFormat == "modded_entity" {
		return top.Name, model.KindEntity
	}
	if k, ok := model.KindFromID(id); ok && (k == model.KindBlock || k == model.KindItem) {
		return top.Name, k
	}
	return top.Name, model.KindBlock
}

// wrapErr returns err as a *model.Error with context: the code of a
// *model.Error in its chain, else INTERNAL.
func wrapErr(err error, context string) error {
	var e *model.Error
	if errors.As(err, &e) {
		return &model.Error{Code: e.Code, Message: context + ": " + e.Message, OpIndex: e.OpIndex}
	}
	return model.Errf(model.CodeInternal, "%s: %v", context, err)
}

// messageOf returns the message of a *model.Error (without its code), or
// err.Error().
func messageOf(err error) string {
	var e *model.Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}
