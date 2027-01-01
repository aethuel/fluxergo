package fluxer

import (
	"context"
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// GuildMember is a user as a member of a guild. In a text it becomes a mention.
type GuildMember struct {
	memberData
	ID                         Snowflake              `json:"-"` // the same as User.ID
	GuildID                    Snowflake              `json:"guild_id,omitzero"`
	User                       *User                  `json:"user,omitzero"`
	Nickname                   string                 `json:"nick,omitzero"`
	Avatar                     string                 `json:"avatar,omitzero"` // only for this guild, see DisplayAvatarURL
	Banner                     string                 `json:"banner,omitzero"`
	AccentColor                int                    `json:"accent_color,omitzero"`
	JoinedAt                   time.Time              `json:"joined_at,omitzero"`
	CommunicationDisabledUntil time.Time              `json:"communication_disabled_until,omitzero"` // see Timeout
	Roles                      GuildMemberRoleManager `json:"-"`

	client *Client
}

type memberData struct {
	RoleIDs           []Snowflake                         `json:"roles,omitzero"`
	Muted             bool                                `json:"mute,omitzero"` // see VoiceState.ServerMute
	Deafened          bool                                `json:"deaf,omitzero"`
	MentionFlags      *rest.LegacyMentionReplyPreferences `json:"mention_flags,omitzero"`
	MentionReplyFlags *rest.MentionReplyPreferences       `json:"mention_reply_flags,omitzero"`
	ProfileFlags      *rest.GuildMemberProfileFlags       `json:"profile_flags,omitzero"`
}

func (m *GuildMember) key() Snowflake { return m.ID }

func (m *GuildMember) bind(c *Client) {
	m.client = c
	m.Roles.Cache.src = rolesOfMember{m}
	if m.User != nil {
		m.User = c.adopt(m.User)
		m.ID = m.User.ID
	}
}

// sameAs: only the account may have changed.
func (m *GuildMember) sameAs(o *GuildMember) bool {
	return m.Nickname == o.Nickname && m.Avatar == o.Avatar && m.Banner == o.Banner && m.AccentColor == o.AccentColor &&
		m.JoinedAt.Equal(o.JoinedAt) && m.CommunicationDisabledUntil.Equal(o.CommunicationDisabledUntil) && slices.Equal(m.RoleIDs, o.RoleIDs) &&
		m.Muted == o.Muted && m.Deafened == o.Deafened && equal(m.MentionFlags, o.MentionFlags) && equal(m.MentionReplyFlags, o.MentionReplyFlags) &&
		equal(m.ProfileFlags, o.ProfileFlags)
}

func equal[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// member makes one of which only the IDs are known.
func (c *Client) partialMember(guild Snowflake, user *User) *GuildMember {
	m := &GuildMember{GuildID: guild, User: user}
	m.bind(c)
	return m
}

// String is the text that mentions the member.
func (m *GuildMember) String() string { return UserMention(m.ID) }

// Partial reports whether only the user is known. Fetch gets the rest.
func (m *GuildMember) Partial() bool { return m.JoinedAt.IsZero() }

// Guild is the guild of the member. If the client does not know it, only its ID is set.
func (m *GuildMember) Guild() *Guild { return m.client.guild(m.GuildID) }

// DisplayName is the nickname, or else the display name of the user.
func (m *GuildMember) DisplayName() string {
	if m.Nickname != "" || m.User == nil {
		return m.Nickname
	}
	return m.User.DisplayName()
}

// DisplayColor is the color the name has in the chat, 0 without one.
func (m *GuildMember) DisplayColor() int {
	if r := m.Roles.Color(); r != nil {
		return r.Color
	}
	return 0
}

// DisplayHexColor is the DisplayColor as a text, for example "#5865f2".
func (m *GuildMember) DisplayHexColor() string { return hexOf(m.DisplayColor()) }

// AvatarURL is the address of the avatar for this guild, "" without one.
func (m *GuildMember) AvatarURL(options ...ImageURLOptions) string {
	return m.client.picture(m.Avatar, options, "guilds", string(m.GuildID), "users", string(m.ID), "avatars")
}

// DisplayAvatarURL is the address of what others see: the avatar for this guild, the one of the user, or the default picture.
func (m *GuildMember) DisplayAvatarURL(options ...ImageURLOptions) string {
	if m.Avatar == "" && m.User != nil {
		return m.User.DisplayAvatarURL(options...)
	}
	return m.AvatarURL(options...)
}

// BannerURL is the address of the banner for this guild, "" without one.
func (m *GuildMember) BannerURL(options ...ImageURLOptions) string {
	return m.client.picture(m.Banner, options, "guilds", string(m.GuildID), "users", string(m.ID), "banners")
}

// DisplayBannerURL is the address of the banner for this guild, or of the one of the user.
func (m *GuildMember) DisplayBannerURL(options ...ImageURLOptions) string {
	if m.Banner == "" && m.User != nil {
		return m.User.BannerURL(options...)
	}
	return m.BannerURL(options...)
}

// Voice tells in which voice channel the member is. It is never nil; without a channel its ChannelID is empty.
func (m *GuildMember) Voice() *VoiceState {
	if m.client != nil {
		if v := m.client.cache.voiceState(m.GuildID, m.ID); v != nil {
			return v
		}
	}
	v := &VoiceState{GuildID: m.GuildID, ID: m.ID, member: m, ServerMute: m.Muted, ServerDeaf: m.Deafened}
	v.bind(m.client)
	return v
}

// Presence is the online status, nil if it is not known. See FetchMembersOptions.WithPresences.
func (m *GuildMember) Presence() *Presence {
	if m.client == nil {
		return nil
	}
	return m.client.cache.presence(m.GuildID, m.ID)
}

// Permissions is what the member may do in the guild. In a channel it can be different, see PermissionsIn. It is 0 if the
// client does not know the guild or its roles.
func (m *GuildMember) Permissions() Permissions {
	if m.client == nil {
		return 0
	}
	p, _ := m.client.permissions(m)
	return p
}

// PermissionsIn is what the member may do in a channel.
func (m *GuildMember) PermissionsIn(channel *Channel) Permissions { return channel.PermissionsFor(m) }

// IsCommunicationDisabled reports whether the member is timed out.
func (m *GuildMember) IsCommunicationDisabled() bool {
	return m.CommunicationDisabledUntil.After(time.Now())
}

// IsAbove reports whether the member stands above another one, so that they could kick or ban them with the permission for
// it. The owner is above everybody, nobody is above themselves.
func (m *GuildMember) IsAbove(other *GuildMember) bool {
	owner := m.Guild().OwnerID
	if owner == "" || m.ID == other.ID || other.ID == owner {
		return false
	}
	if m.ID == owner {
		return true
	}
	mine, theirs := m.Roles.Highest(), other.Roles.Highest()
	return mine != nil && theirs != nil && mine.ComparePositionTo(theirs) > 0
}

// Fetch asks the server for the current state.
func (m *GuildMember) Fetch(ctx context.Context) (*GuildMember, error) {
	return m.Guild().Members.Fetch(ctx, m.ID, FetchOptions{Force: true})
}

// DMChannel is the channel for direct messages with the member, if the client knows it, otherwise nil.
func (m *GuildMember) DMChannel() *Channel { return m.user().DMChannel() }

// CreateDM opens the channel for direct messages with the member.
func (m *GuildMember) CreateDM(ctx context.Context) (*Channel, error) { return m.user().CreateDM(ctx) }

// DeleteDM closes it again.
func (m *GuildMember) DeleteDM(ctx context.Context) error { return m.user().DeleteDM(ctx) }

// Send sends the member a direct message, a text or MessageCreateOptions.
func (m *GuildMember) Send[M string | MessageOptions](ctx context.Context, message M) (*Message, error) {
	return m.user().Send(ctx, message)
}

func (m *GuildMember) user() *User {
	if m.User != nil {
		return m.User
	}
	return &User{ID: m.ID, client: m.client}
}

// GuildMemberEditOptions describe changes to a member. Only what is set changes.
type GuildMemberEditOptions struct {
	Nick                       *string     `json:"nick,omitzero"` // new("") removes it
	Roles                      []Snowflake `json:"roles,omitzero"`
	Mute                       *bool       `json:"mute,omitzero"` // in voice channels, for everybody
	Deaf                       *bool       `json:"deaf,omitzero"`
	Channel                    *Snowflake  `json:"channel_id,omitzero"` // the voice channel to move to, new(fluxer.Snowflake("")) for out of it
	CommunicationDisabledUntil *time.Time  `json:"-"`                   // see Timeout
	Reason                     string      `json:"-"`

	TimeoutReason string `json:"timeout_reason,omitzero"` // Fluxer shows it to the member; the same as Reason if it is empty
	ConnectionID  string `json:"connection_id,omitzero"`  // for Channel: only this device of somebody who is there with several
}

// Edit changes the member.
func (m *GuildMember) Edit(ctx context.Context, options GuildMemberEditOptions) (*GuildMember, error) {
	return m.Guild().Members.Edit(ctx, m.ID, options)
}

// SetNickname changes the nickname, an empty one removes it.
func (m *GuildMember) SetNickname(ctx context.Context, nickname string, reason ...string) (*GuildMember, error) {
	return m.Edit(ctx, GuildMemberEditOptions{Nick: &nickname, Reason: first(reason)})
}

// Timeout keeps the member from writing and talking for this long. 0 lifts it.
func (m *GuildMember) Timeout(ctx context.Context, d time.Duration, reason ...string) (*GuildMember, error) {
	if d <= 0 {
		return m.DisableCommunicationUntil(ctx, time.Time{}, reason...)
	}
	return m.DisableCommunicationUntil(ctx, time.Now().Add(d), reason...)
}

// DisableCommunicationUntil is like Timeout, but until a point in time. A zero time lifts it.
func (m *GuildMember) DisableCommunicationUntil(ctx context.Context, t time.Time, reason ...string) (*GuildMember, error) {
	return m.Edit(ctx, GuildMemberEditOptions{CommunicationDisabledUntil: &t, Reason: first(reason)})
}

// Kick removes the member from the guild.
func (m *GuildMember) Kick(ctx context.Context, reason ...string) error {
	return m.Guild().Members.Kick(ctx, m.ID, reason...)
}

// Ban bans the member from the guild.
func (m *GuildMember) Ban(ctx context.Context, options ...BanOptions) error {
	return m.Guild().Bans.Create(ctx, m.ID, options...)
}

// --- guild.Members ---

// GuildMemberManager is guild.Members.
type GuildMemberManager struct {
	// Cache are the members the client has seen. For all of them use FetchAll.
	Cache Cache[*GuildMember]
	guild *Guild
}

const memberPage = 1000

// Me is the bot itself as a member, nil if the client does not know it yet.
func (m GuildMemberManager) Me() *GuildMember {
	if m.guild == nil || m.guild.client == nil {
		return nil
	}
	return m.guild.client.cache.myself(m.guild.id())
}

// FetchMe returns the bot itself as a member, from the cache if possible.
func (m GuildMemberManager) FetchMe(ctx context.Context, options ...FetchOptions) (*GuildMember, error) {
	c, o := m.guild.owner(), first(options)
	if me := m.Me(); me != nil && !o.Force {
		return me, nil
	}
	me, err := c.call[GuildMember](ctx, rest.Ops.GetCurrentGuildMember, nil, m.guild.id())
	return m.keep(me, err, o)
}

func (m GuildMemberManager) keep(x *GuildMember, err error, o FetchOptions) (*GuildMember, error) {
	if err != nil {
		return nil, err
	}
	x.GuildID = m.guild.id()
	if o.keeps() {
		m.guild.client.cache.putMembers(m.guild.id(), x)
	}
	return x, nil
}

// Fetch returns a member, from the cache if possible.
func (m GuildMemberManager) Fetch[U UserResolvable](ctx context.Context, user U, options ...FetchOptions) (*GuildMember, error) {
	id, o := idOf(user), first(options)
	if x := m.Cache.Get(id); x != nil && !x.Partial() && !o.Force {
		return x, nil
	}
	x, err := m.guild.owner().call[GuildMember](ctx, rest.Ops.GetGuildMember, nil, m.guild.id(), id)
	return m.keep(x, err, o)
}

// FetchMembersOptions choose the members for FetchAll. Without any it is all of them.
type FetchMembersOptions struct {
	Users         []Snowflake   // only these
	Query         string        // only those whose name begins like this
	Limit         int           // at most this many, with Query up to 100
	WithPresences bool          // also find out who is online, see GuildMember.Presence
	Time          time.Duration // how long to wait at most, without it see FetchAll
}

const usersPerRequest = 100

// FetchAll fetches several members at once through the live connection. The server gives out the whole list only about every
// 30 seconds per guild; the call waits until then. Without a time limit, it gives up when nothing has come for two minutes.
func (m GuildMemberManager) FetchAll(ctx context.Context, options ...FetchMembersOptions) (Collection[*GuildMember], error) {
	o := first(options)
	if o.Time > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, o.Time)
		defer stop()
	}
	if len(o.Users) <= usersPerRequest {
		return m.request(ctx, o)
	}
	var out Collection[*GuildMember]
	for some := range slices.Chunk(o.Users, usersPerRequest) {
		o.Users = some
		list, err := m.request(ctx, o)
		if err != nil {
			return out, err
		}
		out = append(out, list...)
	}
	return out, nil
}

func (m GuildMemberManager) request(ctx context.Context, o FetchMembersOptions) (Collection[*GuildMember], error) {
	c := m.guild.owner()
	if c == nil {
		return nil, errNoClient
	}
	type part struct {
		members Collection[*GuildMember]
		*GuildMembersChunk
	}
	_, bounded := ctx.Deadline()
	ctx, stop := context.WithCancel(ctx) // whoever still wants to pass on something
	defer stop()
	name := strconv.FormatUint(rand.Uint64(), 36) + "-" // every nonce begins with it, so a late answer counts as well
	var current atomic.Value                            // the nonce of the last question, a string
	parts := make(chan part, 64)
	refused := make(chan *GatewayRateLimit, 1)
	// Watch instead of On: this may be called in a handler of the same guild.
	defer c.Watch(Events.GuildMembersChunk, func(list Collection[*GuildMember], _ *Guild, d *GuildMembersChunk) {
		if strings.HasPrefix(d.Nonce, name) {
			select {
			case parts <- part{list, d}:
			case <-ctx.Done():
			}
		}
	})()
	defer c.Watch(Events.GatewayRateLimited, func(r *GatewayRateLimit) {
		if r.Meta.Nonce == current.Load() {
			select {
			case refused <- r:
			default: // it has refused the same question more than once
			}
		}
	})()
	type answer struct {
		members Collection[*GuildMember]
		parts   int
	}
	answers := make(map[string]*answer) // by nonce
	var asked *shard
	var session int64
	var most int                               // parts of the best answer in this session
	var moved, next time.Time                  // when something last went on, and when to ask again
	asking, sent := false, make(chan error, 1) // sending may have to wait for its turn, while answers still come
	ask := func() {
		nonce := name + strconv.Itoa(len(answers))
		answers[nonce] = &answer{}
		c.asked.Store(nonce, true)
		context.AfterFunc(ctx, func() { c.asked.Delete(nonce) })
		current.Store(nonce)
		asked = c.shardFor(m.guild.id())
		if asked != nil {
			session = asked.signIns.Load()
		}
		asking, next = true, time.Time{}
		go func() {
			sent <- c.send(ctx, m.guild.id(), opRequestMembers, memberRequest{m.guild.id(), o.Query, o.Limit, o.Users, o.WithPresences, nonce})
		}()
	}
	ask()
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for {
		select {
		case err := <-sent:
			if err != nil && len(answers) == 1 {
				return nil, err
			}
			if asking = false; err != nil {
				asked = nil // without a connection, look tries again
			}
			if next.IsZero() { // otherwise the answer was faster
				next = time.Now().Add(membersAgain)
			}
			if moved.IsZero() {
				moved = time.Now()
			}
		case d := <-parts:
			a := answers[d.Nonce]
			if a == nil {
				continue
			}
			next = time.Now().Add(membersAgain)
			a.members = append(a.members, d.members...)
			c.cache.putMembers(m.guild.id(), d.members...)
			c.cache.putPresences(m.guild.id(), d.Presences...)
			if a.parts++; a.parts >= d.Count {
				return a.members, nil
			}
			if a.parts > most { // the same part once more is no progress
				most, moved = a.parts, time.Now()
			}
		case r := <-refused:
			if r.Meta.Nonce == current.Load() {
				next = time.Now().Add(time.Duration(r.RetryAfter * float64(time.Second)))
				moved = next
			}
		case <-look.C:
			if !bounded && !asking && time.Since(moved) > membersPatience {
				return nil, fmt.Errorf("fluxer: members of guild %s: %w", m.guild.id(), rest.ErrTimeout)
			}
			s := c.shardFor(m.guild.id())
			if asking || s == nil || s.conn.Load() == nil {
				continue
			}
			if s != asked || s.signIns.Load() != session { // a new session knows nothing about the question
				if s.state() == Status.Ready { // until then, the server drops questions
					most, moved = 0, time.Time{}
					ask()
				}
			} else if time.Now().After(next) {
				ask()
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Without a time limit of its own, FetchAll gives up when nothing has come for this long.
const membersPatience = 2 * time.Minute

// The server drops some questions without a word, so FetchAll asks again when nothing has come for this long.
const membersAgain = 30 * time.Second

type memberRequest struct {
	GuildID   Snowflake   `json:"guild_id"`
	Query     string      `json:"query"`
	Limit     int         `json:"limit"`
	UserIDs   []Snowflake `json:"user_ids,omitzero"`
	Presences bool        `json:"presences,omitzero"`
	Nonce     string      `json:"nonce"`
}

// GuildSearchMembersOptions are the options of Search.
type GuildSearchMembersOptions struct {
	Query string // the beginning of the name
	Limit int    // at most this many, up to 100
}

// Search finds members by the beginning of their name.
func (m GuildMemberManager) Search(ctx context.Context, options GuildSearchMembersOptions) (Collection[*GuildMember], error) {
	if options.Query == "" {
		return nil, nil // the server would send everybody
	}
	if options.Limit <= 0 {
		options.Limit = 1
	}
	return m.request(ctx, FetchMembersOptions{Query: options.Query, Limit: options.Limit})
}

// GuildListMembersOptions choose a page of List.
type GuildListMembersOptions struct {
	After Snowflake // only members with a higher ID
	Limit int       // at most this many, up to 1000
}

// List fetches one page of the members, sorted by ID. All goes through all pages.
func (m GuildMemberManager) List(ctx context.Context, options GuildListMembersOptions) (Collection[*GuildMember], error) {
	if options.Limit <= 0 {
		options.Limit = 1
	}
	out, err := m.guild.owner().list[GuildMember](ctx, rest.Ops.ListGuildMembers, params("limit", amount(options.Limit), "after", string(options.After)), m.guild.id())
	for _, x := range out {
		x.GuildID = m.guild.id()
	}
	return out, err
}

// All goes through all members in a for loop, page by page: for member, err := range guild.Members.All(ctx). It ends after
// the first error.
func (m GuildMemberManager) All(ctx context.Context) iter.Seq2[*GuildMember, error] {
	return pages(func(after Snowflake) ([]*GuildMember, Snowflake, error) {
		list, err := m.List(ctx, GuildListMembersOptions{After: after, Limit: memberPage})
		if err != nil || len(list) < memberPage {
			return list, "", err
		}
		return list, list.Last().ID, nil
	})
}

// pages turns a paged list into one loop. next gets where the last page ended and returns "" after the last one.
func pages[T any](next func(from Snowflake) ([]T, Snowflake, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var from Snowflake
		for {
			list, end, err := next(from)
			for _, v := range list {
				if !yield(v, nil) {
					return
				}
			}
			if err != nil {
				yield(*new(T), err)
				return
			}
			if end == "" || end == from {
				return
			}
			from = end
		}
	}
}

// Edit changes a member.
func (m GuildMemberManager) Edit[U UserResolvable](ctx context.Context, user U, options GuildMemberEditOptions) (*GuildMember, error) {
	if t := options.CommunicationDisabledUntil; t == nil || t.IsZero() {
		options.TimeoutReason = ""
	} else if options.TimeoutReason == "" {
		options.TimeoutReason = options.Reason
	}
	body := struct {
		GuildMemberEditOptions
		Until rest.Nullable[time.Time] `json:"communication_disabled_until,omitzero"`
	}{options, timeOrNull(options.CommunicationDisabledUntil)}
	x, err := m.guild.owner().call[GuildMember](because(ctx, options.Reason), rest.Ops.UpdateGuildMember, edit{body}, m.guild.id(), idOf(user))
	return m.keep(x, err, FetchOptions{Cache: new(false)})
}

// GuildMemberEditMeOptions describe how the bot appears in this guild. Only what is set changes, new("") removes something.
type GuildMemberEditMeOptions struct {
	Nick        *string `json:"nick,omitzero"`
	Avatar      *string `json:"avatar,omitzero"` // a file or an address
	Banner      *string `json:"banner,omitzero"` // same here
	Bio         *string `json:"bio,omitzero"`
	Pronouns    *string `json:"pronouns,omitzero"`
	AccentColor *int    `json:"accent_color,omitzero"`
	Reason      string  `json:"-"`

	ProfileFlags *rest.GuildMemberProfileFlags `json:"profile_flags,omitzero"` // hides the general avatar or banner here
	MentionFlags *rest.MentionReplyPreferences `json:"mention_flags,omitzero"` // whether answers mention the own account here
}

// EditMe changes how the bot itself appears in this guild.
func (m GuildMemberManager) EditMe(ctx context.Context, options GuildMemberEditMeOptions) (*GuildMember, error) {
	c := m.guild.owner()
	if err := c.images(ctx, &options.Avatar, &options.Banner); err != nil {
		return nil, err
	}
	x, err := c.call[GuildMember](because(ctx, options.Reason), rest.Ops.UpdateCurrentGuildMember, edit{options}, m.guild.id())
	return m.keep(x, err, FetchOptions{Cache: new(false)})
}

// Kick removes a member from the guild.
func (m GuildMemberManager) Kick[U UserResolvable](ctx context.Context, user U, reason ...string) error {
	return m.guild.owner().run(because(ctx, reason...), rest.Ops.RemoveGuildMember, nil, m.guild.id(), idOf(user))
}

// Ban bans somebody, even if they are not a member.
func (m GuildMemberManager) Ban[U UserResolvable](ctx context.Context, user U, options ...BanOptions) error {
	return m.guild.Bans.Create(ctx, idOf(user), options...)
}

// Unban lifts a ban.
func (m GuildMemberManager) Unban[U UserResolvable](ctx context.Context, user U, reason ...string) error {
	return m.guild.Bans.Remove(ctx, idOf(user), reason...)
}

// AddOrRemoveGuildMemberRoleOptions say who and which role.
type AddOrRemoveGuildMemberRoleOptions struct {
	User   Snowflake
	Role   Snowflake
	Reason string
}

// AddRole gives a member a role.
func (m GuildMemberManager) AddRole(ctx context.Context, options AddOrRemoveGuildMemberRoleOptions) error {
	return m.guild.owner().run(because(ctx, options.Reason), rest.Ops.AddGuildMemberRole, nil, m.guild.id(), options.User, options.Role)
}

// RemoveRole takes a role away.
func (m GuildMemberManager) RemoveRole(ctx context.Context, options AddOrRemoveGuildMemberRoleOptions) error {
	return m.guild.owner().run(because(ctx, options.Reason), rest.Ops.RemoveGuildMemberRole, nil, m.guild.id(), options.User, options.Role)
}

// --- member.Roles ---

// GuildMemberRoleManager is member.Roles.
type GuildMemberRoleManager struct {
	// Cache are the roles of the member, the highest first and @everyone last.
	Cache Cache[*Role]
}

type rolesOfMember struct{ m *GuildMember }

func (v rolesOfMember) get(id Snowflake) *Role {
	if id != v.m.GuildID && !slices.Contains(v.m.RoleIDs, id) {
		return nil
	}
	return v.m.client.role(v.m.GuildID, id)
}

func (v rolesOfMember) values() []*Role {
	if v.m.client == nil {
		return nil
	}
	return Collection[*Role](v.m.client.cache.roles(v.m.GuildID)).Filter(func(r *Role) bool {
		return r.IsEveryone() || slices.Contains(v.m.RoleIDs, r.ID)
	})
}

func (v rolesOfMember) size() int { return len(v.m.RoleIDs) + 1 }

func (m GuildMemberRoleManager) member() *GuildMember {
	if v, ok := m.Cache.src.(rolesOfMember); ok {
		return v.m
	}
	return &GuildMember{}
}

// Highest is the role that stands above all others of the member.
func (m GuildMemberRoleManager) Highest() *Role { return m.Cache.First() }

// Color is the role that gives the name its color, nil if none does.
func (m GuildMemberRoleManager) Color() *Role {
	return m.Cache.Find(func(r *Role) bool { return r.Color != 0 })
}

// Hoist is the role under which the member appears in the list of members, nil if there is none.
func (m GuildMemberRoleManager) Hoist() *Role {
	return m.Cache.Find(func(r *Role) bool { return r.Hoist })
}

// Icon is the role whose picture is shown next to the name, nil if there is none.
func (m GuildMemberRoleManager) Icon() *Role {
	return m.Cache.Find(func(r *Role) bool { return r.Icon != "" || r.UnicodeEmoji != "" })
}

// BotRole is the role that belongs to this bot, nil for people.
func (m GuildMemberRoleManager) BotRole() *Role {
	x := m.member()
	return m.Cache.Find(func(r *Role) bool { return r.Tags != nil && r.Tags.BotID == x.ID })
}

// Add gives the member one or more roles.
func (m GuildMemberRoleManager) Add[R RolesResolvable](ctx context.Context, roles R, reason ...string) error {
	x, ids := m.member(), roleIDs(roles)
	if len(ids) == 1 {
		return x.Guild().Members.AddRole(ctx, AddOrRemoveGuildMemberRoleOptions{x.ID, ids[0], first(reason)})
	}
	for _, id := range x.RoleIDs {
		if !slices.Contains(ids, id) {
			ids = append(slices.Clip(ids), id)
		}
	}
	return m.set(ctx, ids, reason)
}

// Remove takes one or more roles away.
func (m GuildMemberRoleManager) Remove[R RolesResolvable](ctx context.Context, roles R, reason ...string) error {
	x, ids := m.member(), roleIDs(roles)
	if len(ids) == 1 {
		return x.Guild().Members.RemoveRole(ctx, AddOrRemoveGuildMemberRoleOptions{x.ID, ids[0], first(reason)})
	}
	return m.set(ctx, slices.DeleteFunc(slices.Clone(x.RoleIDs), func(id Snowflake) bool { return slices.Contains(ids, id) }), reason)
}

// Set replaces all roles of the member. The role of a bot stays.
func (m GuildMemberRoleManager) Set[R RolesResolvable](ctx context.Context, roles R, reason ...string) error {
	return m.set(ctx, roleIDs(roles), reason)
}

func (m GuildMemberRoleManager) set(ctx context.Context, ids []Snowflake, reason []string) error {
	_, err := m.member().Edit(ctx, GuildMemberEditOptions{Roles: append([]Snowflake{}, ids...), Reason: first(reason)})
	return err
}
