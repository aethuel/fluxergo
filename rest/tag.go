package rest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
)

// Tag is the name and discriminator, e.g. "max#1234". Without a discriminator just "max".
func (u UserPartialResponse) Tag() string { return tag(u.Username, u.Discriminator) }

// Tag is the name and discriminator, see UserPartialResponse.Tag.
func (u UserPrivateResponse) Tag() string { return tag(u.Username, u.Discriminator) }

func tag(name, discriminator string) string {
	if discriminator == "" {
		return name
	}
	return name + "#" + discriminator
}

// Partial is the public part of the account.
func (u UserPrivateResponse) Partial() UserPartialResponse {
	return UserPartialResponse{
		ID: u.ID, Username: u.Username, Discriminator: u.Discriminator, GlobalName: u.GlobalName,
		Avatar: u.Avatar, AvatarColor: u.AvatarColor, Bot: u.Bot, System: u.System, Flags: u.Flags,
	}
}

var numbered, tagless = decoding(false), decoding(true)

// DecodeOptions clears Discriminator where "0000" means "none": on instances without
// numbers and for webhooks. Before the discovery, numbers are assumed.
func (c *Client) DecodeOptions() json.Options {
	if e := c.endpoints.Load(); e != nil && e.tagless {
		return tagless
	}
	return numbered
}

func decoding(tagless bool) json.Options {
	return json.WithUnmarshalers(json.JoinUnmarshalers(
		cleaned(tagless, func(u *UserPartialResponse) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *UserPrivateResponse) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *UserUpdateResponse) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *ClaimAccountResponseUser) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *InviteResponseInviter) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *GuildMemberSearchResult) (*string, bool) { return &u.Discriminator, u.IsBot }),
		cleaned(tagless, func(u *OAuth2MeResponseUser) (*string, bool) { return &u.Discriminator, u.Bot }),
		cleaned(tagless, func(u *OAuth2UserInfoResponse) (*string, bool) { return &u.Discriminator, u.Bot }),
	))
}

func cleaned[T any](tagless bool, read func(*T) (discriminator *string, bot bool)) *json.Unmarshalers {
	return json.UnmarshalFromFunc(func(d *jsontext.Decoder, u *T) error {
		err := json.UnmarshalDecode(d, u, json.WithUnmarshalers(nil)) // nil, otherwise the function would call itself
		if number, bot := read(u); (tagless || bot) && strings.Trim(*number, "0") == "" {
			*number = ""
		}
		return err
	})
}

// Tagless reports whether the users of the instance have no numbers behind their names. Before the first request this is
// not known, and then false.
func (c *Client) Tagless() bool {
	e := c.endpoints.Load()
	return e != nil && e.tagless
}
