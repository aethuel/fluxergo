package fluxer

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// ErrNoSoundboard: the soundboard is off for the instance, the guild or the call, or the instance is too old for one.
var ErrNoSoundboard = errors.New("fluxer: no soundboard here")

// Where it is off, its routes do not exist. A missing sound or guild has a code of its own.
func soundboardOff(err error) error {
	if IsCode(err, rest.CodeNotFound) {
		return ErrNoSoundboard
	}
	return err
}

// SoundboardSound is a short sound that everybody in a voice channel can hear. Every instance has some, guilds add their own.
type SoundboardSound struct {
	SoundID   Snowflake `json:"sound_id"`
	GuildID   Snowflake `json:"guild_id,omitzero"` // empty for a sound every instance has
	Name      string    `json:"name"`
	Volume    float64   `json:"volume"`              // from 0 to 1
	EmojiID   Snowflake `json:"emoji_id,omitzero"`   // see Emoji
	EmojiName string    `json:"emoji_name,omitzero"` // one like 🦆
	Available bool      `json:"available"`           // false if the guild has more than it may have
	User      *User     `json:"user,omitzero"`       // who made it, nil if that is not known
	UserID    Snowflake `json:"user_id,omitzero"`    // the same, always known

	partial bool
	client  *Client
}

func (s *SoundboardSound) key() Snowflake { return s.SoundID }

func (s *SoundboardSound) bind(c *Client) {
	s.client = c
	if s.User = c.adopt(s.User); s.User != nil {
		s.UserID = s.User.ID
	} else if s.UserID != "" {
		s.User = c.user(s.UserID)
	}
}

// String is the name.
func (s *SoundboardSound) String() string { return s.Name }

// Partial reports whether only the ID is known.
func (s *SoundboardSound) Partial() bool { return s.partial }

// CreatedAt is when the sound was made.
func (s *SoundboardSound) CreatedAt() time.Time { return s.SoundID.Time() }

// Emoji is the emoji next to the name, nil without one.
func (s *SoundboardSound) Emoji() *Emoji {
	switch {
	case s.EmojiID != "":
		if e := s.Guild(); e != nil {
			if known := e.Emojis.Cache.Get(s.EmojiID); known != nil {
				return &known.Emoji
			}
		}
	case s.EmojiName == "":
		return nil
	}
	return &Emoji{ID: s.EmojiID, Name: s.EmojiName, client: s.client}
}

// URL is the address of the sound, see Client.Download.
func (s *SoundboardSound) URL() string {
	if s.client == nil || s.client.REST.Known() == nil {
		return ""
	}
	return s.client.REST.Known().Media + "/soundboard-sounds/" + string(s.SoundID)
}

// Guild is the guild of the sound, nil for one every instance has.
func (s *SoundboardSound) Guild() *Guild { return s.client.guild(s.GuildID) }

func (s *SoundboardSound) manager() GuildSoundboardSoundManager {
	if g := s.Guild(); g != nil {
		return g.SoundboardSounds
	}
	return GuildSoundboardSoundManager{}
}

// Fetch asks the server for the current state.
func (s *SoundboardSound) Fetch(ctx context.Context) (*SoundboardSound, error) {
	return s.manager().Fetch(ctx, s.SoundID, FetchOptions{Force: true})
}

// Edit changes the sound.
func (s *SoundboardSound) Edit(ctx context.Context, options GuildSoundboardSoundEditOptions) (*SoundboardSound, error) {
	return s.manager().Edit(ctx, s.SoundID, options)
}

// Delete deletes the sound.
func (s *SoundboardSound) Delete(ctx context.Context, reason ...string) error {
	return s.manager().Delete(ctx, s.SoundID, reason...)
}

// --- guild.SoundboardSounds ---

// GuildSoundboardSoundManager is guild.SoundboardSounds.
type GuildSoundboardSoundManager struct {
	// Cache are the sounds of the guild.
	Cache Cache[*SoundboardSound]
	guild *Guild
}

func (m GuildSoundboardSoundManager) from(s *SoundboardSound, err error) (*SoundboardSound, error) {
	if err != nil {
		return nil, soundboardOff(err)
	}
	s.GuildID = m.guild.id()
	return s, nil
}

// GuildSoundboardSoundCreateOptions describe a new sound.
type GuildSoundboardSoundCreateOptions struct {
	File      string // MP3 or Ogg, at most 5.2 seconds and 512 KB: a file or an address
	Name      string
	Volume    *float64 // from 0 to 1, without it 1
	EmojiID   Snowflake
	EmojiName string // one like 🦆, instead of EmojiID
	Reason    string
}

// Create creates a sound.
func (m GuildSoundboardSoundManager) Create(ctx context.Context, options GuildSoundboardSoundCreateOptions) (*SoundboardSound, error) {
	c := m.guild.owner()
	sound, err := c.sound(ctx, options.File)
	if err != nil {
		return nil, err
	}
	return m.from(c.call[SoundboardSound](because(ctx, options.Reason), rest.Ops.CreateGuildSoundboardSound, struct {
		Name      string    `json:"name"`
		Sound     string    `json:"sound"`
		Volume    *float64  `json:"volume,omitzero"`
		EmojiID   Snowflake `json:"emoji_id,omitzero"`
		EmojiName string    `json:"emoji_name,omitzero"`
	}{options.Name, sound, options.Volume, options.EmojiID, options.EmojiName}, m.guild.id()))
}

// Fetch returns a sound, from the cache if possible. IsNotFound means that there is no such sound.
func (m GuildSoundboardSoundManager) Fetch[S SoundboardSoundResolvable](ctx context.Context, sound S, options ...FetchOptions) (*SoundboardSound, error) {
	id, o := idOf(sound), first(options)
	if s := m.Cache.Get(id); s != nil && !o.Force {
		return s, nil
	}
	c := m.guild.owner()
	s, err := m.from(c.call[SoundboardSound](ctx, rest.Ops.GetGuildSoundboardSound, nil, m.guild.id(), id))
	if err == nil && o.keeps() {
		c.cache.putSounds(m.guild.id(), s)
	}
	return s, err
}

// FetchAll fetches all sounds of the guild.
func (m GuildSoundboardSoundManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*SoundboardSound], error) {
	c := m.guild.owner()
	all, err := c.call[struct {
		Items Collection[*SoundboardSound] `json:"items"`
	}](ctx, rest.Ops.ListGuildSoundboardSounds, nil, m.guild.id())
	if err != nil {
		return nil, soundboardOff(err)
	}
	for _, s := range all.Items {
		s.GuildID = m.guild.id()
		s.bind(c)
	}
	if first(options).keeps() {
		c.cache.setSounds(m.guild.id(), all.Items)
	}
	return all.Items, nil
}

// GuildSoundboardSoundEditOptions describe changes to a sound. Only what is set changes. A new emoji replaces the old one,
// new("") removes it.
type GuildSoundboardSoundEditOptions struct {
	Name      *string    `json:"name,omitzero"`
	Volume    *float64   `json:"volume,omitzero"`
	EmojiID   *Snowflake `json:"emoji_id,omitzero"`
	EmojiName *string    `json:"emoji_name,omitzero"`
	Reason    string     `json:"-"`
}

// Edit changes a sound.
func (m GuildSoundboardSoundManager) Edit[S SoundboardSoundResolvable](ctx context.Context, sound S, options GuildSoundboardSoundEditOptions) (*SoundboardSound, error) {
	return m.from(m.guild.owner().call[SoundboardSound](because(ctx, options.Reason), rest.Ops.UpdateGuildSoundboardSound, edit{options}, m.guild.id(), idOf(sound)))
}

// Delete deletes a sound.
func (m GuildSoundboardSoundManager) Delete[S SoundboardSoundResolvable](ctx context.Context, sound S, reason ...string) error {
	return soundboardOff(m.guild.owner().run(because(ctx, reason...), rest.Ops.DeleteGuildSoundboardSound, nil, m.guild.id(), idOf(sound)))
}

// --- Playing ---

// FetchDefaultSoundboardSounds fetches the sounds every instance has.
func (c *Client) FetchDefaultSoundboardSounds(ctx context.Context) (Collection[*SoundboardSound], error) {
	all, err := c.list[SoundboardSound](ctx, rest.Ops.ListDefaultSoundboardSounds, nil)
	return all, soundboardOff(err)
}

// SendSoundboardSoundOptions say which sound to play, if there is no SoundboardSound at hand.
type SendSoundboardSoundOptions struct {
	SoundID Snowflake
	GuildID Snowflake // where the sound is from, may be left out
}

// SendSoundboardSound plays a sound in this voice channel. The bot has to be in it, and be neither muted by others nor deaf. Bots are deaf
// unless they join with SelfDeaf: new(false). Since Fluxer 2026.1229 it is ErrNoSoundboard in every call on LiveKit.
func (ch *Channel) SendSoundboardSound[S *SoundboardSound | SendSoundboardSoundOptions](ctx context.Context, sound S) error {
	var o SendSoundboardSoundOptions
	switch s := any(sound).(type) {
	case *SoundboardSound:
		o = SendSoundboardSoundOptions{s.SoundID, s.GuildID}
	case SendSoundboardSoundOptions:
		o = s
	}
	return soundboardOff(ch.client.run(ctx, rest.Ops.SendSoundboardSound, struct {
		SoundID Snowflake `json:"sound_id"`
		GuildID Snowflake `json:"source_guild_id,omitzero"`
	}{o.SoundID, o.GuildID}, ch.ID))
}

// FetchSoundboardSounds fetches the sounds of several guilds at once, by the ID of the guild. A guild the bot is not in
// never answers, so ctx should end at some point.
func (m *GuildManager) FetchSoundboardSounds(ctx context.Context, guildIDs ...Snowflake) (map[Snowflake]Collection[*SoundboardSound], error) {
	c := m.client
	// The gateway closes the connection when it is asked for something it does not have.
	info, err := c.REST.GetWellKnownFluxer(ctx)
	if err != nil {
		return nil, err
	}
	if !info.Features.Soundboard {
		return nil, ErrNoSoundboard
	}
	byShard, missing := map[*shard][]Snowflake{}, map[Snowflake]bool{}
	for _, id := range guildIDs {
		s := c.shardFor(id)
		if s == nil {
			return nil, ErrNotConnected
		}
		if !missing[id] {
			byShard[s], missing[id] = append(byShard[s], id), true
		}
	}
	type answer struct {
		guild  Snowflake
		sounds Collection[*SoundboardSound]
	}
	answers := make(chan answer, len(missing))
	defer c.Watch(Events.SoundboardSounds, func(sounds Collection[*SoundboardSound], g *Guild) {
		select {
		case answers <- answer{g.ID, sounds}:
		case <-ctx.Done():
		}
	})()
	for s, ids := range byShard {
		if err := s.command(ctx, opSoundboard, map[string]any{"guild_ids": ids}); err != nil {
			return nil, err
		}
	}
	out := make(map[Snowflake]Collection[*SoundboardSound], len(missing))
	for len(missing) > 0 {
		select {
		case a := <-answers:
			if missing[a.guild] {
				out[a.guild] = a.sounds
				c.cache.setSounds(a.guild, a.sounds)
				delete(missing, a.guild)
			}
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
	return out, nil
}

// VoiceChannelEffect is something that was just played in the voice channel the bot is in.
type VoiceChannelEffect struct {
	ChannelID     Snowflake `json:"channel_id"`
	GuildID       Snowflake `json:"guild_id,omitzero"` // empty in a call
	UserID        Snowflake `json:"user_id"`
	SoundID       Snowflake `json:"sound_id,omitzero"`
	SoundVolume   float64   `json:"sound_volume,omitzero"`
	Emoji         *Emoji    `json:"emoji,omitzero"`
	AnimationType *int      `json:"animation_type,omitzero"` // VoiceChannelEffectSendAnimationType, nil for a sound of the soundboard
	AnimationID   int       `json:"animation_id,omitzero"`

	client *Client
}

func (e *VoiceChannelEffect) bind(c *Client) {
	e.client = c
	if e.Emoji != nil {
		e.Emoji.client = c
	}
}

// Guild is the guild, nil in a call.
func (e *VoiceChannelEffect) Guild() *Guild { return e.client.guild(e.GuildID) }

// Channel is the voice channel.
func (e *VoiceChannelEffect) Channel() *Channel { return e.client.channel(e.ChannelID, e.GuildID) }

// User is who played it. If the client does not know them, only the ID is set.
func (e *VoiceChannelEffect) User() *User { return e.client.user(e.UserID) }

// SoundboardSound is the sound, nil if it is not from this guild.
func (e *VoiceChannelEffect) SoundboardSound() *SoundboardSound {
	if g := e.Guild(); g != nil {
		return g.SoundboardSounds.Cache.Get(e.SoundID)
	}
	return nil
}

// --- Events ---

type soundsData struct {
	GuildID Snowflake                    `json:"guild_id"`
	Sounds  Collection[*SoundboardSound] `json:"soundboard_sounds"`
}

func (d *soundsData) bind(c *Client) {
	for _, s := range d.Sounds {
		s.GuildID = d.GuildID
		s.bind(c)
	}
}

func soundsOf(c *Client, d *soundsData) func(func(Collection[*SoundboardSound], *Guild)) {
	return two(d.Sounds, c.guild(d.GuildID))
}

func (c *cache) sound(guild, id Snowflake) *SoundboardSound {
	return c.read(guild, func(e *guildCache) *SoundboardSound { return e.sounds.get(id) })
}

func (c *cache) putSounds(guild Snowflake, list ...*SoundboardSound) {
	c.write(guild, kindSounds, func(e *guildCache) {
		for _, s := range list {
			e.sounds.put(s)
		}
		e.sounds.trim(c.limit(kindSounds), nil)
	})
}

func (c *cache) setSounds(guild Snowflake, list []*SoundboardSound) {
	c.write(guild, kindSounds, func(e *guildCache) { fill(c, &e.sounds, kindSounds, slices.Clone(list)) })
}

func (c *cache) removeSound(guild, id Snowflake) {
	c.write(guild, kindSounds, func(e *guildCache) { e.sounds.remove(id) })
}
