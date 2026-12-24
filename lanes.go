package fluxer

import (
	"context"
	"sync"
)

// Above this the client stops reading instead of using unlimited memory.
const maxPending = 4096

// Same key: in order, otherwise parallel. Goroutines only exist while there is work.
type lanes struct {
	mu      sync.Mutex
	active  map[uint64]*lane
	idle    []*lane       // finished lanes for reuse
	pending chan struct{} // holds one slot per waiting task
	slots   chan struct{} // nil: any number at the same time
	serial  bool
	wg      sync.WaitGroup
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

func (l *lanes) init(workers int) {
	l.active = make(map[uint64]*lane)
	l.pending = make(chan struct{}, maxPending)
	if workers == 1 {
		l.serial = true
	} else if workers > 1 {
		l.slots = make(chan struct{}, workers)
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
	l.wg.Add(1)
	go l.work(c, ln)
}

func (l *lanes) work(c *Client, ln *lane) {
	defer l.wg.Done()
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
			if l.slots != nil {
				l.slots <- struct{}{}
			}
			c.runTask(batch[i])
			if l.slots != nil {
				<-l.slots
			}
			if !batch[i].free {
				<-l.pending
			}
			batch[i] = task{}
		}
	}
}
