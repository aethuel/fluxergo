package fluxer

import (
	"context"
	"errors"
	"math/rand/v2"
	"strconv"

	"github.com/aethuel/fluxergo/rest"
)

// MessageOptions describe a message with more than a text. When editing, what is not set stays as it is, and only Content, Embeds,
// Files, Attachments, AllowedMentions and Flags can be changed.
type MessageOptions struct {
	Content         string
	Embeds          []*EmbedBuilder
	Files           []*AttachmentBuilder
	Poll            *PollData
	Stickers        []Snowflake
	AllowedMentions *MessageMentionOptions // whom it notifies, without it ClientOptions.AllowedMentions
	Flags           rest.MessageFlags      // MessageFlags
	TTS             bool
	// MessageReference is the message it answers or forwards. Message.Reply and Message.Forward set it by themselves.
	MessageReference *MessageReferenceOptions

	// Nonce is any text up to 32 characters. For some minutes, Fluxer does not send a second message with the same one.
	Nonce string
	// EnforceNonce chooses one, so that the message can safely be sent again if the connection breaks.
	EnforceNonce bool

	// Attachments are the old files that stay when editing, like message.Attachments. Without it, new Files replace them, and
	// an empty list removes all.
	Attachments []*Attachment

	// User accounts only: something the account has saved.
	FavoriteMemeID Snowflake
	FavoriteItemID Snowflake
}

// The names discord.js has for them.
type (
	MessageCreateOptions = MessageOptions
	MessageReplyOptions  = MessageOptions
	MessageEditOptions   = MessageOptions
)

// MessageReferenceOptions say which message is answered or forwarded.
type MessageReferenceOptions struct {
	Type      rest.MessageReferenceType // MessageReferenceType.Default answers, MessageReferenceType.Forward forwards
	MessageID Snowflake

	// Only to forward: where the message is, and if not everything is to go along, which parts of it, at most 10 each.
	ChannelID   Snowflake
	GuildID     Snowflake
	Attachments []Snowflake
	Embeds      []int // the first one is 0
}

// MessageMentionOptions say whom a message notifies, whatever its text mentions. An empty one notifies nobody.
type MessageMentionOptions struct {
	Parse       []string    `json:"parse"`          // everybody of these kinds, see AllowedMentionsTypes
	Users       []Snowflake `json:"users,omitzero"` // only these
	Roles       []Snowflake `json:"roles,omitzero"` // same here
	RepliedUser *bool       `json:"replied_user,omitzero"`
}

func messageOf[M string | MessageOptions](message M) MessageOptions {
	if text, ok := any(message).(string); ok {
		return MessageOptions{Content: text}
	}
	return any(message).(MessageOptions)
}

type messageBody struct {
	Content         string                 `json:"content,omitzero"`
	Embeds          []*EmbedBuilder        `json:"embeds,omitzero"`
	Poll            *pollBody              `json:"poll,omitzero"`
	StickerIDs      []Snowflake            `json:"sticker_ids,omitzero"`
	AllowedMentions *MessageMentionOptions `json:"allowed_mentions,omitzero"`
	Flags           *rest.MessageFlags     `json:"flags,omitzero"`
	TTS             bool                   `json:"tts,omitzero"`
	Nonce           string                 `json:"nonce,omitzero"`
	Reference       *referenceBody         `json:"message_reference,omitzero"`
	Attachments     []any                  `json:"attachments,omitzero"`
	FavoriteMemeID  Snowflake              `json:"favorite_meme_id,omitzero"`
	FavoriteItemID  Snowflake              `json:"favorite_item_id,omitzero"`

	// Webhooks
	Username    string      `json:"username,omitzero"`
	AvatarURL   string      `json:"avatar_url,omitzero"`
	ThreadName  string      `json:"thread_name,omitzero"`
	AppliedTags []Snowflake `json:"applied_tags,omitzero"`
}

type referenceBody struct {
	MessageID   Snowflake                 `json:"message_id"`
	ChannelID   Snowflake                 `json:"channel_id,omitzero"`
	GuildID     Snowflake                 `json:"guild_id,omitzero"`
	Type        rest.MessageReferenceType `json:"type,omitzero"`
	Attachments []Snowflake               `json:"attachment_ids,omitzero"`
	Embeds      []int                     `json:"embed_indices,omitzero"`
}

func (o MessageOptions) body(c *Client, early ...uploaded) *messageBody {
	b := &messageBody{Content: o.Content, Embeds: o.Embeds, Poll: o.Poll.body(c), StickerIDs: o.Stickers, AllowedMentions: o.AllowedMentions, TTS: o.TTS, Nonce: o.Nonce,
		FavoriteMemeID: o.FavoriteMemeID, FavoriteItemID: o.FavoriteItemID}
	if o.Flags != 0 {
		b.Flags = &o.Flags
	}
	if b.AllowedMentions == nil && c != nil {
		b.AllowedMentions = c.options.AllowedMentions
	}
	if b.Nonce == "" && (o.EnforceNonce || c != nil && c.options.EnforceNonce) {
		b.Nonce = strconv.FormatUint(rand.Uint64(), 36)
	}
	if r := o.MessageReference; r != nil {
		b.Reference = &referenceBody{r.MessageID, r.ChannelID, r.GuildID, r.Type, r.Attachments, r.Embeds}
	}
	if len(o.Files) > 0 || o.Attachments != nil {
		b.Attachments = fileList(o.Files, o.Attachments, early)
	}
	return b
}

func (o MessageOptions) check() error {
	for _, e := range o.Embeds {
		if e == nil {
			return errors.New("fluxer: an embed is nil")
		}
		if e.err != nil {
			return e.err
		}
	}
	return nil
}

// sendTo sends a message to any channel.
func (c *Client) sendTo(ctx context.Context, channel, guild Snowflake, o MessageOptions) (*Message, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	files, done, err := openFiles(ctx, c, o.Files)
	if err != nil {
		return nil, err
	}
	defer done()
	early, err := c.ahead(ctx, channel, files)
	if err != nil {
		return nil, err
	}
	if early != nil {
		files = nil
	}
	body := o.body(c, early...)
	return c.back(guild)(c.ask[Message](ctx, &rest.Request{Op: rest.Ops.SendMessage, Args: []string{string(channel)}, Body: body, Files: files, Repeatable: body.Nonce != ""}))
}

func (o MessageOptions) onlyRemoves() bool {
	return o.Content == "" && o.Flags == 0 && len(o.Embeds)+len(o.Files)+len(o.Attachments) == 0 && (o.Embeds != nil || o.Attachments != nil)
}

func (m *Message) keepsSomething(o MessageOptions) bool {
	return m.Content != "" || o.Embeds == nil && len(m.Embeds) > 0 || o.Attachments == nil && len(m.Attachments) > 0
}

func (c *Client) editMessage(ctx context.Context, m *Message, o MessageOptions) (*Message, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	files, done, err := openFiles(ctx, c, o.Files)
	if err != nil {
		return nil, err
	}
	defer done()
	early, err := c.ahead(ctx, m.ChannelID, files)
	if err != nil {
		return nil, err
	}
	if early != nil {
		files = nil
	}
	body := o.body(c, early...)
	body.Nonce = ""
	if o.onlyRemoves() && (m.partial || m.keepsSomething(o)) { // without flags, Fluxer takes this for an empty message
		if m.partial {
			if m, err = m.Fetch(ctx); err != nil {
				return nil, err
			}
		}
		body.Flags = &m.Flags
	}
	return c.back(m.guildID())(c.ask[Message](ctx, &rest.Request{Op: rest.Ops.EditMessage, Args: []string{string(m.ChannelID), string(m.ID)}, Body: body, Files: files}))
}
