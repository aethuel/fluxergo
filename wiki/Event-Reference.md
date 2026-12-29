All events a client can listen to, with what a handler for them looks like. How to use them is on the page about [events](Events), and what Fluxer itself sends is in [its documentation](https://docs.fluxer.com/gateway/events/).

"Tested" means: a test received the event while connected to a real instance and compared every field. A few rare events needed an instance that was adapted for the test. For the others, the shape comes from the Fluxer source code. The intents only matter if you use them, see [Client Options](Client-Options#intents).

| Event | Handler | When | Gateway name | Intent | Tested |
| ----- | ------- | ---- | ------------ | ------ | ------ |
| `ClientReady` | `func(client *Client)` | connected and all guilds loaded, once per login | – |  | yes |
| `Invalidated` | `func()` | the token does not work any more | – |  | yes |
| `Error` | `func(err error)` | errors in the background, e.g. an unreadable event | – |  | – |
| `Warn` | `func(text string)` | something does not work right now, e.g. the instance cannot be reached at the start | – |  | yes |
| `Debug` | `func(text string)` |  | – |  | – |
| `CacheSweep` | `func(text string)` | see Sweepers | – |  | – |
| `GuildCreate` | `func(guild *Guild)` | the bot joined a guild, not on startup | `GUILD_CREATE` | `Guilds` | yes |
| `GuildUpdate` | `func(old, now *Guild)` |  | `GUILD_UPDATE` | `Guilds` | yes |
| `GuildDelete` | `func(guild *Guild)` | the bot is no longer in the guild | `GUILD_DELETE` | `Guilds` | yes |
| `GuildAvailable` | `func(guild *Guild)` | back after an outage | – | `Guilds` | yes |
| `GuildUnavailable` | `func(guild *Guild)` | an outage | – | `Guilds` | yes |
| `GuildMemberAdd` | `func(member *GuildMember)` |  | `GUILD_MEMBER_ADD` | `GuildMembers` | yes |
| `GuildMemberUpdate` | `func(old, now *GuildMember)` | nickname, roles and so on. A new name of the account is UserUpdate | `GUILD_MEMBER_UPDATE` | `GuildMembers` | yes |
| `GuildMemberAvailable` | `func(member *GuildMember)` | a member the client did not know, because something about them has changed | – | `GuildMembers` | yes |
| `GuildMemberRemove` | `func(member *GuildMember)` |  | `GUILD_MEMBER_REMOVE` | `GuildMembers` | yes |
| `GuildMembersChunk` | `func(members Collection[*GuildMember], guild *Guild, chunk *GuildMembersChunk)` | see Members.FetchAll | `GUILD_MEMBERS_CHUNK` |  | yes |
| `GuildBanAdd` | `func(ban *GuildBan)` |  | `GUILD_BAN_ADD` | `GuildModeration` | yes |
| `GuildBanRemove` | `func(ban *GuildBan)` |  | `GUILD_BAN_REMOVE` | `GuildModeration` | yes |
| `GuildRoleCreate` | `func(role *Role)` |  | `GUILD_ROLE_CREATE` | `Guilds` | yes |
| `GuildRoleUpdate` | `func(old, now *Role)` |  | `GUILD_ROLE_UPDATE` | `Guilds` | yes |
| `GuildRoleDelete` | `func(role *Role)` |  | `GUILD_ROLE_DELETE` | `Guilds` | yes |
| `GuildEmojiCreate` | `func(emoji *GuildEmoji)` |  | – | `GuildExpressions` | yes |
| `GuildEmojiUpdate` | `func(old, now *GuildEmoji)` |  | – | `GuildExpressions` | yes |
| `GuildEmojiDelete` | `func(emoji *GuildEmoji)` |  | – | `GuildExpressions` | yes |
| `GuildStickerCreate` | `func(sticker *Sticker)` |  | – | `GuildExpressions` | yes |
| `GuildStickerUpdate` | `func(old, now *Sticker)` |  | – | `GuildExpressions` | yes |
| `GuildStickerDelete` | `func(sticker *Sticker)` |  | – | `GuildExpressions` | yes |
| `GuildSoundboardSoundCreate` | `func(sound *SoundboardSound)` |  | `GUILD_SOUNDBOARD_SOUND_CREATE` | `GuildExpressions` | yes |
| `GuildSoundboardSoundUpdate` | `func(old, now *SoundboardSound)` |  | `GUILD_SOUNDBOARD_SOUND_UPDATE` | `GuildExpressions` | yes |
| `GuildSoundboardSoundDelete` | `func(sound *SoundboardSound)` |  | `GUILD_SOUNDBOARD_SOUND_DELETE` | `GuildExpressions` | yes |
| `GuildSoundboardSoundsUpdate` | `func(sounds Collection[*SoundboardSound], guild *Guild)` | several at once, because more or fewer are available | `GUILD_SOUNDBOARD_SOUNDS_UPDATE` | `GuildExpressions` | yes |
| `SoundboardSounds` | `func(sounds Collection[*SoundboardSound], guild *Guild)` | the answer to Guilds.FetchSoundboardSounds | `SOUNDBOARD_SOUNDS` |  | yes |
| `GuildAuditLogEntryCreate` | `func(entry *GuildAuditLogsEntry, guild *Guild)` |  | `GUILD_AUDIT_LOG_ENTRY_CREATE` | `GuildModeration` | yes |
| `InviteCreate` | `func(invite *Invite)` |  | `INVITE_CREATE` | `GuildInvites` | yes |
| `InviteDelete` | `func(invite *Invite)` |  | `INVITE_DELETE` | `GuildInvites` | yes |
| `ChannelCreate` | `func(channel *Channel)` |  | `CHANNEL_CREATE` | `Guilds` | yes |
| `ChannelUpdate` | `func(old, now *Channel)` |  | `CHANNEL_UPDATE` | `Guilds` | yes |
| `ChannelDelete` | `func(channel *Channel)` |  | `CHANNEL_DELETE` | `Guilds` | yes |
| `ChannelPinsUpdate` | `func(channel *Channel, at time.Time)` | the time is zero if nothing is pinned any more | `CHANNEL_PINS_UPDATE` | `DirectMessages`, `Guilds` | yes |
| `WebhooksUpdate` | `func(channel *Channel)` |  | `WEBHOOKS_UPDATE` | `GuildWebhooks` | yes |
| `ThreadCreate` | `func(thread *Channel, newlyCreated bool)` | also when the bot is added to a private thread | `THREAD_CREATE` | `Guilds` | yes |
| `ThreadUpdate` | `func(old, now *Channel)` |  | `THREAD_UPDATE` | `Guilds` | yes |
| `ThreadDelete` | `func(thread *Channel)` |  | `THREAD_DELETE` | `Guilds` | yes |
| `ThreadListSync` | `func(threads Collection[*Channel], guild *Guild)` | all open threads of some channels, for example because the bot can see them now | `THREAD_LIST_SYNC` | `Guilds` | yes |
| `ThreadMemberUpdate` | `func(old, now *ThreadMember)` | the bot itself in a thread | `THREAD_MEMBER_UPDATE` | `Guilds` | yes |
| `ThreadMembersUpdate` | `func(added, removed Collection[*ThreadMember], thread *Channel)` |  | `THREAD_MEMBERS_UPDATE` | `GuildMembers`, `Guilds` | yes |
| `MessageCreate` | `func(message *Message)` |  | `MESSAGE_CREATE` | `DirectMessages`, `GuildMessages` | yes |
| `MessageUpdate` | `func(old, now *Message)` |  | `MESSAGE_UPDATE` | `DirectMessages`, `GuildMessages` | yes |
| `MessageDelete` | `func(message *Message)` |  | `MESSAGE_DELETE` | `DirectMessages`, `GuildMessages` | yes |
| `MessageBulkDelete` | `func(messages Collection[*Message], channel *Channel)` |  | `MESSAGE_DELETE_BULK` | `DirectMessages`, `GuildMessages` | yes |
| `MessageReactionAdd` | `func(reaction *MessageReaction, user *User)` |  | `MESSAGE_REACTION_ADD` | `DirectMessageReactions`, `GuildMessageReactions` | yes |
| `MessageReactionRemove` | `func(reaction *MessageReaction, user *User)` |  | `MESSAGE_REACTION_REMOVE` | `DirectMessageReactions`, `GuildMessageReactions` | yes |
| `MessageReactionRemoveAll` | `func(message *Message, reactions Collection[*MessageReaction])` |  | `MESSAGE_REACTION_REMOVE_ALL` | `DirectMessageReactions`, `GuildMessageReactions` | yes |
| `MessageReactionRemoveEmoji` | `func(reaction *MessageReaction)` |  | `MESSAGE_REACTION_REMOVE_EMOJI` | `DirectMessageReactions`, `GuildMessageReactions` | yes |
| `MessagePollVoteAdd` | `func(answer *PollAnswer, userID Snowflake)` |  | `MESSAGE_POLL_VOTE_ADD` | `DirectMessagePolls`, `GuildMessagePolls` | yes |
| `MessagePollVoteRemove` | `func(answer *PollAnswer, userID Snowflake)` |  | `MESSAGE_POLL_VOTE_REMOVE` | `DirectMessagePolls`, `GuildMessagePolls` | yes |
| `TypingStart` | `func(typing *Typing)` |  | `TYPING_START` | `DirectMessageTyping`, `GuildMessageTyping` | yes |
| `VoiceStateUpdate` | `func(old, now *VoiceState)` |  | `VOICE_STATE_UPDATE` | `GuildVoiceStates` | yes |
| `VoiceServerUpdate` | `func(server *VoiceServer)` |  | `VOICE_SERVER_UPDATE` |  | yes |
| `VoiceChannelEffectSend` | `func(effect *VoiceChannelEffect)` | somebody plays a sound in the channel the bot is in | `VOICE_CHANNEL_EFFECT_SEND` | `GuildVoiceStates` | yes |
| `StageInstanceCreate` | `func(stage *StageInstance)` |  | `STAGE_INSTANCE_CREATE` | `Guilds` | yes |
| `StageInstanceUpdate` | `func(old, now *StageInstance)` |  | `STAGE_INSTANCE_UPDATE` | `Guilds` | yes |
| `StageInstanceDelete` | `func(stage *StageInstance)` |  | `STAGE_INSTANCE_DELETE` | `Guilds` | yes |
| `UserUpdate` | `func(old, now *User)` | somebody changed their name or avatar | – | `GuildMembers` | yes |
| `PresenceUpdate` | `func(old, now *Presence)` |  | `PRESENCE_UPDATE` | `GuildPresences` | yes |
| `GatewayRateLimited` | `func(limit *GatewayRateLimit)` | a gateway command was sent too often | `RATE_LIMITED` |  | yes |
| `GuildHealthUpdate` | `func(health *GuildHealth)` |  | `GUILD_HEALTH_UPDATE` | `Guilds` | yes |
| `GuildRoleUpdateBulk` | `func(old, now []*Role)` | several at once, after GuildRoleUpdate for each of them | `GUILD_ROLE_UPDATE_BULK` | `Guilds` | yes |
| `ChannelUpdateBulk` | `func(old, now []*Channel)` | same here | `CHANNEL_UPDATE_BULK` | `Guilds` | yes |
| `GuildEmojisUpdate` | `func(emojis *GuildEmojis)` | the full list on every change | `GUILD_EMOJIS_UPDATE` | `GuildExpressions` | yes |
| `GuildStickersUpdate` | `func(stickers *GuildStickers)` | same here | `GUILD_STICKERS_UPDATE` | `GuildExpressions` | yes |
| `VoiceJoinQueued` | `func(queued *VoiceJoinQueued)` |  | `VOICE_JOIN_QUEUED` |  | yes |
| `VoiceSignal` | `func(signal *VoiceSignal)` |  | `VOICE_SIGNAL` |  | yes |
| `EntranceSoundPlay` | `func(sound *EntranceSound)` |  | `ENTRANCE_SOUND_PLAY` | `GuildVoiceStates` | yes |
| `StageCountsUpdate` | `func(counts *StageCounts)` |  | `STAGE_COUNTS_UPDATE` | `Guilds` | yes |
| `StageAudienceListUpdate` | `func(list *StageAudienceList)` |  | `STAGE_AUDIENCE_LIST_UPDATE` |  | yes |
| `StageVoiceStatesSync` | `func(states *VoiceStates)` |  | `STAGE_VOICE_STATES_SYNC` |  | yes |
| `GuildCountsUpdate` | `func(counts *GuildCounts)` |  | `GUILD_COUNTS_UPDATE` |  | yes |
| `ChannelMemberCountsUpdate` | `func(counts *ChannelMemberCounts)` |  | `CHANNEL_MEMBER_COUNTS_UPDATE` |  | yes |
| `ForumUnreads` | `func(unreads *ForumUnreads)` |  | `FORUM_UNREADS` |  | yes |
| `GuildMemberListUpdate` | `func(list *GuildMemberList)` |  | `GUILD_MEMBER_LIST_UPDATE` |  | yes |
| `ThreadMemberListUpdate` | `func(list *ThreadMemberList)` |  | `THREAD_MEMBER_LIST_UPDATE` |  | yes |
| `GuildSync` | `func(guild *Guild)` | full state of a guild | `GUILD_SYNC` |  | yes |
| `AccountReady` | `func(state *AccountState)` | what an app needs at the start, before ClientReady and after every new session | – |  | yes |
| `AccountUpdate` | `func(account *Account)` |  | `USER_UPDATE` |  | yes |
| `ChannelRecipientAdd` | `func(channel *Channel, user *User)` |  | `CHANNEL_RECIPIENT_ADD` |  | yes |
| `ChannelRecipientRemove` | `func(channel *Channel, user *User)` |  | `CHANNEL_RECIPIENT_REMOVE` |  | yes |
| `MessageAck` | `func(ack *MessageAck)` |  | `MESSAGE_ACK` |  | yes |
| `CallCreate` | `func(call *Call)` |  | `CALL_CREATE` |  | yes |
| `CallUpdate` | `func(call *Call)` |  | `CALL_UPDATE` |  | yes |
| `CallDelete` | `func(call *CallDelete)` |  | `CALL_DELETE` |  | yes |
| `PassiveUpdates` | `func(updates *PassiveUpdates)` |  | `PASSIVE_UPDATES` |  | yes |
| `StreamCreate` | `func(stream *Stream)` | this and the next three: sharing a screen on Fluxer's new voice server | `STREAM_CREATE` |  | yes |
| `StreamUpdate` | `func(stream *Stream)` |  | `STREAM_UPDATE` |  | yes |
| `StreamDelete` | `func(stream *StreamDelete)` |  | `STREAM_DELETE` |  | yes |
| `StreamServerUpdate` | `func(server *StreamServer)` |  | `STREAM_SERVER_UPDATE` |  | yes |
| `MessageReactionAddMany` | `func(reactions *ReactionAddMany)` |  | `MESSAGE_REACTION_ADD_MANY` |  | yes |
| `MessagePollVoteAddMany` | `func(votes *PollVoteMany)` |  | `MESSAGE_POLL_VOTE_ADD_MANY` |  | yes |
| `MessagePollVoteRemoveMany` | `func(votes *PollVoteMany)` |  | `MESSAGE_POLL_VOTE_REMOVE_MANY` |  | yes |
| `MessagePollOwnVotesUpdate` | `func(votes *PollOwnVotes)` |  | `MESSAGE_POLL_OWN_VOTES_UPDATE` |  | yes |
| `ChannelPinsAck` | `func(ack *ChannelPinsAck)` |  | `CHANNEL_PINS_ACK` |  | yes |
| `RelationshipAdd` | `func(friend *Friend)` |  | `RELATIONSHIP_ADD` |  | yes |
| `RelationshipUpdate` | `func(friend *Friend)` |  | `RELATIONSHIP_UPDATE` |  | yes |
| `RelationshipRemove` | `func(friend *ObjectID)` |  | `RELATIONSHIP_REMOVE` |  | yes |
| `RecentMentionDelete` | `func(message *MessageID)` |  | `RECENT_MENTION_DELETE` |  | yes |
| `SavedMessageCreate` | `func(message *Message)` |  | `SAVED_MESSAGE_CREATE` |  | yes |
| `SavedMessageDelete` | `func(message *MessageID)` |  | `SAVED_MESSAGE_DELETE` |  | yes |
| `UserNoteUpdate` | `func(note *UserNote)` |  | `USER_NOTE_UPDATE` |  | yes |
| `UserSettingsUpdate` | `func(settings *UserSettings)` |  | `USER_SETTINGS_UPDATE` |  | yes |
| `UserGuildSettingsUpdate` | `func(settings *UserGuildSettings)` |  | `USER_GUILD_SETTINGS_UPDATE` |  | yes |
| `UserPinnedDMsUpdate` | `func(channelIDs []Snowflake)` |  | `USER_PINNED_DMS_UPDATE` |  | yes |
| `UserConnectionsUpdate` | `func(connections *UserConnections)` |  | `USER_CONNECTIONS_UPDATE` |  | yes |
| `SessionsReplace` | `func(sessions []Session)` |  | `SESSIONS_REPLACE` |  | yes |
| `AuthSessionChange` | `func(change *AuthSessionChange)` | a new password replaced the login. Fluxer closes its connections before, so do not count on this | `AUTH_SESSION_CHANGE` |  | yes |
| `OperatorPassUpdate` | `func(passes *OperatorPasses)` |  | `OPERATOR_PASS_UPDATE` |  | – |
| `WebAuthnCredentialsUpdate` | `func(passkeys []WebAuthnCredential)` |  | `WEBAUTHN_CREDENTIALS_UPDATE` |  | yes |
| `FavoriteMemeCreate` | `func(meme *FavoriteMeme)` |  | `FAVORITE_MEME_CREATE` |  | yes |
| `FavoriteMemeUpdate` | `func(meme *FavoriteMeme)` |  | `FAVORITE_MEME_UPDATE` |  | yes |
| `FavoriteMemeDelete` | `func(meme *FavoriteMemeDelete)` |  | `FAVORITE_MEME_DELETE` |  | yes |
| `FavoriteItemCreate` | `func(item *FavoriteItem)` |  | `FAVORITE_ITEM_CREATE` |  | yes |
| `FavoriteItemUpdate` | `func(item *FavoriteItem)` |  | `FAVORITE_ITEM_UPDATE` |  | yes |
| `FavoriteItemsUpdate` | `func(items *FavoriteItems)` |  | `FAVORITE_ITEMS_UPDATE` |  | yes |
| `FavoriteItemDelete` | `func(items *FavoriteItemDelete)` |  | `FAVORITE_ITEM_DELETE` |  | yes |
| `FavoritesStateUpdate` | `func(state *FavoritesState)` |  | `FAVORITES_STATE_UPDATE` |  | yes |

About the live connections, with `client.WS.On(fluxer.WebSocketShardEvents.…)`:

| Event | Handler | When |
| ----- | ------- | ---- |
| `Hello` | `func(shardID int)` | the server has answered |
| `Ready` | `func(unavailableGuilds []Snowflake, shardID int)` | a new session has begun and its guilds are there |
| `Resumed` | `func(shardID int)` | it is back and has missed nothing |
| `Closed` | `func(code, shardID int)` | it has ended. If FetchStatus says Disconnected, for good |
| `SocketError` | `func(err error, shardID int)` | why it broke or did not come up |
| `HeartbeatComplete` | `func(stats HeartbeatStats, shardID int)` | the server is still there |
| `Dispatch` | `func(packet *RawPacket, shardID int)` | every event the way it comes from the gateway |
