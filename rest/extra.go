package rest

// Mention returns the text that mentions the user.
func (u UserPartialResponse) Mention() string { return "<@" + string(u.ID) + ">" }

// DisplayName is the display name, or else the username.
func (u UserPartialResponse) DisplayName() string {
	if u.GlobalName != "" {
		return u.GlobalName
	}
	return u.Username
}

// String returns the notation used in messages.
func (e GuildEmojiResponse) String() string {
	if e.Animated {
		return "<a:" + e.Name + ":" + string(e.ID) + ">"
	}
	return "<:" + e.Name + ":" + string(e.ID) + ">"
}

// Permissions around threads and forum posts, which the API document leaves out.
const (
	PermissionManageThreads         Permissions = 1 << 34
	PermissionCreatePublicThreads   Permissions = 1 << 35
	PermissionCreatePrivateThreads  Permissions = 1 << 36
	PermissionSendMessagesInThreads Permissions = 1 << 38
)

// Further values the API document leaves out.
const (
	MessageFlagFailedToMentionSomeRolesInThread MessageFlags    = 1 << 8
	PublicUserFlagProfileHidden                 PublicUserFlags = 1 << 7
)

type permissionName struct {
	bit  Permissions
	name string
}

var threadPermissionNames = []permissionName{
	{PermissionManageThreads, "MANAGE_THREADS"}, {PermissionCreatePublicThreads, "CREATE_PUBLIC_THREADS"},
	{PermissionCreatePrivateThreads, "CREATE_PRIVATE_THREADS"}, {PermissionSendMessagesInThreads, "SEND_MESSAGES_IN_THREADS"},
}

// Names lists the set permissions the way Fluxer calls them, e.g. BAN_MEMBERS.
func (p Permissions) Names() []string {
	var out []string
	for _, list := range [][]permissionName{permissionNames, threadPermissionNames} {
		for _, n := range list {
			if p&n.bit != 0 {
				out = append(out, n.name)
			}
		}
	}
	return out
}

// Missing returns which of the needed permissions are not set. Administrators miss none.
func (p Permissions) Missing(needed Permissions) Permissions {
	if p&PermissionAdministrator != 0 {
		return 0
	}
	return needed &^ p
}
