package fluxer

import (
	"fmt"
	"slices"
	"time"
)

// SweeperOptions say what to remove from memory from time to time. Only closed threads go by themselves, after 4 hours.
type SweeperOptions struct {
	Bans           SweepOptions[*GuildBan]
	Emojis         SweepOptions[*GuildEmoji]
	GuildMembers   SweepOptions[*GuildMember]
	Invites        SweepOptions[*Invite]
	Messages       SweepOptions[*Message]
	Presences      SweepOptions[*Presence]
	Reactions      SweepOptions[*MessageReaction]
	StageInstances SweepOptions[*StageInstance]
	Stickers       SweepOptions[*Sticker]
	ThreadMembers  SweepOptions[*ThreadMember]
	Threads        SweepOptions[*Channel]
	Users          SweepOptions[*User]
	VoiceStates    SweepOptions[*VoiceState]
}

// SweepOptions say how often to look and what to remove.
type SweepOptions[T any] struct {
	Interval time.Duration // for example time.Hour, a negative one turns it off
	Lifetime time.Duration // only for messages, threads and invites: removes what is older, closed or expired for this long
	Filter   func(T) bool  // removes everything for which it returns true
}

// Sweepers is client.Sweepers. It removes things from memory, not from Fluxer.
type Sweepers struct{ client *Client }

func (s *Sweepers) start() (stop func()) {
	o := s.client.options.Sweepers
	if o.Threads.Interval == 0 && o.Threads.Lifetime == 0 && o.Threads.Filter == nil {
		o.Threads = SweepOptions[*Channel]{Interval: time.Hour, Lifetime: 4 * time.Hour}
	}
	done := make(chan struct{})
	every(s.client, done, o.Bans, nil, s.SweepBans)
	every(s.client, done, o.Emojis, nil, s.SweepEmojis)
	every(s.client, done, o.GuildMembers, nil, s.SweepGuildMembers)
	every(s.client, done, o.Invites, ExpiredInviteSweepFilter, s.SweepInvites)
	every(s.client, done, o.Messages, OutdatedMessageSweepFilter, s.SweepMessages)
	every(s.client, done, o.Presences, nil, s.SweepPresences)
	every(s.client, done, o.Reactions, nil, s.SweepReactions)
	every(s.client, done, o.StageInstances, nil, s.SweepStageInstances)
	every(s.client, done, o.Stickers, nil, s.SweepStickers)
	every(s.client, done, o.ThreadMembers, nil, s.SweepThreadMembers)
	every(s.client, done, o.Threads, ArchivedThreadSweepFilter, s.SweepThreads)
	every(s.client, done, o.Users, nil, s.SweepUsers)
	every(s.client, done, o.VoiceStates, nil, s.SweepVoiceStates)
	return func() { close(done) }
}

func every[T any](c *Client, done chan struct{}, o SweepOptions[T], byAge func(time.Duration) func(T) bool, sweep func(func(T) bool) int) {
	filter := o.Filter
	if filter == nil && byAge != nil && o.Lifetime > 0 {
		filter = byAge(o.Lifetime)
	}
	if o.Interval <= 0 || filter == nil {
		return
	}
	once := func() {
		defer func() {
			if r := recover(); r != nil {
				c.panicked("a filter of Sweepers", r)
			}
		}()
		sweep(filter)
	}
	go func() {
		t := time.NewTicker(o.Interval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				once()
			case <-done:
				return
			}
		}
	}()
}

// ArchivedThreadSweepFilter is for threads that have been closed for this long.
func ArchivedThreadSweepFilter(lifetime time.Duration) func(*Channel) bool {
	return func(t *Channel) bool { return t.Archived() && time.Since(t.ArchivedAt()) > lifetime }
}

// ExpiredInviteSweepFilter is for invites that have expired this long ago.
func ExpiredInviteSweepFilter(lifetime time.Duration) func(*Invite) bool {
	return func(i *Invite) bool { return !i.ExpiresAt.IsZero() && time.Since(i.ExpiresAt) > lifetime }
}

// OutdatedMessageSweepFilter is for messages that were written or changed this long ago.
func OutdatedMessageSweepFilter(lifetime time.Duration) func(*Message) bool {
	return func(m *Message) bool {
		at := m.CreatedAt()
		if m.EditedAt.After(at) {
			at = m.EditedAt
		}
		return time.Since(at) > lifetime
	}
}

func (s *Sweepers) swept(what string, n int) int {
	s.client.emitAnywhere(Events.CacheSweep, one(fmt.Sprintf("Swept %d %s", n, what)))
	return n
}

// The filter comes from the outside and may use the cache itself, so it runs without the lock.
func sweepGuilds[V interface {
	comparable
	keyed
}](s *Sweepers, what string, of func(*guildCache) *store[V], filter func(V) bool) (n int) {
	c := &s.client.cache
	for _, id := range c.guildIDs() {
		list := c.read(id, func(e *guildCache) []V { return of(e).values() })
		list = slices.DeleteFunc(list, func(v V) bool { return !filter(v) })
		if len(list) == 0 {
			continue
		}
		c.mu.Lock()
		if e := c.guilds.get(id); e != nil {
			for _, v := range list {
				if of(e).get(v.key()) == v {
					of(e).remove(v.key())
					n++
				}
			}
		}
		c.mu.Unlock()
	}
	return s.swept(what, n)
}

// SweepBans removes the bans for which filter returns true, and returns how many. The others work the same.
func (s *Sweepers) SweepBans(filter func(*GuildBan) bool) int {
	return sweepGuilds(s, "bans", func(e *guildCache) *store[*GuildBan] { return &e.bans }, filter)
}

// SweepEmojis removes emojis, see SweepBans.
func (s *Sweepers) SweepEmojis(filter func(*GuildEmoji) bool) int {
	return sweepGuilds(s, "emojis", func(e *guildCache) *store[*GuildEmoji] { return &e.emojis }, filter)
}

// SweepGuildMembers removes members, see SweepBans. The bot itself stays.
func (s *Sweepers) SweepGuildMembers(filter func(*GuildMember) bool) int {
	return sweepGuilds(s, "guild members", func(e *guildCache) *store[*GuildMember] { return &e.members }, filter)
}

// SweepInvites removes invites, see SweepBans.
func (s *Sweepers) SweepInvites(filter func(*Invite) bool) int {
	return sweepGuilds(s, "invites", func(e *guildCache) *store[*Invite] { return &e.invites }, filter)
}

// SweepPresences removes presences, see SweepBans.
func (s *Sweepers) SweepPresences(filter func(*Presence) bool) int {
	return sweepGuilds(s, "presences", func(e *guildCache) *store[*Presence] { return &e.presences }, filter)
}

// SweepStageInstances removes what is going on on stages, see SweepBans.
func (s *Sweepers) SweepStageInstances(filter func(*StageInstance) bool) int {
	return sweepGuilds(s, "stage instances", func(e *guildCache) *store[*StageInstance] { return &e.stages }, filter)
}

// SweepStickers removes stickers, see SweepBans.
func (s *Sweepers) SweepStickers(filter func(*Sticker) bool) int {
	return sweepGuilds(s, "stickers", func(e *guildCache) *store[*Sticker] { return &e.stickers }, filter)
}

// SweepThreadMembers removes members of threads, see SweepBans.
func (s *Sweepers) SweepThreadMembers(filter func(*ThreadMember) bool) (n int) {
	c := &s.client.cache
	for _, id := range c.guildIDs() {
		var list []*ThreadMember
		c.read(id, func(e *guildCache) any {
			for _, t := range e.threadMembers {
				list = append(list, t.values()...)
			}
			return nil
		})
		for _, m := range list {
			if filter(m) {
				c.write(id, kindThreadMembers, func(e *guildCache) { e.threadMembers[m.ThreadID].remove(m.ID) })
				n++
			}
		}
	}
	return s.swept("thread members", n)
}

// SweepThreads removes threads and their messages, see SweepBans.
func (s *Sweepers) SweepThreads(filter func(*Channel) bool) (n int) {
	for _, ch := range s.client.cache.allChannels() {
		if ch.IsThread() && filter(ch) {
			s.client.cache.removeChannel(ch)
			n++
		}
	}
	return s.swept("threads", n)
}

// SweepVoiceStates removes voice states, see SweepBans.
func (s *Sweepers) SweepVoiceStates(filter func(*VoiceState) bool) (n int) {
	c := &s.client.cache
	for _, id := range c.guildIDs() {
		for _, v := range c.voiceStates(id) {
			if filter(v) {
				c.write(id, kindVoiceStates, func(e *guildCache) { e.voice = slices.DeleteFunc(slices.Clone(e.voice), v.sameDevice) })
				n++
			}
		}
	}
	return s.swept("voice states", n)
}

// SweepUsers removes users, see SweepBans.
func (s *Sweepers) SweepUsers(filter func(*User) bool) (n int) {
	b := &s.client.cache.people
	for _, u := range s.client.Users.Cache.Values() {
		if filter(u) {
			b.mu.Lock()
			b.users.remove(u.ID)
			b.mu.Unlock()
			n++
		}
	}
	return s.swept("users", n)
}

// SweepMessages removes messages, see SweepBans.
func (s *Sweepers) SweepMessages(filter func(*Message) bool) (n int) {
	b := &s.client.cache.messages
	for _, ch := range b.places() {
		var ids []Snowflake
		for _, m := range b.list(ch) {
			if filter(m) {
				ids = append(ids, m.ID)
			}
		}
		b.remove(ch, ids...)
		n += len(ids)
	}
	return s.swept("messages", n)
}

// SweepReactions removes reactions of messages, see SweepBans.
func (s *Sweepers) SweepReactions(filter func(*MessageReaction) bool) (n int) {
	b := &s.client.cache.messages
	for _, ch := range b.places() {
		for _, m := range b.list(ch) {
			gone := Collection[*MessageReaction](m.ReactionList).Filter(filter)
			if len(gone) == 0 {
				continue
			}
			b.change(ch, m.ID, func(old *Message) *Message {
				now := old.copied()
				now.ReactionList = Collection[*MessageReaction](now.ReactionList).Difference(gone)
				return now
			})
			n += len(gone)
		}
	}
	return s.swept("reactions", n)
}
