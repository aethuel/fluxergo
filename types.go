package fluxer

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Basic types from package rest, so that bots need only one import.
type (
	// Snowflake is a Fluxer ID.
	Snowflake = rest.Snowflake
	// Permissions is a bit field of permissions, see the Permission constants in rest.
	Permissions = rest.Permissions
	// User is a user or bot.
	User = rest.UserPartialResponse
	// Emoji is a custom emoji of a guild.
	Emoji = rest.GuildEmojiResponse
	// Sticker is a sticker of a guild.
	Sticker = rest.GuildStickerResponse
	// Attachment is an attached file.
	Attachment = rest.MessageAttachmentResponse
	// ChannelType is the kind of a channel.
	ChannelType = rest.ChannelType
	// APIError is an error response of the API.
	APIError = rest.Error
	// File is a file to upload.
	File = rest.File
	// RawJSON is data that has not been decoded yet.
	RawJSON = rest.Raw
)

// Channel types.
const (
	ChannelText               = rest.ChannelTypeGuildText
	ChannelDM                 = rest.ChannelTypeDM
	ChannelVoice              = rest.ChannelTypeGuildVoice
	ChannelGroupDM            = rest.ChannelTypeGroupDM
	ChannelCategory           = rest.ChannelTypeGuildCategory
	ChannelAnnouncement       = rest.ChannelTypeGuildAnnouncement
	ChannelAnnouncementThread = rest.ChannelTypeAnnouncementThread
	ChannelPublicThread       = rest.ChannelTypePublicThread
	ChannelPrivateThread      = rest.ChannelTypePrivateThread
	ChannelStage              = rest.ChannelTypeGuildStageVoice
	ChannelForum              = rest.ChannelTypeGuildForum
	ChannelMedia              = rest.ChannelTypeGuildMedia
	ChannelLink               = rest.ChannelTypeGuildLink
)

// Set fills a field that may also be null: Topic: fluxer.Set("new").
func Set[T any](v T) rest.Nullable[T] { return rest.Set(v) }

// Null clears such a field on the server: Topic: fluxer.Null[string]().
func Null[T any]() rest.Nullable[T] { return rest.Null[T]() }

// OpenFile opens a file for uploading. The caller closes it through the
// second return value.
func OpenFile(path string) (File, io.Closer, error) {
	f, err := os.Open(path)
	if err != nil {
		return File{}, nil, err
	}
	return File{Name: filepath.Base(path), Reader: f}, f, nil
}

// Message is a message. All API fields are directly available, e.g.
// m.Content, m.Author, m.Embeds, m.Attachments, m.Poll.
type Message struct {
	rest.MessageResponse
	GuildID     Snowflake    `json:"guild_id,omitzero"`
	ChannelType *ChannelType `json:"channel_type,omitzero"` // nil if the server does not state them
	Member      *Member      `json:"member,omitzero"`       // only for events from guilds

	client *Client
}

// Channel is a channel. Threads and forum posts are channels too.
type Channel struct {
	rest.ChannelResponse
	NewlyCreated bool `json:"newly_created,omitzero"` // ThreadCreate: new, not just become visible

	client *Client
}

// Member is a user as a member of a guild.
type Member struct {
	rest.GuildMemberResponse
	GuildID Snowflake `json:"guild_id,omitzero"`

	client *Client
}

// Role is a role of a guild.
type Role struct {
	rest.GuildRoleResponse
	GuildID Snowflake `json:"guild_id,omitzero"`

	client *Client
}

// Guild is a server. The lists (Channels, Roles, Members …) are only filled
// in the GuildCreate event.
type Guild struct {
	rest.GuildResponse
	JoinedAt       time.Time                    `json:"joined_at,omitzero"`
	Channels       []*Channel                   `json:"channels,omitzero"`
	Threads        []*Channel                   `json:"threads,omitzero"`
	Roles          []*Role                      `json:"roles,omitzero"`
	Members        []*Member                    `json:"members,omitzero"`
	VoiceStates    []*VoiceState                `json:"voice_states,omitzero"`
	Emojis         []Emoji                      `json:"emojis,omitzero"`   // only in GuildCreate, otherwise use FetchEmojis
	Stickers       []Sticker                    `json:"stickers,omitzero"` // same here
	StageInstances []rest.StageInstanceResponse `json:"stage_instances,omitzero"`
	Unavailable    bool                         `json:"unavailable,omitzero"`

	client *Client
}

type binder interface{ bind(*Client) }

func (m *Message) bind(c *Client) {
	m.client = c
	if m.Member != nil { // in message events the member lacks user and guild
		m.Member.client, m.Member.GuildID, m.Member.User = c, m.GuildID, m.Author
	}
}

func (ch *Channel) bind(c *Client) { ch.client = c }
func (m *Member) bind(c *Client)   { m.client = c }
func (r *Role) bind(c *Client)     { r.client = c }

func (g *Guild) bind(c *Client) {
	g.client = c
	for _, ch := range g.Channels {
		ch.client, ch.GuildID = c, g.ID
	}
	for _, ch := range g.Threads {
		ch.client, ch.GuildID = c, g.ID
	}
	for _, r := range g.Roles {
		r.client, r.GuildID = c, g.ID
	}
	for _, m := range g.Members {
		m.client, m.GuildID = c, g.ID
	}
	for _, v := range g.VoiceStates {
		v.GuildID = g.ID
	}
}

func (c *Client) do[T any](ctx context.Context, op *rest.Operation, major, path string, body any, files []File) (*T, error) {
	v := new(T)
	if err := c.REST.Do(ctx, &rest.Request{Op: op, Major: major, Path: path, Body: body, Files: files, Out: v}); err != nil {
		return nil, err
	}
	if b, ok := any(v).(binder); ok {
		b.bind(c)
	}
	return v, nil
}
