package rest

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Get calls a route without a type for the answer, for example "/channels/123". out is a pointer to where the JSON goes,
// nil discards it.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.raw(ctx, http.MethodGet, path, nil, out, nil)
}

// Post is like Get, with a body that is sent as JSON.
func (c *Client) Post(ctx context.Context, path string, body, out any, files ...File) error {
	return c.raw(ctx, http.MethodPost, path, body, out, files)
}

// Put is like Post.
func (c *Client) Put(ctx context.Context, path string, body, out any) error {
	return c.raw(ctx, http.MethodPut, path, body, out, nil)
}

// Patch is like Post.
func (c *Client) Patch(ctx context.Context, path string, body, out any, files ...File) error {
	return c.raw(ctx, http.MethodPatch, path, body, out, files)
}

// Delete is like Get.
func (c *Client) Delete(ctx context.Context, path string, out any) error {
	return c.raw(ctx, http.MethodDelete, path, nil, out, nil)
}

func (c *Client) raw(ctx context.Context, method, path string, body, out any, files []File) error {
	path = "/" + strings.TrimLeft(path, "/")
	op, major := find(method, path)
	return c.Do(ctx, &Request{Op: op, Path: path, Major: major, own: true, Body: body, Files: files, Out: out})
}

type pattern struct {
	op    *Operation
	parts []string
	fixed int // how many parts are no placeholders
}

var patterns = sync.OnceValue(func() map[string][]pattern {
	out := map[string][]pattern{}
	for _, op := range allOps {
		p := pattern{op: op, parts: strings.Split(op.Route, "/")}
		for _, s := range p.parts {
			if !isPlaceholder(s) {
				p.fixed++
			}
		}
		out[op.Method] = append(out[op.Method], p)
	}
	for _, list := range out { // /users/@me before /users/{user_id}
		slices.SortStableFunc(list, func(a, b pattern) int { return b.fixed - a.fixed })
	}
	return out
})

func isPlaceholder(s string) bool { return strings.HasPrefix(s, "{") }

// find tells which operation a path belongs to, because the server counts by operations. It makes one up for a route this
// package does not know.
func find(method, path string) (op *Operation, major string) {
	path, _, _ = strings.Cut(path, "?")
	parts := strings.Split(path, "/")
	for _, p := range patterns()[method] {
		if major, ok := p.match(parts); ok {
			return p.op, major
		}
	}
	for i, s := range parts {
		if s != "" && strings.Trim(s, "0123456789") == "" {
			if major == "" {
				major = s
			}
			parts[i] = "{id}"
		}
	}
	route := strings.Join(parts, "/")
	return &Operation{ID: method + " " + route, Method: method, Route: route}, major
}

func (p pattern) match(parts []string) (major string, ok bool) {
	if len(parts) != len(p.parts) {
		return "", false
	}
	for i, want := range p.parts {
		if !isPlaceholder(want) {
			if want != parts[i] {
				return "", false
			}
			continue
		}
		if parts[i] == "" {
			return "", false
		}
		if want == "{"+p.op.Major+"}" {
			major = parts[i]
		}
	}
	return major, true
}
