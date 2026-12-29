package fluxer

import "time"

// Kept separate because decoding any event refers to them.
var (
	eventError      = internal[func(err error)]("error")
	eventDebug      = internal[func(text string)]("debug")
	eventWarn       = internal[func(text string)]("warn")
	eventUserUpdate = internal[func(old, now *User)]("userUpdate")

	eventMemberAvailable = internal[func(member *GuildMember)]("guildMemberAvailable")

	eventEmojiCreate   = internal[func(emoji *GuildEmoji)]("emojiCreate")
	eventEmojiUpdate   = internal[func(old, now *GuildEmoji)]("emojiUpdate")
	eventEmojiDelete   = internal[func(emoji *GuildEmoji)]("emojiDelete")
	eventStickerCreate = internal[func(sticker *Sticker)]("stickerCreate")
	eventStickerUpdate = internal[func(old, now *Sticker)]("stickerUpdate")
	eventStickerDelete = internal[func(sticker *Sticker)]("stickerDelete")

	eventRoleUpdate    = changes("GUILD_ROLE_UPDATE", setOf(kindRoles), roleIn, roleBefore, keepRole)
	eventChannelUpdate = changes("CHANNEL_UPDATE", setOf(kindChannels), asIs[*Channel], channelBefore, keepChannel)
)

// Events are all events a client can listen to (as of Fluxer 2026.1226). The handlers get the same values as in discord.js.
var Events = struct {
	// Connection

	ClientReady Event[func(client *Client)] // connected and all guilds loaded, once per login
	Invalidated Event[func()]               // the token does not work any more
	Error       Event[func(err error)]      // errors in the background, e.g. an unreadable event
	Warn        Event[func(text string)]    // something does not work right now, e.g. the instance cannot be reached at the start
	Debug       Event[func(text string)]
	CacheSweep  Event[func(text string)] // see Sweepers

	// Guilds

	GuildCreate                 Event[func(guild *Guild)] // the bot joined a guild, not on startup
	GuildUpdate                 Event[func(old, now *Guild)]
	GuildDelete                 Event[func(guild *Guild)] // the bot is no longer in the guild
	GuildAvailable              Event[func(guild *Guild)] // back after an outage
	GuildUnavailable            Event[func(guild *Guild)] // an outage
	GuildMemberAdd              Event[func(member *GuildMember)]
	GuildMemberUpdate           Event[func(old, now *GuildMember)] // nickname, roles and so on. A new name of the account is UserUpdate
	GuildMemberAvailable        Event[func(member *GuildMember)]   // a member the client did not know, because something about them has changed
	GuildMemberRemove           Event[func(member *GuildMember)]
	GuildMembersChunk           Event[func(members Collection[*GuildMember], guild *Guild, chunk *GuildMembersChunk)] // see Members.FetchAll
	GuildBanAdd                 Event[func(ban *GuildBan)]
	GuildBanRemove              Event[func(ban *GuildBan)]
	GuildRoleCreate             Event[func(role *Role)]
	GuildRoleUpdate             Event[func(old, now *Role)]
	GuildRoleDelete             Event[func(role *Role)]
	GuildEmojiCreate            Event[func(emoji *GuildEmoji)]
	GuildEmojiUpdate            Event[func(old, now *GuildEmoji)]
	GuildEmojiDelete            Event[func(emoji *GuildEmoji)]
	GuildStickerCreate          Event[func(sticker *Sticker)]
	GuildStickerUpdate          Event[func(old, now *Sticker)]
	GuildStickerDelete          Event[func(sticker *Sticker)]
	GuildSoundboardSoundCreate  Event[func(sound *SoundboardSound)]
	GuildSoundboardSoundUpdate  Event[func(old, now *SoundboardSound)]
	GuildSoundboardSoundDelete  Event[func(sound *SoundboardSound)]
	GuildSoundboardSoundsUpdate Event[func(sounds Collection[*SoundboardSound], guild *Guild)] // several at once, because more or fewer are available
	SoundboardSounds            Event[func(sounds Collection[*SoundboardSound], guild *Guild)] // the answer to Guilds.FetchSoundboardSounds
	GuildAuditLogEntryCreate    Event[func(entry *GuildAuditLogsEntry, guild *Guild)]
	InviteCreate                Event[func(invite *Invite)]
	InviteDelete                Event[func(invite *Invite)]

	// Channels and threads

	ChannelCreate       Event[func(channel *Channel)]
	ChannelUpdate       Event[func(old, now *Channel)]
	ChannelDelete       Event[func(channel *Channel)]
	ChannelPinsUpdate   Event[func(channel *Channel, at time.Time)] // the time is zero if nothing is pinned any more
	WebhooksUpdate      Event[func(channel *Channel)]
	ThreadCreate        Event[func(thread *Channel, newlyCreated bool)] // also when the bot is added to a private thread
	ThreadUpdate        Event[func(old, now *Channel)]
	ThreadDelete        Event[func(thread *Channel)]
	ThreadListSync      Event[func(threads Collection[*Channel], guild *Guild)] // all open threads of some channels, for example because the bot can see them now
	ThreadMemberUpdate  Event[func(old, now *ThreadMember)]                     // the bot itself in a thread
	ThreadMembersUpdate Event[func(added, removed Collection[*ThreadMember], thread *Channel)]

	// Messages

	MessageCreate              Event[func(message *Message)]
	MessageUpdate              Event[func(old, now *Message)]
	MessageDelete              Event[func(message *Message)]
	MessageBulkDelete          Event[func(messages Collection[*Message], channel *Channel)]
	MessageReactionAdd         Event[func(reaction *MessageReaction, user *User)]
	MessageReactionRemove      Event[func(reaction *MessageReaction, user *User)]
	MessageReactionRemoveAll   Event[func(message *Message, reactions Collection[*MessageReaction])]
	MessageReactionRemoveEmoji Event[func(reaction *MessageReaction)]
	// While the results of a poll are secret, the answer has the ID 0 and userID is empty.
	MessagePollVoteAdd    Event[func(answer *PollAnswer, userID Snowflake)]
	MessagePollVoteRemove Event[func(answer *PollAnswer, userID Snowflake)]
	TypingStart           Event[func(typing *Typing)]

	// Voice and stages

	VoiceStateUpdate       Event[func(old, now *VoiceState)]
	VoiceServerUpdate      Event[func(server *VoiceServer)]
	VoiceChannelEffectSend Event[func(effect *VoiceChannelEffect)] // somebody plays a sound in the channel the bot is in
	StageInstanceCreate    Event[func(stage *StageInstance)]
	StageInstanceUpdate    Event[func(old, now *StageInstance)]
	StageInstanceDelete    Event[func(stage *StageInstance)]

	// Users

	UserUpdate     Event[func(old, now *User)] // somebody changed their name or avatar
	PresenceUpdate Event[func(old, now *Presence)]

	// What only Fluxer has.

	GatewayRateLimited      Event[func(limit *GatewayRateLimit)] // a gateway command was sent too often
	GuildHealthUpdate       Event[func(health *GuildHealth)]
	GuildRoleUpdateBulk     Event[func(old, now []*Role)]        // several at once, after GuildRoleUpdate for each of them
	ChannelUpdateBulk       Event[func(old, now []*Channel)]     // same here
	GuildEmojisUpdate       Event[func(emojis *GuildEmojis)]     // the full list on every change
	GuildStickersUpdate     Event[func(stickers *GuildStickers)] // same here
	VoiceJoinQueued         Event[func(queued *VoiceJoinQueued)]
	VoiceSignal             Event[func(signal *VoiceSignal)]
	EntranceSoundPlay       Event[func(sound *EntranceSound)]
	StageCountsUpdate       Event[func(counts *StageCounts)]
	StageAudienceListUpdate Event[func(list *StageAudienceList)]
	StageVoiceStatesSync    Event[func(states *VoiceStates)]

	// On request: RequestGuildCounts, RequestChannelMemberCounts, RequestForumUnreads, Subscribe

	GuildCountsUpdate         Event[func(counts *GuildCounts)]
	ChannelMemberCountsUpdate Event[func(counts *ChannelMemberCounts)]
	ForumUnreads              Event[func(unreads *ForumUnreads)]
	GuildMemberListUpdate     Event[func(list *GuildMemberList)]
	ThreadMemberListUpdate    Event[func(list *ThreadMemberList)]
	GuildSync                 Event[func(guild *Guild)] // full state of a guild

	// Mostly for user accounts. Bots with friends get the three about relationships, too.

	AccountReady              Event[func(state *AccountState)] // what an app needs at the start, before ClientReady and after every new session
	AccountUpdate             Event[func(account *Account)]
	ChannelRecipientAdd       Event[func(channel *Channel, user *User)]
	ChannelRecipientRemove    Event[func(channel *Channel, user *User)]
	MessageAck                Event[func(ack *MessageAck)]
	CallCreate                Event[func(call *Call)]
	CallUpdate                Event[func(call *Call)]
	CallDelete                Event[func(call *CallDelete)]
	PassiveUpdates            Event[func(updates *PassiveUpdates)]
	StreamCreate              Event[func(stream *Stream)] // this and the next three: sharing a screen on Fluxer's new voice server
	StreamUpdate              Event[func(stream *Stream)]
	StreamDelete              Event[func(stream *StreamDelete)]
	StreamServerUpdate        Event[func(server *StreamServer)]
	MessageReactionAddMany    Event[func(reactions *ReactionAddMany)]
	MessagePollVoteAddMany    Event[func(votes *PollVoteMany)]
	MessagePollVoteRemoveMany Event[func(votes *PollVoteMany)]
	MessagePollOwnVotesUpdate Event[func(votes *PollOwnVotes)]
	ChannelPinsAck            Event[func(ack *ChannelPinsAck)]
	RelationshipAdd           Event[func(friend *Friend)]
	RelationshipUpdate        Event[func(friend *Friend)]
	RelationshipRemove        Event[func(friend *ObjectID)]
	RecentMentionDelete       Event[func(message *MessageID)]
	SavedMessageCreate        Event[func(message *Message)]
	SavedMessageDelete        Event[func(message *MessageID)]
	UserNoteUpdate            Event[func(note *UserNote)]
	UserSettingsUpdate        Event[func(settings *UserSettings)]
	UserGuildSettingsUpdate   Event[func(settings *UserGuildSettings)]
	UserPinnedDMsUpdate       Event[func(channelIDs []Snowflake)]
	UserConnectionsUpdate     Event[func(connections *UserConnections)]
	SessionsReplace           Event[func(sessions []Session)]
	AuthSessionChange         Event[func(change *AuthSessionChange)] // a new password replaced the login. Fluxer closes its connections before, so do not count on this
	OperatorPassUpdate        Event[func(passes *OperatorPasses)]
	WebAuthnCredentialsUpdate Event[func(passkeys []WebAuthnCredential)]
	FavoriteMemeCreate        Event[func(meme *FavoriteMeme)]
	FavoriteMemeUpdate        Event[func(meme *FavoriteMeme)]
	FavoriteMemeDelete        Event[func(meme *FavoriteMemeDelete)]
	FavoriteItemCreate        Event[func(item *FavoriteItem)]
	FavoriteItemUpdate        Event[func(item *FavoriteItem)]
	FavoriteItemsUpdate       Event[func(items *FavoriteItems)]
	FavoriteItemDelete        Event[func(items *FavoriteItemDelete)]
	FavoritesStateUpdate      Event[func(state *FavoritesState)]
}{
	ClientReady: internal[func(*Client)]("clientReady"),
	Invalidated: internal[func()]("invalidated"),
	Error:       eventError,
	Warn:        eventWarn,
	Debug:       eventDebug,
	CacheSweep:  internal[func(string)]("cacheSweep"),

	GuildUpdate: changes("GUILD_UPDATE", setOf(kindGuilds), func(_ *Client, p guildPayload) *Guild {
		p.guild.loaded = nil // an update only brings the settings
		return p.guild
	}, func(c *Client, g *Guild) *Guild {
		old := c.cache.guild(g.ID)
		g.keepNumbers(old)
		return old
	}, func(c *Client, g *Guild) { c.cache.updateGuild(g) }),
	GuildDelete:      gives("GUILD_DELETE", wholeGuild, guildGone, func(c *Client, g *Guild) { c.cache.removeGuild(g.ID) }),
	GuildUnavailable: gives("guildUnavailable", setOf(kindGuilds), guildGone, func(c *Client, g *Guild) { c.cache.change(g.ID, func(g *Guild) { g.unavailable = true }) }),
	GuildMemberAdd: plain("GUILD_MEMBER_ADD", setOf(kindMembers, kindGuilds, kindUsers), func(c *Client, m *GuildMember) {
		c.cache.count(m.GuildID, +1)
		c.cache.putMembers(m.GuildID, m)
	}),
	GuildMemberUpdate: changed("GUILD_MEMBER_UPDATE", setOf(kindMembers, kindUsers),
		func(c *Client, m *GuildMember) *GuildMember { return c.cache.member(m.GuildID, m.ID) },
		func(c *Client, m *GuildMember) {
			known := c.cache.member(m.GuildID, m.ID) != nil
			if c.cache.putMembers(m.GuildID, m); !known {
				c.emit(eventMemberAvailable, one(m))
			}
		}, (*GuildMember).sameAs),
	GuildMemberAvailable: eventMemberAvailable,
	// It only carries the user, the rest comes from the cache.
	GuildMemberRemove: gives("GUILD_MEMBER_REMOVE", setOf(kindMembers, kindVoiceStates, kindPresences, kindGuilds, kindUsers), func(c *Client, m *GuildMember) *GuildMember {
		if old := c.cache.member(m.GuildID, m.ID); old != nil {
			return old
		}
		return m
	}, func(c *Client, m *GuildMember) {
		c.cache.count(m.GuildID, -1)
		c.cache.removeMember(m.GuildID, m.ID)
	}),
	GuildMembersChunk: define("GUILD_MEMBERS_CHUNK", 0, func(c *Client, d *membersData) func(func(Collection[*GuildMember], *Guild, *GuildMembersChunk)) {
		c.cache.putMembers(d.GuildID, d.Members...)
		c.cache.putPresences(d.GuildID, d.Presences...)
		return chunkOf(c, d)
	}, chunkOf),
	GuildBanAdd:     plain("GUILD_BAN_ADD", setOf(kindBans, kindUsers), func(c *Client, b *GuildBan) { c.cache.putBans(b.GuildID, b) }),
	GuildBanRemove:  gives("GUILD_BAN_REMOVE", setOf(kindBans, kindUsers), banGone, func(c *Client, b *GuildBan) { c.cache.removeBan(b.GuildID, b.key()) }),
	GuildRoleCreate: gives("GUILD_ROLE_CREATE", setOf(kindRoles), roleIn, keepRole),
	GuildRoleUpdate: eventRoleUpdate,
	GuildRoleDelete: gives("GUILD_ROLE_DELETE", setOf(kindRoles), func(c *Client, d *roleGone) *Role { return c.role(d.GuildID, d.RoleID) },
		func(c *Client, r *Role) { c.cache.removeRole(r.GuildID, r.ID) }),
	GuildEmojiCreate:   eventEmojiCreate,
	GuildEmojiUpdate:   eventEmojiUpdate,
	GuildEmojiDelete:   eventEmojiDelete,
	GuildStickerCreate: eventStickerCreate,
	GuildStickerUpdate: eventStickerUpdate,
	GuildStickerDelete: eventStickerDelete,
	GuildSoundboardSoundCreate: plain("GUILD_SOUNDBOARD_SOUND_CREATE", setOf(kindSounds, kindGuilds), func(c *Client, s *SoundboardSound) {
		c.hasSoundboard(s.GuildID)
		keepSound(c, s)
	}),
	GuildSoundboardSoundUpdate: changes("GUILD_SOUNDBOARD_SOUND_UPDATE", setOf(kindSounds), asIs[*SoundboardSound],
		func(c *Client, s *SoundboardSound) *SoundboardSound { return c.cache.sound(s.GuildID, s.SoundID) }, keepSound),
	GuildSoundboardSoundDelete: gives("GUILD_SOUNDBOARD_SOUND_DELETE", setOf(kindSounds), func(c *Client, s *SoundboardSound) *SoundboardSound {
		if old := c.cache.sound(s.GuildID, s.SoundID); old != nil {
			return old
		}
		s.partial = true
		return s
	}, func(c *Client, s *SoundboardSound) { c.cache.removeSound(s.GuildID, s.SoundID) }),
	GuildSoundboardSoundsUpdate: define("GUILD_SOUNDBOARD_SOUNDS_UPDATE", setOf(kindSounds, kindGuilds), func(c *Client, d *soundsData) func(func(Collection[*SoundboardSound], *Guild)) {
		c.hasSoundboard(d.GuildID)
		c.cache.putSounds(d.GuildID, d.Sounds...)
		return soundsOf(c, d)
	}, soundsOf),
	SoundboardSounds: define("SOUNDBOARD_SOUNDS", setOf(kindSounds), func(c *Client, d *soundsData) func(func(Collection[*SoundboardSound], *Guild)) {
		c.cache.setSounds(d.GuildID, d.Sounds)
		return soundsOf(c, d)
	}, soundsOf),
	GuildAuditLogEntryCreate: define("GUILD_AUDIT_LOG_ENTRY_CREATE", 0, auditEntry, auditEntry),
	InviteCreate:             plain("INVITE_CREATE", setOf(kindInvites, kindUsers), func(c *Client, i *Invite) { c.cache.putInvites(i.GuildID, i) }),
	InviteDelete: gives("INVITE_DELETE", setOf(kindInvites), func(c *Client, i *Invite) *Invite {
		if old := c.cache.invite(i.GuildID, i.Code); old != nil {
			return old
		}
		return i
	}, func(c *Client, i *Invite) { c.cache.removeInvite(i.GuildID, i.Code) }),

	ChannelCreate: plain("CHANNEL_CREATE", setOf(kindChannels, kindUsers), keepChannel),
	ChannelUpdate: eventChannelUpdate,
	ChannelDelete: gives("CHANNEL_DELETE", setOf(kindChannels, kindMessages), channelGone, dropChannel),
	ChannelPinsUpdate: define("CHANNEL_PINS_UPDATE", setOf(kindChannels), func(c *Client, d *pinsData) func(func(*Channel, time.Time)) {
		if ch := c.cache.changeChannel(d.ChannelID, func(ch *Channel) { ch.LastPinAt = d.LastPin }); ch != nil {
			return two(ch, d.LastPin)
		}
		return two(d.channel(c), d.LastPin)
	}, func(c *Client, d *pinsData) func(func(*Channel, time.Time)) { return two(d.channel(c), d.LastPin) }),
	WebhooksUpdate: gives("WEBHOOKS_UPDATE", 0, func(c *Client, p *place) *Channel { return p.channel(c) }, nil),
	ThreadCreate: define("THREAD_CREATE", setOf(kindThreads), func(c *Client, t *Channel) func(func(*Channel, bool)) {
		call := newThread(c, t)
		c.cache.putChannels(t)
		return call
	}, newThread),
	ThreadUpdate: changes("THREAD_UPDATE", setOf(kindThreads), asIs[*Channel], channelBefore, keepChannel),
	ThreadDelete: gives("THREAD_DELETE", setOf(kindThreads, kindMessages), channelGone, dropChannel),
	ThreadListSync: define("THREAD_LIST_SYNC", setOf(kindThreads), func(c *Client, d *threadsData) func(func(Collection[*Channel], *Guild)) {
		c.cache.syncThreads(d)
		return two(Collection[*Channel](d.Threads), c.guild(d.GuildID))
	}, func(c *Client, d *threadsData) func(func(Collection[*Channel], *Guild)) {
		return two(Collection[*Channel](d.Threads), c.guild(d.GuildID))
	}),
	ThreadMemberUpdate: changes("THREAD_MEMBER_UPDATE", setOf(kindThreadMembers, kindThreads), func(c *Client, m *ThreadMember) *ThreadMember { return m.in(m.Thread()) },
		func(_ *Client, m *ThreadMember) *ThreadMember { return m.Thread().Members.Cache.Get(m.ID) },
		func(c *Client, m *ThreadMember) {
			c.cache.putThreadMembers(m.GuildID, m.ThreadID, m)
			if m.ID == c.cache.myID() {
				c.cache.changeChannel(m.ThreadID, func(t *Channel) { t.OwnMember = m })
			}
		}),
	ThreadMembersUpdate: define("THREAD_MEMBERS_UPDATE", setOf(kindThreadMembers, kindThreads), func(c *Client, d *threadMembersData) func(func(added, removed Collection[*ThreadMember], thread *Channel)) {
		added, removed := d.added(c), d.removed(c)
		return three(added, removed, c.cache.followThread(d, added))
	}, func(c *Client, d *threadMembersData) func(func(added, removed Collection[*ThreadMember], thread *Channel)) {
		return three(d.added(c), d.removed(c), c.channel(d.ID, d.GuildID))
	}),

	MessageCreate: plain("MESSAGE_CREATE", setOf(kindMessages, kindUsers), func(c *Client, m *Message) {
		if m.GuildID == "" { // bots learn about direct messages in no other way
			if ch := m.Channel(); !ch.partial {
				c.cache.addChannel(ch)
			}
		}
		c.cache.messages.add(m)
	}),
	MessageUpdate: changes("MESSAGE_UPDATE", setOf(kindMessages, kindUsers), asIs[*Message],
		func(c *Client, m *Message) *Message { return c.cache.messages.get(m.ChannelID, m.ID) },
		func(c *Client, m *Message) { c.cache.messages.replace(m) }),
	MessageDelete: gives("MESSAGE_DELETE", setOf(kindMessages), func(c *Client, d *messageGone) *Message { return d.message(c) },
		func(c *Client, m *Message) { c.cache.messages.remove(m.ChannelID, m.ID) }),
	MessageBulkDelete: define("MESSAGE_DELETE_BULK", setOf(kindMessages), func(c *Client, d *messagesGone) func(func(Collection[*Message], *Channel)) {
		list := d.messages(c)
		c.cache.messages.remove(d.ChannelID, d.IDs...)
		return two(list, d.channel(c))
	}, func(c *Client, d *messagesGone) func(func(Collection[*Message], *Channel)) {
		return two(d.messages(c), d.channel(c))
	}),
	MessageReactionAdd: define("MESSAGE_REACTION_ADD", setOf(kindMessages, kindReactions, kindUsers), func(c *Client, d *reactionData) func(func(*MessageReaction, *User)) {
		u := d.user(c)
		return two(c.reacted(d, u, true), u)
	}, func(c *Client, d *reactionData) func(func(*MessageReaction, *User)) {
		return two(d.reaction(c, +1), d.user(c))
	}),
	MessageReactionRemove: define("MESSAGE_REACTION_REMOVE", setOf(kindMessages, kindReactions), func(c *Client, d *reactionData) func(func(*MessageReaction, *User)) {
		u := d.user(c)
		return two(c.reacted(d, u, false), u)
	}, func(c *Client, d *reactionData) func(func(*MessageReaction, *User)) {
		return two(d.reaction(c, -1), d.user(c))
	}),
	MessageReactionRemoveAll: define("MESSAGE_REACTION_REMOVE_ALL", setOf(kindMessages, kindReactions), func(c *Client, d *reactionData) func(func(*Message, Collection[*MessageReaction])) {
		return two(c.unreacted(d))
	}, func(c *Client, d *reactionData) func(func(*Message, Collection[*MessageReaction])) {
		m := c.message(d.MessageID, d.ChannelID, d.GuildID)
		return two(m, m.Reactions.Cache.Values())
	}),
	MessageReactionRemoveEmoji: define("MESSAGE_REACTION_REMOVE_EMOJI", setOf(kindMessages, kindReactions), func(c *Client, d *reactionData) func(func(*MessageReaction)) {
		m, gone := c.unreacted(d)
		if r := gone.First(); r != nil {
			return one(r)
		}
		return one((&MessageReaction{Emoji: d.Emoji}).in(m))
	}, func(c *Client, d *reactionData) func(func(*MessageReaction)) { return one(d.reaction(c, 0)) }),
	MessagePollVoteAdd: define("MESSAGE_POLL_VOTE_ADD", setOf(kindMessages, kindVoters), func(c *Client, d *voteData) func(func(*PollAnswer, Snowflake)) {
		return two(c.voted(d, +1), d.UserID)
	}, votedFor),
	MessagePollVoteRemove: define("MESSAGE_POLL_VOTE_REMOVE", setOf(kindMessages, kindVoters), func(c *Client, d *voteData) func(func(*PollAnswer, Snowflake)) {
		return two(c.voted(d, -1), d.UserID)
	}, votedFor),
	TypingStart: gives("TYPING_START", setOf(kindUsers), typingOf, nil),

	VoiceStateUpdate: changes("VOICE_STATE_UPDATE", setOf(kindVoiceStates, kindUsers), asIs[*VoiceState], func(c *Client, v *VoiceState) *VoiceState {
		old := Collection[*VoiceState](c.cache.voiceStates(v.GuildID)).Find(v.sameDevice)
		if old == nil && c.cache.has(kindVoiceStates) { // they were in no channel
			old = &VoiceState{GuildID: v.GuildID, ID: v.ID, member: v.member, client: c}
		}
		return old
	}, func(c *Client, v *VoiceState) {
		if v.GuildID == "" {
			c.calls.follow(v)
		}
		c.cache.putVoiceState(v)
	}),
	VoiceServerUpdate:      plain[*VoiceServer]("VOICE_SERVER_UPDATE", 0, nil),
	VoiceChannelEffectSend: plain[*VoiceChannelEffect]("VOICE_CHANNEL_EFFECT_SEND", 0, nil),
	StageInstanceCreate:    plain("STAGE_INSTANCE_CREATE", setOf(kindStages), func(c *Client, s *StageInstance) { c.cache.putStage(s) }),
	StageInstanceUpdate: changes("STAGE_INSTANCE_UPDATE", setOf(kindStages), asIs[*StageInstance],
		func(c *Client, s *StageInstance) *StageInstance { return s.Guild().StageInstances.Cache.Get(s.ID) },
		func(c *Client, s *StageInstance) { c.cache.putStage(s) }),
	StageInstanceDelete: plain("STAGE_INSTANCE_DELETE", setOf(kindStages), func(c *Client, s *StageInstance) { c.cache.removeStage(s) }),

	UserUpdate: eventUserUpdate,
	PresenceUpdate: changed("PRESENCE_UPDATE", setOf(kindPresences, kindUsers),
		func(c *Client, p *Presence) *Presence { return c.cache.presence(p.GuildID, p.key()) },
		func(c *Client, p *Presence) { c.cache.putPresences(p.GuildID, p) }, (*Presence).sameAs),

	GatewayRateLimited: plain[*GatewayRateLimit]("RATE_LIMITED", 0, nil),
	GuildHealthUpdate:  plain[*GuildHealth]("GUILD_HEALTH_UPDATE", 0, nil),
	GuildRoleUpdateBulk: several("GUILD_ROLE_UPDATE_BULK", setOf(kindRoles), func(_ *Client, d *rolesData) []*Role { return d.Roles },
		roleBefore, keepRole, eventRoleUpdate),
	ChannelUpdateBulk: several("CHANNEL_UPDATE_BULK", setOf(kindChannels), func(_ *Client, d *channelsData) []*Channel { return d.Channels },
		channelBefore, keepChannel, eventChannelUpdate),
	GuildEmojisUpdate: plain("GUILD_EMOJIS_UPDATE", setOf(kindEmojis), func(c *Client, g *GuildEmojis) {
		if before, known := c.cache.setEmojis(g.GuildID, g.Emojis); known {
			compare(before, g.Emojis, (*GuildEmoji).sameAs, func(e *GuildEmoji) { c.emit(eventEmojiCreate, one(e)) },
				func(old, now *GuildEmoji) { c.emit(eventEmojiUpdate, two(old, now)) }, func(e *GuildEmoji) { c.emit(eventEmojiDelete, one(e)) })
		}
	}),
	GuildStickersUpdate: plain("GUILD_STICKERS_UPDATE", setOf(kindStickers), func(c *Client, g *GuildStickers) {
		if before, known := c.cache.setStickers(g.GuildID, g.Stickers); known {
			compare(before, g.Stickers, (*Sticker).sameAs, func(s *Sticker) { c.emit(eventStickerCreate, one(s)) },
				func(old, now *Sticker) { c.emit(eventStickerUpdate, two(old, now)) }, func(s *Sticker) { c.emit(eventStickerDelete, one(s)) })
		}
	}),
	VoiceJoinQueued:         plain[*VoiceJoinQueued]("VOICE_JOIN_QUEUED", 0, nil),
	VoiceSignal:             plain[*VoiceSignal]("VOICE_SIGNAL", 0, nil),
	EntranceSoundPlay:       plain[*EntranceSound]("ENTRANCE_SOUND_PLAY", 0, nil),
	StageCountsUpdate:       plain[*StageCounts]("STAGE_COUNTS_UPDATE", 0, nil),
	StageAudienceListUpdate: plain[*StageAudienceList]("STAGE_AUDIENCE_LIST_UPDATE", 0, nil),
	StageVoiceStatesSync:    plain[*VoiceStates]("STAGE_VOICE_STATES_SYNC", 0, nil),

	GuildCountsUpdate: plain("GUILD_COUNTS_UPDATE", setOf(kindGuilds), func(c *Client, v *GuildCounts) {
		for _, n := range v.Counts {
			c.cache.change(n.GuildID, func(g *Guild) { g.MemberCount, g.OnlineCount = n.MemberCount, n.OnlineCount })
		}
	}),
	ChannelMemberCountsUpdate: plain[*ChannelMemberCounts]("CHANNEL_MEMBER_COUNTS_UPDATE", 0, nil),
	ForumUnreads:              plain[*ForumUnreads]("FORUM_UNREADS", 0, nil),
	GuildMemberListUpdate:     plain[*GuildMemberList]("GUILD_MEMBER_LIST_UPDATE", 0, nil),
	ThreadMemberListUpdate:    plain[*ThreadMemberList]("THREAD_MEMBER_LIST_UPDATE", 0, nil),

	AccountReady: internal[func(*AccountState)]("accountReady"),
	AccountUpdate: plain("USER_UPDATE", setOf(kindUsers), func(c *Client, a *Account) {
		c.setUser(a)
	}),
	ChannelRecipientAdd: define("CHANNEL_RECIPIENT_ADD", setOf(kindChannels, kindUsers), func(c *Client, d *recipientData) func(func(*Channel, *User)) {
		d.keep(c, true)
		return recipient(c, d)
	}, recipient),
	ChannelRecipientRemove: define("CHANNEL_RECIPIENT_REMOVE", setOf(kindChannels, kindUsers), func(c *Client, d *recipientData) func(func(*Channel, *User)) {
		d.keep(c, false)
		return recipient(c, d)
	}, recipient),

	MessageAck:                plain[*MessageAck]("MESSAGE_ACK", 0, nil),
	CallCreate:                plain("CALL_CREATE", setOf(kindChannels), callCreated),
	CallUpdate:                plain("CALL_UPDATE", setOf(kindChannels), callChanged),
	CallDelete:                plain("CALL_DELETE", setOf(kindChannels), callEnded),
	PassiveUpdates:            plain[*PassiveUpdates]("PASSIVE_UPDATES", 0, nil),
	StreamCreate:              plain[*Stream]("STREAM_CREATE", 0, nil),
	StreamUpdate:              plain[*Stream]("STREAM_UPDATE", 0, nil),
	StreamDelete:              plain[*StreamDelete]("STREAM_DELETE", 0, nil),
	StreamServerUpdate:        plain[*StreamServer]("STREAM_SERVER_UPDATE", 0, nil),
	MessageReactionAddMany:    plain[*ReactionAddMany]("MESSAGE_REACTION_ADD_MANY", 0, nil),
	MessagePollVoteAddMany:    plain[*PollVoteMany]("MESSAGE_POLL_VOTE_ADD_MANY", 0, nil),
	MessagePollVoteRemoveMany: plain[*PollVoteMany]("MESSAGE_POLL_VOTE_REMOVE_MANY", 0, nil),
	MessagePollOwnVotesUpdate: plain[*PollOwnVotes]("MESSAGE_POLL_OWN_VOTES_UPDATE", 0, nil),
	ChannelPinsAck:            plain[*ChannelPinsAck]("CHANNEL_PINS_ACK", 0, nil),
	RelationshipAdd:           plain[*Friend]("RELATIONSHIP_ADD", 0, nil),
	RelationshipUpdate:        plain[*Friend]("RELATIONSHIP_UPDATE", 0, nil),
	RelationshipRemove:        plain[*ObjectID]("RELATIONSHIP_REMOVE", 0, nil),
	RecentMentionDelete:       plain[*MessageID]("RECENT_MENTION_DELETE", 0, nil),
	SavedMessageCreate:        plain[*Message]("SAVED_MESSAGE_CREATE", 0, nil),
	SavedMessageDelete:        plain[*MessageID]("SAVED_MESSAGE_DELETE", 0, nil),
	UserNoteUpdate:            plain[*UserNote]("USER_NOTE_UPDATE", 0, nil),
	UserSettingsUpdate:        plain[*UserSettings]("USER_SETTINGS_UPDATE", 0, nil),
	UserGuildSettingsUpdate:   plain[*UserGuildSettings]("USER_GUILD_SETTINGS_UPDATE", 0, nil),
	UserPinnedDMsUpdate:       plain[[]Snowflake]("USER_PINNED_DMS_UPDATE", 0, nil),
	UserConnectionsUpdate:     plain[*UserConnections]("USER_CONNECTIONS_UPDATE", 0, nil),
	SessionsReplace:           plain[[]Session]("SESSIONS_REPLACE", 0, nil),
	AuthSessionChange:         plain[*AuthSessionChange]("AUTH_SESSION_CHANGE", 0, nil),
	OperatorPassUpdate:        plain[*OperatorPasses]("OPERATOR_PASS_UPDATE", 0, nil),
	WebAuthnCredentialsUpdate: plain[[]WebAuthnCredential]("WEBAUTHN_CREDENTIALS_UPDATE", 0, nil),
	FavoriteMemeCreate:        plain[*FavoriteMeme]("FAVORITE_MEME_CREATE", 0, nil),
	FavoriteMemeUpdate:        plain[*FavoriteMeme]("FAVORITE_MEME_UPDATE", 0, nil),
	FavoriteMemeDelete:        plain[*FavoriteMemeDelete]("FAVORITE_MEME_DELETE", 0, nil),
	FavoriteItemCreate:        plain[*FavoriteItem]("FAVORITE_ITEM_CREATE", 0, nil),
	FavoriteItemUpdate:        plain[*FavoriteItem]("FAVORITE_ITEM_UPDATE", 0, nil),
	FavoriteItemsUpdate:       plain[*FavoriteItems]("FAVORITE_ITEMS_UPDATE", 0, nil),
	FavoriteItemDelete:        plain[*FavoriteItemDelete]("FAVORITE_ITEM_DELETE", 0, nil),
	FavoritesStateUpdate:      plain[*FavoritesState]("FAVORITES_STATE_UPDATE", 0, nil),
}

var wholeGuild = setOf(kindGuilds, kindChannels, kindRoles, kindMembers, kindThreads, kindVoiceStates, kindPresences, kindEmojis, kindStickers, kindSounds, kindStages, kindMessages, kindUsers)

func init() {
	Events.GuildCreate = guildLoaded("GUILD_CREATE")
	Events.GuildAvailable = guildLoaded("guildAvailable")
	Events.GuildSync = guildLoaded("GUILD_SYNC")

	Events.AccountUpdate.info.always = true                                                             // keeps Client.User up to date
	Events.VoiceStateUpdate.info.also = func(c *Client, _ []byte) bool { return c.options.UserAccount } // bots are in no calls
	Events.GuildMemberUpdate.info.also = func(c *Client, data []byte) bool {
		return c.events.listening(eventMemberAvailable.info) || c.isAboutMe(data)
	}
	Events.GuildMembersChunk.info.also = (*Client).nobodyAsked
	Events.GuildEmojisUpdate.info.also = func(c *Client, _ []byte) bool {
		return c.events.listening(eventEmojiCreate.info, eventEmojiUpdate.info, eventEmojiDelete.info)
	}
	Events.GuildStickersUpdate.info.also = func(c *Client, _ []byte) bool {
		return c.events.listening(eventStickerCreate.info, eventStickerUpdate.info, eventStickerDelete.info)
	}
	Events.GuildRoleUpdateBulk.info.also = func(c *Client, _ []byte) bool { return c.events.listening(eventRoleUpdate.info) }
	Events.ChannelUpdateBulk.info.also = func(c *Client, _ []byte) bool { return c.events.listening(eventChannelUpdate.info) }
	if eventCount > maxEvents {
		panic("fluxer: increase maxEvents")
	}
}

func guildLoaded(name string) Event[func(*Guild)] {
	return define(name, wholeGuild, func(c *Client, p guildPayload) func(func(*Guild)) {
		c.cache.load(p.guild, &p.data)
		return one(p.guild)
	}, func(_ *Client, p guildPayload) func(func(*Guild)) { return one(p.guild) })
}

// several is for events that change many at once. Each of them is also reported with the event for a single change.
func several[P, T any](name string, what kindSet, open func(*Client, P) []T, before func(*Client, T) T, sync func(*Client, T), single Event[func(old, now T)]) Event[func(old, now []T)] {
	return define(name, what, func(c *Client, p P) func(func(old, now []T)) {
		now := open(c, p)
		old := make([]T, len(now))
		for i, v := range now {
			old[i] = before(c, v)
			sync(c, v)
			c.emit(single, two(old[i], v))
		}
		return two(old, now)
	}, func(c *Client, p P) func(func(old, now []T)) {
		now := open(c, p)
		old := make([]T, len(now))
		for i, v := range now {
			old[i] = before(c, v)
		}
		return two(old, now)
	})
}

// isAboutMe: the client always knows which roles it has itself.
func (c *Client) isAboutMe(data []byte) (mine bool) {
	me := c.cache.myID()
	if me == "" || c.cache.guildless() {
		return false
	}
	members(data, func(name, v []byte) {
		if string(name) == "user" {
			members(v, func(name, v []byte) { mine = mine || string(name) == "id" && string(unquote(v)) == string(me) })
		}
	})
	return mine
}

// nobodyAsked: what Members.FetchAll waits for, it keeps itself.
func (c *Client) nobodyAsked(data []byte) bool {
	if !c.cache.has(kindMembers) {
		return false
	}
	nonce := ""
	members(data, func(name, v []byte) {
		if string(name) == "nonce" {
			nonce = string(unquote(v))
		}
	})
	_, asked := c.asked.Load(nonce)
	return !asked
}

func chunkOf(c *Client, d *membersData) func(func(Collection[*GuildMember], *Guild, *GuildMembersChunk)) {
	return three(d.Members, c.guild(d.GuildID), &d.GuildMembersChunk)
}

func auditEntry(c *Client, e *GuildAuditLogsEntry) func(func(*GuildAuditLogsEntry, *Guild)) {
	return two(e, c.guild(e.GuildID))
}

func banGone(c *Client, b *GuildBan) *GuildBan {
	if old := c.guild(b.GuildID).Bans.Cache.Get(b.key()); old != nil {
		return old
	}
	return b
}

// GUILD_DELETE only carries the ID, the rest comes from the cache.
func guildGone(c *Client, p guildPayload) *Guild {
	if old := c.cache.guild(p.guild.ID); old != nil {
		return old
	}
	return p.guild
}

func roleIn(_ *Client, d *roleData) *Role           { return d.Role }
func roleBefore(c *Client, r *Role) *Role           { return c.cache.role(r.GuildID, r.ID) }
func keepRole(c *Client, r *Role)                   { c.cache.putRoles(r.GuildID, r) }
func channelBefore(c *Client, ch *Channel) *Channel { return c.cache.channel(ch.ID) }
func keepChannel(c *Client, ch *Channel)            { c.cache.putChannels(ch) }

// hasSoundboard: Only guilds with a soundboard get events about sounds, and Fluxer does not always tell when it is turned on.
func (c *Client) hasSoundboard(guild Snowflake) {
	if g := c.cache.guild(guild); g != nil && !g.Soundboard {
		c.cache.change(guild, func(g *Guild) { g.Soundboard = true })
	}
}

func keepSound(c *Client, s *SoundboardSound) { c.cache.putSounds(s.GuildID, s) }
func dropChannel(c *Client, ch *Channel)      { c.cache.removeChannel(ch) }

// THREAD_DELETE only carries IDs, the rest comes from the cache.
func channelGone(c *Client, ch *Channel) *Channel {
	if old := c.cache.channel(ch.ID); old != nil {
		return old
	}
	ch.partial = ch.Name == ""
	return ch
}

func votedFor(c *Client, d *voteData) func(func(*PollAnswer, Snowflake)) {
	return two(c.message(d.MessageID, d.ChannelID, d.GuildID).answer(d.AnswerID), d.UserID)
}

// newThread: the gateway sends a thread again when the bot joins it.
func newThread(c *Client, t *Channel) func(func(*Channel, bool)) {
	if !t.NewlyCreated && c.cache.channel(t.ID) != nil {
		return nil
	}
	return two(t, t.NewlyCreated)
}

func recipient(c *Client, d *recipientData) func(func(*Channel, *User)) {
	return two(d.channel(c), d.User)
}
