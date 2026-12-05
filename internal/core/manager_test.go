package core

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
)

func TestUnloadAfterIdleSaves(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)
	mustEdit(t, d, claudeA, "Body", opBody)
	d.Release(claudeA)

	e.clk.Add(9 * time.Minute)
	e.mgr.Tick(e.clk.Now())
	if !isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("unloaded too early")
	}
	e.clk.Add(time.Minute)
	e.mgr.Tick(e.clk.Now())
	if isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("not unloaded after 10 idle minutes")
	}
	evs := rec.take()
	if n := len(evs); n < 2 || evs[n-2].Type != EventSaved || evs[n-1].Type != EventClosed {
		t.Fatalf("events = %v", typesOf(evs))
	}
	_, err := d.Edit(human1, raw(`{"op":"add_group","name":"x"}`), "")
	wantCode(t, err, model.CodeInternal) // the old document is closed

	d2, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	if d2 == d || d2.Model().Group("g1") == nil || !d2.Saved() {
		t.Fatal("the reloaded document lost the unsaved edit")
	}
}

func TestNoUnloadWhileViewedOrLocked(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	release := d.AddViewer()
	e.clk.Add(30 * time.Minute)
	e.mgr.Tick(e.clk.Now())
	if !isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("unloaded while viewed")
	}
	release()
	release() // twice is harmless
	if d.Viewers() != 0 {
		t.Fatalf("viewers = %d", d.Viewers())
	}
	e.clk.Add(9 * time.Minute)
	e.mgr.Tick(e.clk.Now())
	if !isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("the idle time did not restart when the viewer left")
	}

	// Access through Get restarts the idle time too.
	if _, err := e.mgr.Get("entity/wolf"); err != nil {
		t.Fatal(err)
	}
	e.clk.Add(9 * time.Minute)
	e.mgr.Tick(e.clk.Now())
	if !isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("unloaded although accessed")
	}
	e.clk.Add(time.Minute)
	e.mgr.Tick(e.clk.Now())
	if isLoaded(t, e.mgr, "entity/wolf") {
		t.Fatal("not unloaded")
	}
}

// isLoaded reports the loaded flag of a model in the list.
func isLoaded(t *testing.T, m *Manager, id string) bool {
	t.Helper()
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range list {
		if info.ID == id {
			return info.Loaded
		}
	}
	t.Fatalf("%s not in the list", id)
	return false
}

func TestListAndSubscribeList(t *testing.T) {
	e := newEnv(t)
	got := make(chan []ModelInfo, 64)
	cancel := e.mgr.SubscribeList(func(l []ModelInfo) { got <- l })
	defer cancel()

	wolf := e.create("entity/wolf")
	waitList(t, got, func(l []ModelInfo) bool {
		return len(l) == 1 && l[0] == ModelInfo{ID: "entity/wolf", Name: "wolf", Kind: model.KindEntity, Loaded: true, Lock: HolderFree, Saved: true}
	})
	release := wolf.AddViewer()
	waitList(t, got, func(l []ModelInfo) bool { return len(l) == 1 && l[0].Viewers == 1 })
	mustEdit(t, wolf, claudeA, "", opBody)
	waitList(t, got, func(l []ModelInfo) bool { return l[0].Lock == HolderClaude && !l[0].Saved })
	release()
	waitList(t, got, func(l []ModelInfo) bool { return l[0].Viewers == 0 })

	// A model that is not loaded: name and kind come from the file.
	other := e.newManager()
	if _, err := other.Create("mobs/fox", model.KindEntity, CreateOptions{Name: "Fox"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.file("models/block"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.file("models/block/raw.bbmodel"), []byte("\xef\xbb\xbf"+`{"name":"Raw","meta":{"model_format":"java_block"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := e.mgr.List()
	if err != nil {
		t.Fatal(err)
	}
	want := []ModelInfo{
		{ID: "block/raw", Name: "Raw", Kind: model.KindBlock, Lock: HolderFree, Saved: true},
		{ID: "entity/wolf", Name: "wolf", Kind: model.KindEntity, Loaded: true, Lock: HolderClaude},
		{ID: "mobs/fox", Name: "Fox", Kind: model.KindEntity, Lock: HolderFree, Saved: true},
	}
	if !slices.Equal(list, want) {
		t.Fatalf("List =\n%+v\nwant\n%+v", list, want)
	}

	// Files added outside Tsumiki show up through the periodic refresh.
	e.clk.Add(listRefreshInterval)
	e.mgr.Tick(e.clk.Now())
	waitList(t, got, func(l []ModelInfo) bool { return len(l) == 3 })
}

// waitList waits for a list notification that satisfies ok.
func waitList(t *testing.T, ch <-chan []ModelInfo, ok func([]ModelInfo) bool) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	var last []ModelInfo
	for {
		select {
		case l := <-ch:
			if ok(l) {
				return
			}
			last = l
		case <-timeout:
			t.Fatalf("no matching list notification; last: %+v", last)
		}
	}
}

func TestConcurrentEditors(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustPaint(t, d, claudeA, "", "", opTex)

	var mu sync.Mutex
	var revs []int
	cancel := d.Subscribe(func(ev Event) {
		if ev.Type == EventUpdate {
			mu.Lock()
			revs = append(revs, ev.Rev)
			mu.Unlock()
		}
	})
	defer cancel()

	const workers, each = 6, 12
	var wg sync.WaitGroup
	errs := make(chan error, workers*each*2)
	for w := range workers {
		wg.Go(func() {
			for i := range each {
				if w%2 == 0 {
					_, err := d.Edit(claudeA, raw(fmt.Sprintf(`{"op":"add_cube","name":"c%d_%d","from":[0,0,0],"size":[1,1,1]}`, w, i)), "")
					if err != nil {
						errs <- err
					}
				} else {
					_, err := d.Paint(claudeA, "t1", raw(fmt.Sprintf(`{"op":"pixels","points":[[%d,%d,"#ff0000"]]}`, w, i)), "")
					if err != nil {
						errs <- err
					}
				}
				// Readers and failing writers at the same time.
				_ = d.Snapshot()
				_ = d.Info(claudeB)
				if _, err := d.Edit(human1, raw(`{"op":"add_group","name":"x"}`), ""); err == nil {
					errs <- fmt.Errorf("the human edited while Claude held the lock")
				}
				d.Touch(claudeA)
			}
		})
	}
	// Viewers and selection from other goroutines.
	wg.Go(func() {
		for range 50 {
			release := d.AddViewer()
			d.SetSelection(human1, []string{"c1"})
			release()
		}
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if want := 1 + workers*each; d.Rev() != want {
		t.Fatalf("rev = %d, want %d", d.Rev(), want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(revs) != workers*each || !slices.IsSorted(revs) {
		t.Fatalf("got %d updates (sorted %v), want %d in order", len(revs), slices.IsSorted(revs), workers*each)
	}
	if n := len(d.Model().Cubes); n != workers/2*each {
		t.Fatalf("%d cubes, want %d", n, workers/2*each)
	}
}

func TestCloseSavesAndStops(t *testing.T) {
	e := newEnv(t)
	mgr := NewManager(e.ws, nil)
	mgr.SetClock(e.clk.Now)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	mgr.Start(ctx)

	d, err := mgr.Create("entity/wolf", "", CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rec := subscribe(t, d)
	mustEdit(t, d, human1, "", opBody)
	if err := mgr.Close(); err != nil {
		t.Fatal(err)
	}
	evs := rec.take()
	if n := len(evs); n < 2 || evs[n-2].Type != EventSaved || evs[n-1].Type != EventClosed {
		t.Fatalf("events = %v", typesOf(evs))
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	_, err = mgr.Get("entity/wolf")
	wantCode(t, err, model.CodeInternal)
	_, err = mgr.Create("entity/fox", "", CreateOptions{})
	wantCode(t, err, model.CodeInternal)
	mgr.Start(ctx) // no effect after Close

	d2, err := e.mgr.Get("entity/wolf")
	if err != nil {
		t.Fatal(err)
	}
	if d2.Model().Group("g1") == nil {
		t.Fatal("Close did not save")
	}
}

func TestSaveAllAndLastActivity(t *testing.T) {
	e := newEnv(t)
	a := e.create("entity/a")
	b := e.create("entity/b")
	mustEdit(t, a, human1, "", opBody)
	e.clk.Add(time.Minute)
	mustEdit(t, b, human1, "", opBody)
	release := b.AddViewer()
	defer release()
	at, viewers := e.mgr.LastActivity()
	if !at.Equal(e.clk.Now()) || viewers != 1 {
		t.Fatalf("LastActivity = %v, %d", at, viewers)
	}
	if err := e.mgr.SaveAll(); err != nil {
		t.Fatal(err)
	}
	if !a.Saved() || !b.Saved() {
		t.Fatal("SaveAll left unsaved changes")
	}
}

func TestStartTicks(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	d.Acquire(claudeA, "x")
	e.clk.Add(2 * time.Minute)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	e.mgr.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for d.lockHolderForTest() != HolderFree {
		if time.Now().After(deadline) {
			t.Fatal("the ticker did not expire the lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// lockHolderForTest reads the holder without expiring the lock itself.
func (d *Document) lockHolderForTest() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lock.holder
}

func TestCaseInsensitiveLookup(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	other, err := e.mgr.Get("Entity/Wolf")
	if err != nil {
		if model.CodeOf(err) == model.CodeNotFound {
			t.Skip("case-sensitive file system")
		}
		t.Fatal(err)
	}
	if isCaseInsensitiveOS() && other != d {
		t.Fatal("a second document for the same file")
	}
}

func isCaseInsensitiveOS() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }
