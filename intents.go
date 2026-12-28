package fluxer

import "slices"

// Which events belong to which intent, as Discord defines it. Names that only Fluxer has are where they fit.
var intentEvents = func() map[Intents][]string {
	b := GatewayIntentBits
	messages := []string{"MESSAGE_CREATE", "MESSAGE_UPDATE", "MESSAGE_DELETE", "MESSAGE_DELETE_BULK"}
	reactions := []string{"MESSAGE_REACTION_ADD", "MESSAGE_REACTION_REMOVE", "MESSAGE_REACTION_REMOVE_ALL", "MESSAGE_REACTION_REMOVE_EMOJI"}
	votes := []string{"MESSAGE_POLL_VOTE_ADD", "MESSAGE_POLL_VOTE_REMOVE"}
	return map[Intents][]string{
		b.Guilds: {"GUILD_CREATE", "GUILD_UPDATE", "GUILD_DELETE", "GUILD_ROLE_CREATE", "GUILD_ROLE_UPDATE", "GUILD_ROLE_UPDATE_BULK", "GUILD_ROLE_DELETE",
			"CHANNEL_CREATE", "CHANNEL_UPDATE", "CHANNEL_UPDATE_BULK", "CHANNEL_DELETE", "CHANNEL_PINS_UPDATE", "THREAD_CREATE", "THREAD_UPDATE", "THREAD_DELETE",
			"THREAD_LIST_SYNC", "THREAD_MEMBER_UPDATE", "THREAD_MEMBERS_UPDATE", "STAGE_INSTANCE_CREATE", "STAGE_INSTANCE_UPDATE", "STAGE_INSTANCE_DELETE",
			"GUILD_HEALTH_UPDATE", "STAGE_COUNTS_UPDATE"},
		b.GuildMembers:           {"GUILD_MEMBER_ADD", "GUILD_MEMBER_UPDATE", "GUILD_MEMBER_REMOVE", "THREAD_MEMBERS_UPDATE"},
		b.GuildModeration:        {"GUILD_AUDIT_LOG_ENTRY_CREATE", "GUILD_BAN_ADD", "GUILD_BAN_REMOVE"},
		b.GuildExpressions:       {"GUILD_EMOJIS_UPDATE", "GUILD_STICKERS_UPDATE", "GUILD_SOUNDBOARD_SOUND_CREATE", "GUILD_SOUNDBOARD_SOUND_UPDATE", "GUILD_SOUNDBOARD_SOUND_DELETE", "GUILD_SOUNDBOARD_SOUNDS_UPDATE"},
		b.GuildWebhooks:          {"WEBHOOKS_UPDATE"},
		b.GuildInvites:           {"INVITE_CREATE", "INVITE_DELETE"},
		b.GuildVoiceStates:       {"VOICE_STATE_UPDATE", "ENTRANCE_SOUND_PLAY", "VOICE_CHANNEL_EFFECT_SEND"},
		b.GuildPresences:         {"PRESENCE_UPDATE"},
		b.GuildMessages:          messages,
		b.GuildMessageReactions:  reactions,
		b.GuildMessageTyping:     {"TYPING_START"},
		b.DirectMessages:         slices.Concat(messages, []string{"CHANNEL_PINS_UPDATE"}),
		b.DirectMessageReactions: reactions,
		b.DirectMessageTyping:    {"TYPING_START"},
		b.GuildMessagePolls:      votes,
		b.DirectMessagePolls:     votes,
	}
}()

var intentOfEvent = func() map[string]Intents {
	out := map[string]Intents{}
	for bit, names := range intentEvents {
		for _, n := range names {
			out[n] |= bit
		}
	}
	return out
}()

const ownRoles = "GUILD_MEMBER_UPDATE" // as with Discord, the bot always learns about its own ones

// ignored are the events the server does not have to send. What is not about any intent always arrives.
func (i Intents) ignored() (out []string) {
	if i == 0 {
		return nil
	}
	for name, by := range intentOfEvent {
		if i&by == 0 && (name != ownRoles || !i.guilds()) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (i Intents) guilds() bool { return i == 0 || i&GatewayIntentBits.Guilds != 0 }

var directIntents = GatewayIntentBits.DirectMessages | GatewayIntentBits.DirectMessageReactions | GatewayIntentBits.DirectMessageTyping | GatewayIntentBits.DirectMessagePolls

// wants: the server does not tell guilds and direct messages apart, and it always sends messages that mention the bot.
func (c *Client) wants(f frame) bool {
	i := c.options.Intents
	all, known := intentOfEvent[string(f.Type)]
	if i == 0 || !known {
		return true
	}
	by := i & all
	switch {
	case by == 0:
		return string(f.Type) == ownRoles && c.isAboutMe(f.Data)
	case all&directIntents == 0 || by&directIntents != 0 && by&^directIntents != 0:
		return true
	}
	direct := true
	members(f.Data, func(name, v []byte) { direct = direct && (string(name) != "guild_id" || string(v) == "null") })
	return direct == (by&directIntents != 0)
}
