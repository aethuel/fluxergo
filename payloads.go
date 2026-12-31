package fluxer

import (
	"cmp"
	jsonv2 "encoding/json/v2"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// RawPacket is an event the way it comes from the gateway, the fields have the same names as there.
type RawPacket struct {
	Op int     `json:"op"`
	T  string  `json:"t"` // the name, e.g. "MESSAGE_CREATE"
	S  int64   `json:"s"` // its number within the session
	D  RawJSON `json:"d"`
}

// GatewayRateLimit: the gateway rejected a command because it was sent too often.
type GatewayRateLimit struct {
	Opcode     int     `json:"opcode"`
	RetryAfter float64 `json:"retry_after"` // seconds
	Meta       struct {
		GuildID Snowflake `json:"guild_id"`
		Nonce   string    `json:"nonce"`
	} `json:"meta"`
}

// --- Guilds ---

// guildPayload is everything about a guild. Its settings are partly under "properties" and partly next to the rest.
type guildPayload struct {
	guild *Guild
	data  guildData
}

func (p *guildPayload) read(c *Client, data []byte) error {
	var props []byte
	said := false
	members(data, func(name, v []byte) {
		switch string(name) {
		case "properties":
			props = v
		case "soundboard":
			said = true
		}
	})
	p.guild = &Guild{soundboard: said}
	err := jsonv2.Unmarshal(data, p.guild, c.REST.DecodeOptions())
	if err == nil && props != nil {
		err = jsonv2.Unmarshal(props, p.guild, c.REST.DecodeOptions())
	}
	if err == nil {
		err = jsonv2.Unmarshal(data, &p.data, c.REST.DecodeOptions())
	}
	if err != nil {
		return err
	}
	p.guild.bind(c)
	p.data.bind(c, p.guild.ID)
	if !c.cache.complete() {
		p.guild.loaded = &p.data
	}
	return nil
}

func (d *guildData) bind(c *Client, guild Snowflake) {
	for _, r := range d.Roles {
		r.in(guild).bind(c)
	}
	for _, list := range [][]*Channel{d.Channels, d.Threads} {
		for _, ch := range list {
			ch.GuildID = guild
			ch.bind(c)
		}
	}
	for _, m := range d.Members {
		m.GuildID = guild
		m.bind(c)
	}
	for _, v := range d.VoiceStates {
		v.GuildID = guild
		v.bind(c)
	}
	for _, e := range d.Emojis {
		e.GuildID = guild
		e.bind(c)
	}
	for _, s := range d.Stickers {
		s.GuildID = guild
		s.bind(c)
	}
	for _, s := range d.Sounds {
		s.GuildID = guild
		s.bind(c)
	}
	for _, s := range d.StageInstances {
		s.GuildID = guild
		s.bind(c)
	}
	for _, p := range d.Presences {
		p.GuildID = guild
		p.bind(c)
	}
}

// Nobody is listening while the guilds arrive at the start: what the cache does not keep is not even decoded.
func (c *Client) loadGuild(data []byte) {
	if c.cache.guildless() && !c.keepsUsers() {
		return
	}
	defer func() { // READY can contain many guilds, one that is broken must not cost the others
		if r := recover(); r != nil {
			c.panicked(Events.GuildCreate.Name(), r)
		}
	}()
	if p, ok := decode[guildPayload](c, Events.GuildCreate.info, c.needed(data)); ok {
		c.cache.load(p.guild, &p.data)
	}
}

func (c *Client) needed(data []byte) []byte {
	out := make([]byte, 1, len(data))
	out[0] = '{'
	ok := members(data, func(name, v []byte) {
		keep := true
		switch string(name) {
		case "channels":
			keep = c.cache.has(kindChannels)
		case "threads":
			keep = c.cache.has(kindThreads)
		case "stage_instances":
			keep = c.cache.has(kindStages)
		case "roles":
			keep = c.cache.has(kindRoles)
		case "members": // bots only get themselves
			keep = !c.cache.guildless() || c.keepsUsers()
		case "voice_states":
			keep = c.cache.has(kindVoiceStates)
		case "emojis":
			keep = c.cache.has(kindEmojis)
		case "stickers":
			keep = c.cache.has(kindStickers)
		case "soundboard_sounds":
			keep = c.cache.has(kindSounds)
		case "presences":
			keep = c.cache.has(kindPresences)
		}
		if keep {
			if len(out) > 1 {
				out = append(out, ',')
			}
			out = append(append(append(append(out, '"'), name...), '"', ':'), v...)
		}
	})
	if !ok {
		return data // decode reports the error
	}
	return append(out, '}')
}

// For the gateway, an outage looks like leaving and joining again. Like discord.js, the client tells them apart.
func (c *Client) outage(ev *eventInfo, data []byte) *eventInfo {
	if ev != Events.GuildCreate.info && ev != Events.GuildDelete.info {
		return ev
	}
	var id Snowflake
	down := false
	members(data, func(name, v []byte) {
		switch string(name) {
		case "id":
			id = Snowflake(unquote(v))
		case "unavailable":
			down = string(v) == "true"
		}
	})
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	if ev == Events.GuildDelete.info && down {
		if c.down == nil {
			c.down = make(map[Snowflake]bool)
		}
		c.down[id] = true
		return Events.GuildUnavailable.info
	}
	if ev == Events.GuildCreate.info && c.down[id] {
		ev = Events.GuildAvailable.info
	}
	delete(c.down, id)
	return ev
}

// GuildEmojis are all emojis of a guild after a change.
type GuildEmojis struct {
	GuildID Snowflake               `json:"guild_id"`
	Emojis  Collection[*GuildEmoji] `json:"emojis"`
}

func (g *GuildEmojis) bind(c *Client) {
	for _, e := range g.Emojis {
		e.GuildID = g.GuildID
		e.bind(c)
	}
}

// GuildStickers are all stickers of a guild after a change.
type GuildStickers struct {
	GuildID  Snowflake            `json:"guild_id"`
	Stickers Collection[*Sticker] `json:"stickers"`
}

func (g *GuildStickers) bind(c *Client) {
	for _, s := range g.Stickers {
		s.GuildID = g.GuildID
		s.bind(c)
	}
}

// GuildHealth: a guild is degraded or back to normal.
type GuildHealth struct {
	GuildID  Snowflake `json:"guild_id"`
	Degraded bool      `json:"degraded"`
}

// GuildMembersChunk tells which part of the requested members this is.
type GuildMembersChunk struct {
	Index     int                   `json:"chunk_index"`
	Count     int                   `json:"chunk_count"` // how many parts there are
	NotFound  []Snowflake           `json:"not_found,omitzero"`
	Presences Collection[*Presence] `json:"presences,omitzero"` // only if they were asked for
	Nonce     string                `json:"nonce,omitzero"`
}

type membersData struct {
	GuildMembersChunk
	GuildID Snowflake                `json:"guild_id"`
	Members Collection[*GuildMember] `json:"members"`
}

func (d *membersData) bind(c *Client) {
	for _, m := range d.Members {
		m.GuildID = d.GuildID
		m.bind(c)
	}
	for _, p := range d.Presences {
		p.GuildID = d.GuildID
		p.bind(c)
	}
}

type (
	roleData struct {
		GuildID Snowflake `json:"guild_id"`
		Role    *Role     `json:"role"`
	}
	rolesData struct {
		GuildID Snowflake `json:"guild_id"`
		Roles   []*Role   `json:"roles"`
	}
	roleGone struct {
		GuildID Snowflake `json:"guild_id"`
		RoleID  Snowflake `json:"role_id"`
	}
)

func (d *roleData) bind(c *Client) { d.Role.in(d.GuildID).bind(c) }

func (d *rolesData) bind(c *Client) {
	for _, r := range d.Roles {
		r.in(d.GuildID).bind(c)
	}
}

// --- Channels and threads ---

type channelsData struct {
	GuildID  Snowflake  `json:"guild_id"`
	Channels []*Channel `json:"channels"`
}

func (d *channelsData) bind(c *Client) {
	for _, ch := range d.Channels {
		ch.GuildID = cmp.Or(ch.GuildID, d.GuildID)
		ch.bind(c)
	}
}

// place is where something happened.
type place struct {
	GuildID   Snowflake `json:"guild_id,omitzero"`
	ChannelID Snowflake `json:"channel_id"`
}

func (p place) channel(c *Client) *Channel { return c.channel(p.ChannelID, p.GuildID) }

type pinsData struct {
	place
	LastPin time.Time `json:"last_pin_timestamp,omitzero"`
}

type recipientData struct {
	place
	User *User `json:"user"`
}

// keep adds them to the channel or removes them.
func (d *recipientData) keep(c *Client, added bool) {
	c.cache.changeChannel(d.ChannelID, func(ch *Channel) {
		if ch.Recipients = ch.Recipients.Filter(func(u *User) bool { return u.ID != d.User.ID }); added {
			ch.Recipients = append(ch.Recipients, d.User)
		}
	})
}

func (d *recipientData) bind(c *Client) {
	d.User = c.adopt(d.User)
}

type threadsData struct {
	GuildID    Snowflake       `json:"guild_id"`
	ChannelIDs []Snowflake     `json:"channel_ids"` // the threads of these channels are complete, nil: of all
	Threads    []*Channel      `json:"threads"`
	Members    []*ThreadMember `json:"members"` // the own memberships
}

func (d *threadsData) bind(c *Client) {
	for _, t := range d.Threads {
		t.GuildID = d.GuildID
		t.bind(c)
		for _, m := range d.Members {
			if m.ThreadID == t.ID {
				t.OwnMember = m.in(t)
			}
		}
	}
}

type threadMembersData struct {
	ID               Snowflake       `json:"id"`
	GuildID          Snowflake       `json:"guild_id"`
	MemberCount      int             `json:"member_count"`
	AddedMembers     []*ThreadMember `json:"added_members"`
	RemovedMemberIDs []Snowflake     `json:"removed_member_ids"`
}

func (d *threadMembersData) added(c *Client) Collection[*ThreadMember] {
	thread := c.channel(d.ID, d.GuildID)
	for _, m := range d.AddedMembers {
		m.in(thread)
	}
	return d.AddedMembers
}

func (d *threadMembersData) removed(c *Client) (out Collection[*ThreadMember]) {
	thread := c.channel(d.ID, d.GuildID)
	for _, id := range d.RemovedMemberIDs {
		old := thread.Members.Cache.Get(id)
		if old == nil {
			old = (&ThreadMember{ID: id}).in(thread)
		}
		out = append(out, old)
	}
	return out
}

// --- Messages ---

type messageGone struct {
	place
	ID       Snowflake    `json:"id"`
	AuthorID Snowflake    `json:"author_id,omitzero"`
	Content  string       `json:"content,omitzero"`
	Member   *GuildMember `json:"member,omitzero"`
}

// message is the deleted message, or what Fluxer tells about it if the client has not seen it.
func (d *messageGone) message(c *Client) *Message {
	m := c.message(d.ID, d.ChannelID, d.GuildID)
	if m.partial {
		m.Content, m.Member = d.Content, d.Member
		if m.Author = c.user(d.AuthorID); d.Member != nil {
			d.Member.GuildID = d.GuildID
			d.Member.bind(c)
		}
	}
	return m
}

type messagesGone struct {
	place
	IDs []Snowflake `json:"ids"`
}

func (d *messagesGone) messages(c *Client) (out Collection[*Message]) {
	for _, id := range d.IDs {
		out = append(out, c.message(id, d.ChannelID, d.GuildID))
	}
	return out
}

type reactionData struct {
	place
	MessageID Snowflake    `json:"message_id"`
	UserID    Snowflake    `json:"user_id,omitzero"`
	Emoji     *Emoji       `json:"emoji,omitzero"` // nil if all are gone
	Member    *GuildMember `json:"member,omitzero"`
}

func (d *reactionData) bind(c *Client) {
	if e := d.Emoji; e != nil {
		e.client = c
		e.Animated = e.Animated || e.ID != "" && c.moves(e.ID, d) // the server only says it for the first reaction
	}
	if d.Member != nil {
		d.Member.GuildID = d.GuildID
		d.Member.bind(c)
	}
}

// moves looks up whether an emoji is animated.
func (c *Client) moves(id Snowflake, d *reactionData) bool {
	if m := c.cache.messages.get(d.ChannelID, d.MessageID); m != nil {
		if r := m.Reactions.Cache.Get(id); r != nil {
			return r.Emoji.Animated
		}
	}
	if e := c.cache.read(d.GuildID, func(g *guildCache) *GuildEmoji { return g.emojis.get(id) }); e != nil {
		return e.Animated
	}
	return false
}

func (d *reactionData) user(c *Client) *User {
	if d.Member != nil && d.Member.User != nil {
		return d.Member.User
	}
	return c.user(d.UserID)
}

type voteData struct {
	place
	MessageID Snowflake `json:"message_id"`
	UserID    Snowflake `json:"user_id"`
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
	Flags        int       `json:"flags"` // of threads and forums
}

// Typing is somebody who has started to write.
type Typing struct {
	GuildID   Snowflake
	StartedAt time.Time
	User      *User
	Member    *GuildMember // nil in direct messages, or if the client does not know them
	Channel   *Channel
}

// Guild is the guild, nil in direct messages.
func (t *Typing) Guild() *Guild { return t.Channel.client.guild(t.GuildID) }

// InGuild reports whether it is in a guild and not in direct messages.
func (t *Typing) InGuild() bool { return t.GuildID != "" }

type typingData struct {
	place
	UserID    Snowflake    `json:"user_id"`
	Timestamp int64        `json:"timestamp"` // seconds
	Member    *GuildMember `json:"member,omitzero"`
}

func (d *typingData) bind(c *Client) {
	if d.Member != nil {
		d.Member.GuildID = d.GuildID
		d.Member.bind(c)
	}
}

func typingOf(c *Client, d *typingData) *Typing {
	t := &Typing{GuildID: d.GuildID, StartedAt: time.Unix(d.Timestamp, 0), Member: d.Member, Channel: d.channel(c)}
	if t.Member == nil && d.GuildID != "" {
		t.Member = c.cache.member(d.GuildID, d.UserID)
	}
	if t.Member != nil {
		t.User = t.Member.User
	}
	if t.User == nil {
		t.User = c.user(d.UserID)
	}
	return t
}

// --- Voice ---

// VoiceServer holds the credentials for the voice server (LiveKit).
type VoiceServer struct {
	GuildID       Snowflake `json:"guild_id"`
	ChannelID     Snowflake `json:"channel_id"`
	ConnectionID  string    `json:"connection_id"`
	Endpoint      string    `json:"endpoint"`
	Room          string    `json:"room"`
	Token         string    `json:"token"`
	Shard         RawJSON   `json:"shard"`        // large stages only
	E2EEKey       string    `json:"e2ee_key"`     // set if the channel is encrypted
	P2P           bool      `json:"p2p"`          // direct connection without a voice server
	FluxerVoice   bool      `json:"fluxer_voice"` // Fluxer's new voice server
	RegionID      string    `json:"region_id"`    // only with FluxerVoice, the next one too
	NativeDesktop bool      `json:"native_desktop"`
	// MediaTransport is where the media connection can already be opened while signing in, see Fluxer's documentation. Only with
	// FluxerVoice, and only if the server supports it.
	MediaTransport *VoiceMediaTransport `json:"media_transport"`
	ICEServers     []ICEServer          `json:"ice_servers"` // only with P2P
}

// VoiceMediaTransport is the QUIC address of Fluxer's new voice server.
type VoiceMediaTransport struct {
	Version           int     `json:"v"` // always 1, ignore others
	Hostname          string  `json:"hostname"`
	Port              int     `json:"quic_port"`
	TLSAuthentication RawJSON `json:"quic_tls_authentication"`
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

// --- User accounts ---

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
