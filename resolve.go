package fluxer

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Wherever discord.js takes an ID or the object itself, these allow both.
type (
	// UserResolvable is a user, also Client.User, or who a member or message belongs to, or an ID.
	UserResolvable interface {
		~string | *User | *ClientUser | *GuildMember | *ThreadMember | *Message
	}
	// RoleResolvable is a role or its ID.
	RoleResolvable interface{ ~string | *Role }
	// RolesResolvable are one or more roles.
	RolesResolvable interface {
		~string | *Role | []Snowflake | []*Role | Collection[*Role]
	}
	// ChannelResolvable is a channel or its ID.
	ChannelResolvable interface{ ~string | *Channel }
	// MessageResolvable is a message or its ID.
	MessageResolvable interface{ ~string | *Message }
	// MessagesResolvable are messages, their IDs, or a number for the latest ones.
	MessagesResolvable interface {
		int | []Snowflake | []*Message | Collection[*Message]
	}
	// EmojiResolvable is an emoji: "👍", "name:id", what appears in a message, or a GuildEmoji.
	EmojiResolvable interface{ ~string | *GuildEmoji | *Emoji }
	// StickerResolvable is a sticker or its ID.
	StickerResolvable interface{ ~string | *Sticker }
	// SoundboardSoundResolvable is a sound or its ID.
	SoundboardSoundResolvable interface{ ~string | *SoundboardSound }
	// MemberOrRole is somebody or a role, for permissions in a channel.
	MemberOrRole interface{ *GuildMember | *Role }
	// ColorResolvable is a color: 0x5865F2, "#5865F2", a name of Colors like "Blurple", "Random", or red, green and blue.
	ColorResolvable interface{ ~int | ~string | [3]int }
)

// text is the content of any type that is a string.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case Snowflake:
		return string(v)
	}
	if r := reflect.ValueOf(v); r.Kind() == reflect.String {
		return r.String()
	}
	return ""
}

func idOf(v any) Snowflake {
	switch v := v.(type) {
	case *Message:
		if v != nil && v.Author != nil {
			return v.Author.ID
		}
		return ""
	case keyed:
		if r := reflect.ValueOf(v); r.Kind() == reflect.Pointer && r.IsNil() {
			return ""
		}
		return v.key()
	}
	return Snowflake(text(v))
}

func messageID(v any) Snowflake {
	if m, ok := v.(*Message); ok {
		if m == nil {
			return ""
		}
		return m.ID
	}
	return Snowflake(text(v))
}

func roleIDs(v any) []Snowflake {
	switch v := v.(type) {
	case []Snowflake:
		return v
	case []*Role:
		return Collection[*Role](v).Keys()
	case Collection[*Role]:
		return v.Keys()
	}
	return []Snowflake{idOf(v)}
}

// --- Pictures ---

// image makes what the server expects of a file on disk, an address on the web or a finished data: address.
func (c *Client) image(ctx context.Context, source string) (string, error) {
	if source == "" || strings.HasPrefix(source, "data:") {
		return source, nil
	}
	data, err := c.load(ctx, source)
	if err != nil {
		return "", fmt.Errorf("fluxer: picture: %w", err)
	}
	return imageData(data)
}

// sound is like image. The server finds out itself what kind of sound it is.
func (c *Client) sound(ctx context.Context, source string) (string, error) {
	if source == "" || strings.HasPrefix(source, "data:") {
		return source, nil
	}
	data, err := c.load(ctx, source)
	if err != nil {
		return "", fmt.Errorf("fluxer: sound: %w", err)
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

func (c *Client) load(ctx context.Context, source string) ([]byte, error) {
	if !isWeb(source) {
		return os.ReadFile(source)
	}
	if c == nil {
		return nil, errNoClient
	}
	body, err := c.REST.Download(ctx, source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(io.LimitReader(body, 64<<20))
}

func imageData(data []byte) (string, error) {
	typ := http.DetectContentType(data)
	if !strings.HasPrefix(typ, "image/") {
		return "", fmt.Errorf("fluxer: this is not a picture but %s", typ)
	}
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// images replaces pictures in options. Those that are not set stay that way.
func (c *Client) images(ctx context.Context, fields ...**string) error {
	for _, f := range fields {
		if *f == nil {
			continue
		}
		data, err := c.image(ctx, **f)
		if err != nil {
			return err
		}
		*f = &data
	}
	return nil
}

// --- Colors ---

// Colors are named colors, the same as in discord.js.
var Colors = struct {
	Default, White, Aqua, Green, Blue, Yellow, Purple, LuminousVividPink, Fuchsia, Gold, Orange, Red, Grey, Navy, DarkAqua, DarkGreen,
	DarkBlue, DarkPurple, DarkVividPink, DarkGold, DarkOrange, DarkRed, DarkGrey, DarkerGrey, LightGrey, DarkNavy, Blurple, Greyple,
	DarkButNotBlack, NotQuiteBlack int
}{
	Default: 0x000000, White: 0xFFFFFF, Aqua: 0x1ABC9C, Green: 0x57F287, Blue: 0x3498DB, Yellow: 0xFEE75C, Purple: 0x9B59B6,
	LuminousVividPink: 0xE91E63, Fuchsia: 0xEB459E, Gold: 0xF1C40F, Orange: 0xE67E22, Red: 0xED4245, Grey: 0x95A5A6, Navy: 0x34495E,
	DarkAqua: 0x11806A, DarkGreen: 0x1F8B4C, DarkBlue: 0x206694, DarkPurple: 0x71368A, DarkVividPink: 0xAD1457, DarkGold: 0xC27C0E,
	DarkOrange: 0xA84300, DarkRed: 0x992D22, DarkGrey: 0x979C9F, DarkerGrey: 0x7F8C8D, LightGrey: 0xBCC0C0, DarkNavy: 0x2C3E50,
	Blurple: 0x5865F2, Greyple: 0x99AAB5, DarkButNotBlack: 0x2C2F33, NotQuiteBlack: 0x23272A,
}

var hexColor = regexp.MustCompile(`^#?([0-9A-Fa-f]{6})$`)

// ResolveColor turns a color into its number, see ColorResolvable.
func ResolveColor[C ColorResolvable](color C) (int, error) {
	n := -1
	switch v := any(color).(type) {
	case [3]int:
		n = v[0]<<16 | v[1]<<8 | v[2]
	case int:
		n = v
	default:
		if r := reflect.ValueOf(v); r.Kind() == reflect.Int {
			n = int(r.Int())
			break
		}
		switch name := text(v); {
		case name == "Random":
			n = rand.IntN(0x1000000)
		case hexColor.MatchString(name):
			x, _ := strconv.ParseInt(strings.TrimPrefix(name, "#"), 16, 32)
			n = int(x)
		default:
			if f := reflect.ValueOf(Colors).FieldByName(name); name != "" && f.IsValid() {
				n = int(f.Int())
			}
		}
	}
	if n < 0 || n > 0xFFFFFF {
		return 0, fmt.Errorf("fluxer: %v is no color", color)
	}
	return n, nil
}

func hexOf(color int) string { return fmt.Sprintf("#%06x", color) }

// --- Emojis ---

var emojiInText = regexp.MustCompile(`^<?(?:(a)?:)?([\w-]{2,32}):(\d{17,20})>?$`)

// ParseEmoji reads an emoji the way it appears in a message, like "<:party:123>" or "👍". It is nil if that is no emoji.
func ParseEmoji(s string) *Emoji {
	if !strings.Contains(s, ":") {
		if s == "" {
			return nil
		}
		return &Emoji{Name: s}
	}
	m := emojiInText.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	return &Emoji{ID: Snowflake(m[3]), Name: m[2], Animated: m[1] != ""}
}

// emoji finds out which emoji is meant. It is nil without one.
func (c *Client) emoji(v any) *Emoji {
	switch v := v.(type) {
	case *GuildEmoji:
		if v == nil {
			return nil
		}
		return &v.Emoji
	case *Emoji:
		return v
	}
	s := text(v)
	if s != "" && strings.Trim(s, "0123456789") == "" && len(s) >= 17 && c != nil {
		if e := ResolveGuildEmoji(c, Snowflake(s)); e != nil {
			return &e.Emoji
		}
	}
	if e := ParseEmoji(s); e != nil || s == "" {
		return e
	}
	return &Emoji{Name: s} // the server says what is wrong with it
}
