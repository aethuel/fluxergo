package fluxer

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Invite leads to a channel of a guild.
type Invite struct {
	Code          string    `json:"code"`
	GuildID       Snowflake `json:"-"`
	Inviter       *User     `json:"inviter,omitzero"` // nil if it is not known
	Uses          int       `json:"uses,omitzero"`
	MaxUses       int       `json:"max_uses,omitzero"`   // 0: any number
	MaxAge        int       `json:"max_age,omitzero"`    // seconds, 0: forever
	Temporary     bool      `json:"temporary,omitzero"`  // members leave again when they go offline
	CreatedAt     time.Time `json:"created_at,omitzero"` // only from FetchAll and InviteCreate
	ExpiresAt     time.Time `json:"expires_at,omitzero"` // zero if it stays
	MemberCount   int       `json:"member_count,omitzero"`
	PresenceCount int       `json:"presence_count,omitzero"` // how many are online
	Type          int       `json:"type,omitzero"`

	inviteData
	client *Client
}

type inviteData struct {
	RawGuild   *Guild    `json:"guild,omitzero"`
	RawChannel *Channel  `json:"channel,omitzero"`
	RawGuildID Snowflake `json:"guild_id,omitzero"`
	RawPlace   Snowflake `json:"channel_id,omitzero"`
}

func (i *Invite) key() Snowflake { return Snowflake(i.Code) }

func (i *Invite) bind(c *Client) {
	i.client = c
	if i.GuildID = i.RawGuildID; i.GuildID == "" && i.RawGuild != nil {
		i.GuildID = i.RawGuild.ID
	}
	if i.RawGuild != nil {
		i.RawGuild.bind(c)
	}
	if i.RawChannel != nil {
		i.RawChannel.GuildID, i.RawChannel.partial = i.GuildID, true
		i.RawChannel.bind(c)
	}
	i.Inviter = c.adopt(i.Inviter)
}

// String is the address, so an invite can be sent as it is.
func (i *Invite) String() string { return i.URL() }

// URL is the address to pass on.
func (i *Invite) URL() string {
	if i.client == nil || i.client.REST.Known() == nil {
		return ""
	}
	return strings.TrimRight(i.client.REST.Known().Invite, "/") + "/" + i.Code
}

// Guild is the guild the invite leads to, nil for a group.
func (i *Invite) Guild() *Guild {
	if i.client != nil {
		if g := i.client.cache.guild(i.GuildID); g != nil {
			return g
		}
	}
	if i.RawGuild != nil {
		return i.RawGuild
	}
	return i.client.guild(i.GuildID)
}

// Channel is the channel the invite leads to.
func (i *Invite) Channel() *Channel {
	if i.RawChannel != nil {
		if i.client != nil {
			if ch := i.client.cache.channel(i.RawChannel.ID); ch != nil {
				return ch
			}
		}
		return i.RawChannel
	}
	return i.client.channel(i.RawPlace, i.GuildID)
}

// Delete deletes the invite.
func (i *Invite) Delete(ctx context.Context, reason ...string) error {
	return i.client.run(because(ctx, reason...), rest.Ops.DeleteInvite, nil, Snowflake(i.Code))
}

// InviteCreateOptions describe a new invite. All of them are optional.
type InviteCreateOptions struct {
	MaxAge    *int   `json:"max_age,omitzero"`  // seconds, new(0) for forever, without it a day
	MaxUses   int    `json:"max_uses,omitzero"` // without it any number
	Temporary bool   `json:"temporary,omitzero"`
	Unique    bool   `json:"unique,omitzero"` // never return one that exists already
	Reason    string `json:"-"`
}

func (c *Client) createInvite(ctx context.Context, channel, guild Snowflake, o InviteCreateOptions) (*Invite, error) {
	i, err := c.call[Invite](because(ctx, o.Reason), rest.Ops.CreateChannelInvite, o, channel)
	if err != nil {
		return nil, err
	}
	c.cache.putInvites(guild, i)
	return i, nil
}

func (c *Client) fetchInvites(ctx context.Context, op *rest.Operation, id, guild Snowflake) (Collection[*Invite], error) {
	list, err := c.list[Invite](ctx, op, nil, id)
	if err != nil {
		return nil, err
	}
	c.cache.putInvites(guild, list...)
	return list, nil
}

// FetchInvite looks up an invite by its code or address: where it leads and how many members are there.
func (c *Client) FetchInvite(ctx context.Context, code string) (*Invite, error) {
	return c.call[Invite](ctx, rest.Ops.GetInvite, nil, Snowflake(inviteCode(code)))
}

func inviteCode(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	return s[strings.LastIndexByte(s, '/')+1:]
}

// GuildInviteManager is guild.Invites.
type GuildInviteManager struct {
	// Cache is what the client has seen or fetched, by the code. For all of them use FetchAll.
	Cache Cache[*Invite]
	guild *Guild
}

// Create creates an invite to a channel.
func (m GuildInviteManager) Create[C ChannelResolvable](ctx context.Context, channel C, options ...InviteCreateOptions) (*Invite, error) {
	return m.guild.owner().createInvite(ctx, idOf(channel), m.guild.id(), first(options))
}

// Fetch returns an invite of the guild, from the cache if possible.
func (m GuildInviteManager) Fetch(ctx context.Context, code string, options ...FetchOptions) (*Invite, error) {
	code = inviteCode(code)
	if i := m.Cache.Get(Snowflake(code)); i != nil && !first(options).Force {
		return i, nil
	}
	if m.guild.owner() == nil {
		return nil, errNoClient
	}
	return m.guild.client.FetchInvite(ctx, code)
}

// FetchInvitesOptions choose which invites FetchAll returns.
type FetchInvitesOptions struct {
	ChannelID Snowflake // only those to this channel
}

// FetchAll fetches all invites of the guild.
func (m GuildInviteManager) FetchAll(ctx context.Context, options ...FetchInvitesOptions) (Collection[*Invite], error) {
	if id := first(options).ChannelID; id != "" {
		return m.guild.owner().fetchInvites(ctx, rest.Ops.ListChannelInvites, id, m.guild.id())
	}
	return m.guild.owner().fetchInvites(ctx, rest.Ops.ListGuildInvites, m.guild.id(), m.guild.id())
}

// Delete deletes an invite.
func (m GuildInviteManager) Delete(ctx context.Context, code string, reason ...string) error {
	if m.guild.owner() == nil {
		return errNoClient
	}
	return m.guild.client.run(because(ctx, reason...), rest.Ops.DeleteInvite, nil, Snowflake(inviteCode(code)))
}

// InviteGenerationOptions change what GenerateInvite returns.
type InviteGenerationOptions struct {
	Permissions Permissions // already chosen, combine PermissionFlagsBits with |
	Guild       Snowflake   // already chosen, too
	// DisableGuildSelect asks not to offer any other guild than Guild. The apps of Fluxer do not follow it yet.
	DisableGuildSelect bool
	Channel            Snowflake // a group instead of a guild
}

// GenerateInvite is the address where people add the bot to their guild. It is "" before Login.
func (c *Client) GenerateInvite(options ...InviteGenerationOptions) string {
	o := first(options)
	app := c.Application()
	if app == nil {
		return ""
	}
	q := url.Values{"client_id": {string(app.ID)}, "scope": {"bot"}, "permissions": {strconv.FormatUint(uint64(o.Permissions), 10)}}
	if o.Guild != "" {
		q.Set("guild_id", string(o.Guild))
	}
	if o.DisableGuildSelect {
		q.Set("disable_guild_select", "true")
	}
	if o.Channel != "" {
		q.Set("channel_id", string(o.Channel))
	}
	return c.address("/oauth2/authorize?" + q.Encode())
}
