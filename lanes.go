package fluxer

import (
	"context"
	"sync"

	"github.com/aethuel/fluxergo/internal/listeners"
)

// Above this the client stops reading instead of using unlimited memory.
const maxPending = 4096

// Same key: in order, otherwise parallel. Goroutines only exist while there is work.
type lanes struct {
	mu      sync.Mutex
	active  map[uint64]*lane
	idle    []*lane       // finished lanes for reuse
	pending chan struct{} // holds one slot per waiting task
	slots   chan struct{} // one for each running handler, nil: any number at the same time
	serial  bool          // a single lane for everything
	strict  bool          // a lane waits until a handler is done
	running tally
}

type lane struct {
	key   uint64
	queue []task
	spare []task
}

type task struct {
	ev   *eventInfo
	buf  *buffer
	data []byte
	run  func() // alternatively: any function
	free bool   // holds no slot in pending: a handler queued it and must not wait for itself
}

func (l *lanes) init(o *ClientOptions) {
	l.active = make(map[uint64]*lane)
	l.pending = make(chan struct{}, maxPending)
	l.serial = o.Workers == 1
	l.strict = l.serial || o.Sequential
	if o.Workers > 1 {
		l.slots = make(chan struct{}, o.Workers)
	}
}

func (l *lanes) push(ctx context.Context, c *Client, key uint64, t task) error {
	select {
	case l.pending <- struct{}{}:
	default:
		select {
		case l.pending <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	l.add(c, key, t)
	return nil
}

func (l *lanes) add(c *Client, key uint64, t task) {
	if l.serial {
		key = 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if ln := l.active[key]; ln != nil {
		ln.queue = append(ln.queue, t)
		return
	}
	var ln *lane
	if n := len(l.idle); n > 0 {
		ln, l.idle = l.idle[n-1], l.idle[:n-1]
	} else {
		ln = &lane{}
	}
	ln.key = key
	ln.queue = append(ln.queue, t)
	l.active[key] = ln
	l.running.add(1)
	go l.work(c, ln)
}

func (l *lanes) work(c *Client, ln *lane) {
	defer l.running.add(-1)
	for {
		l.mu.Lock()
		batch := ln.queue
		if len(batch) == 0 {
			delete(l.active, ln.key)
			if len(l.idle) < 64 && cap(ln.queue) <= 64 {
				l.idle = append(l.idle, ln)
			}
			l.mu.Unlock()
			return
		}
		ln.queue, ln.spare = ln.spare[:0], batch
		l.mu.Unlock()
		for i := range batch {
			c.runTask(batch[i])
			if !batch[i].free {
				<-l.pending
			}
			batch[i] = task{}
		}
	}
}

// handle runs a handler of an event in a lane.
func (l *lanes) handle(handler func()) {
	if l.slots == nil {
		l.call(handler)
		return
	}
	l.slots <- struct{}{}
	l.call(func() {
		defer func() { <-l.slots }()
		handler()
	})
}

// call runs a handler anywhere. It takes no slot, because it may be another handler that waits for it.
func (l *lanes) call(handler func()) {
	if l.strict {
		handler()
		return
	}
	l.running.add(1)
	listeners.Call(func() {
		defer l.running.add(-1)
		handler()
	})
}

// tally counts what is running. Unlike with a sync.WaitGroup, something may begin while somebody waits.
type tally struct {
	mu   sync.Mutex
	n    int
	none chan struct{} // closed when nothing runs any more, only there while somebody waits
}

func (t *tally) add(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n += n; t.n == 0 && t.none != nil {
		close(t.none)
		t.none = nil
	}
}

func (t *tally) wait() {
	t.mu.Lock()
	if t.n == 0 {
		t.mu.Unlock()
		return
	}
	if t.none == nil {
		t.none = make(chan struct{})
	}
	none := t.none
	t.mu.Unlock()
	<-none
}
