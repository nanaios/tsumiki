package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/workspace"
)

// TestMain points TSUMIKI_HOME at a temporary folder as a safety net (core
// never touches the user registry, but nothing in the tests may touch the
// real home folder).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tsumiki-core-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("TSUMIKI_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// Actors used by the tests.
var (
	claudeA = Actor{Kind: Claude, ID: "conn-a"}
	claudeB = Actor{Kind: Claude, ID: "conn-b"}
	human1  = Actor{Kind: Human, ID: "tab-1"}
	human2  = Actor{Kind: Human, ID: "tab-2"}
)

// fakeClock is a manually advanced clock.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// testEnv is a temporary workspace with a manager on a fake clock.
type testEnv struct {
	t    *testing.T
	root string
	ws   *workspace.Workspace
	mgr  *Manager
	clk  *fakeClock
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("TSUMIKI_HOME", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, workspace.DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ws.Config.ModID = "testmod"
	e := &testEnv{t: t, root: root, ws: ws, clk: &fakeClock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}}
	e.mgr = e.newManager()
	return e
}

// newManager returns another manager for the same workspace (for reload
// tests), closed at the end of the test.
func (e *testEnv) newManager() *Manager {
	m := NewManager(e.ws, nil)
	m.SetClock(e.clk.Now)
	e.t.Cleanup(func() {
		if err := m.Close(); err != nil {
			e.t.Errorf("Close: %v", err)
		}
	})
	return m
}

// create makes a model and fails the test on error.
func (e *testEnv) create(id string) *Document {
	e.t.Helper()
	d, err := e.mgr.Create(id, "", CreateOptions{})
	if err != nil {
		e.t.Fatalf("Create(%s): %v", id, err)
	}
	return d
}

// file returns the absolute path of a workspace-relative path.
func (e *testEnv) file(rel string) string {
	return filepath.Join(e.root, filepath.FromSlash(rel))
}

// raw turns JSON object strings into an ops array.
func raw(list ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(list))
	for i, s := range list {
		out[i] = json.RawMessage(s)
	}
	return out
}

// mustEdit runs Edit and fails the test on error.
func mustEdit(t *testing.T, d *Document, a Actor, label string, ops ...string) *EditResult {
	t.Helper()
	r, err := d.Edit(a, raw(ops...), label)
	if err != nil {
		t.Fatalf("Edit(%v): %v", ops, err)
	}
	return r
}

// mustPaint runs Paint and fails the test on error.
func mustPaint(t *testing.T, d *Document, a Actor, tex, label string, ops ...string) *PaintResult {
	t.Helper()
	r, err := d.Paint(a, tex, raw(ops...), label)
	if err != nil {
		t.Fatalf("Paint(%v): %v", ops, err)
	}
	return r
}

// wantCode checks the code of a *model.Error.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *model.Error
	if !errors.As(err, &e) {
		t.Fatalf("error = %v, want a *model.Error with code %s", err, code)
	}
	if e.Code != code {
		t.Fatalf("error code = %s (%v), want %s", e.Code, err, code)
	}
}

// pixels returns a copy of a texture's pixels ("" when it does not exist).
func pixels(d *Document, tex string) []byte {
	var out []byte
	d.Read(func(m *model.Model) {
		if t := m.Texture(tex); t != nil && t.Image != nil {
			out = append([]byte(nil), t.Image.Pix...)
		}
	})
	return out
}

// docJSON returns the document as JSON (for comparing states).
func docJSON(t *testing.T, d *Document) string {
	t.Helper()
	var data []byte
	d.Read(func(m *model.Model) {
		var err error
		data, err = json.Marshal(m.Doc())
		if err != nil {
			t.Fatal(err)
		}
	})
	return string(data)
}

// recorder collects events.
type recorder struct {
	mu  sync.Mutex
	evs []Event
}

func (r *recorder) add(e Event) {
	r.mu.Lock()
	r.evs = append(r.evs, e)
	r.mu.Unlock()
}

// take returns the events received so far and forgets them.
func (r *recorder) take() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.evs
	r.evs = nil
	return out
}

func subscribe(t *testing.T, d *Document) *recorder {
	r := &recorder{}
	cancel := d.Subscribe(r.add)
	t.Cleanup(cancel)
	return r
}

// typesOf lists event types.
func typesOf(evs []Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Type
	}
	return out
}

// only returns the events of one type.
func only(evs []Event, typ string) []Event {
	var out []Event
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// Common ops.
const (
	opBody  = `{"op":"add_group","name":"body","origin":[0,12,0],"as":"$body"}`
	opTorso = `{"op":"add_cube","name":"torso","parent":"$body","from":[-4,8,-2],"size":[8,8,4]}`
	opTex   = `{"op":"create","name":"wolf"}`
)
