package fluxer

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
)

// Event describes an event along with the type its handlers receive.
// See Events for the available ones.
type Event[T any] struct {
	info *eventInfo
	_    [0]T // records the type for tools, takes no memory
}

// Name is the gateway name of the event, e.g. "MESSAGE_CREATE".
func (e Event[T]) Name() string { return e.info.name }

type eventInfo struct {
	id     int
	name   string
	cache  Cache                        // parts of the cache this event maintains
	people bool                         // contains users, needed for UserUpdate
	always bool                         // processed even without a handler
	also   func(*Client) bool           // does a derived event need this one?
	handle func(c *Client, data []byte) // decodes, updates the cache, calls handlers
	wake   func(c *Client, data []byte) // serves WaitFor
}

// needs reports whether an event is needed even without a handler.
func (c *Client) needs(i *eventInfo) bool {
	return c.cache.has(i.cache) || i.always || i.people && c.tracksUsers() || i.also != nil && i.also(c)
}

const maxEvents = 128

var (
	eventCount  int
	eventByName = make(map[string]*eventInfo, maxEvents)
)

// define creates an event. sync updates the cache before the handlers run and may
// replace the value they receive.
func define[T any](name string, what Cache, sync func(*Client, T) T) Event[T] {
	_, people := any(*new(T)).(carrier)
	info := &eventInfo{id: eventCount, name: name, cache: what, people: people}
	eventCount++
	eventByName[name] = info
	info.handle = func(c *Client, data []byte) {
		ls := c.events.take(info.id)
		if len(ls) == 0 && !c.needs(info) {
			return
		}
		v, ok := decode[T](c, info, data)
		if !ok {
			return
		}
		if sync != nil {
			v = sync(c, v)
		}
		run(c, info, ls, v)
		if people {
			c.observe(v)
		}
	}
	info.wake = func(c *Client, data []byte) {
		if v, ok := decode[T](c, info, data); ok {
			for _, w := range c.events.waiting(info.id) {
				call(c, info, w.(func(T)), v)
			}
		}
	}
	return Event[T]{info: info}
}

// internal creates an event that the client emits itself.
func internal[T any](name string) Event[T] {
	info := &eventInfo{id: eventCount, name: name}
	eventCount++
	return Event[T]{info: info}
}

func decode[T any](c *Client, info *eventInfo, data []byte) (v T, ok bool) {
	if raw, isRaw := any(&v).(*RawJSON); isRaw {
		*raw = bytes.Clone(data) // data belongs to the reused buffer
		return v, true
	}
	err := jsonv2.Unmarshal(data, &v, c.REST.DecodeOptions())
	if string(data) == "null" && reflect.TypeFor[T]().Kind() == reflect.Pointer {
		err = errors.New("no data") // handlers never receive nil
	}
	if err != nil {
		c.emit(eventError, fmt.Errorf("fluxer: read %s: %w", info.name, err))
		return v, false
	}
	if b, isBinder := any(v).(binder); isBinder {
		b.bind(c)
	}
	return v, true
}

type listener struct {
	id   uint64
	once bool
	fn   any
}

// Reading needs no lock: the lists are never modified, only replaced.
type emitter struct {
	mu        sync.Mutex
	nextID    uint64
	listeners [maxEvents]atomic.Pointer[[]listener]
	waiters   [maxEvents]atomic.Pointer[[]listener]
}

// On registers a handler; the returned function removes it. Events of one guild run in order,
// different guilds run in parallel, so shared data needs a sync.Mutex.
func (c *Client) On[T any](ev Event[T], handler func(T)) (off func()) {
	return c.events.add(&c.events.listeners[ev.info.id], handler, false)
}

// Once is like On, but the handler is called only once.
func (c *Client) Once[T any](ev Event[T], handler func(T)) (off func()) {
	return c.events.add(&c.events.listeners[ev.info.id], handler, true)
}

// Watch calls fn directly in the read loop, before the handlers. fn must return
// immediately. Normal bots want On.
func (c *Client) Watch[T any](ev Event[T], fn func(T)) (off func()) {
	return c.events.add(&c.events.waiters[ev.info.id], fn, false)
}

// WaitFor waits for the next event for which match returns true (nil: the very next one).
// It also works inside a handler, for example to wait for an answer.
func (c *Client) WaitFor[T any](ctx context.Context, ev Event[T], match func(T) bool) (T, error) {
	found := make(chan T, 1)
	off := c.events.add(&c.events.waiters[ev.info.id], func(v T) {
		if match == nil || match(v) {
			select {
			case found <- v:
			default:
			}
		}
	}, false)
	defer off()
	select {
	case v := <-found:
		return v, nil
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func (e *emitter) add(list *atomic.Pointer[[]listener], fn any, once bool) func() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextID++
	id := e.nextID
	next := append(slices.Clip(load(list)), listener{id, once, fn})
	list.Store(&next)
	return func() { e.remove(list, func(l listener) bool { return l.id == id }) }
}

func load(list *atomic.Pointer[[]listener]) []listener {
	if p := list.Load(); p != nil {
		return *p
	}
	return nil
}

func (e *emitter) remove(list *atomic.Pointer[[]listener], drop func(listener) bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(load(list)), drop)
	if len(next) == 0 {
		list.Store(nil)
		return
	}
	list.Store(&next)
}

func isOnce(l listener) bool { return l.once }

func (e *emitter) take(id int) []listener {
	list := &e.listeners[id]
	ls := load(list)
	if !slices.ContainsFunc(ls, isOnce) {
		return ls
	}
	e.mu.Lock() // two shards could access it at the same time
	ls = load(list)
	next := slices.DeleteFunc(slices.Clone(ls), isOnce)
	list.Store(&next)
	e.mu.Unlock()
	return ls
}

func (e *emitter) has(id int) bool { return len(load(&e.listeners[id])) > 0 }

func (e *emitter) waiting(id int) []any {
	var out []any
	for _, l := range load(&e.waiters[id]) {
		out = append(out, l.fn)
	}
	return out
}

func (c *Client) emit[T any](ev Event[T], value T) {
	for _, w := range c.events.waiting(ev.info.id) {
		call(c, ev.info, w.(func(T)), value)
	}
	run(c, ev.info, c.events.take(ev.info.id), value)
}

func run[T any](c *Client, info *eventInfo, ls []listener, value T) {
	for _, l := range ls {
		call(c, info, l.fn.(func(T)), value)
	}
}

// A panic in a handler or in the condition of WaitFor must not take down the whole bot.
func call[T any](c *Client, info *eventInfo, fn func(T), value T) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("fluxer: panic in event handler", "event", info.name, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	fn(value)
}
