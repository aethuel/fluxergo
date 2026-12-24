// Package rest provides every operation of the Fluxer REST API as a typed method.
package rest

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:generate go run ../internal/gen

// Auth is the authentication for requests, created with Bot, User, Bearer, Admin,
// VoiceJoin or VoiceNode.
type Auth struct {
	header string
	sign   func(method, route string, body []byte) string // instead of header
}

// Bot authenticates a bot.
func Bot(token string) Auth { return Auth{header: "Bot " + token} }

// User authenticates a user account with its session token.
func User(sessionToken string) Auth { return Auth{header: sessionToken} }

// Bearer authenticates with an OAuth2 access token.
func Bearer(accessToken string) Auth { return Auth{header: "Bearer " + accessToken} }

// Admin authenticates with an admin API key.
func Admin(key string) Auth { return Auth{header: "Admin " + key} }

// Anonymous sends no authentication.
func Anonymous() Auth { return Auth{} }

// Client calls the REST API. It is safe for concurrent use.
type Client struct {
	// HTTP performs the requests.
	HTTP *http.Client
	// GlobalRateLimit is the total number of requests per second. 0 means 50, like the
	// server; a negative value disables the limit. Set it before the first request.
	GlobalRateLimit int

	auth     Auth
	instance string
	limit    limiter

	endpoints atomic.Pointer[Endpoints]
	discover  chan struct{} // slot for one discovery request
}

// New creates a client for an instance, e.g. "https://api.fluxer.app".
func New(instance string, auth Auth) *Client {
	return &Client{HTTP: sharedHTTP(), auth: auth, instance: strings.TrimRight(instance, "/"), discover: make(chan struct{}, 1)}
}

// NewAt creates a client for a known API address, which saves the discovery.
// Endpoints then only knows this one address.
func NewAt(api string, auth Auth) *Client {
	c := New(api, auth)
	c.endpoints.Store(&Endpoints{APIPublic: c.instance})
	return c
}

var sharedHTTP = sync.OnceValue(func() *http.Client {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{} // the program replaced it, e.g. for tracing or in tests
	}
	t = t.Clone()
	t.MaxIdleConnsPerHost = 64 // the default is 2: parallel handlers would constantly reconnect
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: t}
})

// Endpoints are the addresses from the instance's discovery.
type Endpoints struct {
	API       string `json:"api"`
	APIClient string `json:"api_client"`
	APIPublic string `json:"api_public"`
	Gateway   string `json:"gateway"`
	Media     string `json:"media"`
	StaticCDN string `json:"static_cdn"`
	Admin     string `json:"admin"`
	Invite    string `json:"invite"`
	Webapp    string `json:"webapp"`

	tagless bool // users have no numbers
}

// Endpoints queries the discovery and remembers the result.
func (c *Client) Endpoints(ctx context.Context) (*Endpoints, error) {
	if e := c.endpoints.Load(); e != nil {
		return e, nil
	}
	select { // concurrent callers wait for the one result
	case c.discover <- struct{}{}:
		defer func() { <-c.discover }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e := c.endpoints.Load(); e != nil {
		return e, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.instance+"/.well-known/fluxer", nil)
	if err != nil || req.URL.Host == "" {
		return nil, fmt.Errorf("fluxer: %q is no address like https://chat.example.org", c.instance)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, readError(res)
	}
	var doc struct {
		Endpoints Endpoints `json:"endpoints"`
		Features  struct {
			TagStyle string `json:"tag_style"`
			Identity string `json:"account_identity"`
		} `json:"features"`
	}
	if err := json.UnmarshalRead(res.Body, &doc); err != nil {
		return nil, fmt.Errorf("fluxer: read discovery: %w", err)
	}
	if doc.Endpoints.APIPublic == "" {
		return nil, errors.New("fluxer: discovery without an API address")
	}
	doc.Endpoints.tagless = doc.Features.TagStyle == "none" || doc.Features.Identity == "username"
	c.endpoints.Store(&doc.Endpoints)
	return &doc.Endpoints, nil
}

// Operation describes an API operation.
type Operation struct {
	ID     string
	Method string
	Route  string // with placeholders, e.g. /channels/{channel_id}
}

// Request is a single call of an operation.
type Request struct {
	Op    *Operation
	Path  string // route with values filled in, and the query
	Major string // guild, channel or webhook: the server counts each ID separately
	Body  any    // sent as JSON
	Form  bool   // send Body as a form instead
	Files []File
	Raw   bool // send Files[0] as the plain body
	// Out is where the response goes: a pointer to the JSON type or an *io.ReadCloser
	// that receives the response unread. Nil discards it.
	Out any
}

const maxAttempts = 4

var userAgent = []string{"fluxergo"}

// Without this, user accounts see no threads and roles silently lose newer permissions.
var features = []string{"view_channel_members_permission,channel_threads,stage_channels,polls"}

// Do performs a request, waits for rate limits and retries on 429 and, where
// safe, on short server outages.
func (c *Client) Do(ctx context.Context, r *Request) error {
	e, err := c.Endpoints(ctx)
	if err != nil {
		return err
	}
	target := e.APIPublic + "/v1" + r.Path
	b, err := newBody(r)
	if err != nil {
		return fmt.Errorf("fluxer: %s: %w", r.Op.ID, err)
	}
	var last error
	var leave func()
	for attempt := 1; ; {
		t, err := c.limit.acquire(ctx, r.Op, r.Major, c.GlobalRateLimit)
		if err != nil {
			return errors.Join(err, last)
		}
		req, err := http.NewRequestWithContext(ctx, r.Op.Method, target, nil)
		if err != nil {
			c.limit.release(&t, nil, nil)
			return err
		}
		b.attach(req)
		if c.auth.sign != nil {
			req.Header.Set("Authorization", c.auth.sign(r.Op.Method, r.Op.Route, b.json))
		} else if c.auth.header != "" {
			req.Header.Set("Authorization", c.auth.header)
		}
		req.Header["User-Agent"] = userAgent
		req.Header["X-Fluxer-Features"] = features
		if reason, ok := ctx.Value(reasonKey{}).(string); ok {
			req.Header.Set("X-Audit-Log-Reason", url.PathEscape(reason))
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			c.limit.release(&t, nil, nil)
			var ue *url.Error
			if errors.As(err, &ue) { // the address may contain secret tokens
				ue.URL = r.Op.Route
			}
			return err
		}
		if res.StatusCode < 300 {
			c.limit.release(&t, res.Header, nil)
			return readResult(res, r.Out, c.DecodeOptions())
		}

		apiErr := readError(res)
		single := c.limit.release(&t, res.Header, apiErr)
		last = apiErr
		limited := res.StatusCode == http.StatusTooManyRequests // acquire waits, or lineUp below
		outage := res.StatusCode >= 502 && res.StatusCode <= 504 && r.Op.Method != http.MethodPost
		if !limited && (!outage || attempt == maxAttempts) || !b.rewind() {
			return apiErr
		}
		if single {
			free := time.Now().Add(apiErr.RetryAfter)
			if err := inTime(ctx, apiErr.RetryAfter); err != nil {
				return errors.Join(err, apiErr)
			}
			if leave == nil {
				if leave, err = c.limit.lineUp(ctx, r.Op.Method+r.Path+apiErr.Code); err != nil {
					return errors.Join(err, apiErr)
				}
				defer leave()
			}
			if err := sleep(ctx, time.Until(free)); err != nil {
				return errors.Join(err, apiErr)
			}
		}
		if outage {
			if err := sleep(ctx, time.Duration(attempt)*(250*time.Millisecond+rand.N(250*time.Millisecond))); err != nil {
				return errors.Join(err, apiErr)
			}
			attempt++
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func readResult(res *http.Response, out any, opts json.Options) error {
	if stream, ok := out.(*io.ReadCloser); ok {
		*stream = res.Body
		return nil
	}
	defer func() { _ = res.Body.Close() }()
	if out == nil || res.StatusCode == http.StatusNoContent {
		_, _ = io.CopyN(io.Discard, res.Body, 64<<10) // drain it so the connection can be reused
		return nil
	}
	// Like Slack itself, Slack webhooks answer with plain text ("ok"), not JSON.
	if s, ok := out.(*string); ok && !strings.Contains(res.Header.Get("Content-Type"), "json") {
		text, err := io.ReadAll(res.Body)
		*s = string(text)
		return err
	}
	if err := json.UnmarshalRead(res.Body, out, opts); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("fluxer: read response: %w", err)
	}
	return nil
}

type reasonKey struct{}

// WithReason sets a reason that shows up in the guild's audit log.
func WithReason(ctx context.Context, reason string) context.Context {
	return context.WithValue(ctx, reasonKey{}, reason)
}

// Error is an error response of the API.
type Error struct {
	Status     int           `json:"-"`
	Code       string        `json:"code"`
	Message    string        `json:"message"`
	Fields     []FieldError  `json:"errors"`
	Global     bool          `json:"global"`
	RetryAfter time.Duration `json:"-"` // only with 429
	// Extra holds further details of some errors, e.g. "ticket" for
	// IP_AUTHORIZATION_REQUIRED.
	Extra map[string]Raw `json:",embed"`
}

// FieldError tells which field of a request is invalid.
type FieldError struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	var s strings.Builder
	fmt.Fprintf(&s, "fluxer: HTTP %d %s: %s", e.Status, e.Code, e.Message)
	for _, f := range e.Fields {
		fmt.Fprintf(&s, " [%s: %s]", f.Path, f.Message)
	}
	return s.String()
}

func readError(res *http.Response) *Error {
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	e := &Error{}
	// If the body is not JSON (proxy error page), the status is enough.
	_ = json.Unmarshal(data, e)
	e.Status = res.StatusCode
	if res.StatusCode == http.StatusTooManyRequests {
		var b struct {
			RetryAfter float64 `json:"retry_after"`
		}
		_ = json.Unmarshal(data, &b)
		if b.RetryAfter == 0 {
			b.RetryAfter, _ = strconv.ParseFloat(res.Header.Get("Retry-After"), 64)
		}
		e.RetryAfter = max(time.Duration(b.RetryAfter*float64(time.Second)), 50*time.Millisecond)
		e.Global = e.Global || res.Header.Get("X-RateLimit-Scope") == "global"
	}
	return e
}

type body struct {
	json        []byte
	contentType string
	files       []File
	form        url.Values
	starts      []int64
	raw         bool
}

func newBody(r *Request) (*body, error) {
	b := &body{files: r.Files, raw: r.Raw}
	if v := reflect.ValueOf(r.Body); v.Kind() == reflect.Pointer && v.IsNil() {
		b.json, b.contentType = []byte("{}"), "application/json" // details omitted
	} else if r.Body != nil {
		data, err := json.Marshal(r.Body)
		if err != nil {
			return nil, err
		}
		b.json, b.contentType = data, "application/json"
	}
	if r.Form {
		if err := b.toForm(); err != nil {
			return nil, err
		}
	}
	for _, f := range r.Files {
		start := int64(-1)
		if s, ok := f.Reader.(io.Seeker); ok {
			start, _ = s.Seek(0, io.SeekCurrent)
		}
		b.starts = append(b.starts, start)
	}
	return b, nil
}

func (b *body) toForm() error {
	var fields map[string]Raw
	if err := json.Unmarshal(b.json, &fields); err != nil {
		return err
	}
	b.form = url.Values{}
	for k, v := range fields {
		text := string(v)
		if v.Kind() == '"' {
			if err := json.Unmarshal(v, &text); err != nil {
				return err
			}
		}
		b.form.Set(k, text)
	}
	return nil
}

func (b *body) attach(req *http.Request) {
	if len(b.files) == 0 && b.form == nil {
		if b.json != nil {
			req.Header.Set("Content-Type", b.contentType)
			req.Body = io.NopCloser(bytes.NewReader(b.json))
			req.ContentLength = int64(len(b.json))
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b.json)), nil }
		}
		return
	}
	if b.raw {
		b.file(req)
		return
	}
	b.multipart(req)
}

func (b *body) rewind() bool {
	for i, f := range b.files {
		if b.starts[i] < 0 {
			return false
		}
		if _, err := f.Reader.(io.Seeker).Seek(b.starts[i], io.SeekStart); err != nil {
			return false
		}
	}
	return true
}
