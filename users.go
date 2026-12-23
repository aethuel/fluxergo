package fluxer

import (
	"context"
	"sync"
)

// UserUpdate: a user changed their name, display name or avatar.
type UserUpdate struct {
	Old, New User
}

// Fluxer reports profile changes of others only per shared guild, and never for DM contacts.
// Like discord.js, the client therefore compares every user with their last known state.

type carrier interface{ people(func(User)) }

// Stays empty as long as nobody listens to UserUpdate and CacheUsers is off.
type userBook struct {
	mu    sync.Mutex
	known map[Snowflake]User
}

func (c *Client) tracksUsers() bool {
	return c.cache.has(CacheUsers) || c.events.has(eventUserUpdate.info.id) || load(&c.events.waiters[eventUserUpdate.info.id]) != nil
}

func (b *userBook) meet(u User) (old User, changed bool) {
	if u.ID == "" || u.Username == "" { // webhooks and incomplete data
		return old, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	old, seen := b.known[u.ID]
	if seen && old.Username == u.Username && old.GlobalName == u.GlobalName && old.Avatar == u.Avatar && old.Discriminator == u.Discriminator {
		return old, false
	}
	if b.known == nil {
		b.known = make(map[Snowflake]User)
	}
	b.known[u.ID] = u
	return old, seen
}

func (c *Client) observe(v any) {
	p, ok := v.(carrier)
	if !ok || !c.tracksUsers() {
		return
	}
	p.people(func(u User) {
		if old, changed := c.book.meet(u); changed {
			c.emit(eventUserUpdate, &UserUpdate{Old: old, New: u})
		}
	})
}

func (c *Client) observeUser(u User) {
	if !c.tracksUsers() {
		return
	}
	if old, changed := c.book.meet(u); changed {
		_ = c.lanes.push(context.Background(), c, uint64(number([]byte(u.ID))), task{run: func() {
			c.emit(eventUserUpdate, &UserUpdate{Old: old, New: u})
		}})
	}
}

func (m *Message) people(yield func(User)) {
	if m.WebhookID == "" {
		yield(m.Author)
	}
	for _, u := range m.Mentions {
		yield(u)
	}
}

func (m *Member) people(yield func(User))         { yield(m.User) }
func (g *GuildUser) people(yield func(User))      { yield(g.User) }
func (p *PresenceUpdate) people(yield func(User)) { yield(p.User) }

func (r *ChannelRecipient) people(yield func(User)) { yield(r.User) }

func (ch *Channel) people(yield func(User)) {
	for _, u := range ch.Recipients { // direct messages only
		yield(u)
	}
}

func (g *Guild) people(yield func(User)) {
	for _, m := range g.Members {
		yield(m.User)
	}
}

func (g *GuildMembersChunk) people(yield func(User)) {
	for _, m := range g.Members {
		yield(m.User)
	}
}

func (t *Typing) people(yield func(User)) {
	if t.Member != nil {
		yield(t.Member.User)
	}
}

func (r *Reaction) people(yield func(User)) {
	if r.Member != nil {
		yield(r.Member.User)
	}
}

func (v *VoiceState) people(yield func(User)) {
	if v.Member != nil {
		yield(v.Member.User)
	}
}
