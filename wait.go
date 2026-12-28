package fluxer

import (
	"context"
	"iter"
	"sync"
)

// queue passes on what comes in without ever making the other side wait.
type queue[T any] struct {
	mu    sync.Mutex
	items []T
	wake  chan struct{}
}

func newQueue[T any]() *queue[T] { return &queue[T]{wake: make(chan struct{}, 1)} }

func (q *queue[T]) push(v T) {
	q.mu.Lock()
	q.items = append(q.items, v)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue[T]) take() (items []T) {
	q.mu.Lock()
	defer q.mu.Unlock()
	items, q.items = q.items, nil
	return items
}

// all yields what comes in until ctx ends. What has arrived in time still counts.
func (q *queue[T]) all(ctx context.Context) iter.Seq[T] {
	return func(yield func(T) bool) {
		for over := false; !over; {
			select {
			case <-q.wake:
			case <-ctx.Done():
				over = true
			}
			for _, v := range q.take() {
				if !yield(v) {
					return
				}
			}
		}
	}
}

type pair[A, B any] struct {
	a A
	b B
}

// Collect goes through the events for which filter returns true (nil: all of them) in a for loop, until ctx ends or the loop breaks.
// filter runs between the rounds of the loop, so both may use the same variables.
func (c *Client) Collect[T any](ctx context.Context, event Event[func(T)], filter func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		q := newQueue[T]()
		defer c.Watch(event, q.push)()
		for v := range q.all(ctx) {
			if passes(c, event.info, filter, v) && !yield(v) {
				return
			}
		}
	}
}

// passes: a panic in a filter must not take down the whole bot.
func passes[T any](c *Client, info *eventInfo, filter func(T) bool, v T) (ok bool) {
	if filter == nil {
		return true
	}
	guard(c, info, func(f func(T) bool) { ok = f(v) }, filter)
	return ok
}

// WaitFor waits for the next event for which filter returns true (nil: the very next one). It also works inside a handler,
// for example to wait for an answer. For events with two values there is WaitForBoth.
func (c *Client) WaitFor[T any](ctx context.Context, event Event[func(T)], filter func(T) bool) (v T, err error) {
	for v = range c.Collect(ctx, event, filter) {
		return v, nil
	}
	return v, ctx.Err()
}

// WaitForBoth is like WaitFor for events with two values, for example Events.MessageReactionAdd or all changes.
func (c *Client) WaitForBoth[A, B any](ctx context.Context, event Event[func(A, B)], filter func(A, B) bool) (a A, b B, err error) {
	q := newQueue[pair[A, B]]()
	defer c.Watch(event, func(a A, b B) { q.push(pair[A, B]{a, b}) })()
	for p := range q.all(ctx) {
		if filter == nil || passes(c, event.info, func(p pair[A, B]) bool { return filter(p.a, p.b) }, p) {
			return p.a, p.b, nil
		}
	}
	return a, b, ctx.Err()
}
