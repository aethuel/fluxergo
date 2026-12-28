package rest

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const globalPerSecond = 50

// Fluxer counts as a leaky bucket: each request adds one, and one drains every interval.
type rule struct {
	id    string
	limit int
	every time.Duration
}

func (r *rule) capacity() time.Duration { return time.Duration(r.limit) * r.every }

type bucket struct {
	rule           *rule
	empty          time.Time     // when the bucket would be empty, including waiting requests
	shift          time.Duration // sum of the backward corrections
	queued, flying int
	taken          int // number of slots handed out
}

// Books a slot and returns the time until it is due.
func (b *bucket) book(now time.Time) time.Duration {
	if b.empty.Before(now) {
		b.empty = now
	}
	b.empty = b.empty.Add(b.rule.every)
	return b.empty.Sub(now) - b.rule.capacity()
}

// Syncs with the server; requests already waiting move back by the same amount.
// Only lowers it if the request was alone: responses can overtake each other.
func (b *bucket) correct(empty time.Time, alone bool) {
	d := empty.Sub(b.empty.Add(-time.Duration(b.queued) * b.rule.every))
	switch {
	case d > 0:
		b.empty = b.empty.Add(d)
		b.shift += d
	case alone:
		b.empty = empty
	}
}

type opKey struct{ method, route string }

type opState struct {
	rule   *rule
	free   bool          // the server states no limit
	probe  chan struct{} // the first request is in flight and will bring the limit
	paused time.Time     // after a 429 without details
}

type bucketKey struct{ rule, major string }

type limiter struct {
	options *Options
	waits   func(*RateLimitData) // tells the handlers

	mu      sync.Mutex
	ops     map[opKey]*opState
	rules   map[string]*rule
	buckets map[bucketKey]*bucket
	global  bucket
	swept   time.Time
	queues  map[string]*queue
}

type ticket struct {
	op    *opState
	b     *bucket
	probe chan struct{}
	major string
	alone int // slot number if nothing else was in flight at the start, otherwise 0
}

// acquire waits until the server will accept the request. Every ticket must go to release. waited: others may already wait for this
// request, see inOrder, so it must not wait for them.
func (l *limiter) acquire(ctx context.Context, op *Operation, major string, waited bool) (ticket, error) {
	key := opKey{op.Method, op.Route}
	t := ticket{major: major}
	info := &RateLimitData{Method: op.Method, Route: op.Route, MajorParameter: major}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ops == nil {
		l.ops, l.rules, l.buckets = map[opKey]*opState{}, map[string]*rule{}, map[bucketKey]*bucket{}
		if perSec := l.options.perSecond(); perSec > 0 {
			l.global.rule = &rule{limit: perSec, every: time.Second / time.Duration(perSec)}
		}
	}
	if t.op = l.ops[key]; t.op == nil {
		t.op = &opState{}
		l.ops[key] = t.op
	}
	for {
		if d := time.Until(t.op.paused); d > 0 {
			if err := l.pause(ctx, d, info); err != nil {
				return t, err
			}
			continue
		}
		if t.op.rule != nil || t.op.free {
			break
		}
		if t.op.probe == nil {
			t.probe = make(chan struct{})
			t.op.probe = t.probe
			break
		}
		if waited {
			break
		}
		known := t.op.probe
		l.mu.Unlock()
		select {
		case <-known:
		case <-ctx.Done():
		}
		l.mu.Lock()
		if err := ctx.Err(); err != nil {
			return t, err
		}
	}
	if t.op.rule != nil {
		t.b = l.bucket(t.op.rule, major)
		info.Limit = t.op.rule.limit
		if err := l.take(ctx, t.b, info); err != nil {
			return t, err
		}
		if t.b.queued == 0 && t.b.flying == 1 {
			t.alone = t.b.taken
		}
	}
	if l.global.rule != nil && !exempt(op) {
		info.Limit, info.Global = l.global.rule.limit, true
		if err := l.take(ctx, &l.global, info); err != nil {
			if t.b != nil {
				t.b.empty = t.b.empty.Add(-t.b.rule.every)
			}
			l.finish(&t)
			return t, err
		}
		l.global.flying--
	}
	return t, nil
}

// The server does not count webhooks with a token towards the global limit.
func exempt(op *Operation) bool { return strings.HasPrefix(op.Route, "/webhooks/{webhook_id}/{token}") }

func (l *limiter) bucket(r *rule, major string) *bucket {
	k := bucketKey{r.id, major}
	b := l.buckets[k]
	if b == nil {
		now := time.Now()
		l.sweep(now)
		b = &bucket{rule: r, empty: now} // correct could not count from the year 1
		l.buckets[k] = b
	}
	return b
}

func (l *limiter) take(ctx context.Context, b *bucket, info *RateLimitData) error {
	d, seen := b.book(time.Now()), b.shift
	b.queued++
	for d > 0 {
		if err := l.pause(ctx, d, info); err != nil {
			b.queued--
			b.empty = b.empty.Add(-b.rule.every)
			return err
		}
		d, seen = b.shift-seen, b.shift
	}
	b.queued--
	b.flying++
	b.taken++
	return nil
}

// The headers are rounded, so a request may have to wait this long without being over the limit.
const rounding = 2 * time.Millisecond

// pause releases the lock meanwhile.
func (l *limiter) pause(ctx context.Context, d time.Duration, info *RateLimitData) error {
	l.mu.Unlock()
	defer l.mu.Lock()
	if d > rounding {
		info.RetryAfter = d + l.options.Offset
		if err := l.check(ctx, info); err != nil {
			return err
		}
		d = info.RetryAfter
	}
	return sleep(ctx, d)
}

// check fails if a request must not or does not want to wait that long. Otherwise it tells the handlers, once per request.
func (l *limiter) check(ctx context.Context, info *RateLimitData) error {
	if end, ok := ctx.Deadline(); ok && time.Until(end) < info.RetryAfter {
		return &RateLimitError{*info, context.DeadlineExceeded}
	}
	if l.options.RejectOnRateLimit != nil && l.options.RejectOnRateLimit(info) {
		return &RateLimitError{RateLimitData: *info}
	}
	if !info.told {
		info.told = true
		l.waits(info)
	}
	return nil
}

// finish returns the ticket; call with the lock held.
func (l *limiter) finish(t *ticket) {
	if t.b != nil {
		t.b.flying--
		t.b = nil
	}
	if t.probe != nil {
		close(t.probe)
		t.op.probe, t.probe = nil, nil
	}
}

// release takes over what the response says about the limit. h is nil if there was none.
// single: the server refused only this one, see lineUp.
func (l *limiter) release(t *ticket, h http.Header, e *Error) (single bool) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.finish(t)
	if h == nil {
		return false
	}
	// The keys are already canonical, h.Get would convert them every time.
	id := first(h["X-Ratelimit-Bucket"])
	limited := e != nil && e.Status == http.StatusTooManyRequests
	// Without a code, the answer comes from a proxy in front of the API: then the operation pauses.
	if limited && id == "" && !e.Global && e.Code != "" {
		return true // passed the limit of the route, so the slot stays booked
	}
	if limited && t.b != nil { // the server does not count rejected requests
		t.b.empty = t.b.empty.Add(-t.b.rule.every)
	}
	if limited && e.Global {
		if g := l.global.rule; g != nil {
			l.global.empty = l.global.empty.Add(-g.every)
			l.global.correct(now.Add(e.RetryAfter+g.capacity()-g.every), false)
		} else {
			t.op.paused = now.Add(e.RetryAfter)
		}
		return false
	}
	limit, err1 := strconv.Atoi(first(h["X-Ratelimit-Limit"]))
	remaining, err2 := strconv.Atoi(first(h["X-Ratelimit-Remaining"]))
	after, err3 := strconv.ParseFloat(first(h["X-Ratelimit-Reset-After"]), 64)
	if id == "" || limit <= 0 || errors.Join(err1, err2, err3) != nil {
		switch {
		case limited:
			t.op.paused = now.Add(e.RetryAfter)
		case t.op.rule == nil:
			t.op.free = true
		}
		return false
	}
	r := l.rules[id]
	if r == nil {
		r = &rule{id: id}
		l.rules[id] = r
	}
	if r.limit != limit {
		r.limit, r.every = limit, 0
	}
	reset := time.Duration(after*float64(time.Second)) + time.Millisecond // the header is rounded
	if used := limit - remaining; used > 0 {
		r.every = max(r.every, (reset-time.Millisecond)/time.Duration(used))
	}
	t.op.rule, t.op.free = r, false
	b := t.b
	if b == nil || b.rule != r {
		b = l.bucket(r, t.major)
	} else {
		b.flying--
		t.b = nil
	}
	empty := now.Add(reset)
	if limited {
		if full := now.Add(e.RetryAfter + r.capacity() - r.every); full.After(empty) {
			empty = full
		}
	}
	b.correct(empty, t.alone > 0 && t.alone == b.taken && b.queued == 0)
	return false
}

type queue struct {
	turn chan struct{} // holds one slot
	size int
}

// lineUp waits until nobody else with the same key is busy, first come, first served. Besides inOrder it is for limits that concern
// a single object, such as a published message, or depend on the content: then only one refused request at a time asks again.
func (l *limiter) lineUp(ctx context.Context, key string) (leave func(), err error) {
	l.mu.Lock()
	q := l.queues[key]
	if q == nil {
		if l.queues == nil {
			l.queues = map[string]*queue{}
		}
		q = &queue{turn: make(chan struct{}, 1)}
		l.queues[key] = q
	}
	q.size++
	l.mu.Unlock()
	drop := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if q.size--; q.size == 0 {
			delete(l.queues, key)
		}
	}
	select {
	case q.turn <- struct{}{}:
		return func() { <-q.turn; drop() }, nil
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// Otherwise memory would grow with every channel ever used.
func (l *limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < time.Minute {
		return
	}
	l.swept = now
	for k, b := range l.buckets {
		if b.queued == 0 && b.flying == 0 && now.After(b.empty) {
			delete(l.buckets, k)
		}
	}
}
