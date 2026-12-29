package fluxer

import (
	"context"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// VoiceState tells in which voice channel somebody is and what they do there.
type VoiceState struct {
	GuildID                 Snowflake `json:"guild_id,omitzero"`
	ChannelID               Snowflake `json:"channel_id,omitzero"` // empty: in none
	ID                      Snowflake `json:"user_id"`             // of the user
	SessionID               string    `json:"session_id,omitzero"`
	ServerMute              bool      `json:"mute,omitzero"` // muted by a moderator
	ServerDeaf              bool      `json:"deaf,omitzero"`
	SelfMute                bool      `json:"self_mute,omitzero"`
	SelfDeaf                bool      `json:"self_deaf,omitzero"`
	SelfVideo               bool      `json:"self_video,omitzero"`  // the camera is on
	Streaming               bool      `json:"self_stream,omitzero"` // shares the screen
	Suppress                bool      `json:"suppress,omitzero"`    // on a stage: only listens
	RequestToSpeakTimestamp time.Time `json:"request_to_speak_timestamp,omitzero"`

	// What only Fluxer has.

	ConnectionID string   `json:"connection_id,omitzero"` // somebody can be there with several devices
	Mobile       bool     `json:"is_mobile,omitzero"`
	E2EECapable  bool     `json:"e2ee_capable,omitzero"`
	P2P          bool     `json:"p2p,omitzero"`
	FluxerVoice  bool     `json:"fluxer_voice,omitzero"`       // they are on Fluxer's new voice server
	Viewing      []string `json:"viewer_stream_keys,omitzero"` // streams they are watching
	Version      int      `json:"version,omitzero"`
	Expired      bool     `json:"expired,omitzero"` // they never reached the voice server, so they are out again

	voiceStateData
	member *GuildMember
	client *Client
}

type voiceStateData struct {
	RawMember *GuildMember `json:"member,omitzero"`
}

func (v *VoiceState) key() Snowflake { return v.ID }

func (v *VoiceState) bind(c *Client) {
	v.client = c
	if v.RawMember != nil {
		v.RawMember.GuildID = v.GuildID
		v.RawMember.bind(c)
		v.member = v.RawMember
	}
}

func (v *VoiceState) sameDevice(o *VoiceState) bool {
	return v.ID == o.ID && v.ConnectionID == o.ConnectionID
}

// Guild is the guild, nil in direct messages.
func (v *VoiceState) Guild() *Guild { return v.client.guild(v.GuildID) }

// Channel is the voice channel, nil if they are in none.
func (v *VoiceState) Channel() *Channel {
	if v.ChannelID == "" {
		return nil
	}
	return v.client.channel(v.ChannelID, v.GuildID)
}

// Member is who this is about, nil if the client does not know them.
func (v *VoiceState) Member() *GuildMember {
	if v.client != nil && v.GuildID != "" {
		if m := v.client.cache.member(v.GuildID, v.ID); m != nil {
			return m
		}
	}
	return v.member
}

// Mute reports whether nobody hears them, no matter who has muted them.
func (v *VoiceState) Mute() bool { return v.ServerMute || v.SelfMute }

// Deaf reports whether they hear nobody.
func (v *VoiceState) Deaf() bool { return v.ServerDeaf || v.SelfDeaf }

func (v *VoiceState) change(ctx context.Context, o GuildMemberEditOptions, reason []string) error {
	if v.client == nil {
		return errNoClient
	}
	o.Reason = first(reason)
	_, err := v.Guild().Members.Edit(ctx, v.ID, o)
	return err
}

// SetMute mutes them for everybody, or lifts it.
func (v *VoiceState) SetMute(ctx context.Context, mute bool, reason ...string) error {
	return v.change(ctx, GuildMemberEditOptions{Mute: &mute}, reason)
}

// SetDeaf keeps them from hearing the others, or lifts it.
func (v *VoiceState) SetDeaf(ctx context.Context, deaf bool, reason ...string) error {
	return v.change(ctx, GuildMemberEditOptions{Deaf: &deaf}, reason)
}

// SetChannel moves them to another voice channel. They have to be in one.
func (v *VoiceState) SetChannel[C ChannelResolvable](ctx context.Context, channel C, reason ...string) error {
	return v.change(ctx, GuildMemberEditOptions{Channel: new(idOf(channel))}, reason)
}

// Disconnect removes them from their voice channel.
func (v *VoiceState) Disconnect(ctx context.Context, reason ...string) error {
	return v.change(ctx, GuildMemberEditOptions{Channel: new(Snowflake(""))}, reason)
}

// VoiceStateEditOptions describe changes on a stage.
type VoiceStateEditOptions struct {
	RequestToSpeak *bool // raise or lower the own hand, only for the bot itself
	Suppressed     *bool // new(false) lets them speak, new(true) makes them listen
	Silent         bool  // accept an invitation to speak without the message in the chat, only for user accounts
}

// Edit changes what they can do on a stage.
func (v *VoiceState) Edit(ctx context.Context, options VoiceStateEditOptions) error {
	if v.client == nil {
		return errNoClient
	}
	if v.ID != v.client.cache.myID() {
		return v.client.run(ctx, rest.Ops.UpdateUserVoiceState, &rest.VoiceStateUpdateUserRequest{ChannelID: v.ChannelID, Suppress: options.Suppressed}, v.GuildID, v.ID)
	}
	body := &rest.VoiceStateUpdateSelfRequest{ChannelID: v.ChannelID, Suppress: options.Suppressed}
	if options.Silent {
		body.Silent = &options.Silent
	}
	if r := options.RequestToSpeak; r != nil {
		if body.RequestToSpeakTimestamp = rest.Null[time.Time](); *r {
			body.RequestToSpeakTimestamp = rest.Set(time.Now().UTC())
		}
	}
	return v.client.run(ctx, rest.Ops.UpdateCurrentUserVoiceState, body, v.GuildID)
}

// SetRequestToSpeak raises the bot's hand on a stage, or lowers it.
func (v *VoiceState) SetRequestToSpeak(ctx context.Context, request bool) error {
	return v.Edit(ctx, VoiceStateEditOptions{RequestToSpeak: &request})
}

// SetSuppressed makes somebody on a stage listen, or lets them speak. Bots can speak at once, people first get asked whether
// they want to.
func (v *VoiceState) SetSuppressed(ctx context.Context, suppressed bool) error {
	return v.Edit(ctx, VoiceStateEditOptions{Suppressed: &suppressed})
}

// Fetch asks the server for the current state.
func (v *VoiceState) Fetch(ctx context.Context) (*VoiceState, error) {
	if v.client == nil {
		return nil, errNoClient
	}
	return v.Guild().VoiceStates.Fetch(ctx, v.ID, FetchOptions{Force: true})
}

// VoiceStateManager is guild.VoiceStates.
type VoiceStateManager struct {
	// Cache is who is in the voice channels of the guild, by the ID of the user. Somebody with several devices is in it
	// several times.
	Cache Cache[*VoiceState]
	guild *Guild
}

// Fetch returns the voice state of somebody, from the cache if possible. IsNotFound means that they are in no channel.
func (m VoiceStateManager) Fetch[U UserResolvable](ctx context.Context, user U, options ...FetchOptions) (*VoiceState, error) {
	id := idOf(user)
	if v := m.Cache.Get(id); v != nil && !first(options).Force {
		return v, nil
	}
	v, err := m.guild.owner().call[VoiceState](ctx, rest.Ops.GetUserVoiceState, nil, m.guild.id(), id)
	if err == nil && v.GuildID == "" {
		v.GuildID = m.guild.id()
	}
	return v, err
}

// --- Stages ---

// StageInstance is what is going on on a stage right now.
type StageInstance struct {
	ID                    Snowflake                      `json:"id"`
	GuildID               Snowflake                      `json:"guild_id"`
	ChannelID             Snowflake                      `json:"channel_id"`
	Topic                 string                         `json:"topic"`
	PrivacyLevel          rest.StageInstancePrivacyLevel `json:"privacy_level"` // StageInstancePrivacyLevel
	DiscoverableDisabled  bool                           `json:"discoverable_disabled,omitzero"`
	GuildScheduledEventID Snowflake                      `json:"guild_scheduled_event_id,omitzero"`

	client *Client
}

func (s *StageInstance) key() Snowflake { return s.ID }
func (s *StageInstance) bind(c *Client) { s.client = c }

// CreatedAt is when it started.
func (s *StageInstance) CreatedAt() time.Time { return s.ID.Time() }

// Guild is the guild of the stage.
func (s *StageInstance) Guild() *Guild { return s.client.guild(s.GuildID) }

// Channel is the channel of the stage.
func (s *StageInstance) Channel() *Channel { return s.client.channel(s.ChannelID, s.GuildID) }

// Edit changes the topic or who can see it.
func (s *StageInstance) Edit(ctx context.Context, options StageInstanceEditOptions) (*StageInstance, error) {
	return s.client.editStage(ctx, s.ChannelID, options)
}

// SetTopic changes the topic.
func (s *StageInstance) SetTopic(ctx context.Context, topic string) (*StageInstance, error) {
	return s.Edit(ctx, StageInstanceEditOptions{Topic: &topic})
}

// Delete ends it.
func (s *StageInstance) Delete(ctx context.Context) error { return s.client.endStage(ctx, s.ChannelID) }

// StageInstanceCreateOptions say what is going on on the stage.
type StageInstanceCreateOptions struct {
	Topic                 string                         `json:"topic"`
	PrivacyLevel          rest.StageInstancePrivacyLevel `json:"privacy_level,omitzero"`           // StageInstancePrivacyLevel
	SendStartNotification bool                           `json:"send_start_notification,omitzero"` // tell everybody that it starts
}

// StageInstanceEditOptions describe changes to it.
type StageInstanceEditOptions struct {
	Topic        *string                         `json:"topic,omitzero"`
	PrivacyLevel *rest.StageInstancePrivacyLevel `json:"privacy_level,omitzero"`
}

func (c *Client) startStage(ctx context.Context, channel Snowflake, o StageInstanceCreateOptions) (*StageInstance, error) {
	return c.call[StageInstance](ctx, rest.Ops.CreateStageInstance, struct {
		ChannelID Snowflake `json:"channel_id"`
		StageInstanceCreateOptions
	}{channel, o})
}

func (c *Client) editStage(ctx context.Context, channel Snowflake, o StageInstanceEditOptions) (*StageInstance, error) {
	return c.call[StageInstance](ctx, rest.Ops.UpdateStageInstance, o, channel)
}

func (c *Client) endStage(ctx context.Context, channel Snowflake) error {
	return c.run(ctx, rest.Ops.DeleteStageInstance, struct{}{}, channel)
}

// CreateStageInstance opens this stage for an audience.
func (ch *Channel) CreateStageInstance(ctx context.Context, options StageInstanceCreateOptions) (*StageInstance, error) {
	return ch.client.startStage(ctx, ch.ID, options)
}

// StageInstance is what is going on on this stage, nil if nothing is.
func (ch *Channel) StageInstance() *StageInstance {
	if ch.client == nil {
		return nil
	}
	return ch.Guild().StageInstances.Cache.Find(func(s *StageInstance) bool { return s.ChannelID == ch.ID })
}

// StageInstanceManager is guild.StageInstances.
type StageInstanceManager struct {
	// Cache is what is going on on the stages of the guild.
	Cache Cache[*StageInstance]
	guild *Guild
}

// Create opens a stage for an audience.
func (m StageInstanceManager) Create[C ChannelResolvable](ctx context.Context, channel C, options StageInstanceCreateOptions) (*StageInstance, error) {
	return m.guild.owner().startStage(ctx, idOf(channel), options)
}

// Fetch returns what is going on on a stage, from the cache if possible. IsNotFound means that nobody has started anything.
func (m StageInstanceManager) Fetch[C ChannelResolvable](ctx context.Context, channel C, options ...FetchOptions) (*StageInstance, error) {
	id := idOf(channel)
	if s := m.Cache.Find(func(s *StageInstance) bool { return s.ChannelID == id }); s != nil && !first(options).Force {
		return s, nil
	}
	return m.guild.owner().call[StageInstance](ctx, rest.Ops.GetStageInstance, nil, id)
}

// Edit changes the topic of a stage or who can see it.
func (m StageInstanceManager) Edit[C ChannelResolvable](ctx context.Context, channel C, options StageInstanceEditOptions) (*StageInstance, error) {
	return m.guild.owner().editStage(ctx, idOf(channel), options)
}

// Delete ends what is going on on a stage.
func (m StageInstanceManager) Delete[C ChannelResolvable](ctx context.Context, channel C) error {
	return m.guild.owner().endStage(ctx, idOf(channel))
}

// --- Presences ---

// Presence is whether somebody is online, and their status text.
type Presence struct {
	GuildID      Snowflake      `json:"guild_id,omitzero"`
	User         *User          `json:"user"`
	Status       PresenceStatus `json:"status"` // PresenceUpdateStatus
	AFK          bool           `json:"afk,omitzero"`
	Mobile       bool           `json:"mobile,omitzero"`
	CustomStatus *CustomStatus  `json:"custom_status,omitzero"` // nil without one

	client *Client
}

// CustomStatus is the status text of a user.
type CustomStatus struct {
	Text          string    `json:"text"`
	EmojiID       Snowflake `json:"emoji_id,omitzero"`
	EmojiName     string    `json:"emoji_name,omitzero"`
	EmojiAnimated bool      `json:"emoji_animated,omitzero"`
	ExpiresAt     time.Time `json:"expires_at,omitzero"`
}

func (p *Presence) key() Snowflake {
	if p.User == nil {
		return ""
	}
	return p.User.ID
}

func (p *Presence) bind(c *Client) {
	p.client = c
	if p.User = c.adopt(p.User); p.User != nil && p.User.Partial() { // the gateway may only tell the ID
		p.User = c.user(p.User.ID)
	}
}

func (p *Presence) sameAs(o *Presence) bool {
	return p.Status == o.Status && p.AFK == o.AFK && p.Mobile == o.Mobile && equal(p.CustomStatus, o.CustomStatus)
}

// Guild is the guild this was noticed in.
func (p *Presence) Guild() *Guild { return p.client.guild(p.GuildID) }

// Member is the same person as a member of the guild, nil if the client does not know them.
func (p *Presence) Member() *GuildMember {
	if p.client == nil {
		return nil
	}
	return p.client.cache.member(p.GuildID, p.key())
}

// PresenceManager is guild.Presences.
type PresenceManager struct {
	// Cache is who is online, as far as the client knows. Bots have to ask, see FetchMembersOptions.WithPresences.
	Cache Cache[*Presence]
}
