package fluxer

import (
	"context"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Data for roles and members. All fields except RoleCreate.Name are optional.
type (
	// RoleCreate describes a new role.
	RoleCreate = rest.GuildRoleCreateRequest
	// RoleEdit describes changes to a role.
	RoleEdit = rest.GuildRoleUpdateRequest
	// MemberEdit describes changes to a member.
	MemberEdit = rest.GuildMemberUpdateRequest
	// GuildEdit describes changes to a guild.
	GuildEdit = rest.GuildUpdateRequest
)

// Edit edits the guild settings.
func (g *Guild) Edit(ctx context.Context, edit GuildEdit) (*Guild, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	out, err := g.client.REST.UpdateGuild(ctx, g.ID, &edit)
	if err != nil {
		return nil, err
	}
	return &Guild{GuildResponse: *out, client: g.client}, nil
}

// Leave makes the bot leave the guild.
func (g *Guild) Leave(ctx context.Context) error {
	if g.client == nil {
		return errNoClient
	}
	return g.client.REST.LeaveGuild(ctx, g.ID, nil, nil)
}

// CreateChannel creates a channel.
func (g *Guild) CreateChannel(ctx context.Context, ch ChannelCreate) (*Channel, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	out, err := g.client.REST.CreateGuildChannel(ctx, g.ID, &ch)
	if err != nil {
		return nil, err
	}
	return g.client.channel(*out), nil
}

// FetchChannels fetches all channels.
func (g *Guild) FetchChannels(ctx context.Context) ([]*Channel, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	list, err := g.client.REST.ListGuildChannels(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*Channel, len(list))
	for i := range list {
		out[i] = g.client.channel(list[i])
	}
	return out, nil
}

// CreateRole creates a role.
func (g *Guild) CreateRole(ctx context.Context, role RoleCreate) (*Role, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	out, err := g.client.REST.CreateGuildRole(ctx, g.ID, &role)
	if err != nil {
		return nil, err
	}
	return &Role{*out, g.ID, g.client}, nil
}

// FetchRoles fetches all roles.
func (g *Guild) FetchRoles(ctx context.Context) ([]*Role, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	list, err := g.client.REST.ListGuildRoles(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*Role, len(list))
	for i := range list {
		out[i] = &Role{list[i], g.ID, g.client}
	}
	return out, nil
}

// Role returns a role from the cache.
func (g *Guild) Role(id Snowflake) (*Role, bool) {
	if g.client == nil {
		return nil, false
	}
	return g.client.cache.role(g.ID, id)
}

// FetchMember fetches a member.
func (g *Guild) FetchMember(ctx context.Context, userID Snowflake) (*Member, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	out, err := g.client.REST.GetGuildMember(ctx, g.ID, userID)
	if err != nil {
		return nil, err
	}
	return &Member{*out, g.ID, g.client}, nil
}

// Member returns a member from the cache (only with CacheMembers).
func (g *Guild) Member(userID Snowflake) (*Member, bool) {
	if g.client == nil {
		return nil, false
	}
	return g.client.cache.member(g.ID, userID)
}

// Ban bans a user, even if they are not a member.
func (g *Guild) Ban(ctx context.Context, userID Snowflake, reason string) error {
	if g.client == nil {
		return errNoClient
	}
	body := &rest.GuildBanCreateRequest{}
	if reason != "" {
		body.Reason = Set(reason)
	}
	return g.client.REST.BanGuildMember(ctx, g.ID, userID, body)
}

// Unban lifts a ban.
func (g *Guild) Unban(ctx context.Context, userID Snowflake) error {
	if g.client == nil {
		return errNoClient
	}
	return g.client.REST.UnbanGuildMember(ctx, g.ID, userID)
}

// --- Members ---

// DisplayName is the nickname, or else the display name.
func (m *Member) DisplayName() string {
	if m.Nick != "" {
		return m.Nick
	}
	return m.User.DisplayName()
}

// Edit edits the member.
func (m *Member) Edit(ctx context.Context, edit MemberEdit) (*Member, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	out, err := m.client.REST.UpdateGuildMember(ctx, m.GuildID, m.User.ID, &edit)
	if err != nil {
		return nil, err
	}
	return &Member{*out, m.GuildID, m.client}, nil
}

// SetNickname changes the nickname; an empty text removes it.
func (m *Member) SetNickname(ctx context.Context, nick string) error {
	edit := MemberEdit{Nick: Set(nick)}
	if nick == "" {
		edit.Nick = Null[string]()
	}
	_, err := m.Edit(ctx, edit)
	return err
}

// Timeout keeps the member from writing for d; 0 lifts it.
func (m *Member) Timeout(ctx context.Context, d time.Duration, reason string) error {
	edit := MemberEdit{CommunicationDisabledUntil: Null[time.Time]()}
	if d > 0 {
		edit.CommunicationDisabledUntil = Set(time.Now().Add(d).UTC().Truncate(time.Millisecond))
		if reason != "" {
			edit.TimeoutReason = Set(reason)
		}
	}
	_, err := m.Edit(ctx, edit)
	return err
}

// Kick removes the member.
func (m *Member) Kick(ctx context.Context) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.RemoveGuildMember(ctx, m.GuildID, m.User.ID)
}

// Ban bans the member.
func (m *Member) Ban(ctx context.Context, reason string) error {
	return (&Guild{GuildResponse: rest.GuildResponse{ID: m.GuildID}, client: m.client}).Ban(ctx, m.User.ID, reason)
}

// AddRole gives the member a role.
func (m *Member) AddRole(ctx context.Context, roleID Snowflake) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.AddGuildMemberRole(ctx, m.GuildID, m.User.ID, roleID)
}

// RemoveRole takes a role away.
func (m *Member) RemoveRole(ctx context.Context, roleID Snowflake) error {
	if m.client == nil {
		return errNoClient
	}
	return m.client.REST.RemoveGuildMemberRole(ctx, m.GuildID, m.User.ID, roleID)
}

// Send sends the member a direct message.
func (m *Member) Send(ctx context.Context, content string) (*Message, error) {
	if m.client == nil {
		return nil, errNoClient
	}
	return m.client.Users.Send(ctx, m.User.ID, content)
}

// --- Roles ---

// Mention returns the text that mentions the role.
func (r *Role) Mention() string { return "<@&" + string(r.ID) + ">" }

// Edit edits the role.
func (r *Role) Edit(ctx context.Context, edit RoleEdit) (*Role, error) {
	if r.client == nil {
		return nil, errNoClient
	}
	out, err := r.client.REST.UpdateGuildRole(ctx, r.GuildID, r.ID, &edit)
	if err != nil {
		return nil, err
	}
	return &Role{*out, r.GuildID, r.client}, nil
}

// SetName renames the role.
func (r *Role) SetName(ctx context.Context, name string) (*Role, error) {
	return r.Edit(ctx, RoleEdit{Name: &name})
}

// Delete deletes the role.
func (r *Role) Delete(ctx context.Context) error {
	if r.client == nil {
		return errNoClient
	}
	return r.client.REST.DeleteGuildRole(ctx, r.GuildID, r.ID)
}

// FetchMembers fetches all members through the gateway. The server allows this only about
// every 30 seconds per guild; the call waits until then.
func (g *Guild) FetchMembers(ctx context.Context) ([]*Member, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	nonce := strconv.FormatUint(rand.Uint64(), 36)
	chunks := make(chan *GuildMembersChunk, 64)
	limited := make(chan time.Duration, 1)
	// Watch instead of On: FetchMembers may be called in a handler of the same guild.
	defer g.client.Watch(Events.GuildMembersChunk, func(c *GuildMembersChunk) {
		if c.Nonce == nonce {
			select {
			case chunks <- c:
			case <-ctx.Done():
			}
		}
	})()
	defer g.client.Watch(Events.RateLimited, func(r *GatewayRateLimit) {
		if r.Meta.Nonce == nonce {
			limited <- time.Duration(r.RetryAfter * float64(time.Second))
		}
	})()

	request := func() error { return g.client.RequestMembers(ctx, g.ID, "", 0, nonce) }
	if err := request(); err != nil {
		return nil, err
	}
	var out []*Member
	for got := 0; ; {
		select {
		case c := <-chunks:
			out = append(out, c.Members...)
			if got++; got >= c.ChunkCount {
				return out, nil
			}
		case wait := <-limited:
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			}
			if err := request(); err != nil {
				return nil, err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
