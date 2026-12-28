package fluxer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// ClientUser is client.User: the bot itself.
type ClientUser struct {
	*User
	Verified   bool // the account has confirmed its e-mail address
	MFAEnabled bool // it is protected by a second factor
}

func (c *Client) setUser(a *Account) {
	u := &User{ID: a.ID, Username: a.Username, Discriminator: a.Discriminator, GlobalName: a.GlobalName, Avatar: a.Avatar, Bot: a.Bot, System: a.System, Flags: a.Flags,
		Banner: a.Banner, Bio: a.Bio, Pronouns: a.Pronouns, MentionFlags: a.MentionFlags, MentionReplyFlags: a.MentionReplyFlags}
	if a.AccentColor != nil {
		u.AccentColor = *a.AccentColor
	}
	if a.AvatarColor != nil {
		u.AvatarColor = *a.AvatarColor
	}
	u.bind(c)
	c.cache.setMe(u.ID)
	c.self.Store(&ClientUser{c.seen(u), a.Verified, a.MFAEnabled})
}

// me is the bot as a normal user, nil before it is logged in.
func (c *Client) me() *User {
	if u := c.User(); u != nil {
		return u.User
	}
	return nil
}

// ClientUserEditOptions describe changes to the own account. Only what is set changes, new("") removes something.
type ClientUserEditOptions struct {
	Username    *string `json:"username,omitzero"`
	Avatar      *string `json:"avatar,omitzero"` // a file or an address
	Banner      *string `json:"banner,omitzero"` // same here
	GlobalName  *string `json:"global_name,omitzero"`
	Bio         *string `json:"bio,omitzero"`
	Pronouns    *string `json:"pronouns,omitzero"`
	AccentColor *int    `json:"accent_color,omitzero"`
	Password    string  `json:"password,omitzero"` // needed for some changes
	MFACode     string  `json:"mfa_code,omitzero"` // same here
}

// Edit changes the own account. Fluxer only lets user accounts do that: for a bot, the owner of the application does it in the
// settings, and in a guild it can change itself with GuildMemberManager.EditMe.
func (u *ClientUser) Edit(ctx context.Context, options ClientUserEditOptions) (*ClientUser, error) {
	c := u.client
	if err := c.images(ctx, &options.Avatar, &options.Banner); err != nil {
		return nil, err
	}
	a, err := c.call[Account](ctx, rest.Ops.UpdateCurrentUser, edit{options})
	if err != nil {
		return nil, err
	}
	c.setUser(a)
	return c.User(), nil
}

// SetUsername changes the name of the account, see Edit.
func (u *ClientUser) SetUsername(ctx context.Context, username string) (*ClientUser, error) {
	return u.Edit(ctx, ClientUserEditOptions{Username: &username})
}

// SetAvatar changes the avatar: a file, an address, or "" to remove it, see Edit.
func (u *ClientUser) SetAvatar(ctx context.Context, avatar string) (*ClientUser, error) {
	return u.Edit(ctx, ClientUserEditOptions{Avatar: &avatar})
}

// SetBanner changes the banner: a file, an address, or "" to remove it, see Edit.
func (u *ClientUser) SetBanner(ctx context.Context, banner string) (*ClientUser, error) {
	return u.Edit(ctx, ClientUserEditOptions{Banner: &banner})
}

// --- How the bot appears ---

// PresenceData is how the bot appears. What is not set stays the same.
type PresenceData struct {
	Status     PresenceStatus    // one of PresenceUpdateStatus
	Activities []ActivityOptions // Fluxer shows the first one, an empty list removes it
	AFK        *bool             // nobody is at the device: then others get the notifications
	Mobile     *bool             // shown as being on a phone, only while online
	ShardID    []int             // only for these connections, without it for all
}

// ActivityOptions describe the text below the name. Fluxer shows it as it is, without "Playing" or "Listening to" in front.
type ActivityOptions struct {
	Name    string
	Emoji   string // in front of the text: "👍", or what one of a guild looks like in a message
	ShardID []int  // for SetActivity: only for these connections
}

type presence struct {
	Status       PresenceStatus `json:"status"`
	AFK          bool           `json:"afk"`
	Since        int64          `json:"since"`
	Mobile       bool           `json:"mobile"`
	CustomStatus *CustomStatus  `json:"custom_status"`
}

// presences are what the bot looks like. They survive a reconnect.
type presences struct {
	sending sync.Mutex // held while sending too, otherwise an older state could arrive last
	mu      sync.Mutex
	all     *presence // nil: nobody has set anything
	single  map[int]*presence
}

func (p *presences) of(shard int) *presence {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x := p.single[shard]; x != nil {
		return x
	}
	return p.all
}

func (p *presences) set(shards []int, change func(*presence)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := func(old *presence) *presence {
		n := presence{Status: PresenceUpdateStatus.Online}
		if old != nil {
			n = *old
		}
		change(&n)
		return &n
	}
	if len(shards) == 0 {
		p.all = next(p.all)
		for id, x := range p.single {
			p.single[id] = next(x)
		}
		return
	}
	if p.single == nil {
		p.single = make(map[int]*presence)
	}
	for _, id := range shards {
		old := p.single[id]
		if old == nil {
			old = p.all
		}
		p.single[id] = next(old)
	}
}

func (c *Client) setPresence(ctx context.Context, d PresenceData) error {
	c.presences.sending.Lock()
	defer c.presences.sending.Unlock()
	c.presences.set(d.ShardID, func(p *presence) {
		if d.Status != "" {
			p.Status = d.Status
		}
		if d.AFK != nil {
			p.AFK = *d.AFK
		}
		if d.Mobile != nil {
			p.Mobile = *d.Mobile
		}
		if d.Activities != nil {
			p.CustomStatus = Collection[ActivityOptions](d.Activities).First().status(c)
		}
	})
	for _, s := range c.activeShards() {
		if len(d.ShardID) > 0 && !slices.Contains(d.ShardID, s.id) {
			continue
		}
		if err := s.command(ctx, opPresence, c.presences.of(s.id)); err != nil && !errors.Is(err, ErrNotConnected) {
			return err
		}
	}
	return nil
}

func (a ActivityOptions) status(c *Client) *CustomStatus {
	if a.Name == "" && a.Emoji == "" {
		return nil
	}
	s := &CustomStatus{Text: a.Name}
	if e := c.emoji(a.Emoji); e != nil {
		s.EmojiID, s.EmojiName, s.EmojiAnimated = e.ID, e.Name, e.Animated
	}
	return s
}

// SetPresence changes how the bot appears. It stays that way even after a reconnect.
func (u *ClientUser) SetPresence(ctx context.Context, presence PresenceData) error {
	return u.client.setPresence(ctx, presence)
}

// SetStatus changes the online status, see PresenceUpdateStatus. With shardIDs only for these connections.
func (u *ClientUser) SetStatus(ctx context.Context, status PresenceStatus, shardIDs ...int) error {
	return u.client.setPresence(ctx, PresenceData{Status: status, ShardID: shardIDs})
}

// SetActivity changes the text below the name, "" removes it.
func (u *ClientUser) SetActivity(ctx context.Context, name string, options ...ActivityOptions) error {
	o := first(options)
	o.Name = name
	return u.client.setPresence(ctx, PresenceData{Activities: []ActivityOptions{o}, ShardID: o.ShardID})
}

// SetAFK tells whether nobody is at the device. Then the notifications go to the others.
func (u *ClientUser) SetAFK(ctx context.Context, afk bool, shardIDs ...int) error {
	return u.client.setPresence(ctx, PresenceData{AFK: &afk, ShardID: shardIDs})
}

// Presence is how the bot appears at the moment.
func (u *ClientUser) Presence() *Presence {
	p := u.client.presences.of(0)
	if p == nil {
		p = &presence{Status: PresenceUpdateStatus.Online}
	}
	return &Presence{User: u.User, Status: p.Status, AFK: p.AFK, Mobile: p.Mobile, CustomStatus: p.CustomStatus, client: u.client}
}

// --- client.Application ---

// ClientApplication is client.Application: the application the bot belongs to. Before Fetch only its ID is known.
type ClientApplication struct {
	ID                  Snowflake `json:"id"`
	Name                string    `json:"name"`
	Description         string    `json:"description,omitzero"`
	Icon                string    `json:"icon,omitzero"` // see IconURL
	Owner               *User     `json:"owner"`
	Bot                 *User     `json:"bot,omitzero"`
	BotPublic           bool      `json:"bot_public"` // everybody can invite it
	BotRequireCodeGrant bool      `json:"bot_require_code_grant"`
	VerifyKey           string    `json:"verify_key"`
	RedirectURIs        []string  `json:"redirect_uris,omitzero"`

	client *Client
}

func (a *ClientApplication) bind(c *Client) {
	a.client = c
	for _, u := range []*User{a.Owner, a.Bot} {
		if u != nil {
			u.bind(c)
		}
	}
}

// Application is the application the bot belongs to, nil before Login.
func (c *Client) Application() *ClientApplication {
	if a := c.application.Load(); a != nil {
		return a
	}
	me := c.User()
	if me == nil {
		return nil
	}
	return &ClientApplication{ID: me.ID, client: c} // at Fluxer both have the same ID
}

// String is the name.
func (a *ClientApplication) String() string { return a.Name }

// Partial reports whether only the ID is known. Fetch gets the rest.
func (a *ClientApplication) Partial() bool { return a.Owner == nil }

// CreatedAt is when the application was made.
func (a *ClientApplication) CreatedAt() time.Time { return a.ID.Time() }

// IconURL is the address of the icon, "" without one. It is the avatar of the bot.
func (a *ClientApplication) IconURL(options ...ImageURLOptions) string {
	return a.client.picture(a.Icon, options, "avatars", string(a.ID))
}

// Fetch fetches the name, owner and settings of the application. Afterwards client.Application knows them, too.
func (a *ClientApplication) Fetch(ctx context.Context) (*ClientApplication, error) {
	x, err := a.client.call[ClientApplication](ctx, rest.Ops.GetCurrentUserApplications, nil)
	if err == nil {
		a.client.application.Store(x)
	}
	return x, err
}
