package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
	"github.com/nanaios/tsumiki/internal/workspace"
)

func TestClaudeLockAutoAcquireExtendExpire(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)

	mustEdit(t, d, claudeA, "", opBody) // generated label
	l := d.Lock()
	if l.Holder != HolderClaude || l.Owner != claudeA.ID || l.Label != "add_group" || l.ExpiresIn != 60 {
		t.Fatalf("lock = %+v", l)
	}
	e.clk.Add(30 * time.Second)
	mustEdit(t, d, claudeA, "Shaping the body", `{"op":"add_group","name":"head"}`)
	if l := d.Lock(); l.Label != "Shaping the body" || l.ExpiresIn != 60 {
		t.Fatalf("extended lock = %+v", l)
	}
	e.clk.Add(30 * time.Second)
	mustEdit(t, d, claudeA, "", `{"op":"add_group","name":"tail"}`) // keeps the label
	if l := d.Lock(); l.Label != "Shaping the body" || l.ExpiresIn != 60 {
		t.Fatalf("lock after an unlabeled edit = %+v", l)
	}

	// Touch (any tool call on the model) extends it too.
	e.clk.Add(50 * time.Second)
	d.Touch(claudeA)
	d.Touch(claudeB) // not the holder: no effect
	if l := d.Lock(); l.Owner != claudeA.ID || l.ExpiresIn != 60 {
		t.Fatalf("touched lock = %+v", l)
	}

	rec.take()
	e.clk.Add(59 * time.Second)
	e.mgr.Tick(e.clk.Now())
	if d.Lock().Holder != HolderClaude {
		t.Fatal("lock expired early")
	}
	e.clk.Add(time.Second)
	e.mgr.Tick(e.clk.Now())
	evs := only(rec.take(), EventLock)
	if len(evs) != 1 || evs[0].Lock.Holder != HolderFree || evs[0].Lock.ExpiresIn != 0 || evs[0].Lock.Label != "" {
		t.Fatalf("expiry events = %+v", evs)
	}
	if l := d.Lock(); l.Holder != HolderFree || l.Owner != "" {
		t.Fatalf("lock after expiry = %+v", l)
	}
}

func TestLockConflicts(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, claudeA, "Body", opBody)

	_, err := d.Edit(claudeB, raw(`{"op":"add_group","name":"x"}`), "")
	wantCode(t, err, model.CodeLockedByOtherClaude)
	_, err = d.Edit(human1, raw(`{"op":"add_group","name":"x"}`), "")
	wantCode(t, err, model.CodeLockedByClaude)
	_, err = d.Paint(human1, "", raw(opTex), "")
	wantCode(t, err, model.CodeLockedByClaude)
	wantCode(t, d.Undo(human1), model.CodeLockedByClaude)
	_, err = d.Acquire(human1, "")
	wantCode(t, err, model.CodeLockedByClaude)
	_, err = d.Acquire(claudeB, "mine")
	wantCode(t, err, model.CodeLockedByOtherClaude)

	// Releasing a lock you do not hold changes nothing.
	if l, err := d.Release(claudeB); err != nil || l.Owner != claudeA.ID {
		t.Fatalf("Release by another Claude: %+v %v", l, err)
	}
	if l, err := d.Release(human1); err != nil || l.Holder != HolderClaude {
		t.Fatalf("Release by the human: %+v %v", l, err)
	}
	if l, _ := d.Release(claudeA); l.Holder != HolderFree {
		t.Fatalf("Release by the holder: %+v", l)
	}

	// The human takes the free lock by editing; any tab counts as the holder.
	mustEdit(t, d, human1, "Move", `{"op":"set","id":"g1","move":[0,1,0]}`)
	mustEdit(t, d, human2, "Move", `{"op":"set","id":"g1","move":[0,1,0]}`)
	if err := d.Undo(human2); err != nil {
		t.Fatal(err)
	}
	_, err = d.Edit(claudeA, raw(`{"op":"add_group","name":"x"}`), "")
	wantCode(t, err, model.CodeLockedByHuman)
	if !strings.Contains(err.Error(), "lock_request") {
		t.Fatalf("LOCKED_BY_HUMAN message does not suggest lock_request: %v", err)
	}
	_, err = d.Acquire(claudeA, "")
	wantCode(t, err, model.CodeLockedByHuman)

	// The human lock expires after human_seconds without activity.
	e.clk.Add(40 * time.Second)
	d.Touch(human2)
	e.clk.Add(40 * time.Second)
	e.mgr.Tick(e.clk.Now())
	if d.Lock().Holder != HolderHuman {
		t.Fatal("human lock expired despite the touch")
	}
	e.clk.Add(20 * time.Second)
	e.mgr.Tick(e.clk.Now())
	if d.Lock().Holder != HolderFree {
		t.Fatal("human lock did not expire")
	}
}

func TestLockTimeoutsFromConfig(t *testing.T) {
	e := newEnv(t)
	e.ws.Config.Lock = workspace.LockConfig{ClaudeSeconds: 5, HumanSeconds: 7}
	d := e.create("entity/wolf")
	if l, _ := d.Acquire(claudeA, "x"); l.ExpiresIn != 5 {
		t.Fatalf("claude lock = %+v", l)
	}
	d.Release(claudeA)
	if l, _ := d.Acquire(human1, ""); l.ExpiresIn != 7 {
		t.Fatalf("human lock = %+v", l)
	}
	e.clk.Add(7 * time.Second)
	if d.Lock().Holder != HolderFree {
		t.Fatal("lock did not expire on read")
	}
}

func TestAcquireAndRequest(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)

	// A request while the lock is free or Claude's does nothing.
	if l, err := d.Request(claudeA, "please"); err != nil || l.Requested {
		t.Fatalf("Request on a free lock: %+v %v", l, err)
	}
	if l, err := d.Acquire(claudeA, "Painting the head"); err != nil || l.Holder != HolderClaude || l.Label != "Painting the head" {
		t.Fatalf("Acquire: %+v %v", l, err)
	}
	if l, _ := d.Request(claudeA, "please"); l.Requested {
		t.Fatal("request while holding")
	}
	d.Release(claudeA)
	rec.take()

	mustEdit(t, d, human1, "", opBody)
	l, err := d.Request(claudeA, "  I need to fix the tail  ")
	if err != nil || !l.Requested || l.RequestNote != "I need to fix the tail" || l.Holder != HolderHuman {
		t.Fatalf("Request: %+v %v", l, err)
	}
	evs := only(rec.take(), EventLock)
	if len(evs) != 2 || !evs[1].Lock.Requested { // acquired by the edit, then requested
		t.Fatalf("lock events = %+v", evs)
	}
	// The request lasts while the human edits and ends with the human lock.
	mustEdit(t, d, human1, "", `{"op":"add_group","name":"head"}`)
	if !d.Lock().Requested {
		t.Fatal("request cleared by an edit")
	}
	if l, _ := d.Release(human1); l.Requested || l.RequestNote != "" || l.Holder != HolderFree {
		t.Fatalf("after release: %+v", l)
	}
	_, err = d.Request(human1, "x")
	wantCode(t, err, model.CodeInvalidOp)
}

func TestForceTakeAndLockLost(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	mustEdit(t, d, claudeA, "Body", opBody, opTorso)
	rev := d.Rev()

	_, err := d.ForceTake(claudeB)
	wantCode(t, err, model.CodeInvalidOp)
	l, err := d.ForceTake(human1)
	if err != nil || l.Holder != HolderHuman || l.Owner != "" || l.ExpiresIn != 60 {
		t.Fatalf("ForceTake: %+v %v", l, err)
	}
	mustEdit(t, d, human1, "Move c1", `{"op":"set","id":"c1","move":[1,0,0]}`)
	mustPaint(t, d, human1, "", "Paint t1", opTex, `{"op":"rect","x":0,"y":0,"w":2,"h":2,"color":"#ff0000"}`)

	if _, ok := d.ClaimLockLost(claudeB); ok {
		t.Fatal("LOCK_LOST for a connection that did not hold the lock")
	}
	if _, ok := d.ClaimLockLost(human1); ok {
		t.Fatal("LOCK_LOST for the human")
	}
	summary, ok := d.ClaimLockLost(claudeA)
	if !ok {
		t.Fatal("no LOCK_LOST notice")
	}
	for _, want := range []string{"While you did not hold the lock: ", "rev 2 human: Move c1 (~ c1 torso", "rev 3 human: Paint t1 (", "now rev 3"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary %q does not contain %q", summary, want)
		}
	}
	if _, ok := d.ClaimLockLost(claudeA); ok {
		t.Fatal("LOCK_LOST twice")
	}
	if rev != 1 {
		t.Fatalf("rev before the take = %d", rev)
	}

	// Without ClaimLockLost, the next edit reports LOCK_LOST once.
	d.Release(human1)
	mustEdit(t, d, claudeA, "Again", `{"op":"add_group","name":"head"}`)
	d.ForceTake(human1)
	_, err = d.Edit(claudeA, raw(`{"op":"add_group","name":"tail"}`), "")
	wantCode(t, err, model.CodeLockLost)
	if !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("LOCK_LOST message = %v", err)
	}
	_, err = d.Edit(claudeA, raw(`{"op":"add_group","name":"tail"}`), "")
	wantCode(t, err, model.CodeLockedByHuman)
	if d.Model().Group("g3") != nil {
		t.Fatal("an edit was applied while the lock was lost")
	}

	// ForceTake of a free lock simply gives it to the human.
	d.Release(human1)
	if l, _ := d.ForceTake(human2); l.Holder != HolderHuman {
		t.Fatalf("ForceTake of a free lock = %+v", l)
	}
	if _, ok := d.ClaimLockLost(claudeA); ok {
		t.Fatal("LOCK_LOST after taking a free lock")
	}
}

func TestLostSummaryLimit(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	d.Acquire(claudeA, "x")
	d.ForceTake(human1)
	for i := range 25 {
		mustEdit(t, d, human1, "step", `{"op":"add_group","name":"g`+string(rune('a'+i))+`"}`)
	}
	s, ok := d.ClaimLockLost(claudeA)
	if !ok || !strings.Contains(s, "5 earlier changes; rev 6 human: step") || strings.Count(s, "rev ") != 21 {
		t.Fatalf("summary = %q", s)
	}
}

func TestLockEventsOnlyOnChange(t *testing.T) {
	e := newEnv(t)
	d := e.create("entity/wolf")
	rec := subscribe(t, d)
	d.Acquire(human1, "")
	d.Acquire(human2, "") // same holder, same clock: nothing changes
	d.Touch(human1)
	if evs := rec.take(); !slices.Equal(typesOf(evs), []string{EventLock}) {
		t.Fatalf("events = %v", typesOf(evs))
	}
	e.clk.Add(time.Second)
	d.Touch(human1)
	if evs := rec.take(); len(evs) != 1 || evs[0].Lock.ExpiresIn != 60 {
		t.Fatalf("touch events = %+v", evs)
	}
}
