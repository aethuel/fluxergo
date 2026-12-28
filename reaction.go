package fluxer

import (
	"context"
	"iter"
	"slices"

	"github.com/aethuel/fluxergo/rest"
)

// Emoji is any emoji: one like 👍, or one of a guild with an ID.
type Emoji struct {
	ID       Snowflake `json:"id,omitzero"` // empty for one like 👍
	Name     string    `json:"name,omitzero"`
	Animated bool      `json:"animated,omitzero"`

	client *Client
}

func (e *Emoji) key() Snowflake {
	if e.ID != "" {
		return e.ID
	}
	return Snowflake(e.Name)
}

// String is how it looks in a message.
func (e *Emoji) String() string { return FormatEmoji(e.ID, e.Name, e.Animated) }

// Identifier is how the API names it: "👍" or "party:123".
func (e *Emoji) Identifier() string {
	if e.ID == "" {
		return e.Name
	}
	name := e.Name
	if name == "" {
		name = "_"
	}
	return name + ":" + string(e.ID)
}

// ImageURL is the address of the picture, "" for one like 👍.
func (e *Emoji) ImageURL(options ...ImageURLOptions) string {
	if e.ID == "" {
		return ""
	}
	return e.client.media(e.Animated, options, "emojis", string(e.ID))
}

// MessageReaction is an emoji under a message, with everybody who chose it.
type MessageReaction struct {
	Emoji *Emoji `json:"emoji"`
	Count int    `json:"count"` // 0 if the client does not know the message, then use Fetch
	Me    bool   `json:"me"`    // the bot reacted, too

	Message *Message            `json:"-"`
	Users   ReactionUserManager `json:"-"`

	seen []*User // who reacted while the bot was watching
}

func (r *MessageReaction) key() Snowflake { return r.Emoji.key() }

func (r *MessageReaction) in(m *Message) *MessageReaction {
	r.Message = m
	if r.Emoji == nil {
		r.Emoji = &Emoji{}
	}
	if r.Emoji.client == nil { // it may be shared with a copy
		r.Emoji.client = m.client
	}
	r.Users = ReactionUserManager{Cache[*User]{usersOfReaction{r}}, r}
	return r
}

// String is the emoji the way it looks in a message.
func (r *MessageReaction) String() string { return r.Emoji.String() }

// Partial reports whether the number is unknown, because the client has not seen the message.
func (r *MessageReaction) Partial() bool { return r.Message.partial }

// Fetch fetches the message and returns the reaction with its current number. It is nil if nobody has it any more.
func (r *MessageReaction) Fetch(ctx context.Context) (*MessageReaction, error) {
	m, err := r.Message.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return m.Reactions.Cache.Get(r.key()), nil
}

// React adds the same emoji.
func (r *MessageReaction) React(ctx context.Context) error {
	_, err := r.Message.React(ctx, r.Emoji)
	return err
}

// Remove removes this emoji from the message for everybody.
func (r *MessageReaction) Remove(ctx context.Context) error {
	return r.Message.client.request(ctx, &rest.Request{Op: rest.Ops.RemoveAllReactionsForEmoji, Args: r.args()})
}

func (r *MessageReaction) args(more ...string) []string {
	return append([]string{string(r.Message.ChannelID), string(r.Message.ID), r.Emoji.Identifier()}, more...)
}

// ReactionManager is message.Reactions.
type ReactionManager struct {
	// Cache are the reactions, by the ID or the name of the emoji: message.Reactions.Cache.Get("👍").
	Cache   Cache[*MessageReaction]
	message *Message
}

type reactionsOfMessage struct{ m *Message }

func (v reactionsOfMessage) get(id Snowflake) *MessageReaction {
	return Collection[*MessageReaction](v.m.ReactionList).Get(id)
}
func (v reactionsOfMessage) values() []*MessageReaction { return slices.Clone(v.m.ReactionList) }
func (v reactionsOfMessage) size() int                  { return len(v.m.ReactionList) }

// RemoveAll removes all reactions from the message.
func (m ReactionManager) RemoveAll(ctx context.Context) error {
	if m.message == nil {
		return errNoClient
	}
	return m.message.client.run(ctx, rest.Ops.RemoveAllReactions, nil, m.message.ChannelID, m.message.ID)
}

// ReactionUserManager is reaction.Users.
type ReactionUserManager struct {
	// Cache is who reacted while the bot was watching. Fetch and All know everybody.
	Cache    Cache[*User]
	reaction *MessageReaction
}

type usersOfReaction struct{ r *MessageReaction }

func (v usersOfReaction) get(id Snowflake) *User { return Collection[*User](v.r.seen).Get(id) }
func (v usersOfReaction) values() []*User        { return slices.Clone(v.r.seen) }
func (v usersOfReaction) size() int              { return len(v.r.seen) }

// FetchReactionUsersOptions choose a page of Fetch.
type FetchReactionUsersOptions struct {
	Limit int       // at most this many, up to 100
	After Snowflake // only users with a higher ID
}

// Fetch fetches who reacted, up to 100 at once.
func (m ReactionUserManager) Fetch(ctx context.Context, options ...FetchReactionUsersOptions) (Collection[*User], error) {
	o := first(options)
	if o.Limit == 0 {
		o.Limit = messagePage
	}
	if m.reaction == nil {
		return nil, errNoClient
	}
	var list Collection[*User]
	c := m.reaction.Message.client
	err := c.request(ctx, &rest.Request{Op: rest.Ops.ListReactionUsers, Args: m.reaction.args(), Query: params("limit", amount(o.Limit), "after", string(o.After)), Out: &list})
	return c.known(list), err
}

// All goes through everybody who reacted, however many there are. It ends after the first error.
func (m ReactionUserManager) All(ctx context.Context) iter.Seq2[*User, error] {
	return pages(func(after Snowflake) ([]*User, Snowflake, error) {
		list, err := m.Fetch(ctx, FetchReactionUsersOptions{After: after})
		if err != nil || len(list) < messagePage {
			return list, "", err
		}
		return list, list.Last().ID, nil
	})
}

// Remove takes the reaction of somebody away, for example in MessageReactionAdd: reaction.Users.Remove(ctx, user).
func (m ReactionUserManager) Remove[U UserResolvable](ctx context.Context, user U) error {
	if m.reaction == nil {
		return errNoClient
	}
	id, c := idOf(user), m.reaction.Message.client
	if c != nil && id == c.cache.myID() {
		return m.RemoveMe(ctx)
	}
	return c.request(ctx, &rest.Request{Op: rest.Ops.RemoveReaction, Args: m.reaction.args(string(id))})
}

// RemoveMe takes the bot's own reaction away.
func (m ReactionUserManager) RemoveMe(ctx context.Context) error {
	if m.reaction == nil {
		return errNoClient
	}
	return m.reaction.Message.client.request(ctx, &rest.Request{Op: rest.Ops.RemoveOwnReaction, Args: m.reaction.args()})
}
