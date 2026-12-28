package voice

import (
	"context"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/aethuel/fluxergo/internal/listeners"
)

// Stateful is something EntersState can wait for: an AudioPlayer or a VoiceConnection.
type Stateful[K comparable] interface {
	enters(ctx context.Context, status K) error
}

// EntersState waits until a player or a connection is in this state, and returns at once if it already is.
// With a ctx that has a time limit, it waits no longer than that.
func EntersState[K comparable](ctx context.Context, target Stateful[K], status K) error {
	return target.enters(ctx, status)
}

// machine is a state that others can listen to and wait for. mu also protects what belongs to the state in the outer type.
type machine[K comparable, S any] struct {
	mu        sync.Mutex
	state     S
	changed   chan struct{} // closed with the next change
	listeners []*stateListener[K, S]
	waiting   []stateWaiter[K]
	events    queue // handlers begin one after another and hold up nobody
	kind      func(S) K
	final     *K // after this one no other comes
	log       func() *slog.Logger
}

type stateListener[K comparable, S any] struct {
	only *K // nil: every change
	fn   func(old, now S)
}

type stateWaiter[K comparable] struct {
	status K
	there  chan error
}

func newMachine[K comparable, S any](state S, kind func(S) K, log func() *slog.Logger) machine[K, S] {
	return machine[K, S]{state: state, kind: kind, log: log, changed: make(chan struct{})}
}

// become changes the state. mu must be held. again tells the handlers even if the status stays the same.
func (m *machine[K, S]) become(now S, again bool) {
	old, was, is := m.state, m.kind(m.state), m.kind(now)
	m.state = now
	close(m.changed)
	m.changed = make(chan struct{})
	m.waiting = slices.DeleteFunc(m.waiting, func(w stateWaiter[K]) bool {
		switch {
		case w.status == is:
			w.there <- nil
		case m.final != nil && *m.final == is:
			w.there <- ErrDestroyed
		default:
			return false
		}
		return true
	})
	for _, l := range m.listeners {
		if l.only == nil || *l.only == is && (was != is || again) {
			m.tell(func() { l.fn(old, now) })
		}
	}
}

// tell runs a handler after those before it have begun. A panic in it must not take down the whole bot.
func (m *machine[K, S]) tell(handler func()) {
	m.events.do(func() {
		listeners.Call(func() {
			defer func() {
				if r := recover(); r != nil {
					m.log().Error("voice: panic in event handler", "panic", r, "stack", string(debug.Stack()))
				}
			}()
			handler()
		})
	})
}

func (m *machine[K, S]) listen(only *K, fn func(old, now S)) (off func()) {
	l := &stateListener[K, S]{only, fn}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners = append(slices.Clone(m.listeners), l)
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.listeners = slices.DeleteFunc(slices.Clone(m.listeners), func(x *stateListener[K, S]) bool { return x == l })
	}
}

// forget removes a handler of listen for one status.
func (m *machine[K, S]) forget(only K, fn func(old, now S)) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, l := range slices.Backward(m.listeners) {
		if l.only != nil && *l.only == only && listeners.Same(l.fn, fn) {
			m.listeners = slices.Delete(slices.Clone(m.listeners), i, i+1)
			return true
		}
	}
	return false
}

func (m *machine[K, S]) enters(ctx context.Context, status K) error {
	m.mu.Lock()
	is := m.kind(m.state)
	if is == status {
		m.mu.Unlock()
		return nil
	}
	if m.final != nil && *m.final == is {
		m.mu.Unlock()
		return ErrDestroyed
	}
	w := stateWaiter[K]{status, make(chan error, 1)}
	m.waiting = append(m.waiting, w)
	m.mu.Unlock()
	select {
	case err := <-w.there:
		return err
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.waiting = slices.DeleteFunc(m.waiting, func(x stateWaiter[K]) bool { return x.there == w.there })
	select {
	case err := <-w.there: // just in time
		return err
	default:
		return ctx.Err()
	}
}

// hooks are the handlers for one kind of event.
type hooks[F any] struct {
	mu   sync.Mutex
	list []*F
}

func (h *hooks[F]) add(fn F) (off func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.list = append(slices.Clone(h.list), &fn)
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.list = slices.DeleteFunc(slices.Clone(h.list), func(x *F) bool { return x == &fn })
	}
}

func (h *hooks[F]) all() []*F {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.list
}

func first[T any](list []T) (v T) {
	if len(list) > 0 {
		return list[0]
	}
	return v
}
