package fluxer

import (
	"maps"
	"slices"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// messageBook keeps the latest messages of every channel.
type messageBook struct {
	cache    *cache
	mu       sync.RWMutex
	channels map[Snowflake]*store[*Message]
}

func (b *messageBook) get(channel, id Snowflake) *Message {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.channels[channel].get(id)
}

func (b *messageBook) list(channel Snowflake) []*Message {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.channels[channel].values()
}

// places are the channels of which there are messages.
func (b *messageBook) places() []Snowflake {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return slices.Collect(maps.Keys(b.channels))
}

func (b *messageBook) add(m *Message) {
	if !b.cache.has(kindMessages) {
		return
	}
	limit, keep := b.cache.limit(kindMessages), b.cache.client.options.KeepOverLimit.Messages
	b.mu.Lock()
	s := b.channels[m.ChannelID]
	if s == nil {
		if b.channels == nil {
			b.channels = make(map[Snowflake]*store[*Message])
		}
		s = &store[*Message]{}
		b.channels[m.ChannelID] = s
	}
	s.put(m)
	if keep == nil {
		s.trim(limit, nil)
	}
	b.mu.Unlock()
	trimAsking(&b.mu, func() *store[*Message] { return b.channels[m.ChannelID] }, limit, keep)
}

// change replaces a message by what fn returns. fn runs under the lock and must not ask the rest of the cache, whose locks come first.
func (b *messageBook) change(channel, id Snowflake, fn func(old *Message) *Message) (old, now *Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.channels[channel]
	if old = s.get(id); old == nil {
		return nil, nil
	}
	now = fn(old)
	s.put(now)
	return old, now
}

// replace takes over an edited message from its event and returns the old one. The event leaves out the reactions and what the
// own account has voted for.
func (b *messageBook) replace(m *Message) (old *Message) {
	old, _ = b.change(m.ChannelID, m.ID, func(old *Message) *Message {
		if m.ReactionList == nil {
			m.ReactionList = old.copied().ReactionList
		}
		m.keepVotes(old)
		m.wire()
		return m
	})
	return old
}

// refresh takes over a message from the API, but only if the client has seen it before. Others would be in the wrong order.
func (b *messageBook) refresh(m *Message) {
	b.change(m.ChannelID, m.ID, func(old *Message) *Message {
		for _, r := range m.ReactionList { // only known from before
			if was := old.Reactions.Cache.Get(r.key()); was != nil {
				r.seen = was.seen
			}
		}
		if m.voters = old.voters; m.voters != nil {
			m.wire()
		}
		return m
	})
}

func (b *messageBook) remove(channel Snowflake, ids ...Snowflake) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.channels[channel]
	if s == nil {
		return
	}
	for _, id := range ids {
		s.remove(id)
	}
	if s.len() == 0 {
		delete(b.channels, channel)
	}
}

func (b *messageBook) forget(channel Snowflake) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.channels, channel)
}

// --- Reactions ---

// copied is a message whose reactions can be changed.
func (m *Message) copied() *Message {
	n := *m
	n.ReactionList = make([]*MessageReaction, len(m.ReactionList))
	for i, r := range m.ReactionList {
		n.ReactionList[i] = new(*r)
	}
	n.wire()
	return &n
}

// reacted keeps the reactions of a message up to date and returns the one an event is about.
func (c *Client) reacted(d *reactionData, user *User, added bool) *MessageReaction {
	var out *MessageReaction
	mine := d.UserID == c.cache.myID()
	if c.cache.has(kindReactions) {
		c.cache.messages.change(d.ChannelID, d.MessageID, func(old *Message) *Message {
			m := old.copied()
			i := slices.IndexFunc(m.ReactionList, func(r *MessageReaction) bool { return r.key() == d.Emoji.key() })
			if i < 0 {
				if !added {
					out = (&MessageReaction{Emoji: d.Emoji}).in(m)
					return m
				}
				m.ReactionList = append(m.ReactionList, &MessageReaction{Emoji: d.Emoji})
				i = len(m.ReactionList) - 1
			}
			r := m.ReactionList[i].in(m)
			known := slices.IndexFunc(r.seen, func(u *User) bool { return u.ID == d.UserID })
			switch {
			case added:
				r.Count++
				r.Me = r.Me || mine
				if known < 0 && c.cache.has(kindReactionUsers) {
					r.seen = append(slices.Clip(r.seen), user)
					if limit := c.cache.limit(kindReactionUsers); limit > 0 && len(r.seen) > limit {
						r.seen = r.seen[len(r.seen)-limit:]
					}
				}
			default:
				r.Count--
				r.Me = r.Me && !mine
				if known >= 0 {
					r.seen = slices.Delete(slices.Clone(r.seen), known, known+1)
				}
			}
			if r.Count <= 0 {
				m.ReactionList = slices.Delete(m.ReactionList, i, i+1)
			}
			out = r
			return m
		})
	}
	if out == nil {
		out = (&MessageReaction{Emoji: d.Emoji, Me: added && mine}).in(c.message(d.MessageID, d.ChannelID, d.GuildID))
	}
	return out
}

// reaction is what the client knows about the reaction, with this change already counted.
func (d *reactionData) reaction(c *Client, by int) *MessageReaction {
	m, r := c.message(d.MessageID, d.ChannelID, d.GuildID), &MessageReaction{Emoji: d.Emoji}
	if old := m.Reactions.Cache.Get(d.Emoji.key()); old != nil {
		r.Count, r.Me, r.seen = old.Count, old.Me, old.seen
	}
	if !m.partial {
		r.Count = max(r.Count+by, 0)
	}
	if by != 0 && d.UserID == c.cache.myID() {
		r.Me = by > 0
	}
	return r.in(m)
}

// unreacted removes all reactions, or those with one emoji, and returns the message and what is gone.
func (c *Client) unreacted(d *reactionData) (*Message, Collection[*MessageReaction]) {
	var gone Collection[*MessageReaction]
	_, now := c.cache.messages.change(d.ChannelID, d.MessageID, func(old *Message) *Message {
		m := old.copied()
		m.ReactionList = slices.DeleteFunc(m.ReactionList, func(r *MessageReaction) bool {
			if d.Emoji != nil && r.key() != d.Emoji.key() {
				return false
			}
			gone = append(gone, r)
			return true
		})
		return m
	})
	if now == nil {
		now = c.message(d.MessageID, d.ChannelID, d.GuildID)
	}
	return now, gone
}

// --- Votes ---

// keepVotes takes over from the old message who has voted, as far as the client has seen it.
func (m *Message) keepVotes(old *Message) {
	if m.PollData == nil || old.Poll == nil {
		return
	}
	m.voters = old.voters
	r := m.PollData.Results
	if r == nil || len(r.AnswerCounts) == 0 {
		return
	}
	for i := range r.AnswerCounts {
		n := &r.AnswerCounts[i]
		if was := old.Poll.answer(n.ID); was != nil && was.Me {
			n.MeVoted = true
		}
	}
}

// voted keeps the numbers of a poll up to date and returns the answer an event is about.
func (c *Client) voted(d *voteData, by int) *PollAnswer {
	mine, user := d.UserID == c.cache.myID(), c.user(d.UserID)
	_, now := c.cache.messages.change(d.ChannelID, d.MessageID, func(old *Message) *Message {
		if old.PollData == nil {
			return old
		}
		m, p, r := old.copied(), *old.PollData, rest.MessagePollResponseResults{}
		if p.Results != nil {
			r = *p.Results
		}
		m.PollData, p.Results = &p, &r
		r.TotalVotes = max(r.TotalVotes+by, 0)
		if d.AnswerID != 0 { // otherwise the results are secret for now
			r.AnswerCounts = slices.Clone(r.AnswerCounts)
			i := slices.IndexFunc(r.AnswerCounts, func(n rest.MessagePollResponseResultsAnswerCount) bool { return n.ID == d.AnswerID })
			if i < 0 {
				r.AnswerCounts = append(r.AnswerCounts, rest.MessagePollResponseResultsAnswerCount{ID: d.AnswerID})
				i = len(r.AnswerCounts) - 1
			}
			n := &r.AnswerCounts[i]
			n.Count = max(n.Count+by, 0)
			if mine {
				n.MeVoted = by > 0
			}
			m.voters = c.voters(old.voters, d, user, by)
		}
		m.wire()
		return m
	})
	if now == nil {
		now = c.message(d.MessageID, d.ChannelID, d.GuildID)
	}
	return now.answer(d.AnswerID)
}

func (c *Client) voters(old map[int][]*User, d *voteData, user *User, by int) map[int][]*User {
	if user == nil || !c.cache.has(kindVoters) {
		return old
	}
	out := maps.Clone(old)
	if out == nil {
		out = map[int][]*User{}
	}
	list := slices.DeleteFunc(slices.Clone(out[d.AnswerID]), func(u *User) bool { return u.ID == d.UserID })
	if by > 0 {
		list = append(list, user)
		if limit := c.cache.limit(kindVoters); limit > 0 && len(list) > limit {
			list = list[len(list)-limit:]
		}
	}
	out[d.AnswerID] = list
	return out
}
