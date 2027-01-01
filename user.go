package fluxer

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// User is a user or a bot. In a text it becomes a mention: fmt.Sprint("Hello ", user).
type User struct {
	ID            Snowflake            `json:"id"`
	Username      string               `json:"username"`
	Discriminator string               `json:"discriminator,omitzero"` // the number behind the name, "" where users have none
	GlobalName    string               `json:"global_name,omitzero"`
	Avatar        string               `json:"avatar,omitzero"` // see AvatarURL
	AvatarColor   int                  `json:"avatar_color,omitzero"`
	Bot           bool                 `json:"bot,omitzero"`
	System        bool                 `json:"system,omitzero"`
	Flags         rest.PublicUserFlags `json:"flags,omitzero"` // UserFlags

	// Fluxer keeps these in the profile, so they are only there after Fetch.
	Banner      string `json:"banner,omitzero"` // see BannerURL
	AccentColor int    `json:"accent_color,omitzero"`
	Bio         string `json:"bio,omitzero"`
	Pronouns    string `json:"pronouns,omitzero"`

	MentionFlags      rest.LegacyMentionReplyPreferences `json:"mention_flags,omitzero"`
	MentionReplyFlags rest.MentionReplyPreferences       `json:"mention_reply_flags,omitzero"`

	client *Client
}

func (u *User) key() Snowflake { return u.ID }

func (u *User) bind(c *Client) {
	u.client = c
	if (u.Bot || c.noDiscriminators()) && strings.Trim(u.Discriminator, "0") == "" {
		u.Discriminator = ""
	}
}

func (c *Client) noDiscriminators() bool { return c != nil && c.REST != nil && c.REST.Tagless() }

// String is the text that mentions the user.
func (u *User) String() string { return UserMention(u.ID) }

// Partial reports whether only the ID is known. Fetch gets the rest.
func (u *User) Partial() bool { return u.Username == "" }

// CreatedAt is when the account was made.
func (u *User) CreatedAt() time.Time { return u.ID.Time() }

// DisplayName is the display name, or else the username.
func (u *User) DisplayName() string {
	if u.GlobalName != "" {
		return u.GlobalName
	}
	return u.Username
}

// Tag is the name with the number behind it, e.g. "max#1234", or just the name where users have no numbers.
func (u *User) Tag() string {
	if u.Discriminator == "" {
		return u.Username
	}
	return u.Username + "#" + u.Discriminator
}

// AvatarURL is the address of the avatar, "" without one.
func (u *User) AvatarURL(options ...ImageURLOptions) string {
	return u.client.picture(u.Avatar, options, "avatars", string(u.ID))
}

// DefaultAvatarURL is the address of the picture everybody gets who has none.
func (u *User) DefaultAvatarURL() string { return u.client.defaultPicture(u.ID) }

// DisplayAvatarURL is the address of the avatar, or of the default picture.
func (u *User) DisplayAvatarURL(options ...ImageURLOptions) string {
	if u.Avatar == "" {
		return u.DefaultAvatarURL()
	}
	return u.AvatarURL(options...)
}

// BannerURL is the address of the banner, "" without one. It is only known after Fetch.
func (u *User) BannerURL(options ...ImageURLOptions) string {
	return u.client.picture(u.Banner, options, "banners", string(u.ID))
}

// HexAccentColor is the AccentColor as a text, for example "#5865f2".
func (u *User) HexAccentColor() string { return hexOf(u.AccentColor) }

// Fetch fetches the user with their profile: banner, color, bio and pronouns.
func (u *User) Fetch(ctx context.Context) (*User, error) {
	if u.client == nil {
		return nil, errNoClient
	}
	return u.client.Users.Fetch(ctx, u.ID, FetchOptions{Force: true})
}

// FetchProfile fetches everything the profile shows, also badges and common guilds. With a guild it includes the profile
// they have there.
func (u *User) FetchProfile(ctx context.Context, guildID ...Snowflake) (*rest.UserProfileFullResponse, error) {
	if u.client == nil {
		return nil, errNoClient
	}
	return u.client.REST.GetUserProfile(ctx, u.ID, &rest.GetUserProfileParams{GuildID: first(guildID)})
}

// DMChannel is the channel for direct messages with the user, if the client knows it, otherwise nil.
func (u *User) DMChannel() *Channel {
	if u.client == nil {
		return nil
	}
	return u.client.cache.dmWith(u.ID)
}

// CreateDM opens the channel for direct messages with the user.
func (u *User) CreateDM(ctx context.Context) (*Channel, error) {
	if u.client == nil {
		return nil, errNoClient
	}
	return u.client.Users.CreateDM(ctx, u.ID)
}

// DeleteDM closes it again. The messages stay.
func (u *User) DeleteDM(ctx context.Context) error {
	if u.client == nil {
		return errNoClient
	}
	return u.client.Users.DeleteDM(ctx, u.ID)
}

// Send sends the user a direct message, a text or MessageCreateOptions.
func (u *User) Send[M string | MessageOptions](ctx context.Context, message M) (*Message, error) {
	if u.client == nil {
		return nil, errNoClient
	}
	return u.client.Users.Send(ctx, u.ID, message)
}

// UserManager is client.Users.
type UserManager struct {
	// Cache is everybody the client has seen.
	Cache  Cache[*User]
	client *Client
}

// Fetch returns a user, from the cache if possible. Asked with Force, the server also sends the profile: banner, color,
// bio and pronouns.
func (m *UserManager) Fetch[U UserResolvable](ctx context.Context, user U, options ...FetchOptions) (*User, error) {
	id, o := idOf(user), first(options)
	if u := m.Cache.Get(id); u != nil && !o.Force {
		return u, nil
	}
	u, err := m.client.call[User](ctx, rest.Ops.GetUserByID, nil, id)
	if err != nil {
		return nil, err
	}
	if o.Force { // who hides the profile only has the rest
		if p, err := m.client.REST.GetUserProfile(ctx, id, nil); err == nil {
			u.Banner, u.Bio, u.Pronouns = p.UserProfile.Banner, p.UserProfile.Bio, p.UserProfile.Pronouns
			if p.UserProfile.AccentColor != nil {
				u.AccentColor = *p.UserProfile.AccentColor
			}
		}
	}
	if o.keeps() {
		return m.client.seen(u), nil
	}
	return u, nil
}

// CreateDM opens the channel for direct messages with a user.
func (m *UserManager) CreateDM[U UserResolvable](ctx context.Context, user U, options ...FetchOptions) (*Channel, error) {
	id, o := idOf(user), first(options)
	if ch := m.client.cache.dmWith(id); ch != nil && !o.Force {
		return ch, nil
	}
	ch, err := m.client.call[Channel](ctx, rest.Ops.CreatePrivateChannel, &rest.CreatePrivateChannelRequest{RecipientID: &id})
	if err == nil && o.keeps() {
		m.client.cache.putChannels(ch)
	}
	return ch, err
}

// DeleteDM closes the direct messages with a user. The messages stay.
func (m *UserManager) DeleteDM[U UserResolvable](ctx context.Context, user U) error {
	ch, err := m.CreateDM(ctx, idOf(user))
	if err != nil {
		return err
	}
	return ch.Delete(ctx)
}

// Send sends a user a direct message, a text or MessageCreateOptions.
func (m *UserManager) Send[U UserResolvable, M string | MessageOptions](ctx context.Context, user U, message M) (*Message, error) {
	ch, err := m.CreateDM(ctx, idOf(user))
	if err != nil {
		return nil, err
	}
	return ch.Send(ctx, message)
}

// --- Who the client has seen ---

// Fluxer reports profile changes of others only per shared guild, and never for contacts in direct messages. Like
// discord.js, the client therefore compares everybody with how it saw them last.
type userBook struct {
	mu    sync.RWMutex
	users store[*User]
}

func (b *userBook) put(u *User, limit int, mine, keep func(*User) bool) (old *User) {
	b.mu.Lock()
	old = b.users.put(u)
	if keep == nil {
		b.users.trim(limit, mine)
	}
	b.mu.Unlock()
	if keep != nil {
		trimAsking(&b.mu, func() *store[*User] { return &b.users }, limit, func(u *User) bool { return mine(u) || keep(u) })
	}
	return old
}

func (c *Client) keepsUsers() bool {
	return c != nil && (c.cache.has(kindUsers) || c.events.listening(eventUserUpdate.info))
}

func (u *User) sameAs(o *User) bool {
	return u.Username == o.Username && u.GlobalName == o.GlobalName && u.Avatar == o.Avatar && u.Discriminator == o.Discriminator && u.Flags == o.Flags
}

func (u *User) sameProfile(o *User) bool {
	return u.Banner == o.Banner && u.AccentColor == o.AccentColor && u.Bio == o.Bio && u.Pronouns == o.Pronouns
}

// adopt takes over a user that has just been read. Others may already use one that has a client, so it stays as it is.
func (c *Client) adopt(u *User) *User {
	if u == nil || u.client != nil {
		return u
	}
	u.bind(c)
	return c.seen(u)
}

// seen remembers a new user and returns the object everybody else has, too. If somebody changed, UserUpdate follows.
func (c *Client) seen(u *User) *User {
	if u.ID == "" || u.Partial() || !c.keepsUsers() {
		return u
	}
	b := &c.cache.people
	b.mu.RLock()
	old := b.users.get(u.ID)
	b.mu.RUnlock()
	if old != nil {
		if u.sameProfile(&User{}) { // only Fetch knows the profile
			u.Banner, u.AccentColor, u.Bio, u.Pronouns = old.Banner, old.AccentColor, old.Bio, old.Pronouns
		}
		if old.sameAs(u) && old.sameProfile(u) {
			return old
		}
	}
	me := c.cache.myID() // before the lock: that of the cache comes first
	old = b.put(u, c.cache.limit(kindUsers), func(u *User) bool { return u.ID == me }, c.options.KeepOverLimit.Users)
	if old != nil && !old.sameAs(u) {
		c.lanes.add(c, uint64(number([]byte(u.ID))), task{free: true, run: func() { c.emit(eventUserUpdate, two(old, u)) }})
	}
	return u
}

type everybody struct{ c *Client }

func (v everybody) get(id Snowflake) *User {
	b := &v.c.cache.people
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.users.get(id)
}

func (v everybody) values() []*User {
	b := &v.c.cache.people
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.users.values()
}

func (v everybody) size() int {
	b := &v.c.cache.people
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.users.len()
}
