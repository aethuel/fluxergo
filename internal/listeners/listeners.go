// Package listeners keeps handlers in lists that can be read without a lock, and calls them.
package listeners

import (
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Entry is one registered handler.
type Entry struct {
	Fn   any
	once bool
}

// List is never modified, only replaced. The zero value is empty.
type List struct {
	mu      sync.Mutex
	entries atomic.Pointer[[]*Entry]
}

// Add registers a handler; the returned function removes it.
func (l *List) Add(fn any, once bool) (off func()) {
	e := &Entry{fn, once}
	l.change(func(list []*Entry) []*Entry { return append(list, e) })
	return func() {
		l.change(func(list []*Entry) []*Entry { return slices.DeleteFunc(list, func(x *Entry) bool { return x == e }) })
	}
}

// Remove removes the handler, the newest one if it was registered several times. It reports whether it was there.
func (l *List) Remove[H any](handler H) (found bool) {
	l.change(func(list []*Entry) []*Entry {
		for i, e := range slices.Backward(list) {
			if found = Same(e.Fn.(H), handler); found {
				return slices.Delete(list, i, i+1)
			}
		}
		return list
	})
	return found
}

// Same reports whether two variables hold the same function, like === in JavaScript. Go only compares functions with nil.
func Same[F any](a, b F) bool {
	return *(*unsafe.Pointer)(unsafe.Pointer(&a)) == *(*unsafe.Pointer)(unsafe.Pointer(&b))
}

// Clear removes all handlers.
func (l *List) Clear() { l.change(func([]*Entry) []*Entry { return nil }) }

// All returns the handlers and keeps those for a single call.
func (l *List) All() []*Entry {
	if p := l.entries.Load(); p != nil {
		return *p
	}
	return nil
}

// Any reports whether there are handlers.
func (l *List) Any() bool { return l.entries.Load() != nil }

func isOnce(e *Entry) bool { return e.once }

// Take returns the handlers to call now. Those for a single call are gone afterwards.
func (l *List) Take() (list []*Entry) {
	if list = l.All(); !slices.ContainsFunc(list, isOnce) {
		return list
	}
	l.change(func(all []*Entry) []*Entry { // somebody else could take them at the same time
		list = slices.Clone(all)
		return slices.DeleteFunc(all, isOnce)
	})
	return list
}

func (l *List) change(fn func(copied []*Entry) []*Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if next := fn(slices.Clone(l.All())); len(next) > 0 {
		l.entries.Store(&next)
	} else {
		l.entries.Store(nil)
	}
}
