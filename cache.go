package fluxer

import (
	"slices"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// Cache selects what the client keeps in memory.
type Cache uint8

// Parts of the cache, combine them with |.
const (
	CacheGuilds      Cache = 1 << iota // name, owner etc. of every guild
	CacheChannels                      // channels and active threads
	CacheRoles                         // roles
	CacheMembers                       // members; can take a lot of memory in large guilds
	CacheVoiceStates                   // who is in which voice channel
	CacheUsers                         // users from all events, for Users.Get

	// CacheNone keeps nothing in memory.
	CacheNone Cache = 0
	// DefaultCache is the default.
	DefaultCache = CacheGuilds | CacheChannels | CacheRoles
)

// Cached objects are never modified, only replaced, so pointers can be handed out without copying.
type cache struct {
	what     Cache
	mu       sync.RWMutex
	guilds   map[Snowflake]*guildCache
	channels map[Snowflake]*Channel
}

type guildCache struct {
	guild    *Guild
	channels []Snowflake // keys in cache.channels
	roles    map[Snowflake]*Role
	members  map[Snowflake]*Member
	voice    map[Snowflake]*VoiceState
}

func (c *cache) has(what Cache) bool { return c.what&what != 0 }

// Only call with the write lock held.
func (c *cache) entry(id Snowflake) *guildCache {
	e := c.guilds[id]
	if e == nil {
		if c.guilds == nil {
			c.guilds = make(map[Snowflake]*guildCache)
		}
		e = &guildCache{}
		c.guilds[id] = e
	}
	return e
}

func (c *cache) load(g *Guild) {
	if c.what&^CacheUsers == CacheNone {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(g.ID)
	if c.has(CacheGuilds) {
		e.guild = bare(g)
	}
	if c.has(CacheChannels) {
		c.dropChannels(e)
		e.channels = make([]Snowflake, 0, len(g.Channels)+len(g.Threads))
		c.addChannels(g.Channels)
		c.addChannels(g.Threads)
	}
	if c.has(CacheRoles) {
		e.roles = make(map[Snowflake]*Role, len(g.Roles))
		for _, r := range g.Roles {
			e.roles[r.ID] = r
		}
	}
	if c.has(CacheMembers) {
		e.members = make(map[Snowflake]*Member, len(g.Members))
		for _, m := range g.Members {
			e.members[m.User.ID] = m
		}
	}
	if c.has(CacheVoiceStates) {
		e.voice = make(map[Snowflake]*VoiceState, len(g.VoiceStates))
		for _, v := range g.VoiceStates {
			e.voice[v.UserID] = v
		}
	}
}

func bare(g *Guild) *Guild {
	return &Guild{GuildResponse: g.GuildResponse, JoinedAt: g.JoinedAt, client: g.client}
}

func (c *cache) updateGuild(g *Guild) {
	if !c.has(CacheGuilds) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(g.ID)
	n := bare(g)
	if e.guild != nil && n.JoinedAt.IsZero() {
		n.JoinedAt = e.guild.JoinedAt
	}
	e.guild = n
}

func (c *cache) removeGuild(id Snowflake) *Guild {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.guilds[id]
	delete(c.guilds, id)
	if e == nil {
		return nil
	}
	c.dropChannels(e)
	return e.guild
}

func (c *cache) guild(id Snowflake) (*Guild, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds[id]; e != nil && e.guild != nil {
		return e.guild, true
	}
	return nil, false
}

func (c *cache) guildList() []*Guild {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]*Guild, 0, len(c.guilds))
	for _, e := range c.guilds {
		if e.guild != nil {
			out = append(out, e.guild)
		}
	}
	return out
}

func (c *cache) channel(id Snowflake) (*Channel, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ch, ok := c.channels[id]
	return ch, ok
}

func (c *cache) role(guildID, id Snowflake) (*Role, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds[guildID]; e != nil {
		r, ok := e.roles[id]
		return r, ok
	}
	return nil, false
}

func (c *cache) member(guildID, id Snowflake) (*Member, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds[guildID]; e != nil {
		m, ok := e.members[id]
		return m, ok
	}
	return nil, false
}

func (c *cache) voiceState(guildID, id Snowflake) (*VoiceState, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds[guildID]; e != nil {
		v, ok := e.voice[id]
		return v, ok
	}
	return nil, false
}

func (c *cache) putChannels(list ...*Channel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.addChannels(list)
}

// Only call with the write lock held, same for dropChannels.
func (c *cache) addChannels(list []*Channel) {
	if c.channels == nil {
		c.channels = make(map[Snowflake]*Channel, len(list))
	}
	for _, ch := range list {
		if _, known := c.channels[ch.ID]; !known && ch.GuildID != "" {
			e := c.entry(ch.GuildID)
			e.channels = append(e.channels, ch.ID)
		}
		c.channels[ch.ID] = ch
	}
}

func (c *cache) dropChannels(e *guildCache) {
	for _, id := range e.channels {
		delete(c.channels, id)
	}
	e.channels = nil
}

func (c *cache) removeChannel(ch *Channel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.channels[ch.ID]
	delete(c.channels, ch.ID)
	guild := ch.GuildID
	if guild == "" && old != nil {
		guild = old.GuildID
	}
	e := c.guilds[guild]
	if e == nil {
		return
	}
	e.channels = slices.DeleteFunc(e.channels, func(id Snowflake) bool {
		t := c.channels[id]
		if t != nil && t.ParentID == ch.ID && t.IsThread() { // threads disappear with their channel
			delete(c.channels, id)
			return true
		}
		return id == ch.ID
	})
}

func (c *cache) putRoles(guildID Snowflake, list ...*Role) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(guildID)
	if e.roles == nil {
		e.roles = make(map[Snowflake]*Role)
	}
	for _, r := range list {
		e.roles[r.ID] = r
	}
}

func (c *cache) removeRole(guildID, id Snowflake) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.guilds[guildID]; e != nil {
		delete(e.roles, id)
	}
}

func (c *cache) putMembers(guildID Snowflake, list ...*Member) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(guildID)
	if e.members == nil {
		e.members = make(map[Snowflake]*Member)
	}
	for _, m := range list {
		e.members[m.User.ID] = m
	}
}

func (c *cache) removeMember(guildID, id Snowflake) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.guilds[guildID]; e != nil {
		delete(e.members, id)
		delete(e.voice, id)
	}
}

func (c *cache) putVoiceState(v *VoiceState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(v.GuildID)
	if v.ChannelID == "" {
		delete(e.voice, v.UserID)
		return
	}
	if e.voice == nil {
		e.voice = make(map[Snowflake]*VoiceState)
	}
	e.voice[v.UserID] = v
}

// PermissionsIn computes the permissions of a member in a channel.
// ok is false if the guild, channel or roles are not cached.
func (c *Client) PermissionsIn(ch *Channel, m *Member) (p Permissions, ok bool) {
	g, found := c.cache.guild(ch.GuildID)
	if !found {
		return 0, false
	}
	const all = ^Permissions(0)
	if g.OwnerID == m.User.ID {
		return all, true
	}
	if ch.IsThread() { // threads inherit the permissions of their channel
		if ch, found = c.cache.channel(ch.ParentID); !found {
			return 0, false
		}
	}
	everyone, found := c.cache.role(g.ID, g.ID) // @everyone has the ID of the guild
	if !found {
		return 0, false
	}
	p = everyone.Permissions
	for _, id := range m.Roles {
		if r, ok := c.cache.role(g.ID, id); ok {
			p |= r.Permissions
		}
	}
	if p&rest.PermissionAdministrator != 0 {
		return all, true
	}
	var roleAllow, roleDeny, memberAllow, memberDeny Permissions
	for _, o := range ch.PermissionOverwrites {
		switch {
		case o.ID == g.ID:
			p = p&^o.Deny | o.Allow
		case o.Type == rest.ChannelOverwriteTypeMember && o.ID == m.User.ID:
			memberAllow, memberDeny = o.Allow, o.Deny
		case slices.Contains(m.Roles, o.ID):
			roleAllow |= o.Allow
			roleDeny |= o.Deny
		}
	}
	p = p&^roleDeny | roleAllow
	return p&^memberDeny | memberAllow, true
}
