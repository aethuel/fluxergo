// Package fluxer is a library for building Fluxer bots, similar to discord.js.
package fluxer

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// DefaultInstance is the address where the official instance serves its discovery.
const DefaultInstance = rest.DefaultInstance

// ClientOptions change how a client works. All of them are optional.
type ClientOptions struct {
	// Instance is the address of a self-hosted instance, e.g. "https://chat.example.org". Without it, the official one is used.
	Instance string
	// Intents are the groups of events the bot wants, combined with |, see GatewayIntentBits. Without them everything arrives.
	Intents Intents

	// Presence is how the bot appears from the beginning.
	Presence PresenceData
	// AllowedMentions says whom a message notifies if it does not say so itself.
	AllowedMentions *MessageMentionOptions
	// EnforceNonce makes it safe to send messages again when the connection breaks, see MessageOptions.EnforceNonce.
	EnforceNonce bool

	// MakeCache limits what the client keeps in memory. KeepOverLimit says what stays anyway, and Sweepers remove old things from
	// time to time.
	MakeCache     CacheLimits
	KeepOverLimit CacheFilters
	Sweepers      SweeperOptions

	// WaitGuildTimeout is how long ClientReady waits for all guilds, without it 15 seconds.
	WaitGuildTimeout time.Duration

	// REST changes how requests are sent, WS changes the live connection.
	REST rest.Options
	WS   WebSocketOptions

	// Logger gets what happens in the background, without it slog.Default.
	Logger *slog.Logger
	// Workers is how many handlers may run at the same time, without it any number. With 1 they run strictly one after another.
	Workers int
	// Sequential lets the events of a guild wait until all handlers of the one before are done. Without it, handlers only begin in
	// order, and one that waits for something does not hold up the others.
	Sequential bool
	// UserAccount logs in a user account instead of a bot, see SignIn. Whether this is allowed depends on the rules of the instance.
	UserAccount bool
}

// WebSocketOptions change the live connection. A negative time means to wait forever.
type WebSocketOptions struct {
	// ShardCount is the number of connections the guilds are split across, and ShardIDs are those of this program. Without them, the
	// client opens as many as the server requires.
	ShardCount int
	ShardIDs   []int

	HelloTimeout time.Duration // for the first answer of the server, without it 20 seconds
	ReadyTimeout time.Duration // until the server has finished the login, without it a minute
	// NoCompression turns off the compression. The bot then receives about three times as much data.
	NoCompression bool
	// InitialGuild is for user accounts: a guild the person looks at right away. It then tells everything from the start, even
	// if it is a large one.
	InitialGuild Snowflake
	// Flags are for user accounts: what else the gateway should tell, see GatewayIdentifyFlags.
	Flags int

	// UpdateSessionInfo gets where a connection was when Login ends, and RetrieveSessionInfo returns it at the next start. Then
	// nothing gets lost during a restart that takes less than a minute: the events from in between still arrive.
	UpdateSessionInfo   func(shardID int, info *SessionInfo)
	RetrieveSessionInfo func(shardID int) (*SessionInfo, error)
}

// Client is a bot. Create it with NewClient.
type Client struct {
	// REST is the full API: every Fluxer operation as a method.
	REST *rest.Client
	// WS tells about the live connections.
	WS *WebSocketManager

	Guilds   *GuildManager
	Channels *ChannelManager
	Users    *UserManager
	Sweepers *Sweepers
	// Friends only works with ClientOptions.UserAccount.
	Friends *FriendManager
	// Shard is set if a ShardingManager has started this program, to talk to the others.
	Shard *ShardClientUtil

	options ClientOptions
	token   string
	log     *slog.Logger

	events    emitter
	cache     cache
	calls     callBook
	lanes     lanes
	pace      pace // of commands that count for the whole account
	presences presences
	asked     sync.Map                  // nonces of Members.FetchAll
	place     atomic.Pointer[[2]string] // where the bot runs, latitude and longitude

	shards      atomic.Pointer[[]*shard]
	self        atomic.Pointer[ClientUser]
	application atomic.Pointer[ClientApplication]
	readyAt     atomic.Pointer[time.Time]
	session     atomic.Pointer[context.Context] // ends when the bot signs off
	stop        atomic.Pointer[context.CancelFunc]
	running     sync.Mutex
	meeting     sync.Mutex         // one at a time finds out who the bot is
	down        map[Snowflake]bool // unavailable guilds, guarded by cache.mu
}

// NewClient creates a client. It connects with Login.
func NewClient(options ...ClientOptions) *Client {
	c := &Client{options: first(options)}
	o := &c.options
	if o.Instance == "" {
		o.Instance = DefaultInstance
	}
	if c.log = o.Logger; c.log == nil {
		c.log = slog.Default()
	}
	c.REST = rest.New(o.Instance, rest.Anonymous(), o.REST)
	c.cache.init(c)
	c.lanes.init(o)
	c.WS = &WebSocketManager{c}
	c.Guilds = &GuildManager{Cache[*Guild]{allGuilds{c}}, c}
	c.Channels = &ChannelManager{Cache[*Channel]{allChannels{c}}, c}
	c.Users = &UserManager{Cache[*User]{everybody{c}}, c}
	c.Friends = &FriendManager{c}
	c.Sweepers = &Sweepers{client: c}
	c.Shard = newShardClientUtil(c)
	if p := o.Presence; p.Status != "" || p.Activities != nil || p.AFK != nil || p.Mobile != nil {
		_ = c.setPresence(context.Background(), p) // not connected yet, it is only remembered
	}
	return c
}

// Options are the options the client was created with. After Login, WS.ShardCount is how many connections the whole bot has.
func (c *Client) Options() ClientOptions {
	o := c.options
	if len(c.activeShards()) > 0 {
		o.WS.ShardCount = c.shardTotal()
	}
	return o
}

// User is the bot itself, nil before it is logged in.
func (c *Client) User() *ClientUser { return c.self.Load() }

// IsReady reports whether the bot is connected.
func (c *Client) IsReady() bool { return c.Status() == Status.Ready }

// ReadyAt is when the bot became ready, zero before.
func (c *Client) ReadyAt() time.Time {
	if t := c.readyAt.Load(); t != nil {
		return *t
	}
	return time.Time{}
}

// Uptime is how long the bot has been ready.
func (c *Client) Uptime() time.Duration {
	if t := c.ReadyAt(); !t.IsZero() {
		return time.Since(t)
	}
	return 0
}

func (c *Client) life() context.Context {
	if ctx := c.session.Load(); ctx != nil {
		return *ctx
	}
	return context.Background()
}

func (c *Client) activeShards() []*shard {
	if p := c.shards.Load(); p != nil {
		return *p
	}
	return nil
}

func (c *Client) shardTotal() int {
	if list := c.activeShards(); len(list) > 0 {
		return list[0].count
	}
	return max(c.options.WS.ShardCount, 1)
}

func (c *Client) shardFor(guildID Snowflake) *shard {
	for _, s := range c.activeShards() {
		if s.count == 1 || ShardIDForGuildID(guildID, s.count) == s.id {
			return s
		}
	}
	return nil
}

func (c *Client) send(ctx context.Context, guildID Snowflake, op int, data any) error {
	s := c.shardFor(guildID)
	if s == nil {
		return ErrNotConnected
	}
	return s.command(ctx, op, data)
}

// ShardIDForGuildID is which of count connections is responsible for a guild.
func ShardIDForGuildID(guildID Snowflake, count int) int {
	if count <= 1 {
		return 0
	}
	return int(uint64(number([]byte(guildID))) >> 22 % uint64(count))
}
