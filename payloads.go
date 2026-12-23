package fluxer

import (
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Ready is the data of the Ready event.
type Ready struct {
	User   User          `json:"user"`
	Guilds []*ReadyGuild `json:"guilds"` // their data is in Client.Guilds
}

// ReadyGuild is a guild the bot is in.
type ReadyGuild struct {
	ID Snowflake `json:"id"`
}

// ShardReady: a shard is connected and its guilds are loaded.
type ShardReady struct {
	Shard  int
	Guilds int
}

// ShardDisconnect: a shard lost its connection. It reconnects on its own.
type ShardDisconnect struct {
	Shard int
	Err   error
}

// RawEvent is any gateway event, not yet decoded.
type RawEvent struct {
	Shard int
	Type  string
	Data  RawJSON
}

// GuildUser is a user in relation to a guild (leave, ban).
type GuildUser struct {
	GuildID Snowflake `json:"guild_id"`
	User    User      `json:"user"`
}

// GuildRole is a new or changed role.
type GuildRole struct {
	GuildID Snowflake `json:"guild_id"`
	Role    *Role     `json:"role"`
}

func (r *GuildRole) bind(c *Client) { r.Role.client, r.Role.GuildID = c, r.GuildID }

// GuildRoles are several changed roles at once.
type GuildRoles struct {
	GuildID Snowflake `json:"guild_id"`
	Roles   []*Role   `json:"roles"`
}

func (r *GuildRoles) bind(c *Client) {
	for _, x := range r.Roles {
		x.client, x.GuildID = c, r.GuildID
	}
}

// GuildRoleDelete is a deleted role.
type GuildRoleDelete struct {
	GuildID Snowflake `json:"guild_id"`
	RoleID  Snowflake `json:"role_id"`
}

// GuildEmojis is the new state of all emojis.
type GuildEmojis struct {
	GuildID Snowflake `json:"guild_id"`
	Emojis  []Emoji   `json:"emojis"`
}

// GuildStickers is the new state of all stickers.
type GuildStickers struct {
	GuildID  Snowflake `json:"guild_id"`
	Stickers []Sticker `json:"stickers"`
}

// GuildMembersChunk is the answer to RequestMembers.
type GuildMembersChunk struct {
	GuildID    Snowflake `json:"guild_id"`
	Members    []*Member `json:"members"`
	ChunkIndex int       `json:"chunk_index"`
	ChunkCount int       `json:"chunk_count"`
	Nonce      string    `json:"nonce"`
}

func (g *GuildMembersChunk) bind(c *Client) {
	for _, m := range g.Members {
		m.client, m.GuildID = c, g.GuildID
	}
}

// AuditLogEntry is a new audit log entry.
type AuditLogEntry struct {
	rest.GuildAuditLogEntryResponse
	GuildID Snowflake `json:"guild_id"`
	User    *User     `json:"-"` // who did it; only from FetchAuditLog, otherwise nil: use UserID
	Target  *User     `json:"-"` // who it happened to, if it was a person; same as above
}

// ChannelBulk are several changed channels at once.
type ChannelBulk struct {
	GuildID  Snowflake  `json:"guild_id"`
	Channels []*Channel `json:"channels"`
}

func (b *ChannelBulk) bind(c *Client) {
	for _, ch := range b.Channels {
		ch.client = c
		if ch.GuildID == "" {
			ch.GuildID = b.GuildID
		}
	}
}

// ChannelPins: the pinned messages changed.
type ChannelPins struct {
	GuildID          Snowflake  `json:"guild_id"`
	ChannelID        Snowflake  `json:"channel_id"`
	LastPinTimestamp *time.Time `json:"last_pin_timestamp"`
}

// ChannelRecipient: someone joined or left a group chat.
type ChannelRecipient struct {
	ChannelID Snowflake `json:"channel_id"`
	User      User      `json:"user"`
}

// ThreadMember is a member of a thread.
type ThreadMember struct {
	rest.ThreadMemberResponse
	GuildID  Snowflake       `json:"guild_id"`
	Presence *PresenceUpdate `json:"presence"`
}

// ThreadListSync lists the active threads the bot can see.
type ThreadListSync struct {
	GuildID Snowflake       `json:"guild_id"`
	Threads []*Channel      `json:"threads"`
	Members []*ThreadMember `json:"members"`
}

func (s *ThreadListSync) bind(c *Client) {
	for _, t := range s.Threads {
		t.client, t.GuildID = c, s.GuildID
	}
}

// ThreadMembersUpdate: someone joined or left a thread.
type ThreadMembersUpdate struct {
	ThreadID         Snowflake       `json:"id"`
	GuildID          Snowflake       `json:"guild_id"`
	MemberCount      int             `json:"member_count"`
	AddedMembers     []*ThreadMember `json:"added_members"`
	RemovedMemberIDs []Snowflake     `json:"removed_member_ids"`
}

// MessageDelete is the data of a deleted message.
type MessageDelete struct {
	ID        Snowflake `json:"id"`
	ChannelID Snowflake `json:"channel_id"`
	GuildID   Snowflake `json:"guild_id"`
	AuthorID  Snowflake `json:"author_id"`
	Content   string    `json:"content"`
	Member    *Member   `json:"member"`
}

// MessageBulkDelete are several deleted messages.
type MessageBulkDelete struct {
	ChannelID Snowflake   `json:"channel_id"`
	GuildID   Snowflake   `json:"guild_id"`
	IDs       []Snowflake `json:"ids"`
}

// Reaction: a reaction was added or removed. For the RemoveAll and
// RemoveEmoji events, UserID (and Emoji) stay empty.
type Reaction struct {
	UserID    Snowflake `json:"user_id"`
	ChannelID Snowflake `json:"channel_id"`
	MessageID Snowflake `json:"message_id"`
	GuildID   Snowflake `json:"guild_id"`
	Emoji     struct {
		ID       Snowflake `json:"id"` // empty for Unicode emojis
		Name     string    `json:"name"`
		Animated bool      `json:"animated"`
	} `json:"emoji"`
	Member *Member `json:"member"`
}

func (r *Reaction) bind(c *Client) {
	if r.Member != nil {
		r.Member.client, r.Member.GuildID = c, r.GuildID
	}
}

// PollVote: a vote was added or withdrawn.
type PollVote struct {
	UserID    Snowflake `json:"user_id"`
	ChannelID Snowflake `json:"channel_id"`
	MessageID Snowflake `json:"message_id"`
	GuildID   Snowflake `json:"guild_id"`
	AnswerID  int       `json:"answer_id"`
}

// PollOwnVotes are the votes of the own user account.
type PollOwnVotes struct {
	ChannelID Snowflake `json:"channel_id"`
	MessageID Snowflake `json:"message_id"`
	GuildID   Snowflake `json:"guild_id"`
	AnswerIDs []int     `json:"answer_ids"`
}

// MessageAck: a user account has read up to here.
type MessageAck struct {
	ChannelID    Snowflake `json:"channel_id"`
	MessageID    Snowflake `json:"message_id"`
	MentionCount int       `json:"mention_count"`
	Manual       bool      `json:"manual"`
	Version      string    `json:"version"`
}

// Typing: someone is typing.
type Typing struct {
	ChannelID Snowflake `json:"channel_id"`
	GuildID   Snowflake `json:"guild_id"`
	UserID    Snowflake `json:"user_id"`
	Timestamp int64     `json:"timestamp"`
	Member    *Member   `json:"member"`
}

func (t *Typing) bind(c *Client) {
	if t.Member != nil {
		t.Member.client, t.Member.GuildID = c, t.GuildID
	}
}

// WebhooksUpdate: the webhooks of a channel changed.
type WebhooksUpdate struct {
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
}

// Invite is a new invite.
type Invite struct {
	rest.InviteMetadataResponse
	GuildID Snowflake `json:"guild_id"`
	Channel *Channel  `json:"channel"`
}

func (i *Invite) bind(c *Client) {
	if i.Channel != nil {
		i.Channel.client, i.Channel.GuildID = c, i.GuildID
	}
}

// InviteDelete is a deleted invite.
type InviteDelete struct {
	Code      string    `json:"code"`
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
}

// PresenceUpdate is the online status of a user. The server only sends it to
// user accounts, not to bots.
type PresenceUpdate struct {
	GuildID      Snowflake     `json:"guild_id"`
	User         User          `json:"user"`
	Status       Status        `json:"status"`
	AFK          bool          `json:"afk"`
	Mobile       bool          `json:"mobile"`
	CustomStatus *CustomStatus `json:"custom_status"`
}

// CustomStatus is the status text of a user.
type CustomStatus struct {
	Text          string     `json:"text"`
	EmojiID       Snowflake  `json:"emoji_id"`
	EmojiName     string     `json:"emoji_name"`
	EmojiAnimated bool       `json:"emoji_animated"`
	ExpiresAt     *time.Time `json:"expires_at"`
}

// VoiceState tells which voice channel someone is in (empty ChannelID: none).
type VoiceState struct {
	GuildID      Snowflake  `json:"guild_id"`
	ChannelID    Snowflake  `json:"channel_id"`
	UserID       Snowflake  `json:"user_id"`
	ConnectionID string     `json:"connection_id"`
	SessionID    string     `json:"session_id"`
	Member       *Member    `json:"member"`
	Mute         bool       `json:"mute"`
	Deaf         bool       `json:"deaf"`
	SelfMute     bool       `json:"self_mute"`
	SelfDeaf     bool       `json:"self_deaf"`
	SelfVideo    bool       `json:"self_video"`
	SelfStream   bool       `json:"self_stream"`
	Mobile       bool       `json:"is_mobile"`
	E2EECapable  bool       `json:"e2ee_capable"`
	P2P          bool       `json:"p2p"`
	Viewing      []string   `json:"viewer_stream_keys"` // streams someone is currently watching
	Version      int        `json:"version"`
	Suppress     bool       `json:"suppress"` // on a stage: listener only
	RequestSpeak *time.Time `json:"request_to_speak_timestamp"`
}

func (v *VoiceState) bind(c *Client) {
	if v.Member != nil {
		v.Member.client, v.Member.GuildID = c, v.GuildID
	}
}

// VoiceServer holds the credentials for the voice server (LiveKit).
type VoiceServer struct {
	GuildID      Snowflake   `json:"guild_id"`
	ChannelID    Snowflake   `json:"channel_id"`
	ConnectionID string      `json:"connection_id"`
	Endpoint     string      `json:"endpoint"`
	Room         string      `json:"room"`
	Token        string      `json:"token"`
	Shard        RawJSON     `json:"shard"`       // large stages only
	E2EEKey      string      `json:"e2ee_key"`    // set if the channel is encrypted
	P2P          bool        `json:"p2p"`         // direct connection without a voice server
	ICEServers   []ICEServer `json:"ice_servers"` // only with P2P
}

// ICEServer helps two peers find each other directly (STUN or TURN).
type ICEServer struct {
	URLs       RawJSON `json:"urls"` // text or list, as in WebRTC
	Username   string  `json:"username"`
	Credential string  `json:"credential"`
}

// StageCounts are the participant counts of a stage.
type StageCounts struct {
	GuildID       Snowflake `json:"guild_id"`
	ChannelID     Snowflake `json:"channel_id"`
	ListenerCount int       `json:"listener_count"`
	SpeakerCount  int       `json:"speaker_count"`
	RequestCount  int       `json:"request_count"`
	VideoEnabled  bool      `json:"video_enabled"`
}

// Relationship is a friendship, request or block of a user account.
type Relationship = rest.RelationshipResponse

// ObjectID only holds the ID of a removed object.
type ObjectID struct {
	ID Snowflake `json:"id"`
}

// MessageID only holds the ID of a message.
type MessageID struct {
	MessageID Snowflake `json:"message_id"`
}

// UserNote is a private note about a user.
type UserNote struct {
	ID   Snowflake `json:"id"`
	Note string    `json:"note"`
}

// Account is the own account, with the data only its owner can see.
type Account = rest.UserPrivateResponse

// GatewayRateLimit: the gateway rejected a command because it was sent too often.
type GatewayRateLimit struct {
	Opcode     int     `json:"opcode"`
	RetryAfter float64 `json:"retry_after"` // seconds
	Meta       struct {
		GuildID Snowflake `json:"guild_id"`
		Nonce   string    `json:"nonce"`
	} `json:"meta"`
}
