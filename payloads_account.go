package fluxer

import (
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Data of events that only user accounts receive or that must be requested
// through the gateway.

// --- Requested data ---

// GuildCounts is the answer to RequestGuildCounts.
type GuildCounts struct {
	Counts []struct {
		GuildID     Snowflake `json:"guild_id"`
		MemberCount int       `json:"member_count"`
		OnlineCount int       `json:"online_count"`
	} `json:"counts"`
}

// ChannelMemberCounts is the answer to RequestChannelMemberCounts.
type ChannelMemberCounts struct {
	GuildID Snowflake `json:"guild_id"`
	Nonce   string    `json:"nonce"`
	Counts  []struct {
		GuildID       Snowflake `json:"guild_id"`
		ChannelID     Snowflake `json:"channel_id"`
		MemberCount   int       `json:"member_count"`
		OnlineCount   int       `json:"online_count"`
		ListenerCount *int      `json:"listener_count"` // nil except for stages
	} `json:"counts"`
}

// ForumUnreads is the answer to RequestForumUnreads.
type ForumUnreads struct {
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
	Threads   []struct {
		ThreadID Snowflake `json:"thread_id"`
		Count    int       `json:"count"`
		Missing  bool      `json:"missing"`
	} `json:"threads"`
}

// GuildMemberList is a section of the sorted member list, see Subscribe.
type GuildMemberList struct {
	GuildID     Snowflake         `json:"guild_id"`
	ID          string            `json:"id"` // channels with the same permissions share a list
	ChannelID   Snowflake         `json:"channel_id"`
	MemberCount int               `json:"member_count"`
	OnlineCount int               `json:"online_count"`
	Groups      []MemberListGroup `json:"groups"`
	Ops         []MemberListOp    `json:"ops"`
	Version     *int              `json:"version"`
	Ranges      [][2]int          `json:"ranges"`
}

// MemberListGroup is a group in the list: a role ID, "online" or "offline".
type MemberListGroup struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

// MemberListOp replaces a range of the list.
type MemberListOp struct {
	Op    string           `json:"op"` // "SYNC"
	Range [2]int           `json:"range"`
	Items []MemberListItem `json:"items"`
}

// MemberListItem is either a heading (Group) or a member.
type MemberListItem struct {
	Group  *MemberListGroup `json:"group"`
	Member *ListedMember    `json:"member"`
}

// ListedMember is a member with their online status.
type ListedMember struct {
	Member
	Presence *PresenceUpdate `json:"presence"`
}

func (l *GuildMemberList) bind(c *Client) {
	for _, op := range l.Ops {
		for _, i := range op.Items {
			if i.Member != nil {
				i.Member.client, i.Member.GuildID = c, l.GuildID
			}
		}
	}
}

// ThreadMemberList are the members of a thread, see Subscribe.
type ThreadMemberList struct {
	GuildID  Snowflake `json:"guild_id"`
	ThreadID Snowflake `json:"thread_id"`
	Members  []struct {
		UserID        Snowflake       `json:"user_id"`
		JoinTimestamp time.Time       `json:"join_timestamp"`
		Flags         int             `json:"flags"`
		Member        *Member         `json:"member"`
		Presence      *PresenceUpdate `json:"presence"`
	} `json:"members"`
}

func (l *ThreadMemberList) bind(c *Client) {
	for _, m := range l.Members {
		if m.Member != nil {
			m.Member.client, m.Member.GuildID = c, l.GuildID
		}
	}
}

// --- Stages and calls ---

// VoiceJoinQueued: the server is busy, joining should be retried later.
type VoiceJoinQueued struct {
	GuildID      Snowflake `json:"guild_id"`
	ChannelID    Snowflake `json:"channel_id"`
	ConnectionID string    `json:"connection_id"`
	RetryAfterMS int       `json:"retry_after_ms"`
}

// StageAudienceList is a section of a stage's listener list, see Subscribe.
type StageAudienceList struct {
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
	Count     int       `json:"count"`
	Ops       []struct {
		Op    string          `json:"op"` // "SYNC"
		Range [2]int          `json:"range"`
		Items []StageListener `json:"items"`
	} `json:"ops"`
}

// StageListener is a listener on a stage.
type StageListener struct {
	UserID       Snowflake  `json:"user_id"`
	ConnectionID string     `json:"connection_id"`
	User         User       `json:"user"`
	Nick         string     `json:"nick"`
	Avatar       string     `json:"avatar"`
	Moderator    bool       `json:"moderator"`
	Suppress     bool       `json:"suppress"`
	RequestSpeak *time.Time `json:"request_to_speak_timestamp"`
}

// VoiceStates are all voice states of a channel at once.
type VoiceStates struct {
	GuildID     Snowflake     `json:"guild_id"`
	ChannelID   Snowflake     `json:"channel_id"`
	VoiceStates []*VoiceState `json:"voice_states"`
}

// EntranceSound: someone played a sound when joining a voice channel.
type EntranceSound struct {
	UserID      Snowflake `json:"user_id"`
	ChannelID   Snowflake `json:"channel_id"`
	GuildID     Snowflake `json:"guild_id"`
	SoundID     Snowflake `json:"sound_id"`
	Hash        string    `json:"hash"`
	URL         string    `json:"url"`
	DurationMS  int       `json:"duration_ms"`
	ContentType string    `json:"content_type"`
}

// Call is a call in a direct message.
type Call struct {
	ChannelID   Snowflake     `json:"channel_id"`
	MessageID   Snowflake     `json:"message_id"`
	Region      string        `json:"region"`
	Ringing     []Snowflake   `json:"ringing"` // for whom it is still ringing
	Recipients  []Snowflake   `json:"recipients"`
	VoiceStates []*VoiceState `json:"voice_states"`
	CreatedAt   int64         `json:"created_at"`
}

// CallDelete: the call has ended.
type CallDelete struct {
	ChannelID   Snowflake `json:"channel_id"`
	Unavailable bool      `json:"unavailable"`
}

// VoiceSignal is a message for setting up a direct connection between two peers.
type VoiceSignal struct {
	GuildID      Snowflake `json:"guild_id"`
	ChannelID    Snowflake `json:"channel_id"`
	ConnectionID string    `json:"connection_id"`
	UserID       Snowflake `json:"user_id"`
	From         string    `json:"from"`
	Data         RawJSON   `json:"data"` // SDP or ICE, defined by WebRTC
}

// --- Bundled events ---

// PassiveUpdates sums up what happened in a guild the account is not currently
// looking at.
type PassiveUpdates struct {
	GuildID     Snowflake               `json:"guild_id"`
	Channels    map[Snowflake]Snowflake `json:"channels"` // channel → latest message
	VoiceStates []*VoiceState           `json:"voice_states"`
	StageCounts []StageCounts           `json:"stage_counts"`
}

// GuildHealth: a guild is degraded or back to normal.
type GuildHealth struct {
	GuildID  Snowflake `json:"guild_id"`
	Degraded bool      `json:"degraded"`
}

// ReactionAddMany are several new reactions to a message. The server only bundles
// them for connections that ask for it; fluxergo does not.
type ReactionAddMany struct {
	ChannelID Snowflake `json:"channel_id"`
	MessageID Snowflake `json:"message_id"`
	GuildID   Snowflake `json:"guild_id"`
	Reactions []struct {
		UserID Snowflake `json:"user_id"`
		Emoji  struct {
			ID       Snowflake `json:"id"`
			Name     string    `json:"name"`
			Animated bool      `json:"animated"`
		} `json:"emoji"`
		Member *Member `json:"member"`
	} `json:"reactions"`
}

// PollVoteMany are several votes at once, see ReactionAddMany.
type PollVoteMany struct {
	ChannelID Snowflake `json:"channel_id"`
	MessageID Snowflake `json:"message_id"`
	GuildID   Snowflake `json:"guild_id"`
	Votes     []struct {
		UserID   Snowflake `json:"user_id"`
		AnswerID int       `json:"answer_id"`
	} `json:"votes"`
}

// --- Account ---

// Settings and content of a user account.
type (
	// UserSettings are the settings of the account.
	UserSettings = rest.UserSettingsResponse
	// UserGuildSettings are the account's notification settings for a guild.
	UserGuildSettings = rest.UserGuildSettingsResponse
	// WebAuthnCredential is a passkey of the account.
	WebAuthnCredential = rest.WebAuthnCredentialResponse
	// FavoriteMeme is a saved image or GIF.
	FavoriteMeme = rest.FavoriteMemeResponse
	// OperatorPasses are the operator passes of the account.
	OperatorPasses = rest.OperatorPassPassesResponse
)

// UserConnections are the linked accounts on other services.
type UserConnections struct {
	Connections []rest.ConnectionResponse `json:"connections"`
}

// Session is an open connection of the account ("all" sums up all of them).
type Session struct {
	SessionID string `json:"session_id"`
	Status    Status `json:"status"`
	AFK       bool   `json:"afk"`
	Mobile    bool   `json:"mobile"`
}

// AuthSessionChange: the login was renewed, for example after a password change.
type AuthSessionChange struct {
	OldHash string `json:"old_auth_session_id_hash"`
	NewHash string `json:"new_auth_session_id_hash"`
}

// FavoriteMemeDelete is a removed saved image.
type FavoriteMemeDelete struct {
	MemeID Snowflake `json:"meme_id"`
}

// FavoriteItem is a new or changed bookmark. For saved messages, Item has
// different fields than for files, see Item.Kind.
type FavoriteItem struct {
	Item    rest.AnyFavoriteItemResponse `json:"item"`
	Version string                       `json:"version"`
	Nonce   string                       `json:"nonce"`
}

// FavoriteItems are several changed bookmarks.
type FavoriteItems struct {
	Items   []rest.FavoriteItemResponse `json:"items"`
	Version string                      `json:"version"`
}

// FavoriteItemDelete are removed bookmarks. With Resync the server states no
// IDs; reload the list in that case.
type FavoriteItemDelete struct {
	Kind       string      `json:"kind"`
	ItemIDs    []Snowflake `json:"item_ids"`
	MessageIDs []Snowflake `json:"message_ids"`
	Version    string      `json:"version"`
	Resync     bool        `json:"resync"`
}

// FavoritesState is the state of the bookmarks.
type FavoritesState struct {
	rest.FavoritesStateResponse
	Resync bool `json:"resync"`
}

// ChannelPinsAck: the pinned messages of a channel have been seen.
type ChannelPinsAck struct {
	ChannelID Snowflake `json:"channel_id"`
	Timestamp time.Time `json:"timestamp"`
}
