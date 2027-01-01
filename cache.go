package fluxer

import (
	"maps"
	"slices"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// CacheLimits say how much stays in memory: per guild, for messages and threads per channel, for users in total.
// What is not set has no limit, except for messages with 200. new(0) keeps nothing.
type CacheLimits struct {
	GuildManager                *int // only new(0) makes a difference, the same for the next two
	ChannelManager              *int
	RoleManager                 *int
	UserManager                 *int
	GuildMemberManager          *int
	MessageManager              *int
	ThreadManager               *int
	ThreadMemberManager         *int
	VoiceStateManager           *int
	PresenceManager             *int
	GuildEmojiManager           *int
	GuildStickerManager         *int
	GuildSoundboardSoundManager *int
	GuildBanManager             *int
	GuildInviteManager          *int
	StageInstanceManager        *int
	ReactionManager             *int
	ReactionUserManager         *int
	PollAnswerVoterManager      *int
}

// CacheNothing are the limits for a bot that keeps nothing in memory. It still knows its own roles in each guild if it keeps
// at least GuildManager and RoleManager.
var CacheNothing = CacheLimits{
	new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0), new(0),
}

// CacheFilters choose what stays even above a limit: fn returns true for it. It may look at anything in the cache.
type CacheFilters struct {
	Users        func(*User) bool
	GuildMembers func(*GuildMember) bool
	Messages     func(*Message) bool
	Threads      func(*Channel) bool
	Presences    func(*Presence) bool
}

type kind uint8

const (
	kindGuilds kind = iota
	kindChannels
	kindRoles
	kindUsers
	kindMembers
	kindMessages
	kindThreads
	kindThreadMembers
	kindVoiceStates
	kindPresences
	kindEmojis
	kindStickers
	kindSounds
	kindBans
	kindInvites
	kindStages
	kindReactions
	kindReactionUsers
	kindVoters
	kindCount
)

type kindSet uint32

func setOf(list ...kind) (s kindSet) {
	for _, k := range list {
		s |= 1 << k
	}
	return s
}

const defaultMessages = 200

func (l CacheLimits) numbers() (out [kindCount]int) {
	for i, n := range [kindCount]*int{l.GuildManager, l.ChannelManager, l.RoleManager, l.UserManager, l.GuildMemberManager, l.MessageManager, l.ThreadManager, l.ThreadMemberManager,
		l.VoiceStateManager, l.PresenceManager, l.GuildEmojiManager, l.GuildStickerManager, l.GuildSoundboardSoundManager, l.GuildBanManager, l.GuildInviteManager, l.StageInstanceManager, l.ReactionManager, l.ReactionUserManager, l.PollAnswerVoterManager} {
		switch {
		case n != nil:
			out[i] = max(*n, 0)
		case kind(i) == kindMessages:
			out[i] = defaultMessages
		default:
			out[i] = -1
		}
	}
	return out
}

// Cached objects are never modified, only replaced, so pointers can be handed out without copying.
type cache struct {
	client *Client
	limits [kindCount]int
	keeps  kindSet

	mu       sync.RWMutex
	me       Snowflake // the own account
	guilds   store[*guildCache]
	channels map[Snowflake]*Channel // all of them
	private  store[*Channel]        // direct messages
	messages messageBook
	people   userBook
}

type guildCache struct {
	id            Snowflake
	loaded        bool // the gateway has told everything about it
	guild         *Guild
	me            *GuildMember // the own account, whatever else is kept
	channels      store[*Channel]
	roles         store[*Role]
	members       store[*GuildMember]
	voice         []*VoiceState // somebody can be there with several devices
	presences     store[*Presence]
	emojis        store[*GuildEmoji]
	stickers      store[*Sticker]
	sounds        store[*SoundboardSound]
	bans          store[*GuildBan]
	invites       store[*Invite]
	stages        store[*StageInstance]
	threadMembers map[Snowflake]*store[*ThreadMember]
}

func (g *guildCache) key() Snowflake { return g.id }

func (c *cache) init(client *Client) {
	c.client = client
	c.limits = client.options.MakeCache.numbers()
	for i, n := range c.limits {
		if n != 0 {
			c.keeps |= 1 << i
		}
	}
	if c.limits[kindChannels] == 0 { // threads are channels
		c.keeps &^= 1 << kindThreads
	}
	c.messages.cache = c
}

func (c *cache) has(k kind) bool    { return c.keeps&(1<<k) != 0 }
func (c *cache) any(s kindSet) bool { return c.keeps&s != 0 }
func (c *cache) limit(k kind) int   { return c.limits[k] }

// complete: everything the gateway tells about a guild is kept.
func (c *cache) complete() bool {
	all := wholeGuild &^ setOf(kindMessages, kindUsers)
	return c.keeps&all == all
}

// guildless keeps nothing about guilds.
func (c *cache) guildless() bool {
	return c.keeps&^setOf(kindUsers, kindMessages, kindReactions, kindReactionUsers, kindVoters) == 0
}

func (c *cache) setMe(id Snowflake) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.me = id
}

func (c *cache) myID() Snowflake {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.me
}

func (c *cache) myself(guild Snowflake) *GuildMember {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds.get(guild); e != nil {
		return e.me
	}
	return nil
}

// read gives access to what is known about a guild, under the lock.
func (c *cache) read[T any](guild Snowflake, fn func(*guildCache) T) (v T) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e := c.guilds.get(guild); e != nil {
		v = fn(e)
	}
	return v
}

// write changes what is known about a guild, under the lock.
func (c *cache) write(guild Snowflake, k kind, fn func(*guildCache)) {
	if guild == "" || !c.has(k) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	fn(c.entry(guild))
}

// Only call with the lock held.
func (c *cache) entry(id Snowflake) *guildCache {
	e := c.guilds.get(id)
	if e == nil {
		e = &guildCache{id: id}
		c.guilds.put(e)
	}
	return e
}

// --- Guilds ---

// load takes over everything the gateway tells about a guild.
func (c *cache) load(g *Guild, d *guildData) {
	if c.guildless() {
		return
	}
	defer c.trimFiltered(g.ID, d.Threads) // after the lock
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(g.ID)
	e.loaded = true
	if i := slices.IndexFunc(d.Members, func(m *GuildMember) bool { return m.ID == c.me }); i >= 0 {
		e.me = d.Members[i]
	}
	if c.has(kindGuilds) {
		e.guild = g
		if g.loaded != nil { // only the handlers get what the client does not keep
			e.guild = new(*g)
			e.guild.loaded = nil
			e.guild.bind(c.client)
		}
	}
	if c.has(kindChannels) {
		c.dropChannels(e)
		c.keepChannels(d.Channels)
		c.keepChannels(d.Threads)
	}
	fill(c, &e.roles, kindRoles, d.Roles)
	fill(c, &e.members, kindMembers, d.Members, c.isMe)
	fill(c, &e.emojis, kindEmojis, d.Emojis)
	fill(c, &e.stickers, kindStickers, d.Stickers)
	fill(c, &e.sounds, kindSounds, d.Sounds)
	fill(c, &e.stages, kindStages, d.StageInstances)
	fill(c, &e.presences, kindPresences, d.Presences)
	if c.has(kindVoiceStates) {
		e.voice = d.VoiceStates
	}
}

// trimFiltered removes what is above the limits and has to be asked for one by one.
func (c *cache) trimFiltered(guild Snowflake, threads []*Channel) {
	c.trimMembers(guild)
	c.trimPresences(guild)
	c.trimThreads(threads)
}

// asks reports whether a filter of the bot decides, see trimAsking.
func (c *cache) asks(k kind) bool {
	keep := &c.client.options.KeepOverLimit
	return k == kindMembers && keep.GuildMembers != nil || k == kindPresences && keep.Presences != nil
}

func storeOf[V keyed](c *cache, guild Snowflake, in func(*guildCache) *store[V]) func() *store[V] {
	return func() *store[V] {
		if e := c.guilds.get(guild); e != nil {
			return in(e)
		}
		return nil
	}
}

func fill[V keyed](c *cache, s *store[V], k kind, list []V, keep ...func(V) bool) {
	if !c.has(k) || list == nil && s.len() > 0 && k != kindRoles && k != kindEmojis && k != kindStickers {
		return
	}
	*s = store[V]{}
	for _, v := range list {
		s.put(v)
	}
	if !c.asks(k) {
		s.trim(c.limit(k), first(keep))
	}
}

func (c *cache) updateGuild(g *Guild) {
	c.write(g.ID, kindGuilds, func(e *guildCache) { e.guild = g })
}

// keepNumbers takes over what an update leaves out.
func (g *Guild) keepNumbers(old *Guild) {
	if old == nil {
		return
	}
	if g.JoinedAt.IsZero() {
		g.JoinedAt = old.JoinedAt
	}
	if g.MemberCount == 0 {
		g.MemberCount = old.MemberCount
	}
	if g.OnlineCount == 0 {
		g.OnlineCount = old.OnlineCount
	}
	if g.StageCounts == nil {
		g.StageCounts = old.StageCounts
	}
	if !g.soundboard {
		g.Soundboard = old.Soundboard
	}
}

// change replaces a guild by a changed copy.
func (c *cache) change(id Snowflake, fn func(*Guild)) *Guild {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.guilds.get(id)
	if e == nil || e.guild == nil {
		return nil
	}
	n := *e.guild
	n.bind(c.client)
	fn(&n)
	e.guild = &n
	return &n
}

// count follows members who come and go.
func (c *cache) count(id Snowflake, by int) {
	if g := c.guild(id); g != nil && g.MemberCount > 0 {
		c.change(id, func(g *Guild) { g.MemberCount = max(g.MemberCount+by, 0) })
	}
}

func (c *cache) removeGuild(id Snowflake) *Guild {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.guilds.remove(id)
	if e == nil {
		return nil
	}
	c.dropChannels(e)
	return e.guild
}

func (c *cache) guild(id Snowflake) *Guild {
	return c.read(id, func(e *guildCache) *Guild { return e.guild })
}

func (c *cache) guildIDs() (out []Snowflake) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, e := range c.guilds.values() {
		out = append(out, e.id)
	}
	return out
}

func (c *cache) guildList() (out []*Guild) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, e := range c.guilds.values() {
		if e.guild != nil {
			out = append(out, e.guild)
		}
	}
	return out
}

// --- Channels ---

func (c *cache) channel(id Snowflake) *Channel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.channels[id]
}

func (c *cache) channelsOf(guild Snowflake) []*Channel {
	return c.read(guild, func(e *guildCache) []*Channel { return e.channels.values() })
}

func (c *cache) allChannels() []*Channel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Collect(maps.Values(c.channels))
}

func (c *cache) dmWith(user Snowflake) *Channel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, ch := range c.private.list {
		if ch != nil && ch.Type == ChannelType.DM && len(ch.Recipients) == 1 && ch.Recipients[0].ID == user {
			return ch
		}
	}
	return nil
}

func (c *cache) putChannels(list ...*Channel) {
	if !c.has(kindChannels) {
		return
	}
	defer c.trimThreads(list) // after the lock
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keepChannels(list)
}

// addChannel is for channels the API has just created. If the event was faster, it knows more.
func (c *cache) addChannel(ch *Channel) {
	if c.channel(ch.ID) == nil {
		c.putChannels(ch)
	}
}

// Only call with the lock held, the same for dropChannels.
func (c *cache) keepChannels(list []*Channel) {
	if c.channels == nil {
		c.channels = make(map[Snowflake]*Channel, len(list))
	}
	for _, ch := range list {
		if ch.IsThread() && !c.has(kindThreads) {
			continue
		}
		if old := c.channels[ch.ID]; old != nil && ch.OwnMember == nil {
			ch.OwnMember = old.OwnMember // most sources do not say whether the bot is in the thread
		}
		c.channels[ch.ID] = ch
		if ch.GuildID == "" {
			c.private.put(ch)
			continue
		}
		c.entry(ch.GuildID).channels.put(ch)
	}
}

// trimThreads makes room where these threads are. The filter comes from the bot and may use the cache itself, so it runs without the
// lock.
func (c *cache) trimThreads(added []*Channel) {
	limit, keep := c.limit(kindThreads), c.client.options.KeepOverLimit.Threads
	if limit <= 0 {
		return
	}
	done := map[Snowflake]bool{}
	for _, t := range added {
		if !t.IsThread() || t.GuildID == "" || done[t.ParentID] {
			continue
		}
		done[t.ParentID] = true
		all := slices.DeleteFunc(c.channelsOf(t.GuildID), func(x *Channel) bool { return !x.IsThread() || x.ParentID != t.ParentID })
		var gone []*Channel
		for over := len(all) - limit; over > 0 && len(all) > 0; all = all[1:] {
			if keep == nil || !keep(all[0]) {
				gone = append(gone, all[0])
				over--
			}
		}
		if len(gone) == 0 {
			continue
		}
		c.mu.Lock()
		if e := c.guilds.get(t.GuildID); e != nil {
			for _, x := range gone {
				if c.channels[x.ID] == x {
					c.forgetChannel(e, x.ID)
				}
			}
		}
		c.mu.Unlock()
	}
}

func (c *cache) forgetChannel(e *guildCache, id Snowflake) {
	c.messages.forget(id)
	delete(c.channels, id)
	e.channels.remove(id)
	delete(e.threadMembers, id)
}

func (c *cache) dropChannels(e *guildCache) {
	for _, ch := range e.channels.values() {
		c.forgetChannel(e, ch.ID)
	}
}

func (c *cache) removeChannel(ch *Channel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	guild := ch.GuildID
	if old := c.channels[ch.ID]; guild == "" && old != nil {
		guild = old.GuildID
	}
	if guild == "" {
		c.messages.forget(ch.ID)
		delete(c.channels, ch.ID)
		c.private.remove(ch.ID)
		return
	}
	e := c.guilds.get(guild)
	if e == nil {
		return
	}
	for _, t := range e.channels.values() {
		if t.ParentID == ch.ID && t.IsThread() { // threads disappear with their channel
			c.forgetChannel(e, t.ID)
		}
	}
	c.forgetChannel(e, ch.ID)
	e.stages.sweep(func(s *StageInstance) bool { return s.ChannelID == ch.ID })
}

// syncThreads replaces the open threads of some channels, so that none stays that has been closed or deleted in the meantime.
func (c *cache) syncThreads(d *threadsData) {
	if !c.has(kindThreads) {
		return
	}
	defer c.trimThreads(d.Threads) // after the lock
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.guilds.get(d.GuildID); e != nil {
		for _, t := range e.channels.values() {
			if t.IsThread() && !t.Archived() && (d.ChannelIDs == nil || slices.Contains(d.ChannelIDs, t.ParentID)) && !Collection[*Channel](d.Threads).Has(t.ID) {
				c.forgetChannel(e, t.ID)
			}
		}
	}
	c.keepChannels(d.Threads)
}

// changeChannel replaces a channel by a changed copy.
func (c *cache) changeChannel(id Snowflake, fn func(*Channel)) *Channel {
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.channels[id]
	if old == nil {
		return nil
	}
	n := *old
	n.Overwrites = nil // they point to their channel
	for _, o := range old.Overwrites {
		n.Overwrites = append(n.Overwrites, new(*o))
	}
	n.wire()
	fn(&n)
	c.channels[id] = &n
	if n.GuildID == "" {
		c.private.put(&n)
	} else if e := c.guilds.get(n.GuildID); e != nil {
		e.channels.put(&n)
	}
	return &n
}

func (c *cache) threadMembers(guild, thread Snowflake) []*ThreadMember {
	return c.read(guild, func(e *guildCache) []*ThreadMember { return e.threadMembers[thread].values() })
}

func (c *cache) putThreadMembers(guild, thread Snowflake, list ...*ThreadMember) {
	c.write(guild, kindThreadMembers, func(e *guildCache) {
		if e.threadMembers == nil {
			e.threadMembers = make(map[Snowflake]*store[*ThreadMember])
		}
		s := e.threadMembers[thread]
		if s == nil {
			s = &store[*ThreadMember]{}
			e.threadMembers[thread] = s
		}
		for _, m := range list {
			s.put(m)
		}
		s.trim(c.limit(kindThreadMembers), nil)
	})
}

// followThread keeps up with who is in a thread: how many, and whether the own account is.
func (c *cache) followThread(d *threadMembersData, added []*ThreadMember) *Channel {
	thread := c.changeChannel(d.ID, func(t *Channel) {
		t.MemberCount = d.MemberCount
		if slices.Contains(d.RemovedMemberIDs, c.me) {
			t.OwnMember = nil
		}
		if me := Collection[*ThreadMember](added).Get(c.me); me != nil {
			t.OwnMember = me
		}
	})
	c.putThreadMembers(d.GuildID, d.ID, added...)
	c.write(d.GuildID, kindThreadMembers, func(e *guildCache) {
		for _, id := range d.RemovedMemberIDs {
			e.threadMembers[d.ID].remove(id)
		}
	})
	if thread == nil {
		return c.client.channel(d.ID, d.GuildID)
	}
	return thread
}

// --- Roles ---

func (c *cache) role(guild, id Snowflake) *Role {
	return c.read(guild, func(e *guildCache) *Role { return e.roles.get(id) })
}

func (c *cache) roles(guild Snowflake) []*Role {
	return sortRoles(c.read(guild, func(e *guildCache) []*Role { return e.roles.values() }))
}

func (c *cache) putRoles(guild Snowflake, list ...*Role) {
	c.write(guild, kindRoles, func(e *guildCache) {
		for _, r := range list {
			e.roles.put(r)
		}
	})
}

// addRole is for roles the API has just created, see addChannel.
func (c *cache) addRole(r *Role) {
	if c.role(r.GuildID, r.ID) == nil {
		c.putRoles(r.GuildID, r)
	}
}

func (c *cache) removeRole(guild, id Snowflake) {
	c.write(guild, kindRoles, func(e *guildCache) { e.roles.remove(id) })
}

// --- Members ---

func (c *cache) member(guild, id Snowflake) *GuildMember {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e := c.guilds.get(guild)
	if e == nil {
		return nil
	}
	if m := e.members.get(id); m != nil {
		return m
	}
	if id == c.me {
		return e.me
	}
	return nil
}

// Only call with the lock held.
func (c *cache) isMe(m *GuildMember) bool { return m.ID == c.me }

func (c *cache) trimMembers(guild Snowflake) {
	if !c.asks(kindMembers) {
		return
	}
	me, keep := c.myID(), c.client.options.KeepOverLimit.GuildMembers
	trimAsking(&c.mu, storeOf(c, guild, func(e *guildCache) *store[*GuildMember] { return &e.members }), c.limit(kindMembers), func(m *GuildMember) bool { return m.ID == me || keep(m) })
}

func (c *cache) trimPresences(guild Snowflake) {
	trimAsking(&c.mu, storeOf(c, guild, func(e *guildCache) *store[*Presence] { return &e.presences }), c.limit(kindPresences), c.client.options.KeepOverLimit.Presences)
}

func (c *cache) putMembers(guild Snowflake, list ...*GuildMember) {
	if guild == "" || c.guildless() {
		return
	}
	defer c.trimMembers(guild) // after the lock
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range list {
		if m.ID == c.me {
			c.entry(guild).me = m
		}
	}
	if !c.has(kindMembers) { // somebody only listens to the event
		return
	}
	e := c.entry(guild)
	for _, m := range list {
		if m.ID != "" && !m.Partial() {
			e.members.put(m)
		}
	}
	if !c.asks(kindMembers) {
		e.members.trim(c.limit(kindMembers), c.isMe)
	}
}

func (c *cache) removeMember(guild, id Snowflake) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.guilds.get(guild); e != nil {
		e.members.remove(id)
		e.presences.remove(id)
		e.voice = slices.DeleteFunc(slices.Clone(e.voice), func(v *VoiceState) bool { return v.ID == id })
	}
}

// --- Voice states ---

func (c *cache) voiceStates(guild Snowflake) []*VoiceState {
	return c.read(guild, func(e *guildCache) []*VoiceState { return slices.Clone(e.voice) })
}

// voiceState is the oldest one if somebody is there with several devices.
func (c *cache) voiceState(guild, id Snowflake) *VoiceState {
	return c.read(guild, func(e *guildCache) *VoiceState {
		if i := slices.IndexFunc(e.voice, func(v *VoiceState) bool { return v.ID == id }); i >= 0 {
			return e.voice[i]
		}
		return nil
	})
}

func (c *cache) putVoiceState(v *VoiceState) (old *VoiceState) {
	c.write(v.GuildID, kindVoiceStates, func(e *guildCache) {
		i := slices.IndexFunc(e.voice, v.sameDevice)
		if i >= 0 {
			old = e.voice[i]
		}
		switch {
		case v.ChannelID == "" && i >= 0:
			e.voice = slices.Delete(slices.Clone(e.voice), i, i+1)
		case v.ChannelID == "":
		case i >= 0:
			e.voice[i] = v
		default:
			e.voice = append(e.voice, v)
		}
	})
	return old
}

// --- Everything else ---

func (c *cache) presence(guild, id Snowflake) *Presence {
	return c.read(guild, func(e *guildCache) *Presence { return e.presences.get(id) })
}

func (c *cache) putPresences(guild Snowflake, list ...*Presence) (old *Presence) {
	c.write(guild, kindPresences, func(e *guildCache) {
		for _, p := range list {
			p.GuildID = guild
			old = e.presences.put(p)
		}
		if !c.asks(kindPresences) {
			e.presences.trim(c.limit(kindPresences), nil)
		}
	})
	c.trimPresences(guild)
	return old
}

func (c *cache) setEmojis(guild Snowflake, list []*GuildEmoji) (before []*GuildEmoji, known bool) {
	c.write(guild, kindEmojis, func(e *guildCache) {
		before, known = e.emojis.values(), e.loaded
		for _, x := range list { // the events do not say who made them
			if old := e.emojis.get(x.ID); old != nil && x.Author == nil {
				x.Author = old.Author
			}
		}
		fill(c, &e.emojis, kindEmojis, list)
	})
	return before, known
}

func (c *cache) setStickers(guild Snowflake, list []*Sticker) (before []*Sticker, known bool) {
	c.write(guild, kindStickers, func(e *guildCache) {
		before, known = e.stickers.values(), e.loaded
		for _, x := range list {
			if old := e.stickers.get(x.ID); old != nil && x.User == nil {
				x.User = old.User
			}
		}
		fill(c, &e.stickers, kindStickers, list)
	})
	return before, known
}

func (c *cache) putBans(guild Snowflake, list ...*GuildBan) {
	c.write(guild, kindBans, func(e *guildCache) {
		for _, b := range list {
			e.bans.put(b)
		}
		e.bans.trim(c.limit(kindBans), nil)
	})
}

func (c *cache) removeBan(guild, id Snowflake) (old *GuildBan) {
	c.write(guild, kindBans, func(e *guildCache) { old = e.bans.remove(id) })
	return old
}

func (c *cache) putInvites(guild Snowflake, list ...*Invite) {
	c.write(guild, kindInvites, func(e *guildCache) {
		for _, i := range list {
			e.invites.put(i)
		}
		e.invites.trim(c.limit(kindInvites), nil)
	})
}

func (c *cache) invite(guild Snowflake, code string) *Invite {
	return c.read(guild, func(e *guildCache) *Invite { return e.invites.get(Snowflake(code)) })
}

func (c *cache) removeInvite(guild Snowflake, code string) (old *Invite) {
	c.write(guild, kindInvites, func(e *guildCache) { old = e.invites.remove(Snowflake(code)) })
	return old
}

func (c *cache) putStage(s *StageInstance) (old *StageInstance) {
	c.write(s.GuildID, kindStages, func(e *guildCache) { old = e.stages.put(s) })
	return old
}

func (c *cache) removeStage(s *StageInstance) {
	c.write(s.GuildID, kindStages, func(e *guildCache) { e.stages.remove(s.ID) })
}

// --- What the managers of a guild see ---

func (g *Guild) stock[T any](fn func(*guildCache) T) (v T) {
	if g.client == nil {
		return v
	}
	return g.client.cache.read(g.ID, fn)
}

// extra is what only the guild of GuildCreate knows, because the client does not keep it.
func (g *Guild) extra() *guildData {
	if g.loaded == nil {
		return &guildData{}
	}
	return g.loaded
}

type membersOfGuild struct{ g *Guild }

func (v membersOfGuild) get(id Snowflake) *GuildMember {
	if v.g.client == nil {
		return nil
	}
	if m := v.g.client.cache.member(v.g.ID, id); m != nil {
		return m
	}
	return Collection[*GuildMember](v.g.extra().Members).Get(id)
}

func (v membersOfGuild) values() []*GuildMember {
	list := v.g.stock(func(e *guildCache) []*GuildMember {
		out := e.members.values()
		if out == nil && e.me != nil {
			out = []*GuildMember{e.me}
		}
		return out
	})
	if list == nil {
		list = v.g.extra().Members
	}
	return list
}

func (v membersOfGuild) size() int {
	return max(v.g.stock(func(e *guildCache) int { return e.members.len() }), len(v.g.extra().Members))
}

type emojisOfGuild struct{ g *Guild }

func (v emojisOfGuild) get(id Snowflake) *GuildEmoji {
	if e := v.g.stock(func(e *guildCache) *GuildEmoji { return e.emojis.get(id) }); e != nil {
		return e
	}
	return Collection[*GuildEmoji](v.g.extra().Emojis).Get(id)
}

func (v emojisOfGuild) values() []*GuildEmoji {
	if list := v.g.stock(func(e *guildCache) []*GuildEmoji { return e.emojis.values() }); list != nil {
		return list
	}
	return v.g.extra().Emojis
}

func (v emojisOfGuild) size() int { return len(v.values()) }

type stickersOfGuild struct{ g *Guild }

func (v stickersOfGuild) get(id Snowflake) *Sticker {
	return Collection[*Sticker](v.values()).Get(id)
}

func (v stickersOfGuild) values() []*Sticker {
	if list := v.g.stock(func(e *guildCache) []*Sticker { return e.stickers.values() }); list != nil {
		return list
	}
	return v.g.extra().Stickers
}

func (v stickersOfGuild) size() int { return len(v.values()) }

type soundsOfGuild struct{ g *Guild }

func (v soundsOfGuild) get(id Snowflake) *SoundboardSound {
	return Collection[*SoundboardSound](v.values()).Get(id)
}

func (v soundsOfGuild) values() []*SoundboardSound {
	if list := v.g.stock(func(e *guildCache) []*SoundboardSound { return e.sounds.values() }); list != nil {
		return list
	}
	return v.g.extra().Sounds
}

func (v soundsOfGuild) size() int { return len(v.values()) }

type bansOfGuild struct{ g *Guild }

func (v bansOfGuild) get(id Snowflake) *GuildBan {
	return v.g.stock(func(e *guildCache) *GuildBan { return e.bans.get(id) })
}
func (v bansOfGuild) values() []*GuildBan {
	return v.g.stock(func(e *guildCache) []*GuildBan { return e.bans.values() })
}
func (v bansOfGuild) size() int { return v.g.stock(func(e *guildCache) int { return e.bans.len() }) }

type invitesOfGuild struct{ g *Guild }

func (v invitesOfGuild) get(id Snowflake) *Invite {
	return v.g.stock(func(e *guildCache) *Invite { return e.invites.get(id) })
}
func (v invitesOfGuild) values() []*Invite {
	return v.g.stock(func(e *guildCache) []*Invite { return e.invites.values() })
}
func (v invitesOfGuild) size() int {
	return v.g.stock(func(e *guildCache) int { return e.invites.len() })
}

type voiceOfGuild struct{ g *Guild }

func (v voiceOfGuild) get(id Snowflake) *VoiceState {
	return Collection[*VoiceState](v.values()).Get(id)
}

func (v voiceOfGuild) values() []*VoiceState {
	if list := v.g.stock(func(e *guildCache) []*VoiceState { return slices.Clone(e.voice) }); list != nil {
		return list
	}
	return v.g.extra().VoiceStates
}

func (v voiceOfGuild) size() int { return len(v.values()) }

type stagesOfGuild struct{ g *Guild }

func (v stagesOfGuild) get(id Snowflake) *StageInstance {
	return Collection[*StageInstance](v.values()).Get(id)
}

func (v stagesOfGuild) values() []*StageInstance {
	if list := v.g.stock(func(e *guildCache) []*StageInstance { return e.stages.values() }); list != nil {
		return list
	}
	return v.g.extra().StageInstances
}

func (v stagesOfGuild) size() int { return len(v.values()) }

type presencesOfGuild struct{ g *Guild }

func (v presencesOfGuild) get(id Snowflake) *Presence {
	return v.g.stock(func(e *guildCache) *Presence { return e.presences.get(id) })
}
func (v presencesOfGuild) values() []*Presence {
	return v.g.stock(func(e *guildCache) []*Presence { return e.presences.values() })
}
func (v presencesOfGuild) size() int {
	return v.g.stock(func(e *guildCache) int { return e.presences.len() })
}

// --- Permissions ---

const allPermissions = ^Permissions(0)

// permissions are those of the roles alone, all of them for owners and administrators. ok is false if the client knows too
// little.
func (c *Client) permissions(m *GuildMember) (p Permissions, ok bool) {
	g := c.cache.guild(m.GuildID)
	if g == nil {
		return 0, false
	}
	if g.OwnerID == m.ID {
		return allPermissions, true
	}
	everyone := c.cache.role(g.ID, g.ID) // @everyone has the ID of the guild
	if everyone == nil {
		return 0, false
	}
	p = everyone.Permissions
	for _, id := range m.RoleIDs {
		if r := c.cache.role(g.ID, id); r != nil {
			p |= r.Permissions
		}
	}
	if p&rest.PermissionAdministrator != 0 {
		return allPermissions, true
	}
	return p, true
}

// overwritten applies what is set for a channel. roles are those of the member, or the role itself.
func (c *Client) overwritten(ch *Channel, p Permissions, roles []Snowflake, member Snowflake) (Permissions, bool) {
	if p == allPermissions {
		return p, true
	}
	if ch.IsThread() { // threads inherit the permissions of their channel
		if ch = c.cache.channel(ch.ParentID); ch == nil {
			return 0, false
		}
	}
	var roleAllow, roleDeny, memberAllow, memberDeny Permissions
	for _, o := range ch.Overwrites {
		switch {
		case o.ID == ch.GuildID:
			p = p&^o.Deny | o.Allow
		case o.Type == rest.ChannelOverwriteTypeMember && o.ID == member:
			memberAllow, memberDeny = o.Allow, o.Deny
		case slices.Contains(roles, o.ID):
			roleAllow |= o.Allow
			roleDeny |= o.Deny
		}
	}
	p = p&^roleDeny | roleAllow
	return p&^memberDeny | memberAllow, true
}

func (c *Client) permissionsIn(ch *Channel, m *GuildMember) (Permissions, bool) {
	p, ok := c.permissions(m)
	if !ok {
		return 0, false
	}
	return c.overwritten(ch, p, m.RoleIDs, m.ID)
}

func (c *Client) permissionsOfRole(ch *Channel, r *Role) (Permissions, bool) {
	p := r.Permissions
	if everyone := c.cache.role(r.GuildID, r.GuildID); everyone != nil {
		p |= everyone.Permissions
	}
	if p&rest.PermissionAdministrator != 0 {
		return allPermissions, true
	}
	return c.overwritten(ch, p, []Snowflake{r.ID}, "")
}
