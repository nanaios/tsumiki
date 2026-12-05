package core

import (
	"image"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nanaios/tsumiki/internal/bbmodel"
	"github.com/nanaios/tsumiki/internal/model"
)

// subscriber is one Subscribe registration.
type subscriber struct {
	fn        func(Event)
	cancelled atomic.Bool
}

// queued is an event waiting for delivery. It goes to the subscribers that
// were registered when it was queued. Its document and full textures are
// encoded at delivery (without the state lock): the model and images are
// never modified once committed.
type queued struct {
	ev    Event
	subs  []*subscriber
	model *model.Model // for Event.Doc (nil = no Doc)
	fulls []fullImage  // for Event.Full
}

// queueLocked completes ev with the current state (revision, history, lock,
// saved flag) and queues it for delivery after the state lock is released.
func (d *Document) queueLocked(ev Event, now time.Time, m *model.Model, fulls []fullImage) {
	ev.Rev = d.rev
	ev.History = d.hist.state()
	ev.Lock = d.lockStateLocked(now)
	ev.Saved = d.savedLocked()
	if len(d.subs) == 0 {
		return
	}
	d.pending = append(d.pending, queued{ev: ev, subs: d.subs, model: m, fulls: fulls})
}

// Subscribe registers fn for this document's events. Events are delivered
// in order, synchronously, after the state lock is released; fn must not
// block and must not call back into the Document (copy and enqueue). It
// returns a cancel function.
//
// fn receives the events of the changes made after Subscribe returns. It
// may still be called once while cancel runs on another goroutine.
func (d *Document) Subscribe(fn func(Event)) (cancel func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.subscribeLocked(fn)
}

func (d *Document) subscribeLocked(fn func(Event)) func() {
	s := &subscriber{fn: fn}
	// d.subs is replaced, never changed in place: queued events keep the
	// list they were queued with.
	d.subs = append(slices.Clip(d.subs), s)
	var once sync.Once
	return func() {
		once.Do(func() {
			s.cancelled.Store(true)
			d.mu.Lock()
			i := slices.Index(d.subs, s)
			if i >= 0 {
				d.subs = slices.Delete(slices.Clone(d.subs), i, i+1)
			}
			d.mu.Unlock()
		})
	}
}

// flush delivers the queued events in order. Deliveries are serialized, so
// events reach every subscriber in the order they were queued even when
// several goroutines change the document at once.
func (d *Document) flush() {
	d.deliverMu.Lock()
	defer d.deliverMu.Unlock()
	for {
		d.mu.Lock()
		batch := d.pending
		d.pending = nil
		d.mu.Unlock()
		if len(batch) == 0 {
			return
		}
		for _, q := range batch {
			ev := q.ev
			if q.model != nil {
				ev.Doc = q.model.Doc()
			}
			for _, f := range q.fulls {
				data, err := encodePNG(f.img)
				if err != nil {
					d.mgr.log.Error("encoding a texture for the editor failed", "model", d.id, "texture", f.id, "error", err)
					continue
				}
				b := f.img.Bounds()
				ev.Full = append(ev.Full, TexFull{Texture: f.id, W: b.Dx(), H: b.Dy(), PNG: data})
			}
			for _, s := range q.subs {
				if !s.cancelled.Load() {
					s.fn(ev)
				}
			}
		}
	}
}

// encodePNG encodes a texture image as PNG.
func encodePNG(img *image.NRGBA) ([]byte, error) { return bbmodel.EncodePNG(img) }
