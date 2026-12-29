package fluxer

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Guild is a server. What belongs to it is found in its managers, for example guild.Members and guild.Channels.
type Guild struct {
	ID                          Snowflake                        `json:"id"`
	Name                        string                           `json:"name"`
	OwnerID                     Snowflake                        `json:"owner_id"`
	Icon                        string                           `json:"icon,omitzero"`   // see IconURL
	Banner                      string                           `json:"banner,omitzero"` // see BannerURL
	Splash                      string                           `json:"splash,omitzero"` // behind the invite, see SplashURL
	Features                    []string                         `json:"features,omitzero"`
	VanityURLCode               string                           `json:"vanity_url_code,omitzero"`
	AFKChannelID                Snowflake                        `json:"afk_channel_id,omitzero"`
	AFKTimeout                  int                              `json:"afk_timeout,omitzero"` // seconds
	SystemChannelID             Snowflake                        `json:"system_channel_id,omitzero"`
	SystemChannelFlags          rest.SystemChannelFlags          `json:"system_channel_flags,omitzero"` // GuildSystemChannelFlags
	RulesChannelID              Snowflake                        `json:"rules_channel_id,omitzero"`
	VerificationLevel           rest.GuildVerificationLevel      `json:"verification_level,omitzero"`
	ExplicitContentFilter       rest.GuildExplicitContentFilter  `json:"explicit_content_filter,omitzero"`
	DefaultMessageNotifications rest.DefaultMessageNotifications `json:"default_message_notifications,omitzero"`
	MFALevel                    rest.GuildMFALevel               `json:"mfa_level,omitzero"`
	NSFWLevel                   rest.NSFWLevel                   `json:"nsfw_level,omitzero"`
	JoinedAt                    time.Time                        `json:"joined_at,omitzero"` // when the bot came

	MemberCount               int `json:"member_count,omitzero"`               // the client keeps it up to date
	ApproximateMemberCount    int `json:"approximate_member_count,omitzero"`   // only from Fetch
	ApproximatePresenceCount  int `json:"approximate_presence_count,omitzero"` // how many are online, only from Fetch
	MaxStageVideoChannelUsers int `json:"max_stage_video_channel_users,omitzero"`

	Members          GuildMemberManager          `json:"-"`
	Roles            RoleManager                 `json:"-"`
	Channels         GuildChannelManager         `json:"-"`
	Emojis           GuildEmojiManager           `json:"-"`
	Stickers         GuildStickerManager         `json:"-"`
	SoundboardSounds GuildSoundboardSoundManager `json:"-"`
	Bans             GuildBanManager             `json:"-"`
	Invites          GuildInviteManager          `json:"-"`
	VoiceStates      VoiceStateManager           `json:"-"`
	StageInstances   StageInstanceManager        `json:"-"`
	Presences        PresenceManager             `json:"-"`

	// What only Fluxer has.

	OnlineCount                int                                           `json:"online_count,omitzero"` // when the guild was loaded
	StageCounts                []StageCounts                                 `json:"stage_counts,omitzero"` // how many people were on the stages then, see Events.StageCountsUpdate
	OwnPermissions             Permissions                                   `json:"permissions,omitzero"`  // of the own account, only from Guilds.FetchAll
	NSFW                       bool                                          `json:"nsfw,omitzero"`
	ContentWarningLevel        rest.ContentWarningLevel                      `json:"content_warning_level,omitzero"`
	ContentWarningText         string                                        `json:"content_warning_text,omitzero"`
	DisabledOperations         rest.GuildOperations                          `json:"disabled_operations,omitzero"`
	MessageHistoryCutoff       time.Time                                     `json:"message_history_cutoff,omitzero"` // members without permission see nothing older
	SelfAssignableRoleSections []rest.GuildSelfAssignableRoleSectionResponse `json:"self_assignable_role_sections,omitzero"`
	BadgeIDs                   []Snowflake                                   `json:"badge_ids,omitzero"`
	BannerWidth                int                                           `json:"banner_width,omitzero"`
	BannerHeight               int                                           `json:"banner_height,omitzero"`
	SplashWidth                int                                           `json:"splash_width,omitzero"`
	SplashHeight               int                                           `json:"splash_height,omitzero"`
	SplashCardAlignment        rest.GuildExplicitContentFilter               `json:"splash_card_alignment,omitzero"`
	EmbedSplash                string                                        `json:"embed_splash,omitzero"`
	EmbedSplashWidth           int                                           `json:"embed_splash_width,omitzero"`
	EmbedSplashHeight          int                                           `json:"embed_splash_height,omitzero"`
	ThreadsActive              bool                                          `json:"threads_active,omitzero"`
	Soundboard                 bool                                          `json:"soundboard,omitzero"` // the guild has a soundboard, needs Fluxer 2026.1229 or newer. Guilds.Fetch does not tell
	Visiting                   bool                                          `json:"visiting,omitzero"`   // the account only looks around

	unavailable bool
	soundboard  bool       // whether the server said anything about Soundboard
	loaded      *guildData // only in GuildCreate, if the cache does not keep everything
	client      *Client
}

// guildData is what the gateway tells about a guild besides its settings.
type guildData struct {
	Channels       []*Channel         `json:"channels"`
	Threads        []*Channel         `json:"threads"`
	Roles          []*Role            `json:"roles"`
	Members        []*GuildMember     `json:"members"`
	VoiceStates    []*VoiceState      `json:"voice_states"`
	Emojis         []*GuildEmoji      `json:"emojis"`
	Stickers       []*Sticker         `json:"stickers"`
	Sounds         []*SoundboardSound `json:"soundboard_sounds"`
	StageInstances []*StageInstance   `json:"stage_instances"`
	Presences      []*Presence        `json:"presences"`
}

func (g *Guild) key() Snowflake { return g.ID }

func (g *Guild) bind(c *Client) {
	g.client = c
	g.Members = GuildMemberManager{Cache[*GuildMember]{membersOfGuild{g}}, g}
	g.Roles = RoleManager{Cache[*Role]{rolesOfGuild{g}}, g}
	g.Channels = GuildChannelManager{Cache[*Channel]{channelsOfGuild{g}}, g}
	g.Emojis = GuildEmojiManager{Cache[*GuildEmoji]{emojisOfGuild{g}}, g}
	g.Stickers = GuildStickerManager{Cache[*Sticker]{stickersOfGuild{g}}, g}
	g.SoundboardSounds = GuildSoundboardSoundManager{Cache[*SoundboardSound]{soundsOfGuild{g}}, g}
	g.Bans = GuildBanManager{Cache[*GuildBan]{bansOfGuild{g}}, g}
	g.Invites = GuildInviteManager{Cache[*Invite]{invitesOfGuild{g}}, g}
	g.VoiceStates = VoiceStateManager{Cache[*VoiceState]{voiceOfGuild{g}}, g}
	g.StageInstances = StageInstanceManager{Cache[*StageInstance]{stagesOfGuild{g}}, g}
	g.Presences = PresenceManager{Cache[*Presence]{presencesOfGuild{g}}}
}

func (g *Guild) owner() *Client {
	if g == nil {
		return nil
	}
	return g.client
}

func (g *Guild) id() Snowflake {
	if g == nil {
		return ""
	}
	return g.ID
}

// guild returns a guild, even if the client knows nothing but its ID. In direct messages it is nil.
func (c *Client) guild(id Snowflake) *Guild {
	if id == "" {
		return nil
	}
	if c != nil {
		if g := c.cache.guild(id); g != nil {
			return g
		}
	}
	g := &Guild{ID: id}
	g.bind(c)
	return g
}

// String is the name of the guild.
func (g *Guild) String() string { return g.Name }

// Partial reports whether only the ID is known. Fetch gets the rest.
func (g *Guild) Partial() bool { return g.OwnerID == "" }

// Available is false during an outage of the guild.
func (g *Guild) Available() bool { return !g.unavailable }

// CreatedAt is when the guild was made.
func (g *Guild) CreatedAt() time.Time { return g.ID.Time() }

// NameAcronym are the first letters of the name, shown where there is no icon.
func (g *Guild) NameAcronym() string {
	var b strings.Builder
	for _, word := range strings.Fields(strings.ReplaceAll(g.Name, "'s ", " ")) {
		b.WriteString(string([]rune(word)[:1]))
	}
	return b.String()
}

// Partnered reports whether the guild is a partner of the instance.
func (g *Guild) Partnered() bool { return slices.Contains(g.Features, "PARTNERED") }

// Verified reports whether the instance has checked who runs the guild.
func (g *Guild) Verified() bool { return slices.Contains(g.Features, "VERIFIED") }

// ShardID is which of the connections of the bot is responsible for the guild.
func (g *Guild) ShardID() int {
	if g.client == nil {
		return 0
	}
	return ShardIDForGuildID(g.ID, g.client.shardTotal())
}

// IconURL is the address of the icon, "" without one.
func (g *Guild) IconURL(options ...ImageURLOptions) string {
	return g.client.picture(g.Icon, options, "icons", string(g.ID))
}

// BannerURL is the address of the banner, "" without one.
func (g *Guild) BannerURL(options ...ImageURLOptions) string {
	return g.client.picture(g.Banner, options, "banners", string(g.ID))
}

// SplashURL is the address of the picture behind the invite, "" without one.
func (g *Guild) SplashURL(options ...ImageURLOptions) string {
	return g.client.picture(g.Splash, options, "splashes", string(g.ID))
}

// AFKChannel is where members go who do nothing, nil without one.
func (g *Guild) AFKChannel() *Channel { return g.Channels.Cache.Get(g.AFKChannelID) }

// SystemChannel is where the guild welcomes new members, nil without one.
func (g *Guild) SystemChannel() *Channel { return g.Channels.Cache.Get(g.SystemChannelID) }

// RulesChannel is the channel with the rules, nil without one.
func (g *Guild) RulesChannel() *Channel { return g.Channels.Cache.Get(g.RulesChannelID) }

// Fetch asks the server for the current settings.
func (g *Guild) Fetch(ctx context.Context) (*Guild, error) {
	if g.owner() == nil {
		return nil, errNoClient
	}
	return g.client.Guilds.Fetch(ctx, g.ID, FetchOptions{Force: true})
}

// FetchOwner returns the owner of the guild, from the cache if possible.
func (g *Guild) FetchOwner(ctx context.Context, options ...FetchOptions) (*GuildMember, error) {
	if g.OwnerID == "" {
		full, err := g.Fetch(ctx)
		if err != nil {
			return nil, err
		}
		g = full
	}
	return g.Members.Fetch(ctx, g.OwnerID, options...)
}

// Vanity is the invite code a guild has chosen itself.
type Vanity struct {
	Code string `json:"code"`
	Uses int    `json:"uses"`
}

// FetchVanityData fetches the invite code the guild has chosen itself, empty if there is none, and how often it was used.
func (g *Guild) FetchVanityData(ctx context.Context) (*Vanity, error) {
	return g.owner().call[Vanity](ctx, rest.Ops.GetGuildVanityURL, nil, g.ID)
}

// SetVanityCode chooses the invite code of the guild, an empty one removes it. The guild needs the feature VANITY_URL.
func (g *Guild) SetVanityCode(ctx context.Context, code string, reason ...string) error {
	body := edit{struct {
		Code string `json:"code"`
	}{code}}
	return g.owner().run(because(ctx, reason...), rest.Ops.UpdateGuildVanityURL, body, g.ID)
}

// FetchWebhooks fetches all webhooks of the guild.
func (g *Guild) FetchWebhooks(ctx context.Context) (Collection[*Webhook], error) {
	return g.owner().list[Webhook](ctx, rest.Ops.ListGuildWebhooks, nil, g.ID)
}

// GuildEditOptions describe changes to a guild. Only what is set changes, new("") removes something.
type GuildEditOptions struct {
	Name                        *string                           `json:"name,omitzero"`
	Icon                        *string                           `json:"icon,omitzero"` // a file or an address, the same for the next two
	Banner                      *string                           `json:"banner,omitzero"`
	Splash                      *string                           `json:"splash,omitzero"`
	AFKChannel                  *Snowflake                        `json:"afk_channel_id,omitzero"`
	AFKTimeout                  *int                              `json:"afk_timeout,omitzero"` // seconds
	SystemChannel               *Snowflake                        `json:"system_channel_id,omitzero"`
	SystemChannelFlags          *rest.SystemChannelFlags          `json:"system_channel_flags,omitzero"`
	VerificationLevel           *rest.GuildVerificationLevel      `json:"verification_level,omitzero"`
	ExplicitContentFilter       *rest.GuildExplicitContentFilter  `json:"explicit_content_filter,omitzero"`
	DefaultMessageNotifications *rest.DefaultMessageNotifications `json:"default_message_notifications,omitzero"`
	MFALevel                    *rest.GuildMFALevel               `json:"mfa_level,omitzero"`
	Features                    []string                          `json:"features,omitzero"`
	Reason                      string                            `json:"-"`

	NSFWLevel            *rest.NSFWLevel                  `json:"nsfw_level,omitzero"`
	NSFW                 *bool                            `json:"nsfw,omitzero"`
	ContentWarningLevel  *rest.ContentWarningLevel        `json:"content_warning_level,omitzero"`
	ContentWarningText   *string                          `json:"content_warning_text,omitzero"`
	EmbedSplash          *string                          `json:"embed_splash,omitzero"`
	SplashCardAlignment  *rest.GuildExplicitContentFilter `json:"splash_card_alignment,omitzero"` // 0 centers the invite, 1 is left and 2 right
	MessageHistoryCutoff *time.Time                       `json:"-"`                              // members without permission see nothing older, new(time.Time{}) lifts it
	Password             string                           `json:"password,omitzero"`              // user accounts need it for some changes
	MFACode              string                           `json:"mfa_code,omitzero"`              // same here
}

// Edit changes the settings of the guild.
func (g *Guild) Edit(ctx context.Context, options GuildEditOptions) (*Guild, error) {
	c := g.owner()
	if err := c.images(ctx, &options.Icon, &options.Banner, &options.Splash, &options.EmbedSplash); err != nil {
		return nil, err
	}
	body := struct {
		GuildEditOptions
		Cutoff rest.Nullable[time.Time] `json:"message_history_cutoff,omitzero"`
	}{options, timeOrNull(options.MessageHistoryCutoff)}
	return c.call[Guild](because(ctx, options.Reason), rest.Ops.UpdateGuild, edit{body}, g.ID)
}

// SetName renames the guild.
func (g *Guild) SetName(ctx context.Context, name string, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{Name: &name, Reason: first(reason)})
}

// SetIcon changes the icon: a file, an address, or "" to remove it.
func (g *Guild) SetIcon(ctx context.Context, icon string, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{Icon: &icon, Reason: first(reason)})
}

// SetBanner changes the banner: a file, an address, or "" to remove it.
func (g *Guild) SetBanner(ctx context.Context, banner string, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{Banner: &banner, Reason: first(reason)})
}

// SetSplash changes the picture behind the invite: a file, an address, or "" to remove it.
func (g *Guild) SetSplash(ctx context.Context, splash string, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{Splash: &splash, Reason: first(reason)})
}

// SetAFKChannel chooses where members go who do nothing, "" for nowhere.
func (g *Guild) SetAFKChannel[C ChannelResolvable](ctx context.Context, channel C, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{AFKChannel: new(idOf(channel)), Reason: first(reason)})
}

// SetAFKTimeout sets how long members have to do nothing until then. Fluxer only knows some values: 1, 5, 15, 30 and 60
// minutes.
func (g *Guild) SetAFKTimeout(ctx context.Context, d time.Duration, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{AFKTimeout: new(int(d / time.Second)), Reason: first(reason)})
}

// SetSystemChannel chooses where the guild welcomes new members, "" for nowhere.
func (g *Guild) SetSystemChannel[C ChannelResolvable](ctx context.Context, channel C, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{SystemChannel: new(idOf(channel)), Reason: first(reason)})
}

// SetSystemChannelFlags chooses what does not appear there, see GuildSystemChannelFlags.
func (g *Guild) SetSystemChannelFlags(ctx context.Context, flags rest.SystemChannelFlags, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{SystemChannelFlags: &flags, Reason: first(reason)})
}

// SetVerificationLevel sets how much a user has to prove before writing, see GuildVerificationLevel.
func (g *Guild) SetVerificationLevel(ctx context.Context, level rest.GuildVerificationLevel, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{VerificationLevel: &level, Reason: first(reason)})
}

// SetExplicitContentFilter sets whose pictures are checked, see GuildExplicitContentFilter.
func (g *Guild) SetExplicitContentFilter(ctx context.Context, filter rest.GuildExplicitContentFilter, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{ExplicitContentFilter: &filter, Reason: first(reason)})
}

// SetDefaultMessageNotifications sets what members are notified about, see GuildDefaultMessageNotifications.
func (g *Guild) SetDefaultMessageNotifications(ctx context.Context, level rest.DefaultMessageNotifications, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{DefaultMessageNotifications: &level, Reason: first(reason)})
}

// SetMFALevel sets whether moderators need a second factor, see GuildMFALevel.
func (g *Guild) SetMFALevel(ctx context.Context, level rest.GuildMFALevel, reason ...string) (*Guild, error) {
	return g.Edit(ctx, GuildEditOptions{MFALevel: &level, Reason: first(reason)})
}

// DisableInvites stops all invites for now, or lets them work again.
func (g *Guild) DisableInvites(ctx context.Context, disabled bool, reason ...string) (*Guild, error) {
	now, err := g.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return now.setFeature(ctx, "INVITES_DISABLED", disabled, reason)
}

func (g *Guild) setFeature(ctx context.Context, feature string, on bool, reason []string) (*Guild, error) {
	features := slices.DeleteFunc(append([]string{}, g.Features...), func(f string) bool { return f == feature })
	if on {
		features = append(features, feature)
	}
	return g.Edit(ctx, GuildEditOptions{Features: features, Reason: first(reason)})
}

// SetOwner makes somebody else the owner. User accounts have to give their password, bots none.
func (g *Guild) SetOwner[U UserResolvable](ctx context.Context, owner U, password ...string) (*Guild, error) {
	body := &rest.GuildTransferOwnershipWithVerificationRequest{NewOwnerID: idOf(owner)}
	if p := first(password); p != "" {
		body.Password = &p
	}
	return g.owner().call[Guild](ctx, rest.Ops.TransferGuildOwnership, body, g.ID)
}

// Leave makes the bot leave the guild.
func (g *Guild) Leave(ctx context.Context) error {
	return g.owner().run(ctx, rest.Ops.LeaveGuild, struct{}{}, g.ID)
}

// Delete deletes the guild for good. Only its owner can do that. User accounts have to give their password, bots none.
func (g *Guild) Delete(ctx context.Context, password ...string) error {
	body := &rest.GuildDeleteRequest{}
	if p := first(password); p != "" {
		body.Password = &p
	}
	return g.owner().run(ctx, rest.Ops.DeleteGuild, body, g.ID)
}

// --- client.Guilds ---

// GuildManager is client.Guilds.
type GuildManager struct {
	// Cache are the guilds the bot is in.
	Cache  Cache[*Guild]
	client *Client
}

// Fetch returns a guild, from the cache if possible.
func (m *GuildManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*Guild, error) {
	o := first(options)
	if g := m.Cache.Get(id); g != nil && !o.Force {
		return g, nil
	}
	return m.client.fetchGuild(ctx, id)
}

func (c *Client) fetchGuild(ctx context.Context, id Snowflake) (*Guild, error) {
	raw, err := c.call[RawJSON](ctx, rest.Ops.GetGuild, nil, id)
	if err != nil {
		return nil, err
	}
	var p guildPayload
	if err := p.read(c, *raw); err != nil {
		return nil, err
	}
	if c.cache.guild(id) == nil { // otherwise its roles, emojis and stickers would be unknown
		p.guild.loaded = &p.data
	}
	return p.guild, nil
}

// FetchGuildsOptions choose which guilds FetchAll returns. Without any it is all of them.
type FetchGuildsOptions struct {
	Before Snowflake
	After  Snowflake
	Limit  int
}

const guildPage = 200 // the server sends at most this many at once

// FetchAll fetches the guilds of the bot from the server, with the numbers of their members.
func (m *GuildManager) FetchAll(ctx context.Context, options ...FetchGuildsOptions) (Collection[*Guild], error) {
	o := first(options)
	var out Collection[*Guild]
	for {
		size := guildPage
		if o.Limit > 0 {
			size = min(size, o.Limit-len(out))
		}
		page, err := m.client.list[Guild](ctx, rest.Ops.ListGuilds, params("with_counts", "true", "before", string(o.Before), "after", string(o.After), "limit", amount(size)))
		if err != nil {
			return out, err
		}
		for _, g := range page {
			g.MemberCount, g.OnlineCount = max(g.MemberCount, g.ApproximateMemberCount), max(g.OnlineCount, g.ApproximatePresenceCount)
		}
		out = append(out, page...)
		if len(page) < size || o.Before != "" || o.Limit > 0 && len(out) >= o.Limit {
			return out, nil
		}
		o.After = page.Last().ID
	}
}

// GuildCreateOptions describe a new guild. Without channels and roles it gets the usual ones.
type GuildCreateOptions struct {
	Name                        string
	Icon                        string // a file or an address
	VerificationLevel           *rest.GuildVerificationLevel
	DefaultMessageNotifications *rest.DefaultMessageNotifications
	ExplicitContentFilter       *rest.GuildExplicitContentFilter
	Roles                       []PartialRoleData
	Channels                    []PartialChannelData
	AFKTimeout                  int       // seconds
	SystemChannelID             Snowflake // the ID of one of Channels
	SystemChannelFlags          rest.SystemChannelFlags
}

// PartialRoleData is a role of a new guild. The ID is any number, so that channels can refer to it; "0" is @everyone.
type PartialRoleData struct {
	ID           Snowflake
	Name         string
	Color        int
	Hoist        bool
	Mentionable  bool
	Permissions  Permissions
	UnicodeEmoji string
}

// PartialChannelData is a channel of a new guild. The ID is any number, so that others can refer to it.
type PartialChannelData struct {
	ID                   Snowflake
	Type                 rest.ChannelType
	Name                 string
	ParentID             Snowflake // the ID of a category, which has to come before
	Topic                string
	NSFW                 bool
	Bitrate              int
	UserLimit            int
	RateLimitPerUser     int // seconds
	PermissionOverwrites []OverwriteData
}

func setIf[T comparable](v T) rest.Nullable[T] {
	if v == *new(T) {
		return rest.Nullable[T]{}
	}
	return rest.Set(v)
}

func (o GuildCreateOptions) template() *rest.TemplateSerializedGuild {
	if o.Roles == nil && o.Channels == nil && o.VerificationLevel == nil && o.DefaultMessageNotifications == nil && o.ExplicitContentFilter == nil &&
		o.AFKTimeout == 0 && o.SystemChannelID == "" && o.SystemChannelFlags == 0 {
		return nil
	}
	t := &rest.TemplateSerializedGuild{Name: o.Name, Channels: []rest.TemplateChannel{}, Roles: []rest.TemplateRole{}, SystemChannelID: setIf(rest.Scalar(o.SystemChannelID))}
	if o.VerificationLevel != nil {
		t.VerificationLevel = new(float64(*o.VerificationLevel))
	}
	if o.DefaultMessageNotifications != nil {
		t.DefaultMessageNotifications = new(float64(*o.DefaultMessageNotifications))
	}
	if o.ExplicitContentFilter != nil {
		t.ExplicitContentFilter = new(float64(*o.ExplicitContentFilter))
	}
	if o.AFKTimeout > 0 {
		t.AFKTimeout = new(float64(o.AFKTimeout))
	}
	if o.SystemChannelFlags != 0 {
		t.SystemChannelFlags = new(float64(o.SystemChannelFlags))
	}
	for _, r := range o.Roles {
		t.Roles = append(t.Roles, rest.TemplateRole{ID: rest.Scalar(r.ID), Name: rest.Set(r.Name), Color: &r.Color, Hoist: &r.Hoist, Mentionable: &r.Mentionable,
			Permissions: new(decimal(r.Permissions)), UnicodeEmoji: setIf(r.UnicodeEmoji)})
	}
	for i, ch := range o.Channels {
		x := rest.TemplateChannel{ID: rest.Scalar(ch.ID), Type: float64(ch.Type), Name: rest.Set(ch.Name), Position: i, ParentID: setIf(rest.Scalar(ch.ParentID)), Topic: setIf(ch.Topic),
			NSFW: setIf(ch.NSFW), Bitrate: setIf(ch.Bitrate), UserLimit: setIf(ch.UserLimit), RateLimitPerUser: setIf(ch.RateLimitPerUser)}
		var list []rest.TemplateChannelPermissionOverwrite
		for _, w := range ch.PermissionOverwrites {
			list = append(list, rest.TemplateChannelPermissionOverwrite{ID: rest.Scalar(w.ID), Type: decimal(Permissions(w.Type)), Allow: decimal(w.Allow), Deny: decimal(w.Deny)})
		}
		if list != nil {
			x.PermissionOverwrites = rest.Set(list)
		}
		t.Channels = append(t.Channels, x)
	}
	return t
}

// Create creates a guild that belongs to the account.
func (m *GuildManager) Create(ctx context.Context, options GuildCreateOptions) (*Guild, error) {
	icon, err := m.client.image(ctx, options.Icon)
	if err != nil {
		return nil, err
	}
	return m.client.call[Guild](ctx, rest.Ops.CreateGuild, &rest.GuildCreateRequest{Name: options.Name, Icon: setIf(icon), Template: options.template()})
}

// Join joins a guild with the code of an invite. Only user accounts can do that.
func (m *GuildManager) Join(ctx context.Context, inviteCode string) (*Invite, error) {
	return m.client.call[Invite](ctx, rest.Ops.AcceptInvite, nil, Snowflake(inviteCode))
}

type allGuilds struct{ c *Client }

func (v allGuilds) get(id Snowflake) *Guild { return v.c.cache.guild(id) }
func (v allGuilds) values() []*Guild        { return v.c.cache.guildList() }
func (v allGuilds) size() int               { return len(v.c.cache.guildList()) }
