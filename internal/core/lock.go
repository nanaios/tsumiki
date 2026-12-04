package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/nanaios/tsumiki/internal/model"
)

// maxLostLines is the number of op log entries listed in a LOCK_LOST
// summary (the newest ones).
const maxLostLines = 20

// lockData is the internal lock state of a document.
type lockData struct {
	holder    string // HolderFree, HolderClaude or HolderHuman
	owner     string // Claude connection key
	label     string
	expires   time.Time
	requested bool
	note      string
}

// claudeTTL and humanTTL are the lock timeouts from the workspace config.
func (d *Document) claudeTTL() time.Duration {
	return time.Duration(max(1, d.mgr.ws.Config.Lock.ClaudeSeconds)) * time.Second
}

func (d *Document) humanTTL() time.Duration {
	return time.Duration(max(1, d.mgr.ws.Config.Lock.HumanSeconds)) * time.Second
}

// lockStateLocked returns the public lock state at now.
func (d *Document) lockStateLocked(now time.Time) LockState {
	l := d.lock
	s := LockState{Holder: l.holder, Owner: l.owner, Label: l.label, Requested: l.requested, RequestNote: l.note}
	if l.holder != HolderFree {
		s.ExpiresAt = l.expires
		s.ExpiresIn = max(0, l.expires.Sub(now).Seconds())
	}
	return s
}

// setLockLocked changes the lock and queues EventLock when anything
// changed. A pending request ends with the human lock.
func (d *Document) setLockLocked(l lockData, now time.Time) {
	if l.holder == HolderFree {
		l = lockData{holder: HolderFree}
	}
	if l.holder != HolderHuman {
		l.requested, l.note = false, ""
	}
	if l.holder != HolderClaude {
		l.owner = ""
	}
	if l == d.lock {
		return
	}
	d.lock = l
	d.queueLocked(Event{Type: EventLock}, now, nil, nil)
}

// expireLocked releases a lock whose holder stayed idle too long.
func (d *Document) expireLocked(now time.Time) {
	if d.lock.holder != HolderFree && !now.Before(d.lock.expires) {
		d.setLockLocked(lockData{holder: HolderFree}, now)
	}
}

// expireLock is expireLocked for Manager.Tick.
func (d *Document) expireLock(now time.Time) {
	d.mu.Lock()
	d.expireLocked(now)
	d.mu.Unlock()
	d.after()
}

// holdsLocked reports whether a holds the lock.
func (d *Document) holdsLocked(a Actor) bool {
	switch a.Kind {
	case Claude:
		return d.lock.holder == HolderClaude && d.lock.owner == a.ID
	case Human:
		return d.lock.holder == HolderHuman
	}
	return false
}

// claimLocked checks that a may change the model and takes or extends its
// lock. label (if not empty) becomes Claude's lock label; gen makes a label
// when Claude takes a free lock without one (nil = none).
func (d *Document) claimLocked(a Actor, label string, gen func() string, now time.Time) error {
	switch a.Kind {
	case Claude:
		if rev, ok := d.lost[a.ID]; ok {
			delete(d.lost, a.ID)
			return model.Errf(model.CodeLockLost, "the human took over the lock, so this call changed nothing. %s", d.lostSummaryLocked(rev))
		}
		switch d.lock.holder {
		case HolderFree:
			if label == "" && gen != nil {
				label = gen()
			}
			d.setLockLocked(lockData{holder: HolderClaude, owner: a.ID, label: clip(label, 200), expires: now.Add(d.claudeTTL())}, now)
		case HolderClaude:
			if d.lock.owner != a.ID {
				return model.Errf(model.CodeLockedByOtherClaude, "another Claude session is editing %s (%s); wait until it finishes or its lock expires", d.id, d.lockLabelLocked())
			}
			l := d.lock
			l.expires = now.Add(d.claudeTTL())
			if label != "" {
				l.label = clip(label, 200)
			}
			d.setLockLocked(l, now)
		case HolderHuman:
			return model.Errf(model.CodeLockedByHuman, "the human is editing %s in the editor; ask them, or ask for the lock with model action lock_request", d.id)
		}
	case Human:
		switch d.lock.holder {
		case HolderFree:
			d.setLockLocked(lockData{holder: HolderHuman, expires: now.Add(d.humanTTL())}, now)
		case HolderHuman:
			l := d.lock
			l.expires = now.Add(d.humanTTL())
			d.setLockLocked(l, now)
		case HolderClaude:
			return model.Errf(model.CodeLockedByClaude, "Claude is editing %s (%s)", d.id, d.lockLabelLocked())
		}
	default:
		return model.Errf(model.CodeInvalidOp, "unknown actor kind %q", a.Kind)
	}
	return nil
}

// lockLabelLocked describes the current holder's activity for messages.
func (d *Document) lockLabelLocked() string {
	if d.lock.label == "" {
		return "no label"
	}
	return d.lock.label
}

// lostSummaryLocked lists the op log entries after rev for a LOCK_LOST
// notice: "While you did not hold the lock: rev 13 human: Move c3; ...".
func (d *Document) lostSummaryLocked(rev int) string {
	var items []string
	skipped := 0
	for _, e := range d.oplog {
		if e.Rev <= rev {
			continue
		}
		item := fmt.Sprintf("rev %d %s: %s", e.Rev, e.Actor.Kind, e.Label)
		if e.Summary != "" && e.Summary != e.Label {
			item += " (" + e.Summary + ")"
		}
		items = append(items, item)
	}
	if len(items) > maxLostLines {
		skipped = len(items) - maxLostLines
		items = items[skipped:]
	}
	if len(items) == 0 {
		return fmt.Sprintf("While you did not hold the lock, nothing was changed (still rev %d).", d.rev)
	}
	s := "While you did not hold the lock: "
	if skipped > 0 {
		s += fmt.Sprintf("%d earlier changes; ", skipped)
	}
	return s + strings.Join(items, "; ") + fmt.Sprintf(" (now rev %d)", d.rev)
}

// Lock returns the current lock state.
func (d *Document) Lock() LockState {
	d.mu.Lock()
	now := d.mgr.now()
	d.expireLocked(now)
	s := d.lockStateLocked(now)
	d.mu.Unlock()
	d.after()
	return s
}

// Acquire takes the lock explicitly (Claude's lock_acquire, or a human who
// starts dragging). It extends the lock if a already holds it.
func (d *Document) Acquire(a Actor, label string) (LockState, error) {
	d.mu.Lock()
	now := d.mgr.now()
	err := d.usableLocked()
	if err == nil {
		d.expireLocked(now)
		d.markAccessLocked(now)
		err = d.claimLocked(a, label, nil, now)
	}
	s := d.lockStateLocked(now)
	d.mu.Unlock()
	d.after()
	return s, err
}

// Release gives the lock up if a holds it (Claude's lock_release, or the
// human's "Give to Claude" button). Releasing a lock you do not hold is not
// an error; the state is returned unchanged.
func (d *Document) Release(a Actor) (LockState, error) {
	d.mu.Lock()
	now := d.mgr.now()
	d.expireLocked(now)
	d.markAccessLocked(now)
	if d.holdsLocked(a) {
		d.setLockLocked(lockData{holder: HolderFree}, now)
	}
	s := d.lockStateLocked(now)
	d.mu.Unlock()
	d.after()
	return s, nil
}

// Request records Claude's request for the lock while the human holds it
// (shown in the editor). When the lock is free it does nothing and returns
// the state (Claude should use Acquire); when Claude already holds it, same.
func (d *Document) Request(a Actor, note string) (LockState, error) {
	d.mu.Lock()
	now := d.mgr.now()
	var err error
	if a.Kind != Claude {
		err = model.Errf(model.CodeInvalidOp, "only Claude can request the lock")
	} else {
		d.expireLocked(now)
		d.markAccessLocked(now)
		if d.lock.holder == HolderHuman {
			l := d.lock
			l.requested = true
			l.note = clip(strings.TrimSpace(note), 200)
			d.setLockLocked(l, now)
		}
	}
	s := d.lockStateLocked(now)
	d.mu.Unlock()
	d.after()
	return s, err
}

// ForceTake gives the lock to the human even if Claude holds it (after the
// confirmation dialog). The Claude connection that lost it gets LOCK_LOST
// with a summary of the changes on its next call.
func (d *Document) ForceTake(a Actor) (LockState, error) {
	d.mu.Lock()
	now := d.mgr.now()
	err := d.usableLocked()
	if err == nil && a.Kind != Human {
		err = model.Errf(model.CodeInvalidOp, "only the human can take the lock over")
	}
	if err == nil {
		d.expireLocked(now)
		d.markAccessLocked(now)
		if d.lock.holder == HolderClaude {
			if _, pending := d.lost[d.lock.owner]; !pending {
				d.lost[d.lock.owner] = d.rev
			}
		}
		l := lockData{holder: HolderHuman, expires: now.Add(d.humanTTL())}
		if d.lock.holder == HolderHuman {
			l.requested, l.note = d.lock.requested, d.lock.note
		}
		d.setLockLocked(l, now)
	}
	s := d.lockStateLocked(now)
	d.mu.Unlock()
	d.after()
	return s, err
}

// ClaimLockLost returns, once, the pending LOCK_LOST notice of a Claude
// connection for this document (summary of the changes since the lock was
// taken). The MCP layer calls it at the start of every tool call on the
// model.
func (d *Document) ClaimLockLost(a Actor) (summary string, ok bool) {
	if a.Kind != Claude {
		return "", false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	rev, ok := d.lost[a.ID]
	if !ok {
		return "", false
	}
	delete(d.lost, a.ID)
	return d.lostSummaryLocked(rev), true
}

// Touch records activity: it extends the actor's lock if it holds it and
// marks the document as recently accessed.
func (d *Document) Touch(a Actor) {
	d.mu.Lock()
	now := d.mgr.now()
	d.expireLocked(now)
	d.markAccessLocked(now)
	if d.holdsLocked(a) {
		l := d.lock
		if a.Kind == Claude {
			l.expires = now.Add(d.claudeTTL())
		} else {
			l.expires = now.Add(d.humanTTL())
		}
		d.setLockLocked(l, now)
	}
	d.mu.Unlock()
	d.after()
}
