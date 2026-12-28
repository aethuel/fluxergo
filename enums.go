package fluxer

// ThreadAutoArchiveDuration are the times after which a quiet thread closes, in minutes.
var ThreadAutoArchiveDuration = struct{ OneHour, OneDay, ThreeDays, OneWeek int }{60, 1440, 4320, 10080}

// SortOrderType says how a forum sorts its posts.
var SortOrderType = struct{ LatestActivity, CreationDate int }{0, 1}

// ForumLayoutType says how a forum shows its posts.
var ForumLayoutType = struct{ NotSet, ListView, GalleryView int }{0, 1, 2}

// ChannelFlags are the bits of Channel.Flags.
var ChannelFlags = struct{ Pinned, RequireTag, HideMediaDownloadOptions int }{1 << 1, 1 << 4, 1 << 15}

// GatewayIdentifyFlags say what a user account wants to get from the gateway, for WebSocketOptions.Flags. ChannelThreads and
// StageChannels are always on.
var GatewayIdentifyFlags = struct{ DebounceMessageReactions, ChannelThreads, GuildVisits, StageChannels, Favorites, StageVoiceStates int }{
	1 << 1, 1 << 2, 1 << 3, 1 << 4, 1 << 5, 1 << 6,
}

// ThreadMemberFlags are the bits of ThreadMember.Flags.
var ThreadMemberFlags = struct{ HasInteracted, AllMessages, OnlyMentions, NoMessages int }{1 << 0, 1 << 1, 1 << 2, 1 << 3}

// ReadStateFlags are the bits of MessageAck.Flags: what kind of channel it is about.
var ReadStateFlags = struct{ IsGuildChannel, IsThread int }{1 << 0, 1 << 1}

// ChannelNotificationFlags are the bits of the flags a user account has set for a forum in its notification settings.
var ChannelNotificationFlags = struct{ NewForumThreadsOff, NewForumThreadsOn int }{1 << 13, 1 << 14}

// DiscoveryCategory says under what a guild is listed for others to discover, for example in EditDiscoveryApplication.
var DiscoveryCategory = struct {
	Gaming, Music, Entertainment, Education, ScienceAndTechnology, ContentCreator, AnimeAndManga, MoviesAndTV, Other int
}{0, 1, 2, 3, 4, 5, 6, 7, 8}

// VoiceChannelEffectSendAnimationType says how an effect looks, see VoiceChannelEffect.
var VoiceChannelEffectSendAnimationType = struct{ Premium, Basic int }{0, 1}

// AllowedMentionsTypes are the kinds of mentions, for MessageMentionOptions.Parse.
var AllowedMentionsTypes = struct{ Everyone, Role, User string }{"everyone", "roles", "users"}

// PresenceStatus is whether somebody is online, see PresenceUpdateStatus.
type PresenceStatus string

// PresenceUpdateStatus are the possible values. Texts work as well: SetStatus(ctx, "idle").
var PresenceUpdateStatus = struct{ Online, Idle, DoNotDisturb, Invisible, Offline PresenceStatus }{"online", "idle", "dnd", "invisible", "offline"}

// Status is what a connection is doing at the moment.
var Status = struct{ Ready, Connecting, Reconnecting, Idle, Disconnected, WaitingForGuilds, Identifying, Resuming ConnectionStatus }{
	"ready", "connecting", "reconnecting", "idle", "disconnected", "waiting for guilds", "identifying", "resuming",
}

// ConnectionStatus is one of Status.
type ConnectionStatus string

// Intents are a combination of GatewayIntentBits.
type Intents uint32

// GatewayIntentBits are groups of events. With ClientOptions.Intents, the server only sends those, which saves a lot of
// traffic. Without it everything arrives. MessageContent has no effect, Fluxer always sends the text.
var GatewayIntentBits = struct {
	Guilds, GuildMembers, GuildModeration, GuildExpressions, GuildWebhooks, GuildInvites, GuildVoiceStates, GuildPresences, GuildMessages,
	GuildMessageReactions, GuildMessageTyping, DirectMessages, DirectMessageReactions, DirectMessageTyping, MessageContent,
	GuildMessagePolls, DirectMessagePolls Intents
}{
	Guilds: 1 << 0, GuildMembers: 1 << 1, GuildModeration: 1 << 2, GuildExpressions: 1 << 3, GuildWebhooks: 1 << 5, GuildInvites: 1 << 6,
	GuildVoiceStates: 1 << 7, GuildPresences: 1 << 8, GuildMessages: 1 << 9, GuildMessageReactions: 1 << 10, GuildMessageTyping: 1 << 11,
	DirectMessages: 1 << 12, DirectMessageReactions: 1 << 13, DirectMessageTyping: 1 << 14, MessageContent: 1 << 15,
	GuildMessagePolls: 1 << 24, DirectMessagePolls: 1 << 25,
}
