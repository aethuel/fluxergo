package fluxer

import (
	"context"
	"net/http"

	"github.com/aethuel/fluxergo/rest"
)

// Data for creating and editing channels. All fields except Name and Type
// are optional: Topic: fluxer.Set("topic"), NSFW: new(true).
type (
	// ChannelCreate describes a new channel.
	ChannelCreate = rest.ChannelCreateRequest
	// ChannelEdit describes changes to a channel or thread.
	ChannelEdit = rest.ChannelUpdateRequestBody
	// ForumTag is a tag used when creating a forum.
	ForumTag = rest.ForumTagUpdateRequest
)

// IsThread reports whether the channel is a thread.
func (ch *Channel) IsThread() bool {
	return ch.Type == ChannelPublicThread || ch.Type == ChannelPrivateThread || ch.Type == ChannelAnnouncementThread
}

// Mention returns the text that links the channel.
func (ch *Channel) Mention() string { return "<#" + string(ch.ID) + ">" }

// Send sends a message to the channel.
func (ch *Channel) Send(ctx context.Context, content string) (*Message, error) {
	return ch.SendMessage(ctx, MessageSend{Content: content})
}

// SendMessage sends a message with embeds, files, a poll etc.
func (ch *Channel) SendMessage(ctx context.Context, msg MessageSend) (*Message, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	m, err := ch.client.SendMessage(ctx, ch.ID, msg)
	if err == nil {
		m.GuildID = ch.GuildID
	}
	return m, err
}

// Messages fetches the latest messages (limit 1 to 100).
func (ch *Channel) Messages(ctx context.Context, limit int) ([]*Message, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	ms, err := ch.client.Messages(ctx, ch.ID, limit)
	for _, m := range ms {
		m.GuildID = ch.GuildID
	}
	return ms, err
}

// SendTyping shows the typing indicator.
func (ch *Channel) SendTyping(ctx context.Context) error {
	if ch.client == nil {
		return errNoClient
	}
	_, err := ch.client.REST.IndicateTyping(ctx, ch.ID)
	return err
}

// Edit edits the channel.
func (ch *Channel) Edit(ctx context.Context, edit ChannelEdit) (*Channel, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	if edit.Type == nil && !ch.IsThread() {
		edit.Type = new(ch.Type) // the server validates the fields by channel type
	}
	out, err := ch.client.REST.UpdateChannel(ctx, ch.ID, &edit)
	if err != nil {
		return nil, err
	}
	return ch.client.channel(*out), nil
}

// SetName renames the channel.
func (ch *Channel) SetName(ctx context.Context, name string) (*Channel, error) {
	return ch.Edit(ctx, ChannelEdit{Name: Set(name)})
}

// SetTopic sets the topic; an empty text removes it.
func (ch *Channel) SetTopic(ctx context.Context, topic string) (*Channel, error) {
	if topic == "" {
		return ch.Edit(ctx, ChannelEdit{Topic: Null[string]()})
	}
	return ch.Edit(ctx, ChannelEdit{Topic: Set(topic)})
}

// SetArchived archives or unarchives a thread.
func (ch *Channel) SetArchived(ctx context.Context, archived bool) (*Channel, error) {
	return ch.Edit(ctx, ChannelEdit{Archived: Set(archived)})
}

// SetLocked locks or unlocks a thread.
func (ch *Channel) SetLocked(ctx context.Context, locked bool) (*Channel, error) {
	return ch.Edit(ctx, ChannelEdit{Locked: Set(locked)})
}

// Delete deletes the channel or thread.
func (ch *Channel) Delete(ctx context.Context) error {
	if ch.client == nil {
		return errNoClient
	}
	return ch.client.REST.DeleteChannel(ctx, ch.ID, nil, nil)
}

// SetPermissions overwrites permissions in this channel for a role or a member.
func (ch *Channel) SetPermissions(ctx context.Context, target Snowflake, member bool, allow, deny Permissions) error {
	if ch.client == nil {
		return errNoClient
	}
	kind := rest.ChannelOverwriteTypeRole
	if member {
		kind = rest.ChannelOverwriteTypeMember
	}
	return ch.client.REST.SetChannelPermissionOverwrite(ctx, ch.ID, target,
		&rest.PermissionOverwriteCreateRequest{Type: kind, Allow: Set(allow), Deny: Set(deny)})
}

// CreateInvite creates an invite to this channel.
func (ch *Channel) CreateInvite(ctx context.Context) (*rest.InviteMetadataResponse, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	return ch.client.REST.CreateChannelInvite(ctx, ch.ID, nil)
}

// CreateWebhook creates a webhook.
func (ch *Channel) CreateWebhook(ctx context.Context, name string) (*rest.WebhookCreateResponse, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	return ch.client.REST.CreateWebhook(ctx, ch.ID, &rest.WebhookCreateRequest{Name: name})
}

// --- Threads and forums ---

// ThreadOptions describes a new thread.
type ThreadOptions struct {
	Name string `json:"name"`
	// Type defaults to ChannelPublicThread.
	Type                ChannelType `json:"type,omitzero"`
	AutoArchiveDuration int         `json:"auto_archive_duration,omitzero"` // minutes
	RateLimitPerUser    int         `json:"rate_limit_per_user,omitzero"`   // seconds
}

// PostOptions describes a new forum post.
type PostOptions struct {
	Name        string
	Message     MessageSend
	AppliedTags []Snowflake
}

type postBody struct {
	Name        string      `json:"name"`
	Message     any         `json:"message"`
	AppliedTags []Snowflake `json:"applied_tags,omitzero"`
}

var (
	opThread        = rest.Operation{ID: "start_thread", Method: http.MethodPost, Route: "/channels/{channel_id}/threads"}
	opMessageThread = rest.Operation{ID: "start_thread_from_message", Method: http.MethodPost, Route: "/channels/{channel_id}/messages/{message_id}/threads"}
)

// StartThread starts a thread in the channel.
func (ch *Channel) StartThread(ctx context.Context, opts ThreadOptions) (*Channel, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	if opts.Type == 0 {
		opts.Type = ChannelPublicThread
	}
	return ch.client.do[Channel](ctx, &opThread, string(ch.ID), channelPath(ch.ID)+"/threads", opts, nil)
}

// CreatePost creates a forum post. A post is a thread.
func (ch *Channel) CreatePost(ctx context.Context, post PostOptions) (*Channel, error) {
	if ch.client == nil {
		return nil, errNoClient
	}
	body := postBody{post.Name, post.Message.body(), post.AppliedTags}
	return ch.client.do[Channel](ctx, &opThread, string(ch.ID), channelPath(ch.ID)+"/threads", body, post.Message.Files)
}

// StartThread starts a thread on this message.
func (m *Message) StartThread(ctx context.Context, name string) (*Channel, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	path := channelPath(m.ChannelID) + "/messages/" + string(m.ID) + "/threads"
	return m.client.do[Channel](ctx, &opMessageThread, string(m.ChannelID), path, ThreadOptions{Name: name}, nil)
}

// Join makes the bot join the thread.
func (ch *Channel) Join(ctx context.Context) error {
	if ch.client == nil {
		return errNoClient
	}
	return ch.client.REST.JoinThread(ctx, ch.ID)
}

// Leave leaves the thread.
func (ch *Channel) Leave(ctx context.Context) error {
	if ch.client == nil {
		return errNoClient
	}
	return ch.client.REST.LeaveThread(ctx, ch.ID)
}

// AddMember adds someone to the thread.
func (ch *Channel) AddMember(ctx context.Context, userID Snowflake) error {
	if ch.client == nil {
		return errNoClient
	}
	return ch.client.REST.AddThreadMember(ctx, ch.ID, userID)
}

// RemoveMember removes someone from the thread.
func (ch *Channel) RemoveMember(ctx context.Context, userID Snowflake) error {
	if ch.client == nil {
		return errNoClient
	}
	return ch.client.REST.RemoveThreadMember(ctx, ch.ID, userID)
}

func (c *Client) channel(r rest.ChannelResponse) *Channel {
	return &Channel{ChannelResponse: r, client: c}
}
