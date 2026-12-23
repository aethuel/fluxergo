package fluxer

import (
	"context"

	"github.com/aethuel/fluxergo/rest"
)

// GuildManager is the counterpart of client.guilds in discord.js.
type GuildManager struct{ client *Client }

// Get returns a guild from the cache. Do not modify the result.
func (g *GuildManager) Get(id Snowflake) (*Guild, bool) { return g.client.cache.guild(id) }

// List returns all guilds from the cache.
func (g *GuildManager) List() []*Guild { return g.client.cache.guildList() }

// Fetch fetches a guild from the server.
func (g *GuildManager) Fetch(ctx context.Context, id Snowflake) (*Guild, error) {
	out, err := g.client.REST.GetGuild(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Guild{GuildResponse: *out, client: g.client}, nil
}

// ChannelManager is the counterpart of client.channels.
type ChannelManager struct{ client *Client }

// Get returns a channel or thread from the cache. Do not modify the result.
func (m *ChannelManager) Get(id Snowflake) (*Channel, bool) { return m.client.cache.channel(id) }

// Fetch fetches a channel or thread from the server.
func (m *ChannelManager) Fetch(ctx context.Context, id Snowflake) (*Channel, error) {
	out, err := m.client.REST.GetChannel(ctx, id)
	if err != nil {
		return nil, err
	}
	return m.client.channel(*out), nil
}

// UserManager is the counterpart of client.users.
type UserManager struct{ client *Client }

// Get returns the last seen state of a user (only with CacheUsers or a handler
// for UserUpdate).
func (m *UserManager) Get(id Snowflake) (User, bool) {
	b := &m.client.book
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok := b.known[id]
	return u, ok
}

// Fetch fetches a user from the server. If they changed since last time, a UserUpdate
// follows; for users without a shared guild this is the only immediate way.
func (m *UserManager) Fetch(ctx context.Context, id Snowflake) (*User, error) {
	u, err := m.client.REST.GetUserByID(ctx, id)
	if err == nil {
		m.client.observeUser(*u)
	}
	return u, err
}

// CreateDM opens the direct message channel with a user.
func (m *UserManager) CreateDM(ctx context.Context, id Snowflake) (*Channel, error) {
	out, err := m.client.REST.CreatePrivateChannel(ctx, &rest.CreatePrivateChannelRequest{RecipientID: &id})
	if err != nil {
		return nil, err
	}
	return m.client.channel(*out), nil
}

// Send sends a user a direct message.
func (m *UserManager) Send(ctx context.Context, id Snowflake, content string) (*Message, error) {
	ch, err := m.CreateDM(ctx, id)
	if err != nil {
		return nil, err
	}
	return ch.Send(ctx, content)
}
