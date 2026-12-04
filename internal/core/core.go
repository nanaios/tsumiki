// Package core is the "operation desk" of the resident process: it holds
// the open models, and every edit from Claude (MCP) or a human (WebSocket)
// goes through a Document here. A Document checks the lock, validates and
// applies the operations atomically, records undo history and an operation
// log, and notifies subscribers (the WebSocket clients) of the result.
//
// STUB: the signatures below are the contract; the bodies are to be written.
package core

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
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
	EventClosed    = "closed"    // the document was unloaded (or the process stops)
)

// Event is delivered to subscribers after each change of a Document.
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

// Manager owns the open documents of one workspace.
type Manager struct{}

// NewManager returns a manager for the workspace. Call Start to run the
// timers (lock expiry and unloading) and Close when done.
func NewManager(ws *workspace.Workspace, log *slog.Logger) *Manager {
	panic("not implemented")
}

// Workspace returns the workspace.
func (m *Manager) Workspace() *workspace.Workspace { panic("not implemented") }

// Start runs the background ticker (once per second it calls Tick) until ctx
// is done.
func (m *Manager) Start(ctx context.Context) { panic("not implemented") }

// Tick expires locks (sending EventLock) and saves and unloads documents
// nobody has looked at for UnloadMinutes (no viewers and no access). It is
// exported so tests can drive time.
func (m *Manager) Tick(now time.Time) { panic("not implemented") }

// SetClock replaces the time source (tests).
func (m *Manager) SetClock(now func() time.Time) { panic("not implemented") }

// List returns all models on disk plus their loaded state, sorted by ID.
func (m *Manager) List() ([]ModelInfo, error) { panic("not implemented") }

// SubscribeList calls fn (with the new list) whenever the model list or a
// list-visible state changes (created, loaded, unloaded, lock holder,
// viewers, saved). fn must not block. It returns a cancel function.
func (m *Manager) SubscribeList(fn func([]ModelInfo)) (cancel func()) { panic("not implemented") }

// Get returns the document of a model, loading it from disk if needed. It
// fails with NOT_FOUND when the file does not exist and with INVALID_OP for
// a bad ID.
func (m *Manager) Get(id string) (*Document, error) { panic("not implemented") }

// Create makes a new empty model, saves it immediately and returns its
// document. It fails with ALREADY_EXISTS when the file exists.
func (m *Manager) Create(id string, kind model.Kind, opt CreateOptions) (*Document, error) {
	panic("not implemented")
}

// SaveAll saves every loaded document that has unsaved changes.
func (m *Manager) SaveAll() error { panic("not implemented") }

// Close saves all documents, sends EventClosed to their subscribers and
// stops the timers.
func (m *Manager) Close() error { panic("not implemented") }

// LastActivity returns when any document was last accessed or edited, and
// the total number of viewers (for the idle shutdown).
func (m *Manager) LastActivity() (time.Time, int) { panic("not implemented") }

// Document is one open model.
type Document struct{}

// ID returns the model ID.
func (d *Document) ID() string { panic("not implemented") }

// Read runs fn with the document's state lock held. fn must only read m and
// must not keep references to it after returning.
func (d *Document) Read(fn func(m *model.Model)) { panic("not implemented") }

// Rev returns the current revision (incremented by every change).
func (d *Document) Rev() int { panic("not implemented") }

// Info returns the summary for the MCP model tool, from the point of view
// of actor a.
func (d *Document) Info(a Actor) Info { panic("not implemented") }

// Snapshot returns the full state for an editor that connects.
func (d *Document) Snapshot() Snapshot { panic("not implemented") }

// Edit applies edit operations (see package ops) as actor a. It checks the
// lock first: Claude acquires a free lock automatically (with label as the
// lock label) and extends its own lock; a human acquires a free lock and
// extends the human lock. Errors: LOCK_LOST (once, for a Claude connection
// whose lock was taken by the human; the message summarizes the changes
// made since), LOCKED_BY_HUMAN, LOCKED_BY_OTHER_CLAUDE, LOCKED_BY_CLAUDE
// (human while Claude holds), and the ops errors. One successful call is
// one undo step and one EventUpdate.
func (d *Document) Edit(a Actor, ops []json.RawMessage, label string) (*EditResult, error) {
	panic("not implemented")
}

// Paint applies texture operations (see package paint) as actor a, with
// the same lock rules as Edit. Read-only batches (only read_region) need no
// lock, create no history entry and send no event.
func (d *Document) Paint(a Actor, texture string, ops []json.RawMessage, label string) (*PaintResult, error) {
	panic("not implemented")
}

// Undo reverts the last change (whoever made it). It needs the lock like an
// edit. NOTHING_TO_UNDO when the stack is empty.
func (d *Document) Undo(a Actor) error { panic("not implemented") }

// Redo re-applies the last undone change. NOTHING_TO_REDO when none.
func (d *Document) Redo(a Actor) error { panic("not implemented") }

// Save writes the model to disk (bbmodel, PNG textures, side file) and
// sends EventSaved.
func (d *Document) Save() error { panic("not implemented") }

// ExportJSON writes the Minecraft JSON files of a block or item model
// (see package export) into the workspace and returns the workspace-relative
// paths written and the auxiliary files skipped because they already exist.
// Entity models fail with NOT_IMPLEMENTED (Java export is a later phase).
func (d *Document) ExportJSON() (written, skipped []string, err error) { panic("not implemented") }

// SavedPaths returns the workspace-relative paths of the .bbmodel and the
// texture PNGs, for reporting after a save.
func (d *Document) SavedPaths() []string { panic("not implemented") }

// Saved reports whether there are no unsaved changes.
func (d *Document) Saved() bool { panic("not implemented") }

// Lock returns the current lock state.
func (d *Document) Lock() LockState { panic("not implemented") }

// Acquire takes the lock explicitly (Claude's lock_acquire, or a human who
// starts dragging). It extends the lock if a already holds it.
func (d *Document) Acquire(a Actor, label string) (LockState, error) { panic("not implemented") }

// Release gives the lock up if a holds it (Claude's lock_release, or the
// human's "Give to Claude" button). Releasing a lock you do not hold is not
// an error; the state is returned unchanged.
func (d *Document) Release(a Actor) (LockState, error) { panic("not implemented") }

// Request records Claude's request for the lock while the human holds it
// (shown in the editor). When the lock is free it does nothing and returns
// the state (Claude should use Acquire); when Claude already holds it, same.
func (d *Document) Request(a Actor, note string) (LockState, error) { panic("not implemented") }

// ForceTake gives the lock to the human even if Claude holds it (after the
// confirmation dialog). The Claude connection that lost it gets LOCK_LOST
// with a summary of the changes on its next call.
func (d *Document) ForceTake(a Actor) (LockState, error) { panic("not implemented") }

// ClaimLockLost returns, once, the pending LOCK_LOST notice of a Claude
// connection for this document (summary of the changes since the lock was
// taken). The MCP layer calls it at the start of every tool call on the
// model.
func (d *Document) ClaimLockLost(a Actor) (summary string, ok bool) { panic("not implemented") }

// Touch records activity: it extends the actor's lock if it holds it and
// marks the document as recently accessed.
func (d *Document) Touch(a Actor) { panic("not implemented") }

// SetSelection stores the human selection (sent by the editor) and sends
// EventSelection. Unknown IDs are dropped.
func (d *Document) SetSelection(a Actor, ids []string) { panic("not implemented") }

// Selection returns the last human selection.
func (d *Document) Selection() []string { panic("not implemented") }

// Log returns the operation log entries with Rev > since, oldest first.
func (d *Document) Log(since int) []LogEntry { panic("not implemented") }

// Subscribe registers fn for this document's events. Events are delivered
// in order, synchronously, after the state lock is released; fn must not
// block and must not call back into the Document (copy and enqueue). It
// returns a cancel function.
func (d *Document) Subscribe(fn func(Event)) (cancel func()) { panic("not implemented") }

// AddViewer counts an editor tab looking at the document (it is not
// unloaded while viewed). Call the returned function when the tab leaves.
func (d *Document) AddViewer() (release func()) { panic("not implemented") }
