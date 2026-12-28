package fluxer

import "github.com/aethuel/fluxergo/rest"

// What the bot may do at the moment, as in discord.js but by the rules of Fluxer. All of it comes from the cache. Where the
// cache knows too little, the answer is no.

// --- Members ---

func (m *GuildMember) may(p Permissions) bool {
	if m.client == nil {
		return false
	}
	me := m.client.cache.myself(m.GuildID)
	if me == nil {
		return false
	}
	have, ok := m.client.permissions(me)
	return ok && have&p == p && me.IsAbove(m.latest())
}

// latest prefers what the cache knows by now.
func (m *GuildMember) latest() *GuildMember {
	if now := m.client.cache.member(m.GuildID, m.ID); now != nil {
		return now
	}
	return m
}

// Manageable reports whether the bot stands above the member. Nobody stands above the owner.
func (m *GuildMember) Manageable() bool { return m.may(0) }

// Kickable reports whether the bot may kick the member.
func (m *GuildMember) Kickable() bool { return m.may(rest.PermissionKickMembers) }

// Bannable reports whether the bot may ban the member.
func (m *GuildMember) Bannable() bool { return m.may(rest.PermissionBanMembers) }

// Moderatable reports whether the bot may use Timeout on the member. It never works on administrators.
func (m *GuildMember) Moderatable() bool {
	if !m.may(rest.PermissionModerateMembers) {
		return false
	}
	p, ok := m.client.permissions(m.latest())
	return ok && p&rest.PermissionAdministrator == 0
}

// --- Channels ---

func (ch *Channel) latest() *Channel {
	if ch.client != nil {
		if now := ch.client.cache.channel(ch.ID); now != nil {
			return now
		}
	}
	return ch
}

func (ch *Channel) me() *GuildMember { return ch.client.cache.myself(ch.GuildID) }

// allowed reports whether the bot has all of these permissions here. In direct messages everything is allowed.
func (ch *Channel) allowed(p Permissions) bool {
	if ch.GuildID == "" {
		return true
	}
	me := ch.me()
	if me == nil {
		return false
	}
	have, ok := ch.client.permissionsIn(ch, me)
	return ok && have&p == p
}

// silenced: the bot is timed out. This cannot happen to administrators.
func (ch *Channel) silenced() bool {
	me := ch.me()
	return me != nil && me.IsCommunicationDisabled()
}

// moderates reports whether the bot may do in a thread what only moderators can.
func (ch *Channel) moderates() bool {
	return !ch.silenced() && ch.allowed(rest.PermissionManageThreads)
}

// open reports whether something can be changed inside of a thread. Other channels are always open.
func (ch *Channel) open() bool {
	return !ch.IsThread() || !ch.silenced() && !ch.Archived() && (!ch.Locked() || ch.moderates())
}

// Viewable reports whether the bot can see the channel.
func (ch *Channel) Viewable() bool {
	if ch.client == nil {
		return false
	}
	if now := ch.client.cache.channel(ch.ID); now != nil {
		ch = now
	} else if ch.GuildID != "" && !ch.IsThread() {
		return false // deleted, or hidden from the bot. Archived threads may be missing.
	}
	return ch.allowed(rest.PermissionViewChannel) && (ch.Type != ChannelType.PrivateThread || ch.OwnMember != nil || ch.moderates())
}

// Sendable reports whether the bot may write in the channel or thread.
func (ch *Channel) Sendable() bool {
	if !ch.Viewable() {
		return false
	}
	switch ch = ch.latest(); {
	case !ch.IsTextBased():
		return false
	case ch.IsThread():
		return ch.allowed(rest.PermissionSendMessagesInThreads) && !ch.silenced() && (!ch.Locked() || ch.moderates())
	}
	return ch.allowed(rest.PermissionSendMessages) && !ch.silenced()
}

// Manageable reports whether the bot may change and delete the channel. For threads it means the rights of a moderator.
func (ch *Channel) Manageable() bool {
	if ch.GuildID == "" || !ch.Viewable() {
		return false
	}
	if ch = ch.latest(); ch.IsThread() {
		return ch.moderates()
	}
	return ch.allowed(rest.PermissionManageChannels)
}

// Deletable reports whether the bot may delete the channel or thread. Direct messages can always be closed.
func (ch *Channel) Deletable() bool {
	return ch.client != nil && ch.GuildID == "" || ch.Manageable()
}

// Editable is like Manageable, but also true for threads the bot has started itself, as long as they are not locked.
func (ch *Channel) Editable() bool {
	if ch.Manageable() {
		return true
	}
	if !ch.IsThread() || !ch.Viewable() {
		return false
	}
	ch = ch.latest()
	return ch.OwnerID == ch.client.cache.myID() && !ch.Locked() && !ch.silenced()
}

// Joined reports whether the bot is in the thread.
func (ch *Channel) Joined() bool { return ch.latest().OwnMember != nil }

// Unarchivable reports whether the bot may open an archived thread again. Sending a message does the same.
func (ch *Channel) Unarchivable() bool {
	if !ch.IsThread() || !ch.Viewable() {
		return false
	}
	ch = ch.latest()
	mine := ch.OwnMember != nil || ch.OwnerID == ch.client.cache.myID()
	return ch.Archived() && !ch.silenced() && (ch.moderates() || mine && !ch.Locked())
}

// Joinable reports whether the bot may join a voice channel, a stage or a thread.
func (ch *Channel) Joinable() bool {
	if ch.GuildID == "" || !ch.Viewable() {
		return false
	}
	switch ch = ch.latest(); {
	case ch.IsThread():
		return ch.OwnMember == nil && !ch.Archived() && (!ch.Locked() || ch.moderates())
	case ch.IsVoiceBased():
		return ch.allowed(rest.PermissionConnect) && !ch.silenced() && !ch.Full()
	}
	return false
}

// Speakable reports whether the bot may talk in a voice channel.
func (ch *Channel) Speakable() bool {
	return ch.Type == ChannelType.GuildVoice && ch.Viewable() && ch.latest().allowed(rest.PermissionConnect|rest.PermissionSpeak) && !ch.silenced()
}

// With a camera on, Fluxer does not let more people in than this.
const cameraLimit = 25

// Full reports whether a voice channel has reached its limit.
func (ch *Channel) Full() bool {
	if ch.client == nil {
		return false
	}
	people, camera := map[Snowflake]bool{}, false
	for _, v := range ch.client.cache.voiceStates(ch.GuildID) {
		if v.ChannelID == ch.ID {
			people[v.ID] = true
			camera = camera || v.SelfVideo
		}
	}
	limit := ch.latest().UserLimit
	if camera && (limit == 0 || limit > cameraLimit) {
		limit = cameraLimit
	}
	return limit > 0 && len(people) >= limit
}

// --- Messages ---

func (m *Message) isMine() bool {
	return m.Author != nil && m.Author.ID != "" && m.Author.ID == m.client.cache.myID()
}

// Editable reports whether the bot may change the message. This only works with its own ones, and not with polls and
// forwarded messages.
func (m *Message) Editable() bool {
	if m.client == nil || !m.isMine() || m.System() || m.Poll != nil || len(m.MessageSnapshots) > 0 {
		return false
	}
	ch := m.Channel()
	return ch.Viewable() && ch.open() && !ch.silenced()
}

// Deletable reports whether the bot may delete the message.
func (m *Message) Deletable() bool {
	if m.client == nil {
		return false
	}
	switch m.Type {
	case MessageType.RecipientAdd, MessageType.RecipientRemove, MessageType.Call, MessageType.ChannelNameChange, MessageType.ChannelIconChange, MessageType.ThreadStarterMessage:
		return false
	}
	ch := m.Channel()
	return ch.Viewable() && (m.isMine() || ch.GuildID != "" && ch.allowed(rest.PermissionManageMessages))
}

// BulkDeletable reports whether the message can be deleted with BulkDelete. Its age does not matter to Fluxer.
func (m *Message) BulkDeletable() bool {
	if m.client == nil {
		return false
	}
	ch := m.Channel()
	return ch.GuildID != "" && ch.Viewable() && ch.allowed(rest.PermissionManageMessages)
}

// Pinnable reports whether the bot may pin the message.
func (m *Message) Pinnable() bool {
	if m.client == nil || m.System() {
		return false
	}
	ch := m.Channel()
	return ch.Viewable() && ch.allowed(rest.PermissionPinMessages) && ch.open()
}

// Crosspostable reports whether the bot may publish the message, see Crosspost.
func (m *Message) Crosspostable() bool {
	if m.client == nil || m.Type != MessageType.Default || m.Poll != nil || len(m.MessageSnapshots) > 0 ||
		m.Flags&(MessageFlags.Crossposted|MessageFlags.IsCrosspost) != 0 {
		return false
	}
	ch := m.Channel()
	if ch.Type != ChannelType.GuildAnnouncement || !ch.Viewable() || !ch.allowed(rest.PermissionSendMessages) {
		return false
	}
	if m.isMine() {
		return !ch.silenced()
	}
	return ch.allowed(rest.PermissionManageMessages)
}

// --- Roles, emojis, stickers, invites ---

// Editable reports whether the bot may change the role. It has to stand below the highest one of the bot.
func (r *Role) Editable() bool {
	if r.client == nil {
		return false
	}
	me := r.client.cache.myself(r.GuildID)
	if me == nil {
		return false
	}
	if me.Guild().OwnerID == me.ID {
		return true
	}
	p, ok := r.client.permissions(me)
	mine := me.Roles.Highest()
	return ok && p&rest.PermissionManageRoles != 0 && mine != nil && mine.ComparePositionTo(r.client.role(r.GuildID, r.ID)) > 0
}

// Deletable reports whether the bot may change and delete the emoji. Own ones need less permission, but only emojis from
// Create and FetchAll know who made them.
func (e *GuildEmoji) Deletable() bool { return e.client.ownsExpression(e.GuildID, e.Author) }

// Deletable reports whether the bot may change and delete the sticker, see GuildEmoji.Deletable.
func (s *Sticker) Deletable() bool { return s.client.ownsExpression(s.GuildID, s.User) }

func (c *Client) ownsExpression(guildID Snowflake, creator *User) bool {
	if c == nil {
		return false
	}
	me := c.cache.myself(guildID)
	if me == nil {
		return false
	}
	need := Permissions(rest.PermissionManageExpressions)
	if creator != nil && creator.ID == me.ID {
		need = rest.PermissionCreateExpressions
	}
	p, ok := c.permissions(me)
	return ok && p&need == need
}

// Deletable reports whether the bot may delete the invite: its own ones, others with permission to manage the guild.
func (i *Invite) Deletable() bool {
	if i.client == nil {
		return false
	}
	if i.Inviter != nil && i.Inviter.ID == i.client.cache.myID() {
		return true
	}
	me := i.client.cache.myself(i.GuildID)
	if me == nil {
		return false
	}
	p, ok := i.client.permissions(me)
	return ok && p&rest.PermissionManageGuild != 0
}
