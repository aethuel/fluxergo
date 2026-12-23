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
