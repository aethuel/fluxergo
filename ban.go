package fluxer

import (
	"context"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// GuildBan is somebody who is banned from a guild.
type GuildBan struct {
	GuildID     Snowflake `json:"guild_id,omitzero"`
	User        *User     `json:"user"`
	Reason      string    `json:"reason,omitzero"` // only after Fetch, the event does not tell it
	ModeratorID Snowflake `json:"moderator_id,omitzero"`
	BannedAt    time.Time `json:"banned_at,omitzero"`
	ExpiresAt   time.Time `json:"expires_at,omitzero"` // zero if it stays

	client *Client
}

func (b *GuildBan) key() Snowflake {
	if b.User == nil {
		return ""
	}
	return b.User.ID
}

func (b *GuildBan) bind(c *Client) {
	b.client = c
	b.User = c.adopt(b.User)
}

// Partial reports whether the reason is not known. Fetch gets it.
func (b *GuildBan) Partial() bool { return b.BannedAt.IsZero() }

// Guild is the guild. If the client does not know it, only its ID is set.
func (b *GuildBan) Guild() *Guild { return b.client.guild(b.GuildID) }

// Fetch asks the server for the current state.
func (b *GuildBan) Fetch(ctx context.Context) (*GuildBan, error) {
	return b.Guild().Bans.Fetch(ctx, b.key(), FetchOptions{Force: true})
}

// BanOptions say how to ban somebody.
type BanOptions struct {
	Reason               string
	DeleteMessageSeconds int           // also delete what they have written in this time, up to 7 days
	Duration             time.Duration // Fluxer lifts the ban after this time, 0 for never
}

// GuildBanManager is guild.Bans.
type GuildBanManager struct {
	// Cache is what the client has seen or fetched. For all of them use FetchAll.
	Cache Cache[*GuildBan]
	guild *Guild
}

// Create bans somebody, even if they are not a member.
func (m GuildBanManager) Create[U UserResolvable](ctx context.Context, user U, options ...BanOptions) error {
	o := first(options)
	body := &rest.GuildBanCreateRequest{Reason: setIf(o.Reason)}
	if o.DeleteMessageSeconds > 0 {
		body.DeleteMessageSeconds = &o.DeleteMessageSeconds
	}
	if o.Duration > 0 {
		body.BanDurationSeconds = new(int(o.Duration / time.Second))
	}
	return m.guild.owner().run(because(ctx, o.Reason), rest.Ops.BanGuildMember, body, m.guild.id(), idOf(user))
}

// Remove lifts a ban.
func (m GuildBanManager) Remove[U UserResolvable](ctx context.Context, user U, reason ...string) error {
	return m.guild.owner().run(because(ctx, reason...), rest.Ops.UnbanGuildMember, nil, m.guild.id(), idOf(user))
}

// Fetch returns the ban of a user. IsNotFound means that they are not banned.
func (m GuildBanManager) Fetch[U UserResolvable](ctx context.Context, user U, options ...FetchOptions) (*GuildBan, error) {
	id, o := idOf(user), first(options)
	if b := m.Cache.Get(id); b != nil && !b.Partial() && !o.Force {
		return b, nil
	}
	c := m.guild.owner()
	b, err := c.call[GuildBan](ctx, rest.Ops.GetGuildBan, nil, m.guild.id(), id)
	if err != nil {
		return nil, err
	}
	b.GuildID = m.guild.id()
	if o.keeps() {
		c.cache.putBans(b.GuildID, b)
	}
	return b, nil
}

// FetchAll fetches all bans of the guild.
func (m GuildBanManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*GuildBan], error) {
	c := m.guild.owner()
	list, err := c.list[GuildBan](ctx, rest.Ops.ListGuildBans, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		b.GuildID = m.guild.id()
	}
	if first(options).keeps() {
		c.cache.putBans(m.guild.id(), list...)
	}
	return list, nil
}
