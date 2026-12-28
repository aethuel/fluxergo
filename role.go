package fluxer

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// Role is a role of a guild. In a text it becomes a mention.
type Role struct {
	ID            Snowflake   `json:"id"`
	GuildID       Snowflake   `json:"-"`
	Name          string      `json:"name"`
	Color         int         `json:"color"`
	Hoist         bool        `json:"hoist"` // its members appear in a group of their own
	HoistPosition int         `json:"hoist_position,omitzero"`
	Icon          string      `json:"icon,omitzero"` // see IconURL
	UnicodeEmoji  string      `json:"unicode_emoji,omitzero"`
	Position      int         `json:"position"`
	Permissions   Permissions `json:"permissions"`
	Managed       bool        `json:"managed"` // it belongs to a bot
	Mentionable   bool        `json:"mentionable"`
	Tags          *RoleTags   `json:"tags,omitzero"`

	client *Client
}

// RoleTags say what a role is for.
type RoleTags struct {
	BotID Snowflake `json:"bot_id,omitzero"` // the bot it belongs to
}

func (r *Role) key() Snowflake { return r.ID }
func (r *Role) bind(c *Client) { r.client = c }

func (r *Role) in(guild Snowflake) *Role {
	r.GuildID = guild
	return r
}

// role returns a role that exists, even if the client does not know more about it.
func (c *Client) role(guild, id Snowflake) *Role {
	if c != nil {
		if r := c.cache.role(guild, id); r != nil {
			return r
		}
	}
	return &Role{ID: id, GuildID: guild, client: c}
}

// String is the text that mentions the role.
func (r *Role) String() string {
	if r.IsEveryone() {
		return "@everyone"
	}
	return RoleMention(r.ID)
}

// CreatedAt is when the role was made.
func (r *Role) CreatedAt() time.Time { return r.ID.Time() }

// Guild is the guild of the role. If the client does not know it, only its ID is set.
func (r *Role) Guild() *Guild { return r.client.guild(r.GuildID) }

// IsEveryone reports whether this is @everyone, the role all members have.
func (r *Role) IsEveryone() bool { return r.ID == r.GuildID }

// HexColor is the Color as a text, for example "#5865f2".
func (r *Role) HexColor() string { return hexOf(r.Color) }

// IconURL is the address of the picture, "" without one.
func (r *Role) IconURL(options ...ImageURLOptions) string {
	return r.client.picture(r.Icon, options, "role-icons", string(r.ID))
}

// Members are the members with this role, as far as the client knows them.
func (r *Role) Members() Collection[*GuildMember] {
	return r.Guild().Members.Cache.Filter(func(m *GuildMember) bool { return r.IsEveryone() || slices.Contains(m.RoleIDs, r.ID) })
}

// FetchMemberCount fetches how many members have the role. For several roles, guild.Roles.FetchMemberCounts asks only once.
func (r *Role) FetchMemberCount(ctx context.Context) (int, error) {
	if r.IsEveryone() {
		g, err := r.Guild().Fetch(ctx)
		if err != nil {
			return 0, err
		}
		return g.MemberCount, nil
	}
	all, err := r.Guild().Roles.FetchMemberCounts(ctx)
	return all[r.ID], err
}

// ComparePositionTo is above 0 if the role stands above the other one, and below 0 if it stands under it.
func (r *Role) ComparePositionTo(other *Role) int {
	return cmp.Or(cmp.Compare(r.Position, other.Position), compareIDs(other.ID, r.ID)) // of two at the same place the older one wins
}

// PermissionsIn is what the role alone allows in a channel.
func (r *Role) PermissionsIn(channel *Channel) Permissions { return channel.PermissionsFor(r) }

// Edit changes the role.
func (r *Role) Edit(ctx context.Context, options RoleEditOptions) (*Role, error) {
	return r.Guild().Roles.Edit(ctx, r.ID, options)
}

// SetName renames the role.
func (r *Role) SetName(ctx context.Context, name string, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{Name: &name, Reason: first(reason)})
}

// SetColor changes the color, see ColorResolvable. 0 removes it.
func (r *Role) SetColor[C ColorResolvable](ctx context.Context, color C, reason ...string) (*Role, error) {
	n, err := ResolveColor(color)
	if err != nil {
		return nil, err
	}
	return r.Edit(ctx, RoleEditOptions{Color: &n, Reason: first(reason)})
}

// SetHoist shows the members with this role in a group of their own, or not.
func (r *Role) SetHoist(ctx context.Context, hoist bool, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{Hoist: &hoist, Reason: first(reason)})
}

// SetMentionable lets everybody mention the role, or not.
func (r *Role) SetMentionable(ctx context.Context, mentionable bool, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{Mentionable: &mentionable, Reason: first(reason)})
}

// SetPermissions replaces the permissions of the role.
func (r *Role) SetPermissions(ctx context.Context, permissions Permissions, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{Permissions: &permissions, Reason: first(reason)})
}

// SetIcon changes the picture: a file, an address, or "" to remove it.
func (r *Role) SetIcon(ctx context.Context, icon string, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{Icon: &icon, Reason: first(reason)})
}

// SetUnicodeEmoji shows an emoji instead of a picture, "" removes it.
func (r *Role) SetUnicodeEmoji(ctx context.Context, emoji string, reason ...string) (*Role, error) {
	return r.Edit(ctx, RoleEditOptions{UnicodeEmoji: &emoji, Reason: first(reason)})
}

// SetPosition moves the role. The lowest place above @everyone is 1.
func (r *Role) SetPosition(ctx context.Context, position int, options ...SetRolePositionOptions) error {
	return r.Guild().Roles.SetPosition(ctx, r.ID, position, options...)
}

// Delete deletes the role.
func (r *Role) Delete(ctx context.Context, reason ...string) error {
	return r.Guild().Roles.Delete(ctx, r.ID, reason...)
}

// --- guild.Roles ---

// RoleManager is guild.Roles.
type RoleManager struct {
	// Cache are the roles of the guild, the highest first and @everyone last.
	Cache Cache[*Role]
	guild *Guild
}

type rolesOfGuild struct{ g *Guild }

func (v rolesOfGuild) get(id Snowflake) *Role {
	if v.g.client == nil {
		return nil
	}
	if r := v.g.client.cache.role(v.g.ID, id); r != nil || v.g.loaded == nil {
		return r
	}
	return Collection[*Role](v.g.loaded.Roles).Get(id)
}

func (v rolesOfGuild) values() []*Role {
	if v.g.client == nil {
		return nil
	}
	if list := v.g.client.cache.roles(v.g.ID); list != nil || v.g.loaded == nil {
		return list
	}
	return sortRoles(slices.Clone(v.g.loaded.Roles))
}

func (v rolesOfGuild) size() int { return len(v.values()) }

func sortRoles(list []*Role) []*Role {
	slices.SortFunc(list, func(a, b *Role) int { return b.ComparePositionTo(a) })
	return list
}

// Everyone is the role all members have, nil if the client does not know it.
func (m RoleManager) Everyone() *Role { return m.Cache.Get(m.guild.id()) }

// Highest is the role that stands above all others.
func (m RoleManager) Highest() *Role { return m.Cache.First() }

// BotRoleFor is the role that belongs to a bot, nil if there is none.
func (m RoleManager) BotRoleFor[U UserResolvable](user U) *Role {
	id := idOf(user)
	return m.Cache.Find(func(r *Role) bool { return r.Tags != nil && r.Tags.BotID == id })
}

// Fetch returns a role, from the cache if possible. IsNotFound means that there is no such role.
func (m RoleManager) Fetch[R RoleResolvable](ctx context.Context, role R, options ...FetchOptions) (*Role, error) {
	id, o := idOf(role), first(options)
	if r := m.Cache.Get(id); r != nil && !o.Force {
		return r, nil
	}
	all, err := m.FetchAll(ctx, o)
	return oneOf(all, id, err, rest.CodeUnknownRole, "Role")
}

// FetchAll fetches all roles of the guild.
func (m RoleManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*Role], error) {
	c := m.guild.owner()
	list, err := c.list[Role](ctx, rest.Ops.ListGuildRoles, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		r.GuildID = m.guild.id()
	}
	if first(options).keeps() {
		c.cache.putRoles(m.guild.id(), list...)
	}
	return sortRoles(list), nil
}

// FetchMemberCounts fetches how many members have each role, without @everyone (that is Guild.MemberCount). The bot needs
// permission to manage roles. The numbers can be up to 30 seconds old.
func (m RoleManager) FetchMemberCounts(ctx context.Context) (map[Snowflake]int, error) {
	c := m.guild.owner()
	if c == nil {
		return nil, errNoClient
	}
	list, err := c.REST.GetGuildRoleMemberCounts(ctx, m.guild.id())
	if err != nil {
		return nil, err
	}
	out := make(map[Snowflake]int, len(list))
	for id, n := range list {
		out[Snowflake(id)] = n
	}
	return out, nil
}

// RoleCreateOptions describe a new role.
type RoleCreateOptions struct {
	Name         string       `json:"name"`
	Color        int          `json:"color,omitzero"`       // for example Colors.Red
	Permissions  *Permissions `json:"permissions,omitzero"` // without it the same as @everyone
	Icon         string       `json:"icon,omitzero"`        // a file or an address
	UnicodeEmoji string       `json:"unicode_emoji,omitzero"`
	Hoist        bool         `json:"-"`
	Mentionable  bool         `json:"-"`
	Position     int          `json:"-"` // without it at the bottom
	Reason       string       `json:"-"`

	IconSourceRoleID Snowflake `json:"icon_source_role_id,omitzero"` // copies the icon of another role instead
}

// Create creates a role.
func (m RoleManager) Create(ctx context.Context, options RoleCreateOptions) (*Role, error) {
	c := m.guild.owner()
	if options.Name == "" {
		options.Name = "new role" // the server wants one
	}
	icon, err := c.image(ctx, options.Icon)
	if err != nil {
		return nil, err
	}
	options.Icon = icon
	r, err := c.call[Role](because(ctx, options.Reason), rest.Ops.CreateGuildRole, options, m.guild.id())
	if err != nil {
		return nil, err
	}
	r.GuildID = m.guild.id()
	if options.Hoist || options.Mentionable { // Fluxer does not take these at once
		more := RoleEditOptions{Reason: options.Reason}
		if options.Hoist {
			more.Hoist = new(true)
		}
		if options.Mentionable {
			more.Mentionable = new(true)
		}
		if r, err = r.Edit(ctx, more); err != nil {
			return nil, err
		}
	}
	if options.Position > 0 {
		if err := r.SetPosition(ctx, options.Position, SetRolePositionOptions{Reason: options.Reason}); err != nil {
			return r, err
		}
	}
	c.cache.addRole(r)
	return r, nil
}

// RoleEditOptions describe changes to a role. Only what is set changes, new("") removes something.
type RoleEditOptions struct {
	Name          *string      `json:"name,omitzero"`
	Color         *int         `json:"color,omitzero"`
	Hoist         *bool        `json:"hoist,omitzero"`
	HoistPosition *int         `json:"hoist_position,omitzero"`
	Permissions   *Permissions `json:"permissions,omitzero"`
	Mentionable   *bool        `json:"mentionable,omitzero"`
	Icon          *string      `json:"icon,omitzero"` // a file or an address
	UnicodeEmoji  *string      `json:"unicode_emoji,omitzero"`
	Position      *int         `json:"-"`
	Reason        string       `json:"-"`
}

// Edit changes a role.
func (m RoleManager) Edit[R RoleResolvable](ctx context.Context, role R, options RoleEditOptions) (*Role, error) {
	c, id := m.guild.owner(), idOf(role)
	if err := c.images(ctx, &options.Icon); err != nil {
		return nil, err
	}
	if options.Position != nil {
		if err := m.SetPosition(ctx, id, *options.Position, SetRolePositionOptions{Reason: options.Reason}); err != nil {
			return nil, err
		}
	}
	r, err := c.call[Role](because(ctx, options.Reason), rest.Ops.UpdateGuildRole, edit{options}, m.guild.id(), id)
	if err != nil {
		return nil, err
	}
	return r.in(m.guild.id()), nil
}

// Delete deletes a role.
func (m RoleManager) Delete[R RoleResolvable](ctx context.Context, role R, reason ...string) error {
	return m.guild.owner().run(because(ctx, reason...), rest.Ops.DeleteGuildRole, nil, m.guild.id(), idOf(role))
}

// SetRolePositionOptions change what SetPosition does.
type SetRolePositionOptions struct {
	Relative bool // position is how many places to move up, or down if it is negative
	Reason   string
}

// SetPosition moves a role. The lowest place above @everyone is 1.
func (m RoleManager) SetPosition[R RoleResolvable](ctx context.Context, role R, position int, options ...SetRolePositionOptions) error {
	id, o := idOf(role), first(options)
	if o.Relative {
		r, err := m.Fetch(ctx, id)
		if err != nil {
			return err
		}
		position += r.Position
	}
	return m.SetPositions(because(ctx, o.Reason), []RolePosition{{id, position}})
}

// RolePosition is where a role goes.
type RolePosition struct {
	Role     Snowflake `json:"id"`
	Position int       `json:"position"`
}

// SetPositions moves several roles at once.
func (m RoleManager) SetPositions(ctx context.Context, positions []RolePosition) error {
	return m.guild.owner().run(ctx, rest.Ops.UpdateGuildRolePositions, positions, m.guild.id())
}

// ComparePositions is above 0 if the first role stands above the second one, and below 0 if it stands under it.
func (m RoleManager) ComparePositions[A, B RoleResolvable](role1 A, role2 B) int {
	a, b := m.Cache.Get(idOf(role1)), m.Cache.Get(idOf(role2))
	if a == nil || b == nil {
		return 0
	}
	return a.ComparePositionTo(b)
}

// --- Roles members can take themselves ---

// RoleSection is a group of roles that members can take themselves.
type RoleSection struct {
	ID           Snowflake // of a section that is there already, empty for a new one
	Title        string    // text above the roles
	Roles        []Snowflake
	Descriptions map[Snowflake]string // what to know about a role, shown next to it
	Max          int                  // how many of them somebody can have at the same time, 0 for all
	Required     []Snowflake          // only for members who have one of these roles
}

// SetSelfAssignable chooses which roles members can take and give back themselves. Without any sections there are none.
// Fluxer turns this on step by step. Where it is still off, the error has the code rest.CodeSelfAssignableRolesUnavailable.
func (m RoleManager) SetSelfAssignable(ctx context.Context, sections ...RoleSection) error {
	c, id := m.guild.owner(), m.guild.id()
	if c == nil {
		return errNoClient
	}
	body := &rest.GuildSelfAssignableRoleSectionsUpdateRequest{Sections: []rest.GuildSelfAssignableRoleSectionsUpdateRequestSection{}}
	for _, s := range sections {
		out := rest.GuildSelfAssignableRoleSectionsUpdateRequestSection{Content: &s.Title, RequiredRoleIDs: s.Required}
		if s.ID != "" {
			out.ID = &s.ID
		}
		if s.Max > 0 {
			out.MaxRoles = rest.Set(s.Max)
		}
		for _, id := range s.Roles {
			role := rest.GuildSelfAssignableRoleSectionsUpdateRequestSectionRole{ID: id}
			if text := s.Descriptions[id]; text != "" {
				role.Description = &text
			}
			out.Roles = append(out.Roles, role)
		}
		body.Sections = append(body.Sections, out)
	}
	now, err := m.guild.Fetch(ctx)
	if err != nil {
		return err
	}
	const feature = "SELF_ASSIGNABLE_ROLES_ENABLED" // without it nobody can take the roles
	if on := len(sections) > 0; on != slices.Contains(now.Features, feature) {
		if _, err := now.setFeature(ctx, feature, on, nil); err != nil {
			return err
		}
	}
	return c.run(ctx, rest.Ops.UpdateGuildSelfAssignableRoles, body, id)
}

// Take gives the own account this role, if members can take it themselves.
func (r *Role) Take(ctx context.Context) error {
	return r.client.run(ctx, rest.Ops.AddCurrentGuildMemberRole, nil, r.GuildID, r.ID)
}

// Drop gives a role back that the own account has taken.
func (r *Role) Drop(ctx context.Context) error {
	return r.client.run(ctx, rest.Ops.RemoveCurrentGuildMemberRole, nil, r.GuildID, r.ID)
}
