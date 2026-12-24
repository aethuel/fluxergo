// Package fluxer is a library for building Fluxer bots, similar to discord.js.
package fluxer

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// DefaultInstance is the address where the official instance serves its discovery.
const DefaultInstance = "https://api.fluxer.app"

// Client is a bot. Create it with New.
type Client struct {
	// REST is the full API: every Fluxer operation as a method.
	REST *rest.Client

	// Guilds, Channels and Users work like the managers in discord.js.
	Guilds   *GuildManager
	Channels *ChannelManager
	Users    *UserManager

	token string
	log   *slog.Logger

	events emitter
	cache  cache
	book   userBook

	expressions expressions
	lanes       lanes

	shardCount int   // 0: automatic
	shardIDs   []int // empty: all
	shards     atomic.Pointer[[]*shard]
	user       atomic.Pointer[User]
	presence   atomic.Pointer[presence]
	presenceMu sync.Mutex
	running    sync.Mutex
	down       map[Snowflake]bool // unavailable guilds, guarded by cache.mu
}

type config struct {
	instance    string
	userAccount bool
	http        *http.Client
	global      int
	log         *slog.Logger
	workers     int
	cache       Cache
	shardCount  int
	shardIDs    []int
}

// Option configures a client when it is created.
type Option func(*config)

// WithInstance selects a self-hosted instance, e.g. "http://chat.localhost:8080".
func WithInstance(url string) Option { return func(c *config) { c.instance = url } }

// WithHTTPClient replaces the HTTP client, for the API, the gateway and signing in to voice
// servers (sound and video themselves are no HTTP).
func WithHTTPClient(h *http.Client) Option { return func(c *config) { c.http = h } }

// WithGlobalRateLimit sets the requests per second across all routes (default: 50, like the
// server). A negative value disables the limit, e.g. for instances without limits.
func WithGlobalRateLimit(perSecond int) Option { return func(c *config) { c.global = perSecond } }

// WithLogger sets the logger (default: slog.Default).
func WithLogger(l *slog.Logger) Option { return func(c *config) { c.log = l } }

// WithWorkers limits how many handlers run at the same time (default: unlimited).
// With 1, all handlers run strictly one after another.
func WithWorkers(n int) Option { return func(c *config) { c.workers = max(n, 1) } }

// WithCache sets what the client keeps in memory (default: DefaultCache).
func WithCache(what Cache) Option { return func(c *config) { c.cache = what } }

// WithShards splits the guilds across count connections; ids selects the shards of this process.
// Without this option the client starts sharding on its own once the server requires it.
func WithShards(count int, ids ...int) Option {
	return func(c *config) { c.shardCount, c.shardIDs = count, ids }
}

// WithUserAccount logs in a user account instead of a bot; token is then the session
// token. Whether this is allowed depends on the rules of the instance.
func WithUserAccount() Option { return func(c *config) { c.userAccount = true } }

// New creates a client. It does not connect yet.
func New(token string, opts ...Option) *Client {
	cfg := config{instance: DefaultInstance, log: slog.Default(), cache: DefaultCache}
	for _, o := range opts {
		o(&cfg)
	}
	auth := rest.Bot(token)
	if cfg.userAccount {
		auth = rest.User(token)
	}
	c := &Client{
		REST: rest.New(cfg.instance, auth), token: token, log: cfg.log,
		shardCount: cfg.shardCount, shardIDs: cfg.shardIDs,
	}
	c.REST.GlobalRateLimit = cfg.global
	if cfg.http != nil {
		c.REST.HTTP = cfg.http
	}
	c.cache.what = cfg.cache
	c.lanes.init(cfg.workers)
	c.Guilds, c.Channels, c.Users = &GuildManager{c}, &ChannelManager{c}, &UserManager{c}
	return c
}

// User returns the bot's own user. It is nil before the Ready event.
func (c *Client) User() *User { return c.user.Load() }

// Latency is the average round trip of the latest heartbeats of all shards
// (0 until one has been answered).
func (c *Client) Latency() time.Duration {
	var sum, n int64
	for _, s := range c.activeShards() {
		if l := s.latency.Load(); l > 0 {
			sum, n = sum+l, n+1
		}
	}
	if n == 0 {
		return 0
	}
	return time.Duration(sum / n)
}

func (c *Client) activeShards() []*shard {
	if p := c.shards.Load(); p != nil {
		return *p
	}
	return nil
}

// Happens when an object was built by hand instead of coming from the client.
var errNoClient = errors.New("fluxer: object does not come from a client")

// Reason sets the audit log reason: member.Kick(fluxer.Reason(ctx, "spam")).
func Reason(ctx context.Context, reason string) context.Context { return rest.WithReason(ctx, reason) }
