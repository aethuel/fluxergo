// Package rest provides every operation of the Fluxer REST API as a typed method.
package rest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/aethuel/fluxergo/internal/listeners"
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
	// HTTP performs the requests, see Options.HTTP.
	HTTP *http.Client

	options   Options
	auth      atomic.Pointer[Auth]
	instance  string
	limit     limiter
	listeners [eventCount]listeners.List

	endpoints atomic.Pointer[Endpoints]
	discover  chan struct{} // slot for one discovery request
}

// DefaultInstance is the address where the official instance serves its discovery.
const DefaultInstance = "https://fluxer.com"

// New creates a client for an instance, e.g. "https://fluxer.com".
func New(instance string, auth Auth, options ...Options) *Client {
	c := &Client{instance: strings.TrimRight(instance, "/"), discover: make(chan struct{}, 1)}
	if len(options) > 0 {
		c.options = options[0]
	}
	if c.HTTP = c.options.HTTP; c.HTTP == nil {
		c.HTTP = sharedHTTP()
	}
	c.limit.options, c.limit.waits = &c.options, func(d *RateLimitData) { report(c, Events.RateLimited, d) }
	c.SetAuth(auth)
	return c
}

// NewAt creates a client for a known API address, which saves the discovery.
// Endpoints then only knows this one address.
func NewAt(api string, auth Auth, options ...Options) *Client {
	c := New(api, auth, options...)
	c.endpoints.Store(&Endpoints{APIPublic: c.instance})
	return c
}

// SetAuth changes who the client is.
func (c *Client) SetAuth(auth Auth) { c.auth.Store(&auth) }

var sharedHTTP = sync.OnceValue(func() *http.Client {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{} // the program replaced it, e.g. for tracing or in tests
	}
	t = t.Clone()
	t.MaxIdleConnsPerHost = 64 // the default is 2: parallel handlers would constantly reconnect
	return &http.Client{Transport: t}
})

// IsDefaultHTTP reports whether the client uses the HTTP client everybody gets who does not bring one.
func (c *Client) IsDefaultHTTP() bool { return c.HTTP == sharedHTTP() }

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
	ahead   bool // see UploadAttachments
}

// Known returns the addresses if the client has asked for them already, and otherwise nil.
func (c *Client) Known() *Endpoints { return c.endpoints.Load() }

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
	res, err := c.send(req)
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
			Ahead    bool   `json:"presigned_attachment_uploads"`
		} `json:"features"`
	}
	if err := json.UnmarshalRead(res.Body, &doc); err != nil {
		return nil, fmt.Errorf("fluxer: read discovery: %w", err)
	}
	doc.Endpoints.tagless = doc.Features.TagStyle == "none" || doc.Features.Identity == "username"
	doc.Endpoints.ahead = doc.Features.Ahead
	e := &doc.Endpoints
	// before 2026.1231, instances passed them on as somebody had typed them
	for _, at := range []*string{&e.API, &e.APIClient, &e.APIPublic, &e.Gateway, &e.Media, &e.StaticCDN, &e.Admin, &e.Invite, &e.Webapp} {
		*at = strings.TrimRight(*at, "/")
	}
	if e.APIPublic == "" {
		return nil, errors.New("fluxer: discovery without an API address")
	}
	c.endpoints.Store(e)
	return e, nil
}

// Operation describes an API operation. All of them are in Ops.
type Operation struct {
	ID     string
	Method string
	Route  string // with placeholders, e.g. /channels/{channel_id}
	Major  string // the server counts this placeholder separately, e.g. channel_id
	IDs    uint8  // which placeholders are a Snowflake, one bit for each, the lowest is the first
}

// Request is a single call of an operation.
type Request struct {
	Op *Operation
	// Args are the values for the placeholders of the route, in order.
	Args  []string
	Query url.Values

	Path  string // instead of Args and Query: the finished path
	Major string // same here: the value of Op.Major
	own   bool   // Path comes from the program, a word in place of an ID may be a route this package does not know yet

	Body  any  // sent as JSON
	Form  bool // send Body as a form instead
	Files []File
	Raw   bool // send Files[0] as the plain body
	// Out is where the response goes: a pointer to the JSON type or an *io.ReadCloser
	// that receives the response unread. Nil discards it.
	Out any
	// Repeatable: sending it twice does no harm, so it may be repeated when the connection breaks. Requests that create
	// something are otherwise only sent once.
	Repeatable bool
}

// target is the path and the part of it that has a limit of its own.
func (r *Request) target() (path, major string, err error) {
	if r.Path != "" {
		return r.Path, r.Major, nil
	}
	var p Path
	rest, args := r.Op.Route, r.Args
	for {
		text, after, found := strings.Cut(rest, "{")
		p.Lit(text)
		if !found {
			break
		}
		name, next, _ := strings.Cut(after, "}")
		if len(args) == 0 || args[0] == "" {
			return "", "", fmt.Errorf("fluxer: %s: %s is missing", r.Op.ID, name)
		}
		p.Arg(args[0])
		if name == r.Op.Major {
			major = args[0]
		}
		rest, args = next, args[1:]
	}
	if len(r.Query) > 0 {
		p.Lit("?" + r.Query.Encode())
	}
	return p.String(), major, nil
}

// check refuses what is no ID where Fluxer expects one, and . and .. everywhere. Servers resolve those two, escaped ones
// too, so the request would reach something else.
func (r *Request) check(path string) error {
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	if !r.own {
		route, ids := r.Op.Route, r.Op.IDs
		for part := range strings.SplitSeq(path, "/") {
			var name string
			name, route, _ = strings.Cut(route, "/")
			if !isPlaceholder(name) {
				continue
			}
			if id, _ := url.PathUnescape(part); ids&1 != 0 && !Snowflake(id).Valid() {
				return fmt.Errorf("fluxer: %s: %s: %q is no ID", r.Op.ID, strings.Trim(name, "{}"), id)
			}
			ids >>= 1
		}
	}
	plain, err := url.PathUnescape(path)
	if err != nil {
		return fmt.Errorf("fluxer: %s: %w", r.Op.ID, err)
	}
	for part := range strings.SplitSeq(plain, "/") {
		if part == "." || part == ".." {
			return fmt.Errorf("fluxer: %s: %q cannot be part of a path", r.Op.ID, part)
		}
	}
	return nil
}

const defaultRetries = 3

// Whoever asks for more time than this is not just briefly overloaded.
const patience = 10 * time.Second

var userAgent = []string{"fluxergo"}

// Without this, user accounts see no threads and roles silently lose newer permissions.
var features = []string{"view_channel_members_permission,channel_threads,stage_channels,polls"}

// Do performs a request and waits for its rate limits. See Options for what it repeats.
func (c *Client) Do(ctx context.Context, r *Request) error {
	if _, err := c.Endpoints(ctx); err != nil {
		return err
	}
	path, major, err := r.target()
	if err != nil {
		return err
	}
	if err := r.check(path); err != nil {
		return err
	}
	b, err := newBody(r)
	if err != nil {
		return fmt.Errorf("fluxer: %s: %w", r.Op.ID, err)
	}
	x := &exchange{client: c, op: r.Op, path: path, major: major, solves: !c.options.RejectOnCaptcha, prepare: func(req *http.Request) {
		b.attach(req)
		c.sign(req, r.Op, b.json)
		req.Header["X-Fluxer-Features"] = features
		if reason, ok := ctx.Value(reasonKey{}).(string); ok {
			req.Header.Set("X-Audit-Log-Reason", url.PathEscape(reason))
		}
	}}
	repeatable := r.Repeatable || r.Op.Method != http.MethodPost
	res, err := x.run(ctx, repeatable, b.rewind)
	if err != nil {
		return err
	}
	return readResult(res, r.Out, c.DecodeOptions())
}

func (c *Client) sign(req *http.Request, op *Operation, body []byte) {
	auth := c.auth.Load()
	if auth.sign != nil {
		req.Header.Set("Authorization", auth.sign(op.Method, op.Route, body))
	} else if auth.header != "" {
		req.Header.Set("Authorization", auth.header)
	}
}

// exchange is a request with everything it takes to get an answer.
type exchange struct {
	client      *Client
	op          *Operation
	path, major string
	prepare     func(*http.Request)
	tries       int
	leave       func() // the line for its address, see inOrder
	solves      bool   // a Proxy leaves captchas to the programs behind it
	captcha     string // the token for the next attempt
}

// run repeats the request after a rate limit and, where that is safe, after a short outage.
func (x *exchange) run(ctx context.Context, repeatable bool, rewind func(context.Context) bool) (*http.Response, error) {
	c := x.client
	var last error
	var leave func()
	solved := 0
	defer x.stepOut()
	for attempt := 1; ; {
		res, e, single, err := x.once(ctx)
		if err != nil {
			if !repeatable || !broken(err) || attempt > c.options.retries() || !rewind(ctx) {
				return nil, errors.Join(err, last)
			}
			if wait := x.backoff(attempt, 0); wait < 0 || sleep(ctx, wait) != nil {
				return nil, errors.Join(err, last)
			}
			last = nil
			attempt++
			continue
		}
		if e == nil {
			return res, nil
		}
		if challenge := captchaOf(e); x.solves && challenge != nil && solved < captchaTries && rewind(ctx) {
			x.stepOut()
			if err := x.solve(ctx, challenge); err != nil {
				return nil, errors.Join(err, e)
			}
			solved++
			last = nil
			continue
		}
		last = e
		limited := e.Status == http.StatusTooManyRequests // acquire waits, or lineUp below
		outage := e.Status >= 502 && e.Status <= 504 && repeatable && e.RetryAfter <= patience
		if !limited && (!outage || attempt > c.options.retries()) || !rewind(ctx) {
			return nil, e
		}
		if single {
			x.stepOut() // the others ask themselves, they may not want to wait that long
			info := &RateLimitData{Method: x.op.Method, Route: x.op.Route, MajorParameter: x.major, RetryAfter: e.RetryAfter + c.options.Offset, Code: e.Code}
			free := time.Now().Add(info.RetryAfter)
			if err := c.limit.check(ctx, info); err != nil {
				return nil, errors.Join(err, e)
			}
			if leave == nil {
				if leave, err = c.limit.lineUp(ctx, x.op.Method+x.path+e.Code); err != nil {
					return nil, errors.Join(err, e)
				}
				defer leave()
			}
			if err := sleep(ctx, time.Until(free)); err != nil {
				return nil, errors.Join(err, e)
			}
		}
		if outage {
			wait := x.backoff(attempt, e.Status)
			if wait < 0 {
				return nil, e
			}
			if err := sleep(ctx, max(wait, e.RetryAfter)); err != nil {
				return nil, errors.Join(err, e)
			}
			attempt++
		}
	}
}

func (x *exchange) backoff(attempt, status int) time.Duration {
	if choose := x.client.options.RetryBackoff; choose != nil {
		return choose(&APIRequest{Method: x.op.Method, Path: masked(x.path, x.op.Route), Route: x.op.Route, Retries: attempt - 1}, status)
	}
	return backoff(attempt)
}

func backoff(attempt int) time.Duration {
	return time.Duration(attempt) * (250*time.Millisecond + rand.N(250*time.Millisecond))
}

// broken reports whether the connection failed after it was up. A server that refuses connections is down, trying again at
// once would not help.
func broken(err error) bool {
	return errors.Is(err, ErrTimeout) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// inOrder lets changes at the same address go out one after another, in the order of the calls, as in discord.js. Otherwise two
// messages to a channel could arrive the wrong way round.
func (x *exchange) inOrder(ctx context.Context) (err error) {
	if x.leave != nil || x.op.Method == http.MethodGet {
		return nil
	}
	address, _, _ := strings.Cut(x.path, "?")
	x.leave, err = x.client.limit.lineUp(ctx, address)
	return err
}

func (x *exchange) stepOut() {
	if x.leave != nil {
		x.leave()
		x.leave = nil
	}
}

// once waits for a free slot and sends the request. single: the server refused only this one, see lineUp.
func (x *exchange) once(ctx context.Context) (res *http.Response, e *Error, single bool, err error) {
	c := x.client
	t, err := c.limit.acquire(ctx, x.op, x.major, x.leave != nil)
	if err != nil {
		return nil, nil, false, err
	}
	err = x.inOrder(ctx)
	var req *http.Request
	if err == nil {
		req, err = http.NewRequestWithContext(ctx, x.op.Method, c.api()+"/v1"+x.path, nil)
	}
	if err != nil {
		c.limit.release(&t, nil, nil)
		return nil, nil, false, err
	}
	req.Header["User-Agent"] = c.options.agent()
	for name, values := range c.options.Headers {
		req.Header[http.CanonicalHeaderKey(name)] = values
	}
	x.prepare(req)
	if x.captcha != "" {
		req.Header.Set("X-Captcha-Token", x.captcha)
	}
	res, err = c.send(req)
	if err != nil {
		c.limit.release(&t, nil, nil)
		if ue, ok := errors.AsType[*url.Error](err); ok { // the address may contain secret tokens
			ue.URL = x.op.Route
		}
		return nil, nil, false, err
	}
	c.answered(x, res)
	if res.StatusCode < 300 {
		c.limit.release(&t, res.Header, nil)
		return res, nil, false, nil
	}
	e = readError(res)
	e.Method, e.Route = x.op.Method, x.op.Route
	return res, e, c.limit.release(&t, res.Header, e), nil
}

func (c *Client) api() string {
	if c.options.API != "" {
		return strings.TrimRight(c.options.API, "/")
	}
	return c.endpoints.Load().APIPublic
}

// ErrTimeout: the server took too long to answer or to go on, see Options.Timeout.
var ErrTimeout = errors.New("fluxer: no answer from the server")

// clock ends a request when the server lets it wait for too long.
type clock struct {
	limit time.Duration
	ctx   context.Context //nolint:containedctx // of the request
	end   context.CancelCauseFunc

	mu    sync.Mutex
	timer *time.Timer
	over  bool
}

func (c *clock) start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.over:
	case c.timer == nil:
		c.timer = time.AfterFunc(c.limit, func() { c.end(ErrTimeout) })
	default:
		c.timer.Reset(c.limit)
	}
}

// stop with over is for good.
func (c *clock) stop(over bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.over = c.over || over
	if c.timer != nil {
		c.timer.Stop()
	}
}

func (c *clock) explain(err error) error {
	if err != nil && errors.Is(context.Cause(c.ctx), ErrTimeout) {
		return fmt.Errorf("%w within %s", ErrTimeout, c.limit)
	}
	return err
}

// sending is a body on its way out. The time counts between two reads: then the connection takes nothing. During a read, the server
// waits for us.
type sending struct {
	io.ReadCloser
	*clock
}

func (s sending) Read(p []byte) (int, error) {
	s.stop(false)
	defer s.start()
	return s.ReadCloser.Read(p)
}

// receiving is an answer. The time only counts during a read, so whoever takes it may be as slow as they like.
type receiving struct {
	io.ReadCloser
	*clock
}

func (r receiving) Read(p []byte) (int, error) {
	r.start()
	n, err := r.ReadCloser.Read(p)
	r.stop(false)
	if err == io.EOF { //nolint:errorlint // a reader returns exactly this
		return n, err
	}
	return n, r.explain(err)
}

func (r receiving) Close() error {
	defer r.end(nil)
	return r.ReadCloser.Close()
}

const smallBody = 64 << 10 // fits into the buffers of the connection

// send gives up when nothing goes on for too long. Large files may take as long as they need.
func (c *Client) send(req *http.Request) (*http.Response, error) {
	limit := c.options.timeout()
	if limit <= 0 {
		return c.HTTP.Do(req)
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	out := &clock{limit: limit, ctx: ctx, end: cancel}
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { out.start() }}))
	if req.Body != nil && req.Body != http.NoBody && (req.ContentLength <= 0 || req.ContentLength > smallBody) {
		req.Body = sending{req.Body, out}
		if again := req.GetBody; again != nil {
			req.GetBody = func() (io.ReadCloser, error) {
				b, err := again()
				return sending{b, out}, err
			}
		}
	}
	res, err := c.HTTP.Do(req)
	out.stop(true) // the transport may still be sending
	if err != nil {
		defer cancel(nil)
		return nil, out.explain(err)
	}
	res.Body = receiving{res.Body, &clock{limit: limit, ctx: ctx, end: cancel}}
	return res, nil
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
