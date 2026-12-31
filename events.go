package fluxer

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"

	"github.com/aethuel/fluxergo/internal/listeners"
)

// Event is something that happens. H is what a handler for it looks like, see Events for all of them.
type Event[H any] struct {
	info *eventInfo
	_    [0]H // only for the compiler, takes no memory
}

// Name is how the gateway calls the event, for example "MESSAGE_CREATE".
func (e Event[H]) Name() string { return e.info.name }

func (e Event[H]) about() *eventInfo { return e.info }

type eventInfo struct {
	id     int
	name   string
	cache  kindSet                      // parts of the cache this event maintains
	always bool                         // processed even without a handler
	also   func(*Client, []byte) bool   // is it needed for something else, too?
	handle func(c *Client, data []byte) // decodes, updates the cache, calls the handlers
	wake   func(c *Client, data []byte) // serves Watch
	data   reflect.Type                 // what the gateway sends, tests compare it with the real data
}

// needs reports whether an event is needed even without a handler.
func (c *Client) needs(i *eventInfo, data []byte) bool {
	return i.always || c.cache.any(i.cache) || i.cache&setOf(kindUsers) != 0 && c.keepsUsers() || i.also != nil && i.also(c, data)
}

const maxEvents = 160

var (
	eventCount  int
	eventByName = make(map[string]*eventInfo, maxEvents)
)

func newInfo(name string, what kindSet) *eventInfo {
	info := &eventInfo{id: eventCount, name: name, cache: what}
	eventCount++
	return info
}

// internal creates an event that the client reports itself.
func internal[H any](name string) Event[H] { return Event[H]{info: newInfo(name, 0)} }

// define creates an event. P is the data of the gateway. sync updates the cache and returns how to call the handlers, nil for not at
// all; peek does the latter for Watch, where the cache has to stay as it is.
func define[P, H any](name string, what kindSet, sync, peek func(*Client, P) func(H)) Event[H] {
	info := newInfo(name, what)
	info.data = reflect.TypeFor[P]()
	eventByName[name] = info
	info.handle = func(c *Client, data []byte) {
		if !c.events.handlers[info.id].Any() && !c.needs(info, data) {
			return
		}
		if p, ok := decode[P](c, info, data); ok {
			if call := sync(c, p); call != nil {
				fire(c, info, c.events.handlers[info.id].Take(), call, c.lanes.handle)
			}
		}
	}
	info.wake = func(c *Client, data []byte) {
		if p, ok := decode[P](c, info, data); ok {
			if call := peek(c, p); call != nil {
				fire(c, info, c.events.watchers[info.id].All(), call, atOnce)
			}
		}
	}
	return Event[H]{info: info}
}

func one[T any](v T) func(func(T))            { return func(h func(T)) { h(v) } }
func two[A, B any](a A, b B) func(func(A, B)) { return func(h func(A, B)) { h(a, b) } }
func three[A, B, C any](a A, b B, c C) func(func(A, B, C)) {
	return func(h func(A, B, C)) { h(a, b, c) }
}

// gives is for events with a single value. open gets it from the data without changing the cache, sync then does that.
func gives[P, T any](name string, what kindSet, open func(*Client, P) T, sync func(*Client, T)) Event[func(T)] {
	return define(name, what, func(c *Client, p P) func(func(T)) {
		v := open(c, p)
		if sync != nil {
			sync(c, v)
		}
		return one(v)
	}, func(c *Client, p P) func(func(T)) { return one(open(c, p)) })
}

func asIs[T any](_ *Client, v T) T { return v }

// plain is for events whose data is the value.
func plain[T any](name string, what kindSet, sync func(*Client, T)) Event[func(T)] {
	return gives(name, what, asIs[T], sync)
}

// changes is for events with the old and the new state. before looks up the old one and may complete the new one with what the
// gateway leaves out.
func changes[P, T any](name string, what kindSet, open func(*Client, P) T, before func(c *Client, now T) (old T), sync func(*Client, T)) Event[func(old, now T)] {
	return define(name, what, func(c *Client, p P) func(func(T, T)) {
		now := open(c, p)
		old := before(c, now)
		sync(c, now)
		return two(old, now)
	}, func(c *Client, p P) func(func(T, T)) {
		now := open(c, p)
		return two(before(c, now), now)
	})
}

// changed is like changes, but only reports real changes. The gateway also sends a member again when only their account has a new
// name, for example.
func changed[T any](name string, what kindSet, before func(c *Client, now *T) (old *T), sync func(*Client, *T), same func(old, now *T) bool) Event[func(old, now *T)] {
	report := func(old, now *T) func(func(old, now *T)) {
		if old != nil && same(old, now) {
			return nil
		}
		return two(old, now)
	}
	return define(name, what, func(c *Client, now *T) func(func(old, now *T)) {
		old := before(c, now)
		sync(c, now)
		return report(old, now)
	}, func(c *Client, now *T) func(func(old, now *T)) { return report(before(c, now), now) })
}

// Some data cannot be read as it is.
type reader interface {
	read(c *Client, data []byte) error
}

func decode[P any](c *Client, info *eventInfo, data []byte) (p P, ok bool) {
	var err error
	switch v := any(&p).(type) {
	case *RawJSON:
		*v = bytes.Clone(data) // data belongs to the reused buffer
	case reader:
		err = v.read(c, data)
	default:
		if err = jsonv2.Unmarshal(data, &p, c.REST.DecodeOptions()); err == nil && string(data) == "null" && reflect.TypeFor[P]().Kind() == reflect.Pointer {
			err = errors.New("no data") // handlers never receive nil
		}
	}
	if err != nil {
		c.report(fmt.Errorf("fluxer: read %s: %w", info.name, err))
		return p, false
	}
	if b, isBinder := any(p).(binder); isBinder {
		b.bind(c)
	}
	return p, true
}

// --- Handlers ---

// Reading needs no lock: the lists are never modified, only replaced.
type emitter struct {
	handlers [maxEvents]listeners.List
	watchers [maxEvents]listeners.List
}

func (e *emitter) listening(events ...*eventInfo) bool {
	for _, i := range events {
		if e.handlers[i.id].Any() || e.watchers[i.id].Any() {
			return true
		}
	}
	return false
}

// On registers a handler; the returned function removes it, and so does Off. Handlers of one guild begin in the order of the events.
// None holds up the others, so shared data needs a sync.Mutex. For changes, old is nil if the client does not know it.
func (c *Client) On[H any](event Event[H], handler H) (off func()) {
	return c.events.handlers[event.info.id].Add(handler, false)
}

// Once is like On, but the handler is called only once.
func (c *Client) Once[H any](event Event[H], handler H) (off func()) {
	return c.events.handlers[event.info.id].Add(handler, true)
}

// Off removes a handler of On or Once and reports whether it was there. It has to be the same function.
// A method like bot.onMessage is a new one every time, so keep it in a variable for both.
func (c *Client) Off[H any](event Event[H], handler H) bool {
	return c.events.handlers[event.info.id].Remove(handler)
}

// AnyEvent is any of Events, whatever its handlers look like.
type AnyEvent interface {
	Name() string
	about() *eventInfo
}

// RemoveAllListeners removes all handlers of these events, without any all handlers of the client.
func (c *Client) RemoveAllListeners(events ...AnyEvent) {
	for _, e := range events {
		c.events.handlers[e.about().id].Clear()
	}
	if len(events) == 0 {
		for i := range c.events.handlers {
			c.events.handlers[i].Clear()
		}
	}
}

// ListenerCount is how many handlers an event has.
func (c *Client) ListenerCount(event AnyEvent) int {
	return len(c.events.handlers[event.about().id].All())
}

// Watch is like On, but calls fn at once when an event comes in, before the handlers and even while one of them is busy. fn must
// return immediately, and what it gets does not show yet in the cache. Normal bots want On.
func (c *Client) Watch[H any](event Event[H], fn H) (off func()) {
	return c.events.watchers[event.info.id].Add(fn, false)
}

// emit reports something the client has noticed itself, in a lane. call says how to call the handlers.
func (c *Client) emit[H any](event Event[H], call func(H)) { c.emitBy(event, call, c.lanes.handle) }

// emitAnywhere is for what may also happen inside a handler.
func (c *Client) emitAnywhere[H any](event Event[H], call func(H)) {
	c.emitBy(event, call, c.lanes.call)
}

func (c *Client) emitBy[H any](event Event[H], call func(H), run func(handler func())) {
	c.emitWatchers(event, call)
	c.emitHandlers(event, call, run)
}

func (c *Client) emitWatchers[H any](event Event[H], call func(H)) {
	fire(c, event.info, c.events.watchers[event.info.id].All(), call, atOnce)
}

func (c *Client) emitHandlers[H any](event Event[H], call func(H), run func(handler func())) {
	fire(c, event.info, c.events.handlers[event.info.id].Take(), call, run)
}

func atOnce(handler func()) { handler() }

func fire[H any](c *Client, info *eventInfo, list []*listeners.Entry, call func(H), run func(handler func())) {
	for _, l := range list {
		run(func() { guard(c, info, call, l.Fn.(H)) })
	}
}

// panicked reports a panic outside of handlers: in a filter, or because the server has sent something broken. What was being done is
// left out.
func (c *Client) panicked(where string, r any) {
	c.log.Error("fluxer: panic", "in", where, "panic", r, "stack", string(debug.Stack()))
	c.report(fmt.Errorf("fluxer: panic in %s: %v", where, r))
}

// A panic in a handler or in a filter must not take down the whole bot.
func guard[H any](c *Client, info *eventInfo, call func(H), handler H) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("fluxer: panic in event handler", "event", info.name, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	call(handler)
}

func (c *Client) report(err error) { c.emitAnywhere(eventError, one(err)) }

// debug and warn write to the log and tell Events.Debug and Events.Warn.
func (c *Client) debug(text string, details ...any) {
	c.log.Debug("fluxer: "+text, details...)
	c.tell(eventDebug, text, details)
}

func (c *Client) warn(text string, details ...any) {
	c.log.Warn("fluxer: "+text, details...)
	c.tell(eventWarn, text, details)
}

func (c *Client) tell(event Event[func(string)], text string, details []any) {
	if !c.events.listening(event.info) {
		return
	}
	for i := 0; i+1 < len(details); i += 2 {
		text += fmt.Sprintf(" %v=%v", details[i], details[i+1])
	}
	c.emitAnywhere(event, one(text))
}
