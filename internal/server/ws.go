package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/model"
)

// WebSocket limits.
const (
	// readLimit is the largest message accepted (texture ops can be large).
	readLimit = 64 << 20
	// sendQueue is the number of messages waiting for a slow client before
	// the server gives up and closes the connection (the editor reconnects
	// and gets a fresh snapshot).
	sendQueue = 256
	// writeTimeout bounds one message write.
	writeTimeout = 15 * time.Second
	// maxClientID is the longest client ID accepted from hello.
	maxClientID = 100
)

// ---- messages (web/src/lib/types.ts) -------------------------------------------

// inMsg is any client message; the fields used depend on T.
type inMsg struct {
	T           string            `json:"t"`
	ID          int64             `json:"id"`
	Model       string            `json:"model"`
	Client      string            `json:"client"`
	Kind        string            `json:"kind"`
	Ops         []json.RawMessage `json:"ops"`
	Label       string            `json:"label"`
	Texture     string            `json:"texture"`
	Action      string            `json:"action"`
	IDs         []string          `json:"ids"`
	Name        string            `json:"name"`
	TextureSize []int             `json:"texture_size"`
}

type editorConfig struct {
	ClaudeLockSeconds int    `json:"claude_lock_seconds"`
	HumanLockSeconds  int    `json:"human_lock_seconds"`
	ModID             string `json:"modid"`
}

type snapshotMsg struct {
	T         string            `json:"t"`
	Rev       int               `json:"rev"`
	Doc       *model.Doc        `json:"doc"`
	Textures  map[string]string `json:"textures"`
	Lock      core.LockState    `json:"lock"`
	History   core.HistoryState `json:"history"`
	Saved     bool              `json:"saved"`
	Selection []string          `json:"selection"`
	You       string            `json:"you"`
	Config    editorConfig      `json:"config"`
}

type updateMsg struct {
	T       string            `json:"t"`
	Rev     int               `json:"rev"`
	Actor   string            `json:"actor"`
	By      string            `json:"by"`
	Label   string            `json:"label"`
	Touched []string          `json:"touched"`
	Doc     *model.Doc        `json:"doc"`
	History core.HistoryState `json:"history"`
	Saved   bool              `json:"saved"`
}

type texMsg struct {
	T       string `json:"t"`
	Rev     int    `json:"rev"`
	Texture string `json:"texture"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	RGBA    string `json:"rgba"`
}

type texFullMsg struct {
	T       string `json:"t"`
	Rev     int    `json:"rev"`
	Texture string `json:"texture"`
	PNG     string `json:"png"`
}

type lockMsg struct {
	T    string         `json:"t"`
	Lock core.LockState `json:"lock"`
}

type savedMsg struct {
	T     string `json:"t"`
	Saved bool   `json:"saved"`
	Rev   int    `json:"rev"`
}

type selectionMsg struct {
	T   string   `json:"t"`
	IDs []string `json:"ids"`
}

type renderMsg struct {
	T     string  `json:"t"`
	View  string  `json:"view"`
	Yaw   float64 `json:"yaw"`
	Pitch float64 `json:"pitch"`
}

type errorInfo struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ackMsg struct {
	T      string     `json:"t"`
	ID     int64      `json:"id"`
	OK     bool       `json:"ok"`
	Rev    *int       `json:"rev,omitempty"`
	Error  *errorInfo `json:"error,omitempty"`
	Result any        `json:"result,omitempty"`
}

type modelsMsg struct {
	T      string           `json:"t"`
	Models []core.ModelInfo `json:"models"`
}

type errorMsg struct {
	T       string `json:"t"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type closedMsg struct {
	T string `json:"t"`
}

// publicLock is the lock as the browser sees it (without the Claude connection key).
func publicLock(l core.LockState) core.LockState {
	l.Owner = ""
	return l
}

// errorOf splits an error into code and message.
func errorOf(err error) *errorInfo {
	var e *model.Error
	if errors.As(err, &e) {
		msg := e.Message
		if e.OpIndex >= 0 {
			msg = "ops[" + strconv.Itoa(e.OpIndex) + "]: " + msg
		}
		return &errorInfo{Code: e.Code, Message: msg}
	}
	return &errorInfo{Code: model.CodeInternal, Message: err.Error()}
}

// ---- connections -----------------------------------------------------------------

// client is one WebSocket connection (an editor tab or the model list page).
type client struct {
	s    *Server
	name string // connection name for logs (fixed)
	conn *websocket.Conn
	out  chan []byte
	done chan struct{}
	once sync.Once

	// The fields below are used by the reader goroutine only.
	actor      core.Actor
	bound      *binding
	cancelList func()
}

// binding is a client's subscription to a document (after hello).
type binding struct {
	doc     *core.Document
	cancel  func()
	release func()
}

// serveWS accepts a WebSocket connection. The guard has checked the Host
// and required an allowed Origin, so the library's own origin check is off.
func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		s.log.Warn("WebSocket accept failed", "error", err)
		return
	}
	conn.SetReadLimit(readLimit)
	name := randomID()
	c := &client{
		s:     s,
		name:  name,
		conn:  conn,
		out:   make(chan []byte, sendQueue),
		done:  make(chan struct{}),
		actor: core.Actor{Kind: core.Human, ID: name},
	}
	if !s.addClient(c) {
		_ = conn.Close(websocket.StatusGoingAway, "Tsumiki is stopping")
		return
	}
	defer s.removeClient(c)
	go c.writeLoop()
	c.readLoop(r.Context())
	c.cleanup()
}

func (s *Server) addClient(c *client) bool {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if s.closing {
		return false
	}
	s.clients[c] = true
	s.clientsWG.Add(1)
	return true
}

func (s *Server) removeClient(c *client) {
	s.clientsMu.Lock()
	if s.clients[c] {
		delete(s.clients, c)
		s.clientsWG.Done()
	}
	s.clientsMu.Unlock()
}

func (s *Server) clientCount() int {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	return len(s.clients)
}

// closeClients closes every WebSocket connection and waits for their
// handlers to finish (graceful shutdown).
func (s *Server) closeClients() {
	s.clientsMu.Lock()
	s.closing = true
	list := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		list = append(list, c)
	}
	s.clientsMu.Unlock()
	for _, c := range list {
		c.close(websocket.StatusGoingAway, "Tsumiki is stopping")
	}
	waited := make(chan struct{})
	go func() {
		s.clientsWG.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(shutdownTimeout):
		s.log.Warn("WebSocket handlers did not finish in time")
	}
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ws-" + hex.EncodeToString(b[:])
}

// close ends the connection (once).
func (c *client) close(code websocket.StatusCode, reason string) {
	c.once.Do(func() {
		close(c.done)
		go func() { _ = c.conn.Close(code, reason) }()
	})
}

// send queues a message without blocking. A client that cannot keep up is
// disconnected (it reconnects and resyncs).
func (c *client) send(msg any) {
	data, err := json.Marshal(msg)
	if err != nil {
		c.s.log.Error("encoding a WebSocket message failed", "error", err)
		return
	}
	select {
	case <-c.done:
	case c.out <- data:
	default:
		c.s.log.Warn("WebSocket client too slow; closing it", "connection", c.name)
		c.close(websocket.StatusPolicyViolation, "send queue overflow")
	}
}

func (c *client) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case data := <-c.out:
			if data == nil { // the document was closed: end after the messages before
				c.close(websocket.StatusNormalClosure, "model closed")
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			err := c.conn.Write(ctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				c.close(websocket.StatusInternalError, "write failed")
				return
			}
		}
	}
}

func (c *client) readLoop(ctx context.Context) {
	for {
		typ, data, err := c.conn.Read(ctx)
		if err != nil {
			c.close(websocket.StatusNormalClosure, "")
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		var m inMsg
		if err := json.Unmarshal(data, &m); err != nil {
			c.send(errorMsg{T: "error", Code: model.CodeInvalidOp, Message: "invalid message: " + err.Error()})
			continue
		}
		c.handle(m)
	}
}

// cleanup drops the client's subscriptions when the connection ends.
func (c *client) cleanup() {
	c.unbind()
	if c.cancelList != nil {
		c.cancelList()
		c.cancelList = nil
	}
}

func (c *client) unbind() {
	if b := c.bound; b != nil {
		b.cancel()
		b.release()
		c.bound = nil
	}
}

// ---- requests --------------------------------------------------------------------

func (c *client) handle(m inMsg) {
	switch m.T {
	case "hello":
		c.hello(m)
	case "list":
		c.list()
	case "create":
		c.create(m)
	case "op", "undo", "redo", "lock", "save", "export":
		c.request(m)
	case "select":
		if b := c.bound; b != nil {
			b.doc.SetSelection(c.actor, m.IDs)
		}
	case "touch":
		if b := c.bound; b != nil {
			b.doc.Touch(c.actor)
		}
	case "resync":
		if b := c.bound; b != nil {
			c.send(c.snapshot(b.doc.Snapshot()))
		}
	default:
		c.send(errorMsg{T: "error", Code: model.CodeInvalidOp, Message: "unknown message type " + strings.TrimSpace(m.T)})
	}
}

// hello binds the connection to a model: a snapshot, then its events.
func (c *client) hello(m inMsg) {
	c.unbind()
	if id := strings.TrimSpace(m.Client); id != "" && len(id) <= maxClientID {
		c.actor = core.Actor{Kind: core.Human, ID: id}
	}
	doc, err := c.s.o.Manager.Get(strings.TrimSpace(m.Model))
	if err != nil {
		e := errorOf(err)
		c.send(errorMsg{T: "error", Code: e.Code, Message: e.Message})
		return
	}
	gate := &eventGate{c: c}
	snap, cancel := doc.SubscribeSnapshot(gate.event)
	release := doc.AddViewer()
	c.bound = &binding{doc: doc, cancel: cancel, release: release}
	gate.start(c.snapshot(snap))
}

// eventGate holds back the events that arrive while the snapshot is being
// sent, so the client gets the snapshot first and then every later event
// exactly once, in order.
type eventGate struct {
	c    *client
	mu   sync.Mutex
	open bool
	held []core.Event
}

func (g *eventGate) event(ev core.Event) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.open {
		g.held = append(g.held, ev)
		return
	}
	g.c.sendEvent(ev)
}

func (g *eventGate) start(first snapshotMsg) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.c.send(first)
	for _, ev := range g.held {
		g.c.sendEvent(ev)
	}
	g.held = nil
	g.open = true
}

func (c *client) snapshot(s core.Snapshot) snapshotMsg {
	tex := make(map[string]string, len(s.Textures))
	for id, png := range s.Textures {
		tex[id] = base64.StdEncoding.EncodeToString(png)
	}
	sel := s.Selection
	if sel == nil {
		sel = []string{}
	}
	cfg := c.s.o.Workspace.Config
	return snapshotMsg{
		T:         "snapshot",
		Rev:       s.Rev,
		Doc:       s.Doc,
		Textures:  tex,
		Lock:      publicLock(s.Lock),
		History:   s.History,
		Saved:     s.Saved,
		Selection: sel,
		You:       c.actor.ID,
		Config:    editorConfig{ClaudeLockSeconds: cfg.Lock.ClaudeSeconds, HumanLockSeconds: cfg.Lock.HumanSeconds, ModID: cfg.ModID},
	}
}

// sendEvent translates a document event into messages. It runs on the
// goroutine that changed the document and must not block.
func (c *client) sendEvent(ev core.Event) {
	switch ev.Type {
	case core.EventUpdate:
		by := ""
		if ev.Actor.Kind == core.Human {
			by = ev.Actor.ID
		}
		touched := ev.Touched
		if touched == nil {
			touched = []string{}
		}
		c.send(updateMsg{T: "update", Rev: ev.Rev, Actor: string(ev.Actor.Kind), By: by, Label: ev.Label, Touched: touched, Doc: ev.Doc, History: ev.History, Saved: ev.Saved})
		for _, p := range ev.Patches {
			c.send(texMsg{T: "tex", Rev: ev.Rev, Texture: p.Texture, X: p.X, Y: p.Y, W: p.W, H: p.H, RGBA: base64.StdEncoding.EncodeToString(p.RGBA)})
		}
		for _, f := range ev.Full {
			c.send(texFullMsg{T: "tex_full", Rev: ev.Rev, Texture: f.Texture, PNG: base64.StdEncoding.EncodeToString(f.PNG)})
		}
	case core.EventLock:
		c.send(lockMsg{T: "lock", Lock: publicLock(ev.Lock)})
	case core.EventSaved:
		c.send(savedMsg{T: "saved", Saved: ev.Saved, Rev: ev.Rev})
	case core.EventSelection:
		ids := ev.Selection
		if ids == nil {
			ids = []string{}
		}
		c.send(selectionMsg{T: "selection", IDs: ids})
	case core.EventRender:
		c.send(renderMsg{T: "render", View: ev.Render.View, Yaw: ev.Render.Yaw, Pitch: ev.Render.Pitch})
	case core.EventClosed:
		c.send(closedMsg{T: "closed"})
		select {
		case c.out <- nil: // close after the queued messages
		case <-c.done:
		default:
			c.close(websocket.StatusNormalClosure, "model closed")
		}
	}
}

// list sends the model list and keeps sending it when it changes.
func (c *client) list() {
	models, err := c.s.o.Manager.List()
	if err != nil {
		e := errorOf(err)
		c.send(errorMsg{T: "error", Code: e.Code, Message: e.Message})
		return
	}
	if models == nil {
		models = []core.ModelInfo{}
	}
	if c.cancelList == nil {
		c.cancelList = c.s.o.Manager.SubscribeList(func(l []core.ModelInfo) {
			c.send(modelsMsg{T: "models", Models: l})
		})
	}
	c.send(modelsMsg{T: "models", Models: models})
}

// create makes a new model from the list page.
func (c *client) create(m inMsg) {
	kind := model.Kind(strings.TrimSpace(m.Kind))
	name := strings.TrimSpace(m.Name)
	fail := func(err error) { c.send(ackMsg{T: "ack", ID: m.ID, OK: false, Error: errorOf(err)}) }
	if !kind.Valid() {
		fail(model.Errf(model.CodeInvalidOp, "unknown kind %q (entity, block or item)", m.Kind))
		return
	}
	if err := model.ValidResourceName(name); err != nil {
		fail(err)
		return
	}
	var size [2]int
	if len(m.TextureSize) == 2 {
		size = [2]int{m.TextureSize[0], m.TextureSize[1]}
	} else if len(m.TextureSize) != 0 {
		fail(model.Errf(model.CodeInvalidOp, "texture_size must be [width, height]"))
		return
	}
	doc, err := c.s.o.Manager.Create(string(kind)+"/"+name, kind, core.CreateOptions{TextureSize: size})
	if err != nil {
		fail(err)
		return
	}
	c.send(ackMsg{T: "ack", ID: m.ID, OK: true, Result: map[string]string{"model": doc.ID()}})
}

// request runs a request on the bound document and acks it.
func (c *client) request(m inMsg) {
	b := c.bound
	if b == nil {
		c.send(ackMsg{T: "ack", ID: m.ID, OK: false, Error: &errorInfo{Code: model.CodeNoModelSelected, Message: "say hello with a model first"}})
		return
	}
	d := b.doc
	var (
		result any
		err    error
	)
	switch m.T {
	case "op":
		switch m.Kind {
		case "edit":
			var r *core.EditResult
			if r, err = d.Edit(c.actor, m.Ops, m.Label); err == nil {
				result = map[string]any{"aliases": nonNil(r.Aliases)}
			}
		case "texture":
			var r *core.PaintResult
			if r, err = d.Paint(c.actor, m.Texture, m.Ops, m.Label); err == nil {
				result = map[string]any{"aliases": nonNil(r.Aliases)}
			}
		default:
			err = model.Errf(model.CodeInvalidOp, "unknown op kind %q (edit or texture)", m.Kind)
		}
	case "undo":
		err = d.Undo(c.actor)
	case "redo":
		err = d.Redo(c.actor)
	case "lock":
		switch m.Action {
		case "acquire":
			_, err = d.Acquire(c.actor, "")
		case "release":
			_, err = d.Release(c.actor)
		case "take":
			_, err = d.ForceTake(c.actor)
		default:
			err = model.Errf(model.CodeInvalidOp, "unknown lock action %q (acquire, release or take)", m.Action)
		}
	case "save":
		err = d.Save()
	case "export":
		var written, skipped []string
		if written, skipped, err = d.ExportJSON(); err == nil {
			result = map[string][]string{"written": nonNilList(written), "skipped": nonNilList(skipped)}
		}
	}
	if err != nil {
		c.send(ackMsg{T: "ack", ID: m.ID, OK: false, Error: errorOf(err)})
		return
	}
	rev := d.Rev()
	c.send(ackMsg{T: "ack", ID: m.ID, OK: true, Rev: &rev, Result: result})
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func nonNilList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
