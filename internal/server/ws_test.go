package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/nanaios/tsumiki/internal/core"
	"github.com/nanaios/tsumiki/internal/model"
)

// wsClient is a test WebSocket client.
type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
}

// msg is a decoded server message.
type msg map[string]any

func (m msg) str(k string) string {
	s, _ := m[k].(string)
	return s
}

func (m msg) num(k string) int {
	f, _ := m[k].(float64)
	return int(f)
}

func (m msg) obj(k string) msg {
	o, _ := m[k].(map[string]any)
	return msg(o)
}

func (e *env) dial(t *testing.T) *wsClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, fmt.Sprintf("ws://127.0.0.1:%d/ws", e.port), &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {e.base}}})
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(64 << 20)
	t.Cleanup(func() { conn.CloseNow() })
	return &wsClient{t: t, conn: conn}
}

func (c *wsClient) send(v any) {
	c.t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
		c.t.Fatal(err)
	}
}

// next reads the next message.
func (c *wsClient) next() msg {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.conn.Read(ctx)
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	var m msg
	if err := json.Unmarshal(data, &m); err != nil {
		c.t.Fatal(err)
	}
	return m
}

// until reads messages until one of type typ arrives and returns it.
func (c *wsClient) until(typ string) msg {
	c.t.Helper()
	for i := 0; i < 100; i++ {
		if m := c.next(); m.str("t") == typ {
			return m
		}
	}
	c.t.Fatalf("no %s message", typ)
	return nil
}

// ack waits for the ack of request id.
func (c *wsClient) ack(id int) msg {
	c.t.Helper()
	for i := 0; i < 100; i++ {
		m := c.next()
		if m.str("t") == "ack" && m.num("id") == id {
			return m
		}
	}
	c.t.Fatalf("no ack %d", id)
	return nil
}

// ackWith waits for the ack of request id and returns it with the messages
// that came before it (the server sends a request's events before its ack).
func (c *wsClient) ackWith(id int) (msg, []msg) {
	c.t.Helper()
	var before []msg
	for i := 0; i < 100; i++ {
		m := c.next()
		if m.str("t") == "ack" && m.num("id") == id {
			return m, before
		}
		before = append(before, m)
	}
	c.t.Fatalf("no ack %d", id)
	return nil, nil
}

// find returns the first message of a type in list (nil when there is none).
func find(list []msg, typ string) msg {
	for _, m := range list {
		if m.str("t") == typ {
			return m
		}
	}
	return nil
}

// afterUpdate returns the message right after the first update in list.
func afterUpdate(t *testing.T, list []msg) msg {
	t.Helper()
	for i, m := range list {
		if m.str("t") == "update" && i+1 < len(list) {
			return list[i+1]
		}
	}
	t.Fatalf("no message after an update in %v", list)
	return nil
}

// afterUpdate reads up to the next update and returns the message after it.
func (c *wsClient) afterUpdate() msg {
	c.t.Helper()
	c.until("update")
	return c.next()
}

// hello binds the client to a model and returns the snapshot.
func (c *wsClient) hello(model, client string) msg {
	c.t.Helper()
	c.send(map[string]any{"t": "hello", "model": model, "client": client})
	return c.until("snapshot")
}

func TestWebSocketHelloAndErrors(t *testing.T) {
	e := newEnv(t, envOptions{})
	d, err := e.mgr.Create("entity/wolf", "", core.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Paint(core.Actor{Kind: core.Human, ID: "x"}, "", []json.RawMessage{json.RawMessage(`{"op":"create","name":"wolf","fill":"#ff0000"}`)}, ""); err != nil {
		t.Fatal(err)
	}
	d.Release(core.Actor{Kind: core.Human, ID: "x"})

	c := e.dial(t)
	snap := c.hello("entity/wolf", "tab-1")
	if snap.num("rev") != 1 || snap.str("you") != "tab-1" || snap.obj("doc").str("id") != "entity/wolf" {
		t.Fatalf("snapshot = %v", snap)
	}
	cfg := snap.obj("config")
	if cfg.num("claude_lock_seconds") != 60 || cfg.num("human_lock_seconds") != 60 || cfg.str("modid") != "testmod" {
		t.Fatalf("config = %v", cfg)
	}
	png, err := base64.StdEncoding.DecodeString(snap.obj("textures").str("t1"))
	if err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("texture = %v", err)
	}
	if l := snap.obj("lock"); l.str("holder") != "free" || l["owner"] != nil {
		t.Fatalf("lock = %v", l)
	}
	if d.Viewers() != 1 {
		t.Fatalf("viewers = %d", d.Viewers())
	}

	c.send(map[string]any{"t": "hello", "model": "entity/nope", "client": "tab-1"})
	if m := c.until("error"); m.str("code") != model.CodeNotFound {
		t.Fatalf("unknown model: %v", m)
	}
	if d.Viewers() != 0 {
		t.Fatalf("viewers after rebinding = %d", d.Viewers())
	}
	c.send(map[string]any{"t": "op", "id": 1, "kind": "edit", "ops": []any{}, "label": ""})
	if a := c.ack(1); a["ok"] != false || a.obj("error").str("code") != model.CodeNoModelSelected {
		t.Fatalf("op without a model: %v", a)
	}
	c.send(map[string]any{"t": "fly"})
	if m := c.until("error"); m.str("code") != model.CodeInvalidOp {
		t.Fatalf("unknown message: %v", m)
	}
	if err := c.conn.Write(context.Background(), websocket.MessageText, []byte("{")); err != nil {
		t.Fatal(err)
	}
	if m := c.until("error"); m.str("code") != model.CodeInvalidOp {
		t.Fatalf("bad JSON: %v", m)
	}
}

func TestWebSocketEditsReachEveryEditor(t *testing.T) {
	e := newEnv(t, envOptions{})
	if _, err := e.mgr.Create("entity/wolf", "", core.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	a, b := e.dial(t), e.dial(t)
	a.hello("entity/wolf", "tab-a")
	b.hello("entity/wolf", "tab-b")

	a.send(map[string]any{"t": "op", "id": 1, "kind": "edit", "label": "Add the body", "ops": []any{
		map[string]any{"op": "add_group", "name": "body", "as": "$body"},
		map[string]any{"op": "add_cube", "name": "torso", "parent": "$body", "from": []any{-4, 0, -2}, "size": []any{8, 8, 4}},
	}})
	ack, before := a.ackWith(1)
	if ack["ok"] != true || ack.num("rev") != 1 || ack.obj("result").obj("aliases").str("$body") != "g1" {
		t.Fatalf("ack = %v", ack)
	}
	for _, up := range []msg{find(before, "update"), b.until("update")} {
		if up.num("rev") != 1 || up.str("actor") != "human" || up.str("by") != "tab-a" || up.str("label") != "Add the body" || up["saved"] != false {
			t.Fatalf("update = %v", up)
		}
		if cubes := up.obj("doc").obj("cubes"); cubes["c1"] == nil {
			t.Fatalf("update doc = %v", up.obj("doc"))
		}
		if h := up.obj("history"); h["can_undo"] != true || h.str("undo_label") != "Add the body" {
			t.Fatalf("history = %v", h)
		}
	}

	// A texture: tex_full after create, tex patches after drawing.
	a.send(map[string]any{"t": "op", "id": 2, "kind": "texture", "texture": "", "label": "Texture", "ops": []any{map[string]any{"op": "create", "name": "wolf"}}})
	_, before = a.ackWith(2)
	for _, full := range []msg{afterUpdate(t, before), b.afterUpdate()} {
		if full.str("t") != "tex_full" || full.num("rev") != 2 || full.str("texture") != "t1" || full.str("png") == "" {
			t.Fatalf("tex_full = %v", full)
		}
	}
	a.send(map[string]any{"t": "op", "id": 3, "kind": "texture", "texture": "t1", "label": "Dot", "ops": []any{map[string]any{"op": "pixels", "points": []any{[]any{2, 3, "#0000ff"}}}}})
	_, before = a.ackWith(3)
	for _, tex := range []msg{afterUpdate(t, before), b.afterUpdate()} {
		rgba, _ := base64.StdEncoding.DecodeString(tex.str("rgba"))
		if tex.str("t") != "tex" || tex.num("x") != 2 || tex.num("y") != 3 || tex.num("w") != 1 || tex.num("h") != 1 || string(rgba) != "\x00\x00\xff\xff" {
			t.Fatalf("tex = %v", tex)
		}
	}

	// Selection, undo and redo, save.
	a.send(map[string]any{"t": "select", "ids": []any{"c1", "nope"}})
	if s := b.until("selection"); !slices.Equal(anyStrings(s["ids"]), []string{"c1"}) {
		t.Fatalf("selection = %v", s)
	}

	// Claude's render: every editor gets its camera angles.
	d, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	d.Rendered(core.Actor{Kind: core.Claude, ID: "conn-1"}, core.RenderView{Yaw: 22.5, Pitch: -10})
	for _, r := range []msg{a.until("render"), b.until("render")} {
		if len(r) != 4 || r.str("view") != "" || r["yaw"] != 22.5 || r["pitch"] != -10.0 {
			t.Fatalf("render = %v", r)
		}
	}
	b.send(map[string]any{"t": "undo", "id": 4})
	if ack, before := b.ackWith(4); ack["ok"] != true || ack.num("rev") != 4 || find(before, "tex") == nil {
		t.Fatalf("undo ack = %v", ack)
	}
	if tex := a.until("tex"); tex.num("rev") != 4 {
		t.Fatalf("undo tex = %v", tex)
	}
	b.send(map[string]any{"t": "redo", "id": 5})
	b.ack(5)
	b.send(map[string]any{"t": "save", "id": 6})
	if ack := b.ack(6); ack["ok"] != true {
		t.Fatalf("save ack = %v", ack)
	}
	if s := a.until("saved"); s["saved"] != true || s.num("rev") != 5 {
		t.Fatalf("saved = %v", s)
	}
	b.send(map[string]any{"t": "export", "id": 7})
	if ack := b.ack(7); ack["ok"] != false || ack.obj("error").str("code") != model.CodeNotImplemented {
		t.Fatalf("export of an entity: %v", ack)
	}
	b.send(map[string]any{"t": "resync"})
	if s := b.until("snapshot"); s.num("rev") != 5 || s["saved"] != true {
		t.Fatalf("resync = %v", s)
	}
}

func anyStrings(v any) []string {
	l, _ := v.([]any)
	out := make([]string, len(l))
	for i, x := range l {
		out[i], _ = x.(string)
	}
	return out
}

func TestWebSocketLocks(t *testing.T) {
	e := newEnv(t, envOptions{})
	d, err := e.mgr.Create("entity/wolf", "", core.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c := e.dial(t)
	c.hello("entity/wolf", "tab-1")

	// Claude edits through core: the editor gets the update and the lock, and is refused.
	claude := core.Actor{Kind: core.Claude, ID: "secret-connection-key"}
	if _, err := d.Edit(claude, []json.RawMessage{json.RawMessage(`{"op":"add_group","name":"body"}`)}, "Claude works"); err != nil {
		t.Fatal(err)
	}
	l := c.until("lock").obj("lock")
	if l.str("holder") != "claude" || l.str("label") != "Claude works" || l["owner"] != nil || l.num("expires_in") != 60 {
		t.Fatalf("lock = %v", l)
	}
	if up := c.until("update"); up.str("actor") != "claude" || up.str("by") != "" || !slices.Equal(anyStrings(up["touched"]), []string{"g1"}) {
		t.Fatalf("update = %v", up)
	}
	c.send(map[string]any{"t": "op", "id": 1, "kind": "edit", "label": "Mine", "ops": []any{map[string]any{"op": "add_group", "name": "x"}}})
	if a := c.ack(1); a["ok"] != false || a.obj("error").str("code") != model.CodeLockedByClaude {
		t.Fatalf("edit while Claude holds the lock: %v", a)
	}
	c.send(map[string]any{"t": "lock", "id": 2, "action": "acquire"})
	if a := c.ack(2); a["ok"] != false || a.obj("error").str("code") != model.CodeLockedByClaude {
		t.Fatalf("acquire: %v", a)
	}

	// Take the lock over, then give it back.
	c.send(map[string]any{"t": "lock", "id": 3, "action": "take"})
	a, before := c.ackWith(3)
	if a["ok"] != true {
		t.Fatalf("take: %v", a)
	}
	if l := findLast(before, "lock").obj("lock"); l.str("holder") != "human" {
		t.Fatalf("lock after take = %v", l)
	}
	if _, ok := d.ClaimLockLost(claude); !ok {
		t.Fatal("Claude was not told about the takeover")
	}
	c.send(map[string]any{"t": "touch"})
	c.send(map[string]any{"t": "lock", "id": 4, "action": "release"})
	_, before = c.ackWith(4)
	if l := findLast(before, "lock").obj("lock"); l.str("holder") != "free" {
		t.Fatalf("lock after release = %v", l)
	}
	c.send(map[string]any{"t": "lock", "id": 5, "action": "steal"})
	if a := c.ack(5); a.obj("error").str("code") != model.CodeInvalidOp {
		t.Fatalf("unknown lock action: %v", a)
	}
}

func TestWebSocketListAndCreate(t *testing.T) {
	e := newEnv(t, envOptions{})
	c := e.dial(t)
	c.send(map[string]any{"t": "list"})
	if m := c.until("models"); len(m["models"].([]any)) != 0 {
		t.Fatalf("models = %v", m)
	}
	c.send(map[string]any{"t": "create", "id": 1, "kind": "block", "name": "stone", "texture_size": []any{32, 32}})
	a, before := c.ackWith(1)
	if a["ok"] != true || a.obj("result").str("model") != "block/stone" {
		t.Fatalf("create: %v", a)
	}
	// The manager sends the new list from the background, so it may come
	// before or after the ack.
	oneModel := func(m msg) bool { return m.str("t") == "models" && len(m["models"].([]any)) == 1 }
	var list msg
	for _, m := range before {
		if oneModel(m) {
			list = m
		}
	}
	for list == nil {
		if m := c.until("models"); oneModel(m) {
			list = m
		}
	}
	info := msg(list["models"].([]any)[0].(map[string]any))
	if info.str("id") != "block/stone" || info.str("kind") != "block" || info["loaded"] != true {
		t.Fatalf("list entry = %v", info)
	}
	c.send(map[string]any{"t": "create", "id": 2, "kind": "block", "name": "stone"})
	if a := c.ack(2); a.obj("error").str("code") != model.CodeAlreadyExists {
		t.Fatalf("create again: %v", a)
	}
	c.send(map[string]any{"t": "create", "id": 3, "kind": "block", "name": "Bad Name"})
	if a := c.ack(3); a.obj("error").str("code") != model.CodeInvalidOp {
		t.Fatalf("bad name: %v", a)
	}

	// Export of a block model.
	d, err := e.mgr.Get("block/stone")
	if err != nil {
		t.Fatal(err)
	}
	human := core.Actor{Kind: core.Human, ID: "x"}
	if _, err := d.Paint(human, "", []json.RawMessage{json.RawMessage(`{"op":"create","name":"stone"}`)}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Edit(human, []json.RawMessage{json.RawMessage(`{"op":"add_cube","from":[0,0,0],"size":[16,16,16]}`)}, ""); err != nil {
		t.Fatal(err)
	}
	ed := e.dial(t)
	ed.hello("block/stone", "tab-2")
	ed.send(map[string]any{"t": "export", "id": 9})
	a = ed.ack(9)
	written := anyStrings(a.obj("result")["written"])
	if a["ok"] != true || len(written) != 4 || written[0] != "src/main/resources/assets/testmod/models/block/stone.json" {
		t.Fatalf("export: %v", a)
	}
}

func TestWebSocketClosedOnShutdown(t *testing.T) {
	e := newEnv(t, envOptions{})
	if _, err := e.mgr.Create("entity/wolf", "", core.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	c := e.dial(t)
	c.hello("entity/wolf", "tab-1")
	e.stop()
	select {
	case <-e.done:
		e.done <- nil
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.conn.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusGoingAway {
				t.Fatalf("closed with %v", err)
			}
			return
		}
	}
}

// findLast returns the last message of a type in list (nil when there is none).
func findLast(list []msg, typ string) msg {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].str("t") == typ {
			return list[i]
		}
	}
	return nil
}
