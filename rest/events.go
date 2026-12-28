package rest

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Event is something a Client reports. H is what the handlers look like.
type Event[H any] struct {
	id int
	_  [0]H
}

const eventCount = 3

// Events are what a Client reports, see Client.On.
var Events = struct {
	RateLimited Event[func(info *RateLimitData)]                          // a request has to wait
	Response    Event[func(request *APIRequest, response *http.Response)] // the server has answered; the body is not included
	Debug       Event[func(text string)]                                  // one line for every answer
}{Event[func(*RateLimitData)]{id: 0}, Event[func(*APIRequest, *http.Response)]{id: 1}, Event[func(string)]{id: 2}}

// On registers a handler; the returned function removes it. The request waits until the handler is done.
func (c *Client) On[H any](event Event[H], handler H) (off func()) {
	return c.listeners[event.id].Add(handler, false)
}

// Once is like On, but the handler is called only once.
func (c *Client) Once[H any](event Event[H], handler H) (off func()) {
	return c.listeners[event.id].Add(handler, true)
}

// Off removes a handler of On or Once and reports whether it was there. It has to be the same function, so keep it in a variable.
func (c *Client) Off[H any](event Event[H], handler H) bool {
	return c.listeners[event.id].Remove(handler)
}

func report[T any](c *Client, event Event[func(T)], v T) {
	for _, l := range c.listeners[event.id].Take() {
		l.Fn.(func(T))(v)
	}
}

// RateLimitData tells why a request has to wait.
type RateLimitData struct {
	Method         string
	Route          string        // with placeholders
	MajorParameter string        // the channel, guild or webhook the limit is for
	Limit          int           // how many requests are possible at once, 0 if the server does not say it
	Global         bool          // the limit for all requests together
	RetryAfter     time.Duration // how long it waits
	Code           string        // set if only this one request is refused, for example because of its content

	told bool
}

// RateLimitError is returned instead of waiting, because of Options.RejectOnRateLimit or because the deadline of ctx would
// pass before.
type RateLimitError struct {
	RateLimitData
	cause error
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("fluxer: rate limited, free again in %s", e.RetryAfter.Round(time.Millisecond))
}

// Unwrap is context.DeadlineExceeded if the deadline is the reason.
func (e *RateLimitError) Unwrap() error { return e.cause }

// APIRequest is a request that has been sent.
type APIRequest struct {
	Method  string
	Path    string // without secrets
	Route   string
	Retries int // how often it was sent before
}

func (c *Client) answered(x *exchange, res *http.Response) {
	tries := x.tries
	x.tries++
	if !c.listeners[Events.Response.id].Any() && !c.listeners[Events.Debug.id].Any() {
		return
	}
	r := &APIRequest{Method: x.op.Method, Path: masked(x.path, x.op.Route), Route: x.op.Route, Retries: tries}
	bare := *res
	bare.Body, bare.Request = http.NoBody, nil
	for _, l := range c.listeners[Events.Response.id].Take() {
		l.Fn.(func(*APIRequest, *http.Response))(r, &bare)
	}
	report(c, Events.Debug, fmt.Sprintf("%s %s: %s", r.Method, r.Path, res.Status))
}

// masked hides tokens and codes that would let somebody else do the same.
func masked(path, route string) string {
	path, _, _ = strings.Cut(path, "?")
	parts, names := strings.Split(path, "/"), strings.Split(route, "/")
	if len(parts) != len(names) {
		return route
	}
	for i, n := range names {
		if strings.HasPrefix(n, "{") && !strings.HasSuffix(n, "id}") && n != "{emoji}" {
			parts[i] = n
		}
	}
	return strings.Join(parts, "/")
}
