package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nanaios/tsumiki/internal/bbmodel"
	"github.com/nanaios/tsumiki/internal/model"
)

func TestCreateEditPaintSaveReload(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	if !d.Saved() || d.Rev() != 0 {
		t.Fatalf("new model: saved=%v rev=%d, want saved at rev 0", d.Saved(), d.Rev())
	}
	if _, err := os.Stat(e.file("models/entity/wolf.bbmodel")); err != nil {
		t.Fatalf("Create did not write the file: %v", err)
	}
	info := d.Info(claudeA)
	if info.Kind != model.KindEntity || info.UVMode != model.UVBox || info.TexW != 64 || info.TexH != 64 || info.Name != "wolf" {
		t.Fatalf("new model info = %+v", info)
	}
	if _, err := e.mgr.Create("entity/wolf", "", CreateOptions{}); err == nil {
		t.Fatal("second Create succeeded")
	} else {
		wantCode(t, err, model.CodeAlreadyExists)
	}

	r := mustEdit(t, d, claudeA, "Build the body", opBody, opTorso)
	if r.Rev != 1 || len(r.Lines) != 2 || !slices.Equal(r.Touched, []string{"c1", "g1"}) || r.Aliases["$body"] != "g1" {
		t.Fatalf("Edit result = %+v", r)
	}
	if !strings.HasPrefix(r.Lines[0], "+ g1 body") || !strings.HasPrefix(r.Lines[1], "+ c1 torso 8x8x4") {
		t.Fatalf("lines = %q", r.Lines)
	}
	p := mustPaint(t, d, claudeA, "", "Paint the torso", opTex, `{"op":"paint_face","cube":"c1","color":"#8b5a2b"}`)
	if p.Rev != 2 || !p.Mutated || !slices.Equal(p.Replaced, []string{"t1"}) {
		t.Fatalf("Paint result = %+v", p)
	}
	if d.Saved() {
		t.Fatal("saved after changes")
	}
	before := pixels(d, "t1")
	want := entityDocJSON(t, d)

	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	if !d.Saved() {
		t.Fatal("not saved after Save")
	}
	paths := d.SavedPaths()
	wantPaths := []string{"models/entity/wolf.bbmodel", "src/main/resources/assets/testmod/textures/entity/wolf.png"}
	if !slices.Equal(paths, wantPaths) {
		t.Fatalf("SavedPaths = %q, want %q", paths, wantPaths)
	}
	for _, p := range paths {
		if _, err := os.Stat(e.file(p)); err != nil {
			t.Fatalf("%s not written: %v", p, err)
		}
	}

	// A second manager reads the same files.
	d2, err := e.newManager().Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	if got := entityDocJSON(t, d2); got != want {
		t.Fatalf("reloaded doc differs:\n got %s\nwant %s", got, want)
	}
	if !bytes.Equal(pixels(d2, "t1"), before) {
		t.Fatal("reloaded pixels differ")
	}
}

// entityDocJSON is docJSON without the faces' texture fields, which entity
// models do not use (every face is drawn with the first texture; a loaded
// file names it, a new face leaves it empty).
func entityDocJSON(t *testing.T, d *Document) string {
	t.Helper()
	var doc model.Doc
	if err := json.Unmarshal([]byte(docJSON(t, d)), &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.Cubes {
		for _, f := range c.Faces {
			f.Texture = ""
		}
	}
	data, err := json.Marshal(&doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestGetErrors(t *testing.T) {
	e := newEnv(t)
	_, err := e.mgr.Get("entity/missing")
	wantCode(t, err, model.CodeNotFound)
	for _, id := range []string{"", "../x", "a//b", `a\b`} {
		_, err := e.mgr.Get(id)
		wantCode(t, err, model.CodeInvalidOp)
	}
	_, err = e.mgr.Create("block/x", "bogus", CreateOptions{})
	wantCode(t, err, model.CodeInvalidOp)
	_, err = e.mgr.Create("block/x", "", CreateOptions{TextureSize: [2]int{0, 16}})
	wantCode(t, err, model.CodeInvalidOp)
}

func TestCreateOptions(t *testing.T) {
	e := newEnv(t)
	d, err := e.mgr.Create("props/lamp", model.KindItem, CreateOptions{Name: "Lamp", TextureSize: [2]int{32, 16}})
	if err != nil {
		t.Fatal(err)
	}
	m := d.Model()
	if m.Kind != model.KindItem || m.Name != "Lamp" || m.TexW != 32 || m.TexH != 16 || m.UVMode != model.UVPerFace {
		t.Fatalf("created %+v", m)
	}
	// The ID prefix gives the kind; without one the kind is block.
	b := e.create("misc/thing")
	if b.Model().Kind != model.KindBlock {
		t.Fatalf("kind = %s", b.Model().Kind)
	}
}

func TestConcurrentGetLoadsOnce(t *testing.T) {
	e := newEnv(t)
	e.create("entity/wolf")
	mgr := e.newManager()
	const n = 16
	docs := make([]*Document, n)
	errs := make(chan error, n)
	done := make(chan int, n)
	for i := range n {
		go func() {
			d, err := mgr.Get("entity/wolf")
			if err != nil {
				errs <- err
			}
			docs[i] = d
			done <- i
		}()
	}
	for range n {
		<-done
	}
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	for _, d := range docs {
		if d != docs[0] {
			t.Fatal("Get returned different documents for the same model")
		}
	}
}

func TestNoOpEdit(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, human1, "", opBody)
	rec := subscribe(t, d)
	r := mustEdit(t, d, human1, "", `{"op":"set","id":"g1","name":"body"}`)
	if r.Rev != 1 || len(r.Lines) != 0 || d.Rev() != 1 {
		t.Fatalf("no-op edit: %+v, rev %d", r, d.Rev())
	}
	if evs := only(rec.take(), EventUpdate); len(evs) != 0 {
		t.Fatalf("no-op edit sent %d updates", len(evs))
	}
	_, err := d.Edit(human1, nil, "")
	wantCode(t, err, model.CodeInvalidOp)
}

func TestEditErrorChangesNothing(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, claudeA, "", opBody)
	before := docJSON(t, d)
	_, err := d.Edit(claudeA, raw(`{"op":"add_cube","name":"torso","parent":"g1","from":[-4,8,-2],"size":[8,8,4]}`, `{"op":"set","id":"c9","name":"x"}`), "")
	if err == nil {
		t.Fatal("edit with a bad id succeeded")
	}
	var me *model.Error
	if !errors.As(err, &me) || me.OpIndex != 1 {
		t.Fatalf("error = %v, want op 1", err)
	}
	if docJSON(t, d) != before || d.Rev() != 1 {
		t.Fatal("failed edit changed the model")
	}
}

func TestUndoRedoEdits(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	states := []string{docJSON(t, d)}
	mustEdit(t, d, claudeA, "Body", opBody)
	states = append(states, docJSON(t, d))
	mustEdit(t, d, claudeA, "Torso", `{"op":"add_cube","name":"torso","parent":"g1","from":[-4,8,-2],"size":[8,8,4]}`)
	states = append(states, docJSON(t, d))
	mustEdit(t, d, claudeA, "Move", `{"op":"set","id":"c1","move":[1,2,3]}`, `{"op":"set","id":"g1","name":"chest"}`)
	states = append(states, docJSON(t, d))
	mustEdit(t, d, claudeA, "Delete", `{"op":"delete","ids":["g1"]}`)
	states = append(states, docJSON(t, d))
	if _, err := d.Release(claudeA); err != nil {
		t.Fatal(err)
	}

	h := d.Snapshot().History
	if !h.CanUndo || h.CanRedo || h.UndoLabel != "Delete" {
		t.Fatalf("history = %+v", h)
	}
	for i := len(states) - 2; i >= 0; i-- {
		if err := d.Undo(human1); err != nil {
			t.Fatalf("undo to state %d: %v", i, err)
		}
		if got := docJSON(t, d); got != states[i] {
			t.Fatalf("after undo, state %d:\n got %s\nwant %s", i, got, states[i])
		}
	}
	wantCode(t, d.Undo(human1), model.CodeNothingToUndo)
	h = d.Snapshot().History
	if h.CanUndo || !h.CanRedo || h.RedoLabel != "Body" {
		t.Fatalf("history after undoing all = %+v", h)
	}
	for i := 1; i < len(states); i++ {
		if err := d.Redo(human1); err != nil {
			t.Fatal(err)
		}
		if got := docJSON(t, d); got != states[i] {
			t.Fatalf("after redo, state %d:\n got %s\nwant %s", i, got, states[i])
		}
	}
	wantCode(t, d.Redo(human1), model.CodeNothingToRedo)
	// 4 edits + 4 undos + 4 redos.
	if d.Rev() != 12 {
		t.Fatalf("rev = %d, want 12", d.Rev())
	}

	// A new change clears the redo stack.
	if err := d.Undo(human1); err != nil {
		t.Fatal(err)
	}
	mustEdit(t, d, human1, "Other", `{"op":"add_group","name":"other"}`)
	wantCode(t, d.Redo(human1), model.CodeNothingToRedo)
}

func TestUndoRedoPaintPixelExact(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, human1, "", opBody, opTorso)
	steps := [][]string{
		{opTex},
		{`{"op":"rect","x":2,"y":3,"w":10,"h":6,"color":"#ff000080"}`},
		{`{"op":"line","x1":0,"y1":0,"x2":63,"y2":40,"color":"#00ff00"}`},
		{`{"op":"paint_face","cube":"c1","color":"#8b5a2b","shading":"gradient","noise":0.3}`},
		{`{"op":"flood_fill","x":60,"y":60,"color":"#123456"}`},
		{`{"op":"pixels","points":[[5,5,"transparent"],[6,5,"#ffffff"]]}`},
		{`{"op":"resize","width":32,"height":32,"mode":"scale"}`},
		{`{"op":"rect","x":0,"y":0,"w":3,"h":3,"color":"#0000ff"}`},
	}
	states := [][]byte{pixels(d, "t1")} // nil: no texture yet
	docs := []string{docJSON(t, d)}
	for _, s := range steps {
		mustPaint(t, d, human1, "", "Paint", s...)
		states = append(states, pixels(d, "t1"))
		docs = append(docs, docJSON(t, d))
	}
	rec := subscribe(t, d)
	for i := len(states) - 2; i >= 0; i-- {
		if err := d.Undo(human1); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(pixels(d, "t1"), states[i]) {
			t.Fatalf("undo to step %d: pixels differ", i)
		}
		if docJSON(t, d) != docs[i] {
			t.Fatalf("undo to step %d: document differs", i)
		}
		checkUpdatePixels(t, d, rec.take())
	}
	for i := 1; i < len(states); i++ {
		if err := d.Redo(human1); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(pixels(d, "t1"), states[i]) {
			t.Fatalf("redo to step %d: pixels differ", i)
		}
		if docJSON(t, d) != docs[i] {
			t.Fatalf("redo to step %d: document differs", i)
		}
		checkUpdatePixels(t, d, rec.take())
	}
}

// checkUpdatePixels checks that the patches and full textures of the
// update events match the document's pixels now.
func checkUpdatePixels(t *testing.T, d *Document, evs []Event) {
	t.Helper()
	ups := only(evs, EventUpdate)
	if len(ups) != 1 {
		t.Fatalf("got %d update events (%v), want 1", len(ups), typesOf(evs))
	}
	ev := ups[0]
	m := d.Model()
	for _, p := range ev.Patches {
		img := m.Texture(p.Texture).Image
		got := subPixels(img, image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H))
		if !bytes.Equal(got, p.RGBA) {
			t.Fatalf("patch %s (%d,%d %dx%d) does not match the texture", p.Texture, p.X, p.Y, p.W, p.H)
		}
	}
	for _, f := range ev.Full {
		img, err := bbmodel.DecodePNG(f.PNG)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(img.Pix, m.Texture(f.Texture).Image.Pix) || f.W != img.Bounds().Dx() || f.H != img.Bounds().Dy() {
			t.Fatalf("full texture %s does not match", f.Texture)
		}
	}
	if len(ev.Patches)+len(ev.Full) == 0 && m.Texture("t1") != nil {
		t.Fatalf("update without pixels: %+v", ev)
	}
}

func TestUndoTextureCreateAndDelete(t *testing.T) {
	e := newEnv(t)
	d := e.create("block/stone")
	mustPaint(t, d, human1, "", "Texture", `{"op":"create","name":"stone","fill":"#808080"}`)
	mustEdit(t, d, human1, "Cube", `{"op":"add_cube","name":"block","from":[0,0,0],"size":[16,16,16]}`)
	if got := d.Model().Cube("c1").Faces[model.North].Texture; got != "t1" {
		t.Fatalf("face texture = %q, want t1", got)
	}
	stone := pixels(d, "t1")

	// Deleting the texture with an edit; undo brings its pixels back.
	rec := subscribe(t, d)
	mustEdit(t, d, human1, "Delete texture", `{"op":"delete","ids":["t1"]}`)
	if d.Model().Texture("t1") != nil || d.Model().Cube("c1").Faces[model.North].Texture != "" {
		t.Fatal("texture not deleted")
	}
	if up := only(rec.take(), EventUpdate); len(up) != 1 || len(up[0].Full)+len(up[0].Patches) != 0 {
		t.Fatalf("edit update = %+v", up)
	}
	if err := d.Undo(human1); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pixels(d, "t1"), stone) || d.Model().Cube("c1").Faces[model.North].Texture != "t1" {
		t.Fatal("undo did not restore the texture")
	}
	up := only(rec.take(), EventUpdate)
	if len(up) != 1 || len(up[0].Full) != 1 || up[0].Full[0].Texture != "t1" {
		t.Fatalf("undo update = %+v", up)
	}

	// Undoing the creation removes the texture; redo restores it.
	if err := d.Undo(human1); err != nil { // the cube
		t.Fatal(err)
	}
	if err := d.Undo(human1); err != nil { // the texture
		t.Fatal(err)
	}
	if len(d.Model().Textures) != 0 {
		t.Fatal("texture still there after undoing its creation")
	}
	rec.take()
	if err := d.Redo(human1); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pixels(d, "t1"), stone) {
		t.Fatal("redo of create lost the pixels")
	}
	up = only(rec.take(), EventUpdate)
	if len(up) != 1 || len(up[0].Full) != 1 {
		t.Fatalf("redo update = %+v", up)
	}
}

func TestHistoryCaps(t *testing.T) {
	oldN, oldB := maxHistoryEntries, maxHistoryBytes
	t.Cleanup(func() { maxHistoryEntries, maxHistoryBytes = oldN, oldB })

	e := newEnv(t)
	d := e.create("entity/wolf")
	maxHistoryEntries = 3
	for i := range 5 {
		mustEdit(t, d, human1, "", `{"op":"add_group","name":"g`+string(rune('a'+i))+`"}`)
	}
	undos := 0
	for d.Undo(human1) == nil {
		undos++
	}
	if undos != 3 {
		t.Fatalf("undid %d steps, want 3", undos)
	}

	maxHistoryEntries = 200
	d2 := e.create("entity/fox")
	// create: 64x64x4 bytes after; each full-image rect: 2 x 16384 bytes.
	maxHistoryBytes = 70000
	mustPaint(t, d2, human1, "", "", opTex)
	mustPaint(t, d2, human1, "", "", `{"op":"rect","x":0,"y":0,"w":64,"h":64,"color":"#ff0000"}`)
	mustPaint(t, d2, human1, "", "", `{"op":"rect","x":0,"y":0,"w":64,"h":64,"color":"#00ff00"}`)
	undos = 0
	for d2.Undo(human1) == nil {
		undos++
	}
	if undos != 2 {
		t.Fatalf("undid %d steps, want 2 (the creation was dropped)", undos)
	}
	if d2.Model().Texture("t1") == nil {
		t.Fatal("the texture vanished")
	}

	// The newest entry is kept even when it alone is over the cap.
	maxHistoryBytes = 10
	mustPaint(t, d2, human1, "", "", `{"op":"rect","x":0,"y":0,"w":64,"h":64,"color":"#0000ff"}`)
	if err := d2.Undo(human1); err != nil {
		t.Fatal(err)
	}
}

func TestPaintReadOnlyAndUnchanged(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustPaint(t, d, human1, "", "", opTex, `{"op":"rect","x":0,"y":0,"w":2,"h":2,"color":"#ff0000"}`)
	rec := subscribe(t, d)

	// Claude may read while the human holds the lock.
	r, err := d.Paint(claudeA, "", raw(`{"op":"read_region","x":0,"y":0,"w":3,"h":2}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Mutated || r.Rev != 1 || len(r.Output) != 1 || !strings.Contains(r.Output[0], "a=#ff0000") {
		t.Fatalf("read_region result = %+v", r)
	}
	if evs := rec.take(); len(evs) != 0 {
		t.Fatalf("read-only paint sent events %v", typesOf(evs))
	}
	// Painting the same color again changes nothing.
	r = mustPaint(t, d, human1, "t1", "", `{"op":"rect","x":0,"y":0,"w":2,"h":2,"color":"#ff0000"}`)
	if r.Rev != 1 || r.Changed != 0 || d.Rev() != 1 {
		t.Fatalf("unchanged paint: %+v, rev %d", r, d.Rev())
	}
	if up := only(rec.take(), EventUpdate); len(up) != 0 {
		t.Fatal("unchanged paint sent an update")
	}
	// A palette change is a change without pixels.
	r = mustPaint(t, d, human1, "t1", "", `{"op":"palette","set":{"fur":"#8b5a2b"}}`)
	if r.Rev != 2 {
		t.Fatalf("palette rev = %d", r.Rev)
	}
	if err := d.Undo(human1); err != nil {
		t.Fatal(err)
	}
	if len(d.Model().Texture("t1").Palette) != 0 {
		t.Fatal("undo did not remove the palette entry")
	}
}

func TestEventsOrderAndContent(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)

	mustEdit(t, d, claudeA, "Body", opBody, opTorso)
	evs := rec.take()
	if !slices.Equal(typesOf(evs), []string{EventLock, EventUpdate}) {
		t.Fatalf("edit events = %v", typesOf(evs))
	}
	if l := evs[0].Lock; l.Holder != HolderClaude || l.Owner != claudeA.ID || l.Label != "Body" || l.ExpiresIn != 60 {
		t.Fatalf("lock event = %+v", l)
	}
	up := evs[1]
	if up.Rev != 1 || up.Actor != claudeA || up.Label != "Body" || !slices.Equal(up.Touched, []string{"c1", "g1"}) || up.Saved {
		t.Fatalf("update = %+v", up)
	}
	if up.Doc == nil || up.Doc.Cubes["c1"] == nil || up.Doc.Groups["g1"] == nil || len(up.Patches)+len(up.Full) != 0 {
		t.Fatalf("update doc/pixels = %+v", up)
	}
	if !up.History.CanUndo || up.History.UndoLabel != "Body" || up.Lock.Holder != HolderClaude {
		t.Fatalf("update state = %+v %+v", up.History, up.Lock)
	}

	mustPaint(t, d, claudeA, "", "Texture", opTex, `{"op":"rect","x":0,"y":0,"w":4,"h":4,"color":"#ff0000"}`)
	evs = rec.take()
	if !slices.Equal(typesOf(evs), []string{EventLock, EventUpdate}) { // the label changed
		t.Fatalf("paint events = %v", typesOf(evs))
	}
	if evs[1].Rev != 2 || len(evs[1].Patches) != 0 || len(evs[1].Full) != 1 || evs[1].Full[0].W != 64 {
		t.Fatalf("create update = %+v", evs[1])
	}

	mustPaint(t, d, claudeA, "t1", "Texture", `{"op":"pixels","points":[[10,11,"#00ff00"],[11,12,"#0000ff"]]}`)
	evs = rec.take()
	if !slices.Equal(typesOf(evs), []string{EventUpdate}) {
		t.Fatalf("pixel events = %v", typesOf(evs))
	}
	p := evs[0].Patches
	if len(p) != 1 || p[0].Texture != "t1" || p[0].X != 10 || p[0].Y != 11 || p[0].W != 2 || p[0].H != 2 || len(p[0].RGBA) != 16 {
		t.Fatalf("patch = %+v", p)
	}
	wantPix := []byte{0, 255, 0, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255}
	if !bytes.Equal(p[0].RGBA, wantPix) {
		t.Fatalf("patch pixels = %v, want %v", p[0].RGBA, wantPix)
	}

	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	evs = rec.take()
	if len(evs) != 1 || evs[0].Type != EventSaved || !evs[0].Saved || evs[0].Rev != 3 {
		t.Fatalf("save events = %+v", evs)
	}

	d.SetSelection(human1, []string{"g1", "nope", "c1", "g1"})
	evs = rec.take()
	if len(evs) != 1 || evs[0].Type != EventSelection || !slices.Equal(evs[0].Selection, []string{"g1", "c1"}) {
		t.Fatalf("selection events = %+v", evs)
	}
	if got := d.Selection(); !slices.Equal(got, []string{"g1", "c1"}) {
		t.Fatalf("Selection = %v", got)
	}
	// Claude's render reaches the editors and changes nothing.
	d.Rendered(claudeA, RenderView{View: "sheet", Yaw: 45, Pitch: 30})
	evs = rec.take()
	if len(evs) != 1 || evs[0].Type != EventRender || evs[0].Actor != claudeA || evs[0].Render != (RenderView{View: "sheet", Yaw: 45, Pitch: 30}) || evs[0].Rev != 3 || !evs[0].Saved {
		t.Fatalf("render events = %+v", evs)
	}
	if d.Rev() != 3 || !d.Saved() {
		t.Fatalf("after Rendered: rev %d, saved %v", d.Rev(), d.Saved())
	}
	// Deleted parts leave the selection.
	mustEdit(t, d, claudeA, "", `{"op":"delete","ids":["c1"]}`)
	if got := d.Selection(); !slices.Equal(got, []string{"g1"}) {
		t.Fatalf("Selection after delete = %v", got)
	}
}

func TestSubscribeSnapshot(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustPaint(t, d, human1, "", "", opTex, `{"op":"rect","x":1,"y":1,"w":2,"h":2,"color":"#ff0000"}`)
	mustEdit(t, d, human1, "", opBody)
	d.SetSelection(human1, []string{"g1"})

	rec := &recorder{}
	snap, cancel := d.SubscribeSnapshot(rec.add)
	defer cancel()
	if snap.Rev != 2 || snap.Doc == nil || snap.Doc.Groups["g1"] == nil || snap.Saved || !slices.Equal(snap.Selection, []string{"g1"}) {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Lock.Holder != HolderHuman || !snap.History.CanUndo {
		t.Fatalf("snapshot lock/history = %+v %+v", snap.Lock, snap.History)
	}
	img, err := bbmodel.DecodePNG(snap.Textures["t1"])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(img.Pix, pixels(d, "t1")) {
		t.Fatal("snapshot texture differs")
	}
	if evs := rec.take(); len(evs) != 0 {
		t.Fatalf("events before any change: %v", typesOf(evs))
	}
	mustEdit(t, d, human1, "", `{"op":"add_group","name":"head"}`)
	if ups := only(rec.take(), EventUpdate); len(ups) != 1 || ups[0].Rev != 3 {
		t.Fatalf("update after the snapshot = %+v", ups)
	}
	cancel()
	mustEdit(t, d, human1, "", `{"op":"add_group","name":"tail"}`)
	if evs := rec.take(); len(evs) != 0 {
		t.Fatal("events after cancel")
	}
}

func TestInfo(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, claudeA, "Body", opBody, opTorso)
	mustPaint(t, d, claudeA, "", "Paint", opTex)
	d.SetSelection(human1, []string{"c1", "g1"})

	info := d.Info(claudeA)
	if info.ID != "entity/wolf" || info.Groups != 1 || info.Cubes != 1 || info.Rev != 2 || info.Saved {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Textures) != 1 || info.Textures[0].ID != "t1" || info.Textures[0].Width != 64 ||
		info.Textures[0].Path != "src/main/resources/assets/testmod/textures/entity/wolf.png" {
		t.Fatalf("textures = %+v", info.Textures)
	}
	if !info.LockMine || info.Lock.Holder != HolderClaude || info.Lock.Label != "Paint" {
		t.Fatalf("lock = %+v mine=%v", info.Lock, info.LockMine)
	}
	if d.Info(claudeB).LockMine || d.Info(human1).LockMine {
		t.Fatal("LockMine for someone else")
	}
	if !slices.Equal(info.Selection, []string{"c1 torso", "g1 body"}) {
		t.Fatalf("selection = %q", info.Selection)
	}
	if len(info.Recent) != 2 || info.Recent[0].Rev != 1 || info.Recent[1].Label != "Paint" || info.Recent[1].Actor != claudeA {
		t.Fatalf("recent = %+v", info.Recent)
	}
	if !strings.HasPrefix(info.Recent[0].Summary, "+ g1 body") || !strings.Contains(info.Recent[0].Summary, "(+1 more)") {
		t.Fatalf("summary = %q", info.Recent[0].Summary)
	}
	for i := range 8 {
		mustEdit(t, d, claudeA, "", `{"op":"add_group","name":"x`+string(rune('a'+i))+`"}`)
	}
	info = d.Info(claudeA)
	if len(info.Recent) != recentCount || info.Recent[recentCount-1].Rev != 10 || info.Recent[recentCount-1].Label != "add_group" {
		t.Fatalf("recent = %+v", info.Recent)
	}
	if got := d.Log(8); len(got) != 2 || got[0].Rev != 9 || got[1].Rev != 10 {
		t.Fatalf("Log(8) = %+v", got)
	}
}

func TestOpsLabel(t *testing.T) {
	tests := []struct {
		ops  []string
		want string
	}{
		{[]string{opTorso, opTorso, `{"op":"set","id":"c1"}`}, "add_cube ×2, set"},
		{[]string{`{"op":"a"}`, `{"op":"b"}`, `{"op":"c"}`, `{"op":"d"}`}, "a, b, c, …"},
		{[]string{`[]`, `{"x":1}`}, "edit"},
	}
	for _, tt := range tests {
		if got := opsLabel(raw(tt.ops...), "edit"); got != tt.want {
			t.Errorf("opsLabel(%v) = %q, want %q", tt.ops, got, tt.want)
		}
	}
}

func TestExportJSON(t *testing.T) {
	e := newEnv(t)
	d := e.create("block/stone")
	mustPaint(t, d, human1, "", "", `{"op":"create","name":"stone","fill":"#808080"}`)
	mustEdit(t, d, human1, "", `{"op":"add_cube","name":"block","from":[0,0,0],"size":[16,16,16]}`)
	written, skipped, err := d.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	base := "src/main/resources/assets/testmod/"
	want := []string{base + "models/block/stone.json", base + "blockstates/stone.json", base + "items/stone.json", base + "models/item/stone.json"}
	if !slices.Equal(written, want) || len(skipped) != 0 {
		t.Fatalf("written %q skipped %q, want %q", written, skipped, want)
	}
	data, err := os.ReadFile(e.file(want[0]))
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		Textures map[string]string `json:"textures"`
		Elements []json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(data, &j); err != nil || j.Textures["0"] != "testmod:block/stone" || len(j.Elements) != 1 {
		t.Fatalf("exported model %s (%v)", data, err)
	}
	written, skipped, err = d.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(written, want[:1]) || !slices.Equal(skipped, want[1:]) {
		t.Fatalf("second export: written %q skipped %q", written, skipped)
	}

	w := e.create("entity/wolf")
	_, _, err = w.ExportJSON()
	wantCode(t, err, model.CodeNotImplemented)
}

func TestSavePreservesConcurrentEdits(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, human1, "", opBody)
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	mustEdit(t, d, human1, "", `{"op":"add_group","name":"head"}`)
	if d.Saved() {
		t.Fatal("saved after a later edit")
	}
	// The saved file holds rev 1.
	m, _, err := bbmodel.Load(bbmodel.LoadOptions{ID: "entity/wolf", File: e.file("models/entity/wolf.bbmodel"), Paths: e.ws})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Groups) != 1 {
		t.Fatalf("saved file has %d groups", len(m.Groups))
	}
}

func TestDocumentEventsAreCopies(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)
	mustEdit(t, d, human1, "", opBody)
	up := only(rec.take(), EventUpdate)[0]
	up.Doc.Groups["g1"].Name = "changed by a subscriber"
	if d.Model().Group("g1").Name != "body" {
		t.Fatal("an event's Doc shares data with the model")
	}
	if !reflect.DeepEqual(d.Selection(), []string{}) {
		t.Fatal("selection not empty")
	}
}
