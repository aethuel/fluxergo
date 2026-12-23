package fluxer

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// MessageSend describes a new message. For less common fields use
// Client.REST.SendMessage.
type MessageSend struct {
	Content         string                       `json:"content,omitzero"`
	Embeds          []Embed                      `json:"embeds,omitzero"`
	Poll            *PollCreate                  `json:"poll,omitzero"`
	StickerIDs      []Snowflake                  `json:"sticker_ids,omitzero"`
	AllowedMentions *rest.AllowedMentionsRequest `json:"allowed_mentions,omitzero"`
	Flags           rest.MessageFlags            `json:"flags,omitzero"`
	TTS             bool                         `json:"tts,omitzero"`
	Reference       *Reference                   `json:"message_reference,omitzero"`
	Files           []File                       `json:"-"`
}

// Reference points to the message being replied to.
type Reference struct {
	MessageID Snowflake `json:"message_id"`
}

// Embed is a formatted box in a message.
type Embed struct {
	Title       string       `json:"title,omitzero"`
	Description string       `json:"description,omitzero"`
	URL         string       `json:"url,omitzero"`
	Color       int          `json:"color,omitzero"`
	Timestamp   time.Time    `json:"timestamp,omitzero"`
	Author      *EmbedAuthor `json:"author,omitzero"`
	Footer      *EmbedFooter `json:"footer,omitzero"`
	Image       *EmbedMedia  `json:"image,omitzero"`
	Thumbnail   *EmbedMedia  `json:"thumbnail,omitzero"`
	Fields      []EmbedField `json:"fields,omitzero"`
}

// EmbedAuthor is shown above the title.
type EmbedAuthor struct {
	Name    string `json:"name"`
	URL     string `json:"url,omitzero"`
	IconURL string `json:"icon_url,omitzero"`
}

// EmbedFooter is shown at the bottom.
type EmbedFooter struct {
	Text    string `json:"text"`
	IconURL string `json:"icon_url,omitzero"`
}

// EmbedMedia is an image. For attached files: "attachment://name.png".
type EmbedMedia struct {
	URL string `json:"url"`
}

// EmbedField is a named field.
type EmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitzero"`
}

// Handwritten bodies instead of the generated ones: MessageSend is easier to write.
var (
	opSend = rest.Operation{ID: "send_message", Method: http.MethodPost, Route: "/channels/{channel_id}/messages"}
	opEdit = rest.Operation{ID: "edit_message", Method: http.MethodPatch, Route: "/channels/{channel_id}/messages/{message_id}"}
)

// The server expects a file list in the JSON for uploads.
type messageBody struct {
	MessageSend
	Attachments []attachmentRef `json:"attachments,omitzero"`
}

type attachmentRef struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
}

func (m MessageSend) body() any {
	if len(m.Files) == 0 {
		return m
	}
	return messageBody{MessageSend: m, Attachments: attachmentRefs(m.Files)}
}

func attachmentRefs(files []File) []attachmentRef {
	refs := make([]attachmentRef, len(files))
	for i, f := range files {
		refs[i] = attachmentRef{i, f.Name}
	}
	return refs
}

// Send sends a text message to a channel.
func (c *Client) Send(ctx context.Context, channelID Snowflake, content string) (*Message, error) {
	return c.SendMessage(ctx, channelID, MessageSend{Content: content})
}

// SendMessage sends a message with embeds, files, a poll etc.
func (c *Client) SendMessage(ctx context.Context, channelID Snowflake, msg MessageSend) (*Message, error) {
	return c.do[Message](ctx, &opSend, string(channelID), channelPath(channelID)+"/messages", msg.body(), msg.Files)
}

func channelPath(id Snowflake) string {
	var p rest.Path
	p.Lit("/channels/")
	p.Arg(string(id))
	return p.String()
}

// Message fetches a message.
func (c *Client) Message(ctx context.Context, channelID, messageID Snowflake) (*Message, error) {
	m, err := c.REST.GetMessage(ctx, channelID, messageID, nil)
	if err != nil {
		return nil, err
	}
	return c.message(*m, ""), nil
}

// Messages fetches the latest messages of a channel (limit 1 to 100).
func (c *Client) Messages(ctx context.Context, channelID Snowflake, limit int) ([]*Message, error) {
	ms, err := c.REST.ListMessages(ctx, channelID, &rest.ListMessagesParams{Limit: strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]*Message, len(ms))
	for i := range ms {
		out[i] = c.message(ms[i], "")
	}
	return out, nil
}

func (c *Client) message(m rest.MessageResponse, guildID Snowflake) *Message {
	return &Message{MessageResponse: m, GuildID: guildID, client: c}
}

// BulkDelete deletes several messages at once.
func (c *Client) BulkDelete(ctx context.Context, channelID Snowflake, ids ...Snowflake) error {
	return c.REST.BulkDeleteMessages(ctx, channelID, &rest.BulkDeleteMessagesRequest{MessageIDs: ids})
}

// --- Message methods ---

// Reply replies to this message.
func (m *Message) Reply(ctx context.Context, content string) (*Message, error) {
	return m.ReplyMessage(ctx, MessageSend{Content: content})
}

// ReplyEmbed replies with embeds.
func (m *Message) ReplyEmbed(ctx context.Context, embeds ...Embed) (*Message, error) {
	return m.ReplyMessage(ctx, MessageSend{Embeds: embeds})
}

// ReplyMessage replies with any message.
func (m *Message) ReplyMessage(ctx context.Context, msg MessageSend) (*Message, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	msg.Reference = &Reference{MessageID: m.ID}
	out, err := m.client.SendMessage(ctx, m.ChannelID, msg)
	if err == nil {
		out.GuildID = m.GuildID
	}
	return out, err
}

// Edit changes the text of this message.
func (m *Message) Edit(ctx context.Context, content string) (*Message, error) {
	return m.EditMessage(ctx, MessageSend{Content: content})
}

// EditMessage changes text, embeds or files. Empty fields stay unchanged.
func (m *Message) EditMessage(ctx context.Context, msg MessageSend) (*Message, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	path := channelPath(m.ChannelID) + "/messages/" + string(m.ID)
	out, err := m.client.do[Message](ctx, &opEdit, string(m.ChannelID), path, msg.body(), msg.Files)
	if err == nil {
		out.GuildID = m.GuildID
	}
	return out, err
}

// Delete deletes this message.
func (m *Message) Delete(ctx context.Context) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.DeleteMessage(ctx, m.ChannelID, m.ID)
}

// React reacts to this message. emoji is a Unicode character or "name:id".
func (m *Message) React(ctx context.Context, emoji string) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.AddReaction(ctx, m.ChannelID, m.ID, emoji, nil)
}

// Unreact removes the bot's own reaction.
func (m *Message) Unreact(ctx context.Context, emoji string) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.RemoveOwnReaction(ctx, m.ChannelID, m.ID, emoji, nil)
}

// RemoveReactions removes all reactions of an emoji; with an empty emoji, all of them.
func (m *Message) RemoveReactions(ctx context.Context, emoji string) error {
	if m.client == nil {
		return errNoClient
	}
	if emoji == "" {
		return m.client.REST.RemoveAllReactions(ctx, m.ChannelID, m.ID)
	}
	return m.client.REST.RemoveAllReactionsForEmoji(ctx, m.ChannelID, m.ID, emoji)
}

// Pin pins this message.
func (m *Message) Pin(ctx context.Context) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.PinMessage(ctx, m.ChannelID, m.ID)
}

// Unpin unpins it.
func (m *Message) Unpin(ctx context.Context) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.UnpinMessage(ctx, m.ChannelID, m.ID)
}

// Crosspost publishes a message from an announcement channel.
func (m *Message) Crosspost(ctx context.Context) (*Message, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	out, err := m.client.REST.CrosspostMessage(ctx, m.ChannelID, m.ID)
	if err != nil {
		return nil, err
	}
	return m.client.message(*out, m.GuildID), nil
}

// FetchReactions fetches who reacted with this emoji (at most 100). Custom emojis: "name:id".
func (m *Message) FetchReactions(ctx context.Context, emoji string) ([]User, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	return m.client.REST.ListReactionUsers(ctx, m.ChannelID, m.ID, emoji, &rest.ListReactionUsersParams{Limit: new(100)})
}

// Channel returns the channel of this message, from the cache if possible.
func (m *Message) Channel(ctx context.Context) (*Channel, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	if ch, ok := m.client.Channels.Get(m.ChannelID); ok {
		return ch, nil
	}
	return m.client.Channels.Fetch(ctx, m.ChannelID)
}

// Guild returns the guild of this message from the cache, nil in DMs.
func (m *Message) Guild() *Guild {
	if m.client == nil {
		return nil
	}
	g, _ := m.client.Guilds.Get(m.GuildID)
	return g
}

// --- Polls ---

// Poll is a poll in a message (Message.Poll).
type Poll = rest.MessagePollResponse

// PollMedia is the text of a question or answer.
type PollMedia struct {
	Text string `json:"text"`
}

// PollAnswer is one possible answer.
type PollAnswer struct {
	Media PollMedia `json:"poll_media"`
}

// PollCreate describes a new poll.
type PollCreate struct {
	Question         PollMedia    `json:"question"`
	Answers          []PollAnswer `json:"answers"`
	Hours            int          `json:"duration,omitzero"` // duration in hours
	AllowMultiselect bool         `json:"allow_multiselect,omitzero"`
	Anonymous        bool         `json:"anonymous_voting,omitzero"`
}

// NewPoll builds a poll from a question and answer texts.
func NewPoll(question string, hours int, answers ...string) *PollCreate {
	p := &PollCreate{Question: PollMedia{question}, Hours: hours}
	for _, a := range answers {
		p.Answers = append(p.Answers, PollAnswer{PollMedia{a}})
	}
	return p
}

// EndPoll ends the poll of this message early.
func (m *Message) EndPoll(ctx context.Context) error {
	if m.client == nil {
		return errNoClient
	}
	_, err := m.client.REST.EndPoll(ctx, m.ChannelID, m.ID)
	return err
}
