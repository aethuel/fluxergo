package fluxer

import (
	"cmp"
	"context"
	"errors"
	"iter"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Message is a message in a channel.
type Message struct {
	ID                Snowflake               `json:"id"`
	ChannelID         Snowflake               `json:"channel_id"`
	GuildID           Snowflake               `json:"guild_id,omitzero"` // empty in direct messages
	Author            *User                   `json:"author,omitzero"`
	Member            *GuildMember            `json:"member,omitzero"` // the author as a member, nil if the client does not know them
	Content           string                  `json:"content,omitzero"`
	EditedAt          time.Time               `json:"edited_timestamp,omitzero"` // zero if it was never changed
	Type              rest.MessageType        `json:"type,omitzero"`             // MessageType
	Flags             rest.MessageFlags       `json:"flags,omitzero"`            // MessageFlags
	Pinned            bool                    `json:"pinned,omitzero"`
	TTS               bool                    `json:"tts,omitzero"`
	Nonce             string                  `json:"nonce,omitzero"`
	WebhookID         Snowflake               `json:"webhook_id,omitzero"` // set if a webhook wrote it
	Attachments       Collection[*Attachment] `json:"attachments,omitzero"`
	Embeds            []*Embed                `json:"embeds,omitzero"`
	Stickers          Collection[*Sticker]    `json:"stickers,omitzero"`
	Call              *MessageCall            `json:"call,omitzero"`
	Thread            *Channel                `json:"thread,omitzero"`            // the thread about this message
	Reference         *MessageReference       `json:"message_reference,omitzero"` // what it answers or forwards
	ReferencedMessage *Message                `json:"referenced_message,omitzero"`
	MessageSnapshots  []*MessageSnapshot      `json:"message_snapshots,omitzero"` // what was forwarded

	Mentions  MessageMentions `json:"-"`
	Reactions ReactionManager `json:"-"`
	Poll      *Poll           `json:"-"`

	messageData
	voters  map[int][]*User // of the poll, by the ID of the answer
	partial bool
	client  *Client
}

// messageData are fields of the API that Mentions, Reactions and Poll present in a better way.
type messageData struct {
	MentionEveryone bool                      `json:"mention_everyone,omitzero"`
	MentionHere     bool                      `json:"mention_here,omitzero"`
	ChannelNSFW     bool                      `json:"channel_nsfw,omitzero"` // the channel is for adults, only in MessageCreate
	MentionUsers    Collection[*User]         `json:"mentions,omitzero"`
	KnownUsers      Collection[*User]         `json:"users,omitzero"` // occur in the text without being notified
	MentionRoleIDs  []Snowflake               `json:"mention_roles,omitzero"`
	MentionChannels []*Channel                `json:"mention_channels,omitzero"`
	ReactionList    []*MessageReaction        `json:"reactions,omitzero"`
	PollData        *rest.MessagePollResponse `json:"poll,omitzero"`
	CreatedTime     time.Time                 `json:"timestamp,omitzero"`
	Saved           bool                      `json:"saved,omitzero"`
	PlaceType       *rest.ChannelType         `json:"channel_type,omitzero"` // see Channel
}

// MessageReference tells which message another one answers or forwards.
type MessageReference struct {
	Type      rest.MessageReferenceType `json:"type"` // MessageReferenceType
	MessageID Snowflake                 `json:"message_id,omitzero"`
	ChannelID Snowflake                 `json:"channel_id,omitzero"`
	GuildID   Snowflake                 `json:"guild_id,omitzero"`
}

// MessageCall is what a message about a call tells.
type MessageCall struct {
	EndedAt      time.Time   `json:"ended_timestamp,omitzero"`
	Participants []Snowflake `json:"participants"`
}

// MessageSnapshot is a forwarded message the way it was.
type MessageSnapshot struct {
	Content      string                  `json:"content,omitzero"`
	Embeds       []*Embed                `json:"embeds,omitzero"`
	Attachments  Collection[*Attachment] `json:"attachments,omitzero"`
	Stickers     Collection[*Sticker]    `json:"stickers,omitzero"`
	CreatedAt    time.Time               `json:"timestamp"`
	EditedAt     time.Time               `json:"edited_timestamp,omitzero"`
	Type         rest.MessageType        `json:"type,omitzero"`
	Flags        rest.MessageFlags       `json:"flags,omitzero"`
	MentionUsers []Snowflake             `json:"mentions,omitzero"`
	MentionRoles []Snowflake             `json:"mention_roles,omitzero"`

	MentionChannels []*Channel `json:"mention_channels,omitzero"`
}

func (m *Message) key() Snowflake { return m.ID }

func (m *Message) bind(c *Client) {
	m.client = c
	m.MentionUsers, m.KnownUsers = c.known(m.MentionUsers), c.known(m.KnownUsers)
	if m.Author != nil && m.WebhookID != "" { // this is no user, its name can be different every time
		m.Author.bind(c)
	}
	m.Author = c.adopt(m.Author)
	if m.Member != nil { // it comes without the user and guild
		m.Member.User, m.Member.GuildID = m.Author, m.GuildID
		m.Member.bind(c)
	}
	for _, s := range m.Stickers {
		s.bind(c)
	}
	for _, ch := range m.MentionChannels {
		ch.bind(c)
	}
	if m.Thread != nil {
		m.Thread.bind(c)
	}
	if m.ReferencedMessage != nil {
		m.ReferencedMessage.GuildID = m.GuildID
		m.ReferencedMessage.bind(c)
	}
	m.wire()
}

// wire connects the message with its parts, also when it was copied.
func (m *Message) wire() {
	m.Reactions = ReactionManager{Cache[*MessageReaction]{reactionsOfMessage{m}}, m}
	for _, r := range m.ReactionList {
		r.in(m)
	}
	if m.PollData != nil {
		m.Poll = newPoll(m, m.PollData)
	}
	m.Mentions = MessageMentions{Everyone: m.MentionEveryone, Here: m.MentionHere, Users: m.MentionUsers, message: m}
	if m.Type == MessageType.Reply && m.ReferencedMessage != nil {
		m.Mentions.RepliedUser = m.ReferencedMessage.Author
	}
}

// in tells a message from the API to which guild it belongs.
func (m *Message) in(guild Snowflake) *Message {
	if guild == "" || m.client == nil {
		return m
	}
	m.GuildID = guild
	if m.Member == nil && m.Author != nil && m.WebhookID == "" {
		m.Member = m.client.cache.member(guild, m.Author.ID)
	}
	if m.ReferencedMessage != nil {
		m.ReferencedMessage.in(guild)
	}
	return m
}

// message returns a message, even if the client knows nothing but its ID.
func (c *Client) message(id, channel, guild Snowflake) *Message {
	if c != nil {
		if m := c.cache.messages.get(channel, id); m != nil {
			return m
		}
	}
	m := &Message{ID: id, ChannelID: channel, GuildID: guild, partial: true}
	m.bind(c)
	return m
}

func (m *Message) guildID() Snowflake {
	if m.GuildID == "" && m.client != nil {
		if ch := m.client.cache.channel(m.ChannelID); ch != nil {
			return ch.GuildID
		}
	}
	return m.GuildID
}

// String is the Content.
func (m *Message) String() string { return m.Content }

// Partial reports whether the client has not seen the message itself, for example in MessageReactionAdd for an old message.
// Fetch gets the rest.
func (m *Message) Partial() bool { return m.partial }

// CreatedAt is when the message was written.
func (m *Message) CreatedAt() time.Time { return m.ID.Time() }

// Channel is the channel of the message. If the client does not know it, only its ID is set.
func (m *Message) Channel() *Channel {
	ch := m.client.channel(m.ChannelID, m.GuildID)
	if ch.partial && m.PlaceType != nil {
		ch.Type = *m.PlaceType
		if ch.Type == ChannelType.DM && m.Author != nil && m.client != nil && m.Author.ID != m.client.cache.myID() {
			ch.Recipients, ch.partial = Collection[*User]{m.Author}, false // there is nothing more to know
		}
	}
	return ch
}

// Guild is the guild of the message, nil in direct messages. If the client does not know it, only its ID is set.
func (m *Message) Guild() *Guild { return m.client.guild(m.guildID()) }

// InGuild reports whether the message was written in a guild and not in direct messages.
func (m *Message) InGuild() bool { return m.guildID() != "" }

// HasThread reports whether there is a thread about the message.
func (m *Message) HasThread() bool { return m.Thread != nil }

// System reports whether Fluxer has written the message itself, for example that somebody joined.
func (m *Message) System() bool {
	return m.Type != MessageType.Default && m.Type != MessageType.Reply
}

// URL is the address that opens the message in Fluxer.
func (m *Message) URL() string { return m.client.MessageLink(m.ChannelID, m.ID, m.guildID()) }

// Fetch asks the server for the current state, for example to see all reactions.
func (m *Message) Fetch(ctx context.Context) (*Message, error) {
	return m.Channel().Messages.Fetch(ctx, m.ID, FetchOptions{Force: true})
}

// FetchReference fetches the message this one answers. It is nil if this is no answer.
func (m *Message) FetchReference(ctx context.Context) (*Message, error) {
	r := m.Reference
	if r == nil || r.MessageID == "" {
		return nil, nil
	}
	guild := r.GuildID
	if r.Type != MessageReferenceType.Forward { // without a guild, a forwarded one comes from a direct message
		guild = cmp.Or(guild, m.GuildID)
	}
	return m.client.channel(r.ChannelID, guild).Messages.Fetch(ctx, r.MessageID)
}

// FetchWebhook fetches the webhook that has written the message.
func (m *Message) FetchWebhook(ctx context.Context) (*Webhook, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	return m.client.FetchWebhook(ctx, m.WebhookID)
}

// Reply answers the message, with a text or MessageReplyOptions.
func (m *Message) Reply[M string | MessageOptions](ctx context.Context, message M) (*Message, error) {
	o := messageOf(message)
	o.MessageReference = &MessageReferenceOptions{MessageID: m.ID}
	return m.client.sendTo(ctx, m.ChannelID, m.guildID(), o)
}

// Forward sends the message to another channel.
func (m *Message) Forward[C ChannelResolvable](ctx context.Context, channel C) (*Message, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	to := m.client.channel(idOf(channel), "")
	return to.Send(ctx, MessageOptions{MessageReference: &MessageReferenceOptions{Type: MessageReferenceType.Forward, MessageID: m.ID, ChannelID: m.ChannelID, GuildID: m.guildID()}})
}

// Edit changes the message: its text, or with MessageEditOptions also embeds and files.
func (m *Message) Edit[M string | MessageOptions](ctx context.Context, message M) (*Message, error) {
	return m.client.editMessage(ctx, m, messageOf(message))
}

// Delete deletes the message.
func (m *Message) Delete(ctx context.Context) error {
	return m.client.run(ctx, rest.Ops.DeleteMessage, nil, m.ChannelID, m.ID)
}

// React adds a reaction: "👍", an emoji of a guild, or what it looks like in a message.
func (m *Message) React[E EmojiResolvable](ctx context.Context, emoji E) (*MessageReaction, error) {
	e := m.client.emoji(emoji)
	if e == nil {
		return nil, errors.New("fluxer: there is no emoji to react with")
	}
	if err := m.client.request(ctx, &rest.Request{Op: rest.Ops.AddReaction, Args: []string{string(m.ChannelID), string(m.ID), e.Identifier()}}); err != nil {
		return nil, err
	}
	if known := m.Reactions.Cache.Get(e.key()); known != nil {
		return known, nil
	}
	return (&MessageReaction{Emoji: new(*e), Count: 1, Me: true}).in(m), nil
}

// Pin pins the message.
func (m *Message) Pin(ctx context.Context, reason ...string) error {
	return m.client.run(because(ctx, reason...), rest.Ops.PinMessage, nil, m.ChannelID, m.ID)
}

// Unpin unpins the message.
func (m *Message) Unpin(ctx context.Context, reason ...string) error {
	return m.client.run(because(ctx, reason...), rest.Ops.UnpinMessage, nil, m.ChannelID, m.ID)
}

// Crosspost publishes a message from an announcement channel to everybody who follows it.
func (m *Message) Crosspost(ctx context.Context) (*Message, error) {
	return m.client.back(m.guildID())(m.client.call[Message](ctx, rest.Ops.CrosspostMessage, nil, m.ChannelID, m.ID))
}

// back completes a message that comes from the API.
func (c *Client) back(guild Snowflake) func(*Message, error) (*Message, error) {
	return func(m *Message, err error) (*Message, error) {
		if err != nil {
			return nil, err
		}
		return m.in(guild), nil
	}
}

// StartThread starts a thread about the message.
func (m *Message) StartThread(ctx context.Context, options StartThreadOptions) (*Channel, error) {
	return m.client.startThread(ctx, m.ChannelID, m.ID, options)
}

// SuppressEmbeds hides the embeds of the message, or shows them again.
func (m *Message) SuppressEmbeds(ctx context.Context, suppress bool) (*Message, error) {
	flags := m.Flags &^ MessageFlags.SuppressEmbeds
	if suppress {
		flags |= MessageFlags.SuppressEmbeds
	}
	return m.client.back(m.guildID())(m.client.call[Message](ctx, rest.Ops.EditMessage, &rest.MessageUpdateRequest{Flags: &flags}, m.ChannelID, m.ID))
}

// RemoveAttachments removes all files. A message with nothing else cannot lose them: rest.CodeCannotSendEmptyMessage.
func (m *Message) RemoveAttachments(ctx context.Context) (*Message, error) {
	return m.Edit(ctx, MessageOptions{Attachments: []*Attachment{}})
}

// RemoveAttachment removes one file.
func (m *Message) RemoveAttachment(ctx context.Context, id Snowflake) error {
	return m.client.run(ctx, rest.Ops.DeleteMessageAttachment, nil, m.ChannelID, m.ID, id)
}

// MarkRead marks the channel as read up to this message. Only for user accounts.
func (m *Message) MarkRead(ctx context.Context) error {
	return m.client.run(ctx, rest.Ops.AcknowledgeMessage, &rest.MessageAckRequest{}, m.ChannelID, m.ID)
}

var tokens = regexp.MustCompile(`<(@&|@!?|#)(\d+)>|<a?:([\w-]+):\d+>`)

// CleanContent is the text with names instead of IDs: @Max, @Moderators, #general, :party:. What the client does not know
// stays as it is.
func (m *Message) CleanContent() string {
	return tokens.ReplaceAllStringFunc(m.Content, func(s string) string {
		p := tokens.FindStringSubmatch(s)
		if p[3] != "" {
			return ":" + p[3] + ":"
		}
		if name := m.nameOf(p[1], Snowflake(p[2])); name != "" {
			return p[1][:1] + name
		}
		return s
	})
}

func (m *Message) nameOf(kind string, id Snowflake) string {
	c := m.client
	switch kind {
	case "#":
		if c != nil {
			if ch := c.cache.channel(id); ch != nil {
				return ch.Name
			}
		}
		if ch := Collection[*Channel](m.MentionChannels).Get(id); ch != nil { // from other guilds
			return ch.Name
		}
	case "@&":
		if c != nil {
			if r := c.cache.role(m.guildID(), id); r != nil {
				return r.Name
			}
		}
	default:
		if c != nil {
			if x := c.cache.member(m.guildID(), id); x != nil {
				return x.DisplayName()
			}
		}
		for _, list := range []Collection[*User]{m.MentionUsers, m.KnownUsers} {
			if u := list.Get(id); u != nil {
				return u.DisplayName()
			}
		}
	}
	return ""
}

// --- message.Mentions ---

// MessageMentions is message.Mentions.
type MessageMentions struct {
	Everyone    bool              // @everyone or @here
	Here        bool              // it was @here, only known in MessageCreate
	Users       Collection[*User] // who is mentioned directly
	RepliedUser *User             // whose message is answered, otherwise nil

	message *Message
}

// Roles are the mentioned roles.
func (m MessageMentions) Roles() Collection[*Role] {
	var out Collection[*Role]
	if m.message != nil {
		for _, id := range m.message.MentionRoleIDs {
			out = append(out, m.message.client.role(m.message.guildID(), id))
		}
	}
	return out
}

// Members are the mentioned users as members of the guild. If the client does not know a member, only the user is set.
func (m MessageMentions) Members() Collection[*GuildMember] {
	var out Collection[*GuildMember]
	if m.message == nil || !m.message.InGuild() {
		return nil
	}
	guild := m.message.Guild()
	for _, u := range m.Users {
		x := guild.Members.Cache.Get(u.ID)
		if x == nil {
			x = m.message.client.partialMember(guild.ID, u)
		}
		out = append(out, x)
	}
	return out
}

var channelInText = regexp.MustCompile(`<#(\d+)>`)

// Channels are the linked channels the client knows.
func (m MessageMentions) Channels() Collection[*Channel] {
	var out Collection[*Channel]
	if m.message == nil || m.message.client == nil {
		return nil
	}
	for _, s := range channelInText.FindAllStringSubmatch(m.message.Content, -1) {
		if ch := m.message.client.cache.channel(Snowflake(s[1])); ch != nil && !out.Has(ch.ID) {
			out = append(out, ch)
		}
	}
	return out
}

// CrosspostedChannels are linked channels of other guilds, in a message that was published there.
func (m MessageMentions) CrosspostedChannels() Collection[*Channel] {
	if m.message == nil {
		return nil
	}
	return m.message.MentionChannels
}

// MessageMentionsHasOptions change what Has counts.
type MessageMentionsHasOptions struct {
	IgnoreDirect      bool
	IgnoreRoles       bool
	IgnoreRepliedUser bool
	IgnoreEveryone    bool
}

// Mentionable is what a message can mention.
type Mentionable interface {
	~string | *User | *ClientUser | *GuildMember | *Role | *Channel
}

// Has reports whether the message means somebody: directly, as an answer, through one of their roles or @everyone. It also
// works for roles and channels.
func (m MessageMentions) Has[T Mentionable](target T, options ...MessageMentionsHasOptions) bool {
	if m.message == nil {
		return false
	}
	id, o := idOf(target), first(options)
	_, isRole := any(target).(*Role)
	_, isChannel := any(target).(*Channel)
	if !isRole && !isChannel {
		isRole = slices.Contains(m.message.MentionRoleIDs, id)
		isChannel = m.Channels().Has(id)
	}
	person := !isRole && !isChannel
	if person && !o.IgnoreEveryone && m.Everyone {
		return true
	}
	if person && m.Users.Has(id) {
		answered := m.RepliedUser != nil && m.RepliedUser.ID == id
		if answered && !o.IgnoreRepliedUser {
			return true
		}
		written := strings.Contains(m.message.Content, "<@"+string(id)+">") || strings.Contains(m.message.Content, "<@!"+string(id)+">")
		if !o.IgnoreDirect && (!o.IgnoreRepliedUser || !answered || written) {
			return true
		}
	}
	if !o.IgnoreDirect && (isRole && slices.Contains(m.message.MentionRoleIDs, id) || isChannel && m.Channels().Has(id)) {
		return true
	}
	if o.IgnoreRoles || !person || len(m.message.MentionRoleIDs) == 0 {
		return false
	}
	x, ok := any(target).(*GuildMember)
	if !ok && m.message.InGuild() {
		x = m.message.Guild().Members.Cache.Get(id)
		if me := m.message.Guild().Members.Me(); x == nil && me != nil && me.ID == id {
			x = me
		}
	}
	return x != nil && slices.ContainsFunc(m.message.MentionRoleIDs, func(r Snowflake) bool { return slices.Contains(x.RoleIDs, r) })
}

// --- channel.Messages ---

const messagePage = 100

// MessageManager is channel.Messages.
type MessageManager struct {
	// Cache are the latest messages the client has seen, the oldest first.
	Cache   Cache[*Message]
	channel *Channel
}

type messagesOfChannel struct{ ch *Channel }

func (v messagesOfChannel) get(id Snowflake) *Message {
	if v.ch.client == nil {
		return nil
	}
	return v.ch.client.cache.messages.get(v.ch.ID, id)
}

func (v messagesOfChannel) values() []*Message {
	if v.ch.client == nil {
		return nil
	}
	return v.ch.client.cache.messages.list(v.ch.ID)
}

func (v messagesOfChannel) size() int { return len(v.values()) }

// Fetch returns a message, from the cache if possible.
func (m MessageManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*Message, error) {
	o, c := first(options), m.channel.owner()
	if x := m.Cache.Get(id); x != nil && !o.Force {
		return x, nil
	}
	x, err := c.back(m.guildID())(c.call[Message](ctx, rest.Ops.GetMessage, nil, m.channel.id(), id))
	if err == nil && o.keeps() {
		c.cache.messages.refresh(x)
	}
	return x, err
}

func (m MessageManager) guildID() Snowflake {
	if m.channel == nil {
		return ""
	}
	return m.channel.GuildID
}

// FetchMessagesOptions choose which messages to fetch.
type FetchMessagesOptions struct {
	Limit  int       // at most this many, up to 100 at once
	Before Snowflake // only messages older than this one
	After  Snowflake // only messages newer than this one
	Around Snowflake // those before and after this one
}

// FetchMany fetches up to 100 messages at once, the latest first. Without a Limit it is 50. All goes further back.
func (m MessageManager) FetchMany(ctx context.Context, options ...FetchMessagesOptions) (Collection[*Message], error) {
	o := first(options)
	list, err := m.channel.owner().list[Message](ctx, rest.Ops.ListMessages,
		params("limit", amount(o.Limit), "before", string(o.Before), "after", string(o.After), "around", string(o.Around)), m.channel.id())
	for _, x := range list {
		x.in(m.guildID())
	}
	return list, err
}

// All goes through the messages in a for loop, from the latest to the oldest, as far back as you like:
// for message, err := range channel.Messages.All(ctx). It fetches 100 at a time and ends after the first error.
func (m MessageManager) All(ctx context.Context, options ...FetchMessagesOptions) iter.Seq2[*Message, error] {
	o := first(options)
	return func(yield func(*Message, error) bool) {
		left := o.Limit
		for m, err := range pages(func(before Snowflake) ([]*Message, Snowflake, error) {
			p := FetchMessagesOptions{Limit: messagePage, Before: o.Before}
			if before != "" {
				p.Before = before
			}
			if o.Limit > 0 {
				p.Limit = min(left, messagePage)
			}
			list, err := m.FetchMany(ctx, p)
			if err != nil || len(list) == 0 {
				return nil, "", err
			}
			left -= len(list)
			if o.After != "" && compareIDs(list.Last().ID, o.After) <= 0 {
				return list.Filter(func(x *Message) bool { return compareIDs(x.ID, o.After) > 0 }), "", nil
			}
			if len(list) < p.Limit || o.Limit > 0 && left <= 0 {
				return list, "", nil
			}
			return list, list.Last().ID, nil
		}) {
			if !yield(m, err) {
				return
			}
		}
	}
}

// Edit changes a message without fetching it first.
func (m MessageManager) Edit[M MessageResolvable, O string | MessageOptions](ctx context.Context, message M, options O) (*Message, error) {
	x, ok := any(message).(*Message)
	if !ok {
		x = m.channel.owner().message(messageID(message), m.channel.id(), m.guildID())
	}
	return m.channel.owner().editMessage(ctx, x, messageOf(options))
}

// Delete deletes a message.
func (m MessageManager) Delete[M MessageResolvable](ctx context.Context, message M) error {
	return m.at(message).Delete(ctx)
}

func (m MessageManager) at(message any) *Message {
	if x, ok := message.(*Message); ok && x != nil {
		return x
	}
	return m.channel.owner().message(messageID(message), m.channel.id(), m.guildID())
}

// React adds a reaction to a message, see Message.React.
func (m MessageManager) React[M MessageResolvable, E EmojiResolvable](ctx context.Context, message M, emoji E) error {
	_, err := m.at(message).React(ctx, emoji)
	return err
}

// Pin pins a message.
func (m MessageManager) Pin[M MessageResolvable](ctx context.Context, message M, reason ...string) error {
	return m.at(message).Pin(ctx, reason...)
}

// Unpin unpins a message.
func (m MessageManager) Unpin[M MessageResolvable](ctx context.Context, message M, reason ...string) error {
	return m.at(message).Unpin(ctx, reason...)
}

// Crosspost publishes a message of an announcement channel.
func (m MessageManager) Crosspost[M MessageResolvable](ctx context.Context, message M) (*Message, error) {
	return m.at(message).Crosspost(ctx)
}

// MessagePin is a pinned message.
type MessagePin struct {
	PinnedAt time.Time `json:"pinned_at"`
	Message  *Message  `json:"message"`
}

// FetchPinnedMessagesResponse is the answer of FetchPins.
type FetchPinnedMessagesResponse struct {
	Items   []*MessagePin `json:"items"`
	HasMore bool          `json:"has_more"`
}

func (r *FetchPinnedMessagesResponse) bind(c *Client) {
	for _, p := range r.Items {
		p.Message.bind(c)
	}
}

// FetchPinnedMessagesOptions choose a page of FetchPins. Without a Limit it is all of them.
type FetchPinnedMessagesOptions struct {
	Before time.Time // only what was pinned before
	Limit  int       // at most this many
}

// FetchPins fetches the pinned messages, the latest pin first.
func (m MessageManager) FetchPins(ctx context.Context, options ...FetchPinnedMessagesOptions) (*FetchPinnedMessagesResponse, error) {
	o, c := first(options), m.channel.owner()
	out := &FetchPinnedMessagesResponse{}
	for {
		before := ""
		if !o.Before.IsZero() {
			before = o.Before.Format(time.RFC3339Nano)
		}
		page, err := c.ask[FetchPinnedMessagesResponse](ctx, &rest.Request{Op: rest.Ops.ListPinnedMessages, Args: []string{string(m.channel.id())}, Query: params("before", before, "limit", amount(o.Limit))})
		if err != nil {
			return nil, err
		}
		for _, p := range page.Items {
			p.Message.in(m.guildID())
		}
		out.Items, out.HasMore = append(out.Items, page.Items...), page.HasMore
		if !page.HasMore || len(page.Items) == 0 || o.Limit > 0 {
			return out, nil
		}
		o.Before = page.Items[len(page.Items)-1].PinnedAt
	}
}

// EndPoll ends the poll of a message.
func (m MessageManager) EndPoll[M MessageResolvable](ctx context.Context, message M) (*Message, error) {
	c := m.channel.owner()
	return c.back(m.guildID())(c.call[Message](ctx, rest.Ops.EndPoll, nil, m.channel.id(), messageID(message)))
}

// FetchPollAnswerVotersOptions say whose votes to fetch.
type FetchPollAnswerVotersOptions struct {
	MessageID Snowflake
	AnswerID  int
	After     Snowflake
	Limit     int // up to 100
}

// FetchPollAnswerVoters fetches who chose an answer of a poll.
func (m MessageManager) FetchPollAnswerVoters(ctx context.Context, options FetchPollAnswerVotersOptions) (Collection[*User], error) {
	var page struct {
		Users Collection[*User] `json:"users"`
	}
	c := m.channel.owner()
	err := c.request(ctx, &rest.Request{Op: rest.Ops.ListPollAnswerVoters, Args: []string{string(m.channel.id()), string(options.MessageID), amount(options.AnswerID)},
		Query: params("after", string(options.After), "limit", amount(options.Limit)), Out: &page})
	return c.known(page.Users), err
}

// known replaces users by what the client already has.
func (c *Client) known(list Collection[*User]) Collection[*User] {
	for i, u := range list {
		list[i] = c.adopt(u)
	}
	return list
}
