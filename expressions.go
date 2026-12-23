package fluxer

import (
	"context"
	"reflect"
	"sync"

	"github.com/aethuel/fluxergo/rest"
)

// GuildEmoji is a custom emoji of a guild. In a message: emoji.String().
type GuildEmoji struct {
	Emoji
	GuildID Snowflake
	Creator *User // only known from CreateEmoji and FetchEmojis, otherwise nil

	client *Client
}

// GuildSticker is a sticker of a guild.
type GuildSticker struct {
	Sticker
	GuildID Snowflake
	Creator *User // only known from CreateSticker and FetchStickers, otherwise nil

	client *Client
}

// GuildEmojiUpdate: an emoji was renamed.
type GuildEmojiUpdate struct{ Old, New *GuildEmoji }

// GuildStickerUpdate: the name, description or tags of a sticker changed.
type GuildStickerUpdate struct{ Old, New *GuildSticker }

// StickerCreate describes a new sticker. Image comes from LoadImage.
type StickerCreate = rest.GuildStickerCreateRequest

// StickerEdit describes changes to a sticker.
type StickerEdit = rest.GuildStickerUpdateRequest

// CreateEmoji creates an emoji. image comes from LoadImage.
func (g *Guild) CreateEmoji(ctx context.Context, name, image string) (*GuildEmoji, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	e, err := g.client.REST.CreateGuildEmoji(ctx, g.ID, &rest.GuildEmojiCreateRequest{Name: name, Image: image})
	if err != nil {
		return nil, err
	}
	return &GuildEmoji{Emoji: *e, GuildID: g.ID, Creator: g.client.User(), client: g.client}, nil
}

// FetchEmojis fetches all emojis of the guild.
func (g *Guild) FetchEmojis(ctx context.Context) ([]*GuildEmoji, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	list, err := g.client.REST.ListGuildEmojis(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*GuildEmoji, len(list))
	for i, e := range list {
		out[i] = &GuildEmoji{Emoji{ID: e.ID, Animated: e.Animated, Name: e.Name}, g.ID, &e.User, g.client}
	}
	return out, nil
}

// CreateSticker creates a sticker.
func (g *Guild) CreateSticker(ctx context.Context, s StickerCreate) (*GuildSticker, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	out, err := g.client.REST.CreateGuildSticker(ctx, g.ID, &s)
	if err != nil {
		return nil, err
	}
	return &GuildSticker{Sticker: *out, GuildID: g.ID, Creator: g.client.User(), client: g.client}, nil
}

// FetchStickers fetches all stickers of the guild.
func (g *Guild) FetchStickers(ctx context.Context) ([]*GuildSticker, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	list, err := g.client.REST.ListGuildStickers(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*GuildSticker, len(list))
	for i, s := range list {
		out[i] = &GuildSticker{Sticker{ID: s.ID, Animated: s.Animated, Description: s.Description, Name: s.Name, Tags: s.Tags}, g.ID, &s.User, g.client}
	}
	return out, nil
}

// SetName renames the emoji.
func (e *GuildEmoji) SetName(ctx context.Context, name string) (*GuildEmoji, error) {
	if e.client == nil {
		return nil, errNoClient
	}
	out, err := e.client.REST.UpdateGuildEmoji(ctx, e.GuildID, e.ID, &rest.GuildEmojiUpdateRequest{Name: name})
	if err != nil {
		return nil, err
	}
	return &GuildEmoji{*out, e.GuildID, e.Creator, e.client}, nil
}

// Delete deletes the emoji.
func (e *GuildEmoji) Delete(ctx context.Context) error {
	if e.client == nil {
		return errNoClient
	}
	return e.client.REST.DeleteGuildEmoji(ctx, e.GuildID, e.ID, nil)
}

// Edit edits the sticker.
func (s *GuildSticker) Edit(ctx context.Context, edit StickerEdit) (*GuildSticker, error) {
	if s.client == nil {
		return nil, errNoClient
	}
	out, err := s.client.REST.UpdateGuildSticker(ctx, s.GuildID, s.ID, &edit)
	if err != nil {
		return nil, err
	}
	return &GuildSticker{*out, s.GuildID, s.Creator, s.client}, nil
}

// Delete deletes the sticker.
func (s *GuildSticker) Delete(ctx context.Context) error {
	if s.client == nil {
		return errNoClient
	}
	return s.client.REST.DeleteGuildSticker(ctx, s.GuildID, s.ID, nil)
}

// Fluxer sends the full list on every change. The individual events come from comparing it
// with the previous state, which is only kept if someone listens to these events.
type expressions struct {
	mu       sync.Mutex
	emojis   map[Snowflake][]Emoji
	stickers map[Snowflake][]Sticker
}

func (c *Client) listening(infos ...*eventInfo) bool {
	for _, i := range infos {
		if c.events.has(i.id) || load(&c.events.waiters[i.id]) != nil {
			return true
		}
	}
	return false
}

func (c *Client) tracksEmojis() bool {
	return c.listening(eventEmojiCreate.info, eventEmojiUpdate.info, eventEmojiDelete.info)
}

func (c *Client) tracksStickers() bool {
	return c.listening(eventStickerCreate.info, eventStickerUpdate.info, eventStickerDelete.info)
}

func (x *expressions) learn(c *Client, g *Guild) {
	if c.tracksEmojis() {
		x.swapEmojis(g.ID, g.Emojis)
	}
	if c.tracksStickers() {
		x.swapStickers(g.ID, g.Stickers)
	}
}

func (x *expressions) forget(guild Snowflake) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.emojis, guild)
	delete(x.stickers, guild)
}

func (x *expressions) swapEmojis(guild Snowflake, now []Emoji) (before []Emoji, known bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.emojis == nil {
		x.emojis = make(map[Snowflake][]Emoji)
	}
	before, known = x.emojis[guild]
	x.emojis[guild] = now
	return before, known
}

func (x *expressions) swapStickers(guild Snowflake, now []Sticker) (before []Sticker, known bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.stickers == nil {
		x.stickers = make(map[Snowflake][]Sticker)
	}
	before, known = x.stickers[guild]
	x.stickers[guild] = now
	return before, known
}

func emojisChanged(c *Client, v *GuildEmojis) *GuildEmojis {
	if !c.tracksEmojis() {
		return v
	}
	before, known := c.expressions.swapEmojis(v.GuildID, v.Emojis)
	if !known {
		return v
	}
	wrap := func(e Emoji) *GuildEmoji { return &GuildEmoji{Emoji: e, GuildID: v.GuildID, client: c} }
	compare(before, v.Emojis, func(e Emoji) Snowflake { return e.ID },
		func(e Emoji) { c.emit(eventEmojiCreate, wrap(e)) },
		func(old, e Emoji) { c.emit(eventEmojiUpdate, &GuildEmojiUpdate{wrap(old), wrap(e)}) },
		func(e Emoji) { c.emit(eventEmojiDelete, wrap(e)) })
	return v
}

func stickersChanged(c *Client, v *GuildStickers) *GuildStickers {
	if !c.tracksStickers() {
		return v
	}
	before, known := c.expressions.swapStickers(v.GuildID, v.Stickers)
	if !known {
		return v
	}
	wrap := func(s Sticker) *GuildSticker { return &GuildSticker{Sticker: s, GuildID: v.GuildID, client: c} }
	compare(before, v.Stickers, func(s Sticker) Snowflake { return s.ID },
		func(s Sticker) { c.emit(eventStickerCreate, wrap(s)) },
		func(old, s Sticker) { c.emit(eventStickerUpdate, &GuildStickerUpdate{wrap(old), wrap(s)}) },
		func(s Sticker) { c.emit(eventStickerDelete, wrap(s)) })
	return v
}

func compare[T any](before, now []T, id func(T) Snowflake, created func(T), changed func(old, now T), deleted func(T)) {
	old := make(map[Snowflake]T, len(before))
	for _, v := range before {
		old[id(v)] = v
	}
	for _, v := range now {
		o, ok := old[id(v)]
		delete(old, id(v))
		switch {
		case !ok:
			created(v)
		case !reflect.DeepEqual(o, v):
			changed(o, v)
		}
	}
	for _, v := range before {
		if _, gone := old[id(v)]; gone {
			deleted(v)
		}
	}
}
