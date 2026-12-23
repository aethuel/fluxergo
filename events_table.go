package fluxer

import "github.com/aethuel/fluxergo/rest"

// Kept separate because decoding any event refers to it.
var (
	eventError      = internal[error]("error")
	eventUserUpdate = internal[*UserUpdate]("userUpdate")

	eventEmojiCreate   = internal[*GuildEmoji]("emojiCreate")
	eventEmojiUpdate   = internal[*GuildEmojiUpdate]("emojiUpdate")
	eventEmojiDelete   = internal[*GuildEmoji]("emojiDelete")
	eventStickerCreate = internal[*GuildSticker]("stickerCreate")
	eventStickerUpdate = internal[*GuildStickerUpdate]("stickerUpdate")
	eventStickerDelete = internal[*GuildSticker]("stickerDelete")
)

// Events are all events a client can listen to (as of Fluxer 2026.1218).
var Events = struct {
	// Connection

	Ready           Event[*Ready] // all shards connected, all guilds loaded; once per login
	ClientReady     Event[*Ready] // same moment, named as in discord.js
	ShardReady      Event[*ShardReady]
	ShardDisconnect Event[*ShardDisconnect]
	ShardResume     Event[*ShardReady]
	Error           Event[error]             // background errors, e.g. unreadable events
	Raw             Event[*RawEvent]         // every gateway event
	RateLimited     Event[*GatewayRateLimit] // a gateway command was sent too often

	// Guilds

	GuildCreate              Event[*Guild] // the bot joined a guild, not on startup
	GuildUpdate              Event[*Guild]
	GuildDelete              Event[*Guild]       // the bot is no longer in the guild
	GuildAvailable           Event[*Guild]       // back after an outage
	GuildUnavailable         Event[*Guild]       // temporarily unavailable
	GuildHealthUpdate        Event[*GuildHealth] // degraded
	GuildMemberAdd           Event[*Member]
	GuildMemberUpdate        Event[*Member]
	GuildMemberRemove        Event[*GuildUser]
	GuildMembersChunk        Event[*GuildMembersChunk]
	GuildBanAdd              Event[*GuildUser]
	GuildBanRemove           Event[*GuildUser]
	GuildRoleCreate          Event[*GuildRole]
	GuildRoleUpdate          Event[*GuildRole]
	GuildRoleUpdateBulk      Event[*GuildRoles]
	GuildRoleDelete          Event[*GuildRoleDelete]
	GuildEmojiCreate         Event[*GuildEmoji]
	GuildEmojiUpdate         Event[*GuildEmojiUpdate]
	GuildEmojiDelete         Event[*GuildEmoji]
	GuildEmojisUpdate        Event[*GuildEmojis] // the full list on every change
	GuildStickerCreate       Event[*GuildSticker]
	GuildStickerUpdate       Event[*GuildStickerUpdate]
	GuildStickerDelete       Event[*GuildSticker]
	GuildStickersUpdate      Event[*GuildStickers] // same here
	GuildAuditLogEntryCreate Event[*AuditLogEntry]

	// Channels and threads

	ChannelCreate          Event[*Channel]
	ChannelUpdate          Event[*Channel]
	ChannelUpdateBulk      Event[*ChannelBulk]
	ChannelDelete          Event[*Channel]
	ChannelPinsUpdate      Event[*ChannelPins]
	ChannelRecipientAdd    Event[*ChannelRecipient]
	ChannelRecipientRemove Event[*ChannelRecipient]
	ThreadCreate           Event[*Channel]
	ThreadUpdate           Event[*Channel]
	ThreadDelete           Event[*Channel]
	ThreadListSync         Event[*ThreadListSync]
	ThreadMemberUpdate     Event[*ThreadMember]
	ThreadMembersUpdate    Event[*ThreadMembersUpdate]
	WebhooksUpdate         Event[*WebhooksUpdate]
	InviteCreate           Event[*Invite]
	InviteDelete           Event[*InviteDelete]

	// Messages

	MessageCreate              Event[*Message]
	MessageUpdate              Event[*Message]
	MessageDelete              Event[*MessageDelete]
	MessageBulkDelete          Event[*MessageBulkDelete]
	MessageReactionAdd         Event[*Reaction]
	MessageReactionRemove      Event[*Reaction]
	MessageReactionRemoveAll   Event[*Reaction]
	MessageReactionRemoveEmoji Event[*Reaction]
	MessagePollVoteAdd         Event[*PollVote]
	MessagePollVoteRemove      Event[*PollVote]
	TypingStart                Event[*Typing]

	// Voice and stages

	VoiceStateUpdate        Event[*VoiceState]
	VoiceServerUpdate       Event[*VoiceServer]
	VoiceJoinQueued         Event[*VoiceJoinQueued]
	StageInstanceCreate     Event[*rest.StageInstanceResponse]
	StageInstanceUpdate     Event[*rest.StageInstanceResponse]
	StageInstanceDelete     Event[*rest.StageInstanceResponse]
	StageCountsUpdate       Event[*StageCounts]
	StageAudienceListUpdate Event[*StageAudienceList]
	StageVoiceStatesSync    Event[*VoiceStates]
	VoiceSignal             Event[*VoiceSignal]
	EntranceSoundPlay       Event[*EntranceSound]

	// Users

	UserUpdate     Event[*UserUpdate] // someone changed their name or avatar
	AccountUpdate  Event[*Account]    // the own account, with all settings
	PresenceUpdate Event[*PresenceUpdate]

	// On request: RequestGuildCounts, RequestChannelMemberCounts, RequestForumUnreads, Subscribe

	GuildCountsUpdate         Event[*GuildCounts]
	ChannelMemberCountsUpdate Event[*ChannelMemberCounts]
	ForumUnreads              Event[*ForumUnreads]
	GuildMemberListUpdate     Event[*GuildMemberList]
	ThreadMemberListUpdate    Event[*ThreadMemberList]
	GuildSync                 Event[*Guild] // full state of a guild

	// User accounts only

	MessageAck                Event[*MessageAck]
	CallCreate                Event[*Call]
	CallUpdate                Event[*Call]
	CallDelete                Event[*CallDelete]
	PassiveUpdates            Event[*PassiveUpdates]
	MessageReactionAddMany    Event[*ReactionAddMany]
	MessagePollVoteAddMany    Event[*PollVoteMany]
	MessagePollVoteRemoveMany Event[*PollVoteMany]
	MessagePollOwnVotesUpdate Event[*PollOwnVotes]
	ChannelPinsAck            Event[*ChannelPinsAck]
	RelationshipAdd           Event[*Relationship]
	RelationshipUpdate        Event[*Relationship]
	RelationshipRemove        Event[*ObjectID]
	RecentMentionDelete       Event[*MessageID]
	SavedMessageCreate        Event[*Message]
	SavedMessageDelete        Event[*MessageID]
	UserNoteUpdate            Event[*UserNote]
	UserSettingsUpdate        Event[*UserSettings]
	UserGuildSettingsUpdate   Event[*UserGuildSettings]
	UserPinnedDMsUpdate       Event[[]Snowflake]
	UserConnectionsUpdate     Event[*UserConnections]
	SessionsReplace           Event[[]Session]
	AuthSessionChange         Event[*AuthSessionChange]
	OperatorPassUpdate        Event[*OperatorPasses]
	WebAuthnCredentialsUpdate Event[[]WebAuthnCredential]
	FavoriteMemeCreate        Event[*FavoriteMeme]
	FavoriteMemeUpdate        Event[*FavoriteMeme]
	FavoriteMemeDelete        Event[*FavoriteMemeDelete]
	FavoriteItemCreate        Event[*FavoriteItem]
	FavoriteItemUpdate        Event[*FavoriteItem]
	FavoriteItemsUpdate       Event[*FavoriteItems]
	FavoriteItemDelete        Event[*FavoriteItemDelete]
	FavoritesStateUpdate      Event[*FavoritesState]
}{
	ShardReady:       internal[*ShardReady]("shardReady"),
	ShardDisconnect:  internal[*ShardDisconnect]("shardDisconnect"),
	ShardResume:      internal[*ShardReady]("shardResume"),
	Error:            eventError,
	Raw:              internal[*RawEvent]("raw"),
	GuildAvailable:   internal[*Guild]("guildAvailable"),
	GuildUnavailable: internal[*Guild]("guildUnavailable"),

	RateLimited:       define[*GatewayRateLimit]("RATE_LIMITED", 0, nil),
	GuildMemberAdd:    define("GUILD_MEMBER_ADD", CacheMembers, cacheMember),
	GuildMemberUpdate: define("GUILD_MEMBER_UPDATE", CacheMembers, cacheMember),
	GuildMemberRemove: define("GUILD_MEMBER_REMOVE", CacheMembers|CacheVoiceStates, func(c *Client, m *GuildUser) *GuildUser {
		c.cache.removeMember(m.GuildID, m.User.ID)
		return m
	}),
	GuildMembersChunk: define("GUILD_MEMBERS_CHUNK", CacheMembers, func(c *Client, m *GuildMembersChunk) *GuildMembersChunk {
		c.cache.putMembers(m.GuildID, m.Members...)
		return m
	}),
	GuildBanAdd:       define[*GuildUser]("GUILD_BAN_ADD", 0, nil),
	GuildHealthUpdate: define[*GuildHealth]("GUILD_HEALTH_UPDATE", 0, nil),
	GuildBanRemove:    define[*GuildUser]("GUILD_BAN_REMOVE", 0, nil),
	GuildRoleCreate:   define("GUILD_ROLE_CREATE", CacheRoles, cacheRole),
	GuildRoleUpdate:   define("GUILD_ROLE_UPDATE", CacheRoles, cacheRole),
	GuildRoleUpdateBulk: define("GUILD_ROLE_UPDATE_BULK", CacheRoles, func(c *Client, r *GuildRoles) *GuildRoles {
		c.cache.putRoles(r.GuildID, r.Roles...)
		return r
	}),
	GuildRoleDelete: define("GUILD_ROLE_DELETE", CacheRoles, func(c *Client, r *GuildRoleDelete) *GuildRoleDelete {
		c.cache.removeRole(r.GuildID, r.RoleID)
		return r
	}),
	GuildEmojiCreate:         eventEmojiCreate,
	GuildEmojiUpdate:         eventEmojiUpdate,
	GuildEmojiDelete:         eventEmojiDelete,
	GuildEmojisUpdate:        define("GUILD_EMOJIS_UPDATE", 0, emojisChanged),
	GuildStickerCreate:       eventStickerCreate,
	GuildStickerUpdate:       eventStickerUpdate,
	GuildStickerDelete:       eventStickerDelete,
	GuildStickersUpdate:      define("GUILD_STICKERS_UPDATE", 0, stickersChanged),
	GuildAuditLogEntryCreate: define[*AuditLogEntry]("GUILD_AUDIT_LOG_ENTRY_CREATE", 0, nil),

	ChannelCreate: define("CHANNEL_CREATE", CacheChannels, cacheChannel),
	ChannelUpdate: define("CHANNEL_UPDATE", CacheChannels, cacheChannel),
	ChannelUpdateBulk: define("CHANNEL_UPDATE_BULK", CacheChannels, func(c *Client, b *ChannelBulk) *ChannelBulk {
		c.cache.putChannels(b.Channels...)
		return b
	}),
	ChannelDelete:          define("CHANNEL_DELETE", CacheChannels, uncacheChannel),
	ChannelPinsUpdate:      define[*ChannelPins]("CHANNEL_PINS_UPDATE", 0, nil),
	ChannelRecipientAdd:    define[*ChannelRecipient]("CHANNEL_RECIPIENT_ADD", 0, nil),
	ChannelRecipientRemove: define[*ChannelRecipient]("CHANNEL_RECIPIENT_REMOVE", 0, nil),
	ThreadCreate:           define("THREAD_CREATE", CacheChannels, cacheChannel),
	ThreadUpdate:           define("THREAD_UPDATE", CacheChannels, cacheChannel),
	ThreadDelete:           define("THREAD_DELETE", CacheChannels, uncacheChannel),
	ThreadListSync: define("THREAD_LIST_SYNC", CacheChannels, func(c *Client, s *ThreadListSync) *ThreadListSync {
		c.cache.putChannels(s.Threads...)
		return s
	}),
	ThreadMemberUpdate:  define[*ThreadMember]("THREAD_MEMBER_UPDATE", 0, nil),
	ThreadMembersUpdate: define[*ThreadMembersUpdate]("THREAD_MEMBERS_UPDATE", 0, nil),
	WebhooksUpdate:      define[*WebhooksUpdate]("WEBHOOKS_UPDATE", 0, nil),
	InviteCreate:        define[*Invite]("INVITE_CREATE", 0, nil),
	InviteDelete:        define[*InviteDelete]("INVITE_DELETE", 0, nil),

	MessageCreate:              define[*Message]("MESSAGE_CREATE", 0, nil),
	MessageUpdate:              define[*Message]("MESSAGE_UPDATE", 0, nil),
	MessageDelete:              define[*MessageDelete]("MESSAGE_DELETE", 0, nil),
	MessageBulkDelete:          define[*MessageBulkDelete]("MESSAGE_DELETE_BULK", 0, nil),
	MessageReactionAdd:         define[*Reaction]("MESSAGE_REACTION_ADD", 0, nil),
	MessageReactionRemove:      define[*Reaction]("MESSAGE_REACTION_REMOVE", 0, nil),
	MessageReactionRemoveAll:   define[*Reaction]("MESSAGE_REACTION_REMOVE_ALL", 0, nil),
	MessageReactionRemoveEmoji: define[*Reaction]("MESSAGE_REACTION_REMOVE_EMOJI", 0, nil),
	MessagePollVoteAdd:         define[*PollVote]("MESSAGE_POLL_VOTE_ADD", 0, nil),
	MessagePollVoteRemove:      define[*PollVote]("MESSAGE_POLL_VOTE_REMOVE", 0, nil),
	TypingStart:                define[*Typing]("TYPING_START", 0, nil),

	VoiceStateUpdate: define("VOICE_STATE_UPDATE", CacheVoiceStates, func(c *Client, v *VoiceState) *VoiceState {
		c.cache.putVoiceState(v)
		return v
	}),
	VoiceServerUpdate:       define[*VoiceServer]("VOICE_SERVER_UPDATE", 0, nil),
	VoiceJoinQueued:         define[*VoiceJoinQueued]("VOICE_JOIN_QUEUED", 0, nil),
	StageInstanceCreate:     define[*rest.StageInstanceResponse]("STAGE_INSTANCE_CREATE", 0, nil),
	StageInstanceUpdate:     define[*rest.StageInstanceResponse]("STAGE_INSTANCE_UPDATE", 0, nil),
	StageInstanceDelete:     define[*rest.StageInstanceResponse]("STAGE_INSTANCE_DELETE", 0, nil),
	StageCountsUpdate:       define[*StageCounts]("STAGE_COUNTS_UPDATE", 0, nil),
	StageAudienceListUpdate: define[*StageAudienceList]("STAGE_AUDIENCE_LIST_UPDATE", 0, nil),
	StageVoiceStatesSync:    define[*VoiceStates]("STAGE_VOICE_STATES_SYNC", 0, nil),
	VoiceSignal:             define[*VoiceSignal]("VOICE_SIGNAL", 0, nil),
	EntranceSoundPlay:       define[*EntranceSound]("ENTRANCE_SOUND_PLAY", 0, nil),

	UserUpdate: eventUserUpdate,
	AccountUpdate: define("USER_UPDATE", 0, func(c *Client, a *Account) *Account {
		u := a.Partial()
		c.user.Store(&u)
		c.observeUser(u)
		return a
	}),
	PresenceUpdate: define[*PresenceUpdate]("PRESENCE_UPDATE", 0, nil),

	GuildCountsUpdate:         define[*GuildCounts]("GUILD_COUNTS_UPDATE", 0, nil),
	ChannelMemberCountsUpdate: define[*ChannelMemberCounts]("CHANNEL_MEMBER_COUNTS_UPDATE", 0, nil),
	ForumUnreads:              define[*ForumUnreads]("FORUM_UNREADS", 0, nil),
	GuildMemberListUpdate:     define[*GuildMemberList]("GUILD_MEMBER_LIST_UPDATE", 0, nil),
	ThreadMemberListUpdate:    define[*ThreadMemberList]("THREAD_MEMBER_LIST_UPDATE", 0, nil),

	MessageAck:                define[*MessageAck]("MESSAGE_ACK", 0, nil),
	CallCreate:                define[*Call]("CALL_CREATE", 0, nil),
	CallUpdate:                define[*Call]("CALL_UPDATE", 0, nil),
	CallDelete:                define[*CallDelete]("CALL_DELETE", 0, nil),
	PassiveUpdates:            define[*PassiveUpdates]("PASSIVE_UPDATES", 0, nil),
	MessageReactionAddMany:    define[*ReactionAddMany]("MESSAGE_REACTION_ADD_MANY", 0, nil),
	MessagePollVoteAddMany:    define[*PollVoteMany]("MESSAGE_POLL_VOTE_ADD_MANY", 0, nil),
	MessagePollVoteRemoveMany: define[*PollVoteMany]("MESSAGE_POLL_VOTE_REMOVE_MANY", 0, nil),
	MessagePollOwnVotesUpdate: define[*PollOwnVotes]("MESSAGE_POLL_OWN_VOTES_UPDATE", 0, nil),
	ChannelPinsAck:            define[*ChannelPinsAck]("CHANNEL_PINS_ACK", 0, nil),
	RelationshipAdd:           define[*Relationship]("RELATIONSHIP_ADD", 0, nil),
	RelationshipUpdate:        define[*Relationship]("RELATIONSHIP_UPDATE", 0, nil),
	RelationshipRemove:        define[*ObjectID]("RELATIONSHIP_REMOVE", 0, nil),
	RecentMentionDelete:       define[*MessageID]("RECENT_MENTION_DELETE", 0, nil),
	SavedMessageCreate:        define[*Message]("SAVED_MESSAGE_CREATE", 0, nil),
	SavedMessageDelete:        define[*MessageID]("SAVED_MESSAGE_DELETE", 0, nil),
	UserNoteUpdate:            define[*UserNote]("USER_NOTE_UPDATE", 0, nil),
	UserSettingsUpdate:        define[*UserSettings]("USER_SETTINGS_UPDATE", 0, nil),
	UserGuildSettingsUpdate:   define[*UserGuildSettings]("USER_GUILD_SETTINGS_UPDATE", 0, nil),
	UserPinnedDMsUpdate:       define[[]Snowflake]("USER_PINNED_DMS_UPDATE", 0, nil),
	UserConnectionsUpdate:     define[*UserConnections]("USER_CONNECTIONS_UPDATE", 0, nil),
	SessionsReplace:           define[[]Session]("SESSIONS_REPLACE", 0, nil),
	AuthSessionChange:         define[*AuthSessionChange]("AUTH_SESSION_CHANGE", 0, nil),
	OperatorPassUpdate:        define[*OperatorPasses]("OPERATOR_PASS_UPDATE", 0, nil),
	WebAuthnCredentialsUpdate: define[[]WebAuthnCredential]("WEBAUTHN_CREDENTIALS_UPDATE", 0, nil),
	FavoriteMemeCreate:        define[*FavoriteMeme]("FAVORITE_MEME_CREATE", 0, nil),
	FavoriteMemeUpdate:        define[*FavoriteMeme]("FAVORITE_MEME_UPDATE", 0, nil),
	FavoriteMemeDelete:        define[*FavoriteMemeDelete]("FAVORITE_MEME_DELETE", 0, nil),
	FavoriteItemCreate:        define[*FavoriteItem]("FAVORITE_ITEM_CREATE", 0, nil),
	FavoriteItemUpdate:        define[*FavoriteItem]("FAVORITE_ITEM_UPDATE", 0, nil),
	FavoriteItemsUpdate:       define[*FavoriteItems]("FAVORITE_ITEMS_UPDATE", 0, nil),
	FavoriteItemDelete:        define[*FavoriteItemDelete]("FAVORITE_ITEM_DELETE", 0, nil),
	FavoritesStateUpdate:      define[*FavoritesState]("FAVORITES_STATE_UPDATE", 0, nil),
}

func cacheMember(c *Client, m *Member) *Member {
	c.cache.putMembers(m.GuildID, m)
	return m
}

func cacheRole(c *Client, r *GuildRole) *GuildRole {
	c.cache.putRoles(r.GuildID, r.Role)
	return r
}

func cacheChannel(c *Client, ch *Channel) *Channel {
	c.cache.putChannels(ch)
	return ch
}

// THREAD_DELETE only carries IDs, the rest comes from the cache.
func uncacheChannel(c *Client, ch *Channel) *Channel {
	old, ok := c.cache.channel(ch.ID)
	c.cache.removeChannel(ch)
	if ok && ch.Name == "" {
		return old
	}
	return ch
}

func init() {
	Events.Ready = internal[*Ready]("ready")
	Events.ClientReady = Events.Ready
	Events.AccountUpdate.info.always = true // keeps Client.User up to date
	Events.GuildEmojisUpdate.info.also = (*Client).tracksEmojis
	Events.GuildStickersUpdate.info.also = (*Client).tracksStickers
	Events.GuildCreate = guildEvent("GUILD_CREATE", decodeGuildCreate)
	Events.GuildUpdate = guildEvent("GUILD_UPDATE", decodeGuildUpdate)
	Events.GuildDelete = guildEvent("GUILD_DELETE", decodeGuildDelete)
	Events.GuildSync = guildEvent("GUILD_SYNC", decodeGuildSync)
	if eventCount > maxEvents {
		panic("fluxer: increase maxEvents")
	}
}
