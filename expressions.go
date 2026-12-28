package fluxer

import (
	"context"
	"slices"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// GuildEmoji is an emoji of a guild. In a text it becomes the picture: fmt.Sprint("Party ", emoji).
type GuildEmoji struct {
	Emoji
	GuildID Snowflake `json:"guild_id,omitzero"`
	Author  *User     `json:"user,omitzero"` // who made it; only known after Create or FetchAuthor
	NSFW    bool      `json:"nsfw,omitzero"`
}

func (e *GuildEmoji) bind(c *Client) {
	e.client = c
	e.Author = c.adopt(e.Author)
}

// CreatedAt is when the emoji was made.
func (e *GuildEmoji) CreatedAt() time.Time { return e.ID.Time() }

// Guild is the guild of the emoji. If the client does not know it, only its ID is set.
func (e *GuildEmoji) Guild() *Guild { return e.client.guild(e.GuildID) }

// FetchAuthor returns who made the emoji.
func (e *GuildEmoji) FetchAuthor(ctx context.Context) (*User, error) {
	return e.Guild().Emojis.FetchAuthor(ctx, e.ID)
}

// GuildEmojiEditOptions describe changes to an emoji.
type GuildEmojiEditOptions struct {
	Name   string
	Reason string
}

// Edit changes the emoji.
func (e *GuildEmoji) Edit(ctx context.Context, options GuildEmojiEditOptions) (*GuildEmoji, error) {
	return e.Guild().Emojis.Edit(ctx, e.ID, options)
}

// SetName renames the emoji.
func (e *GuildEmoji) SetName(ctx context.Context, name string, reason ...string) (*GuildEmoji, error) {
	return e.Edit(ctx, GuildEmojiEditOptions{name, first(reason)})
}

// Delete deletes the emoji.
func (e *GuildEmoji) Delete(ctx context.Context, reason ...string) error {
	return e.Guild().Emojis.Delete(ctx, e.ID, reason...)
}

func (e *GuildEmoji) sameAs(o *GuildEmoji) bool {
	return e.Name == o.Name && e.Animated == o.Animated && e.NSFW == o.NSFW
}

// --- guild.Emojis ---

// GuildEmojiManager is guild.Emojis.
type GuildEmojiManager struct {
	// Cache are the emojis of the guild.
	Cache Cache[*GuildEmoji]
	guild *Guild
}

func (m GuildEmojiManager) from(e *GuildEmoji, err error) (*GuildEmoji, error) {
	if err != nil {
		return nil, err
	}
	e.GuildID = m.guild.id()
	return e, nil
}

// GuildEmojiCreateOptions describe a new emoji.
type GuildEmojiCreateOptions struct {
	Attachment string // the picture: a file or an address
	Name       string
	Reason     string
}

// Create creates an emoji.
func (m GuildEmojiManager) Create(ctx context.Context, options GuildEmojiCreateOptions) (*GuildEmoji, error) {
	c := m.guild.owner()
	image, err := c.image(ctx, options.Attachment)
	if err != nil {
		return nil, err
	}
	e, err := m.from(c.call[GuildEmoji](because(ctx, options.Reason), rest.Ops.CreateGuildEmoji, &rest.GuildEmojiCreateRequest{Name: options.Name, Image: image}, m.guild.id()))
	if err == nil {
		e.Author = c.me()
	}
	return e, err
}

// Clone copies an emoji of another guild into this one. The other guild has to allow it, it then has the feature
// CLONE_EMOJI_ENABLED.
func (m GuildEmojiManager) Clone(ctx context.Context, emojiID Snowflake, reason ...string) (*GuildEmoji, error) {
	c := m.guild.owner()
	e, err := m.from(c.call[GuildEmoji](because(ctx, reason...), rest.Ops.CloneGuildEmoji, &rest.GuildEmojiCloneRequest{SourceEmojiID: emojiID}, m.guild.id()))
	if err == nil {
		e.Author = c.me()
	}
	return e, err
}

// Fetch returns an emoji, from the cache if possible. IsNotFound means that there is no such emoji.
func (m GuildEmojiManager) Fetch(ctx context.Context, id Snowflake, options ...FetchOptions) (*GuildEmoji, error) {
	o := first(options)
	if e := m.Cache.Get(id); e != nil && !o.Force {
		return e, nil
	}
	all, err := m.FetchAll(ctx, o)
	return oneOf(all, id, err, rest.CodeUnknownEmoji, "Emoji")
}

// FetchAll fetches all emojis of the guild, with who made them.
func (m GuildEmojiManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*GuildEmoji], error) {
	c := m.guild.owner()
	list, err := c.list[GuildEmoji](ctx, rest.Ops.ListGuildEmojis, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		e.GuildID = m.guild.id()
	}
	if first(options).keeps() {
		c.cache.setEmojis(m.guild.id(), list)
	}
	return list, nil
}

// FetchAuthor returns who made an emoji.
func (m GuildEmojiManager) FetchAuthor(ctx context.Context, id Snowflake) (*User, error) {
	if e := m.Cache.Get(id); e != nil && e.Author != nil {
		return e.Author, nil
	}
	e, err := m.Fetch(ctx, id, FetchOptions{Force: true})
	if err != nil {
		return nil, err
	}
	return e.Author, nil
}

// Edit changes an emoji.
func (m GuildEmojiManager) Edit(ctx context.Context, id Snowflake, options GuildEmojiEditOptions) (*GuildEmoji, error) {
	e, err := m.from(m.guild.owner().call[GuildEmoji](because(ctx, options.Reason), rest.Ops.UpdateGuildEmoji, &rest.GuildEmojiUpdateRequest{Name: options.Name}, m.guild.id(), id))
	if old := m.Cache.Get(id); err == nil && old != nil {
		e.Author = old.Author
	}
	return e, err
}

// Delete deletes an emoji.
func (m GuildEmojiManager) Delete(ctx context.Context, id Snowflake, reason ...string) error {
	return m.guild.owner().run(because(ctx, reason...), rest.Ops.DeleteGuildEmoji, nil, m.guild.id(), id)
}

// ResolveIdentifier turns anything that means an emoji into how the API names it, "👍" or "party:123".
func (m GuildEmojiManager) ResolveIdentifier[E EmojiResolvable](emoji E) string {
	if e := m.guild.owner().emoji(emoji); e != nil {
		return e.Identifier()
	}
	return ""
}

// ResolveGuildEmoji looks up an emoji in all guilds the client knows, nil if it is in none of them.
func ResolveGuildEmoji(client *Client, id Snowflake) *GuildEmoji {
	if client == nil || client.Guilds == nil { // a WebhookClient
		return nil
	}
	for _, g := range client.Guilds.Cache.Values() {
		if e := g.Emojis.Cache.Get(id); e != nil {
			return e
		}
	}
	return nil
}

// --- Stickers ---

// Sticker is a sticker of a guild, or one in a message.
type Sticker struct {
	ID          Snowflake `json:"id"`
	GuildID     Snowflake `json:"guild_id,omitzero"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitzero"`
	Tags        []string  `json:"tags,omitzero"`
	Animated    bool      `json:"animated,omitzero"`
	NSFW        bool      `json:"nsfw,omitzero"`
	User        *User     `json:"user,omitzero"` // who made it; only known after Create or FetchUser

	client *Client
}

func (s *Sticker) key() Snowflake { return s.ID }

func (s *Sticker) bind(c *Client) {
	s.client = c
	s.User = c.adopt(s.User)
}

// String is the name.
func (s *Sticker) String() string { return s.Name }

// CreatedAt is when the sticker was made.
func (s *Sticker) CreatedAt() time.Time { return s.ID.Time() }

// URL is the address of the picture.
func (s *Sticker) URL(options ...ImageURLOptions) string {
	return s.client.media(s.Animated, options, "stickers", string(s.ID))
}

// Guild is the guild of the sticker, nil if it is not known, for example from a message.
func (s *Sticker) Guild() *Guild { return s.client.guild(s.GuildID) }

func (s *Sticker) manager() GuildStickerManager {
	if g := s.Guild(); g != nil {
		return g.Stickers
	}
	return GuildStickerManager{}
}

// Fetch asks the server for the current state.
func (s *Sticker) Fetch(ctx context.Context) (*Sticker, error) {
	if s.GuildID == "" { // from a message: find out where it belongs first
		if s.client == nil {
			return nil, errNoClient
		}
		return s.client.FetchSticker(ctx, s.ID)
	}
	return s.manager().Fetch(ctx, s.ID, FetchOptions{Force: true})
}

// FetchUser returns who made the sticker.
func (s *Sticker) FetchUser(ctx context.Context) (*User, error) {
	return s.manager().FetchUser(ctx, s.ID)
}

// Edit changes the sticker.
func (s *Sticker) Edit(ctx context.Context, options GuildStickerEditOptions) (*Sticker, error) {
	return s.manager().Edit(ctx, s.ID, options)
}

// Delete deletes the sticker.
func (s *Sticker) Delete(ctx context.Context, reason ...string) error {
	return s.manager().Delete(ctx, s.ID, reason...)
}

func (s *Sticker) sameAs(o *Sticker) bool {
	return s.Name == o.Name && s.Description == o.Description && s.Animated == o.Animated && s.NSFW == o.NSFW && slices.Equal(s.Tags, o.Tags)
}

// GuildStickerManager is guild.Stickers.
type GuildStickerManager struct {
	// Cache are the stickers of the guild.
	Cache Cache[*Sticker]
	guild *Guild
}

func (m GuildStickerManager) from(s *Sticker, err error) (*Sticker, error) {
	if err != nil {
		return nil, err
	}
	s.GuildID = m.guild.id()
	return s, nil
}

// GuildStickerCreateOptions describe a new sticker.
type GuildStickerCreateOptions struct {
	File        string // the picture: a file or an address
	Name        string
	Tags        []string
	Description string
	Reason      string
}

// Create creates a sticker.
func (m GuildStickerManager) Create(ctx context.Context, options GuildStickerCreateOptions) (*Sticker, error) {
	c := m.guild.owner()
	image, err := c.image(ctx, options.File)
	if err != nil {
		return nil, err
	}
	s, err := m.from(c.call[Sticker](because(ctx, options.Reason), rest.Ops.CreateGuildSticker,
		&rest.GuildStickerCreateRequest{Name: options.Name, Image: image, Tags: options.Tags, Description: setIf(options.Description)}, m.guild.id()))
	if err == nil {
		s.User = c.me()
	}
	return s, err
}

// Clone copies a sticker of another guild into this one, if that one has the feature CLONE_STICKER_ENABLED.
func (m GuildStickerManager) Clone(ctx context.Context, stickerID Snowflake, reason ...string) (*Sticker, error) {
	c := m.guild.owner()
	s, err := m.from(c.call[Sticker](because(ctx, reason...), rest.Ops.CloneGuildSticker, &rest.GuildStickerCloneRequest{SourceStickerID: stickerID}, m.guild.id()))
	if err == nil {
		s.User = c.me()
	}
	return s, err
}

// Fetch returns a sticker, from the cache if possible. IsNotFound means that there is no such sticker.
func (m GuildStickerManager) Fetch[S StickerResolvable](ctx context.Context, sticker S, options ...FetchOptions) (*Sticker, error) {
	id, o := idOf(sticker), first(options)
	if s := m.Cache.Get(id); s != nil && !o.Force {
		return s, nil
	}
	all, err := m.FetchAll(ctx, o)
	return oneOf(all, id, err, rest.CodeUnknownSticker, "Sticker")
}

// FetchAll fetches all stickers of the guild, with who made them.
func (m GuildStickerManager) FetchAll(ctx context.Context, options ...FetchOptions) (Collection[*Sticker], error) {
	c := m.guild.owner()
	list, err := c.list[Sticker](ctx, rest.Ops.ListGuildStickers, nil, m.guild.id())
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		s.GuildID = m.guild.id()
	}
	if first(options).keeps() {
		c.cache.setStickers(m.guild.id(), list)
	}
	return list, nil
}

// FetchUser returns who made a sticker.
func (m GuildStickerManager) FetchUser[S StickerResolvable](ctx context.Context, sticker S) (*User, error) {
	id := idOf(sticker)
	if s := m.Cache.Get(id); s != nil && s.User != nil {
		return s.User, nil
	}
	s, err := m.Fetch(ctx, id, FetchOptions{Force: true})
	if err != nil {
		return nil, err
	}
	return s.User, nil
}

// GuildStickerEditOptions describe changes to a sticker. Only what is set changes, new("") removes something.
type GuildStickerEditOptions struct {
	Name        *string  `json:"name,omitzero"`
	Description *string  `json:"description,omitzero"`
	Tags        []string `json:"tags,omitzero"`
	Reason      string   `json:"-"`
}

// Edit changes a sticker.
func (m GuildStickerManager) Edit[S StickerResolvable](ctx context.Context, sticker S, options GuildStickerEditOptions) (*Sticker, error) {
	id := idOf(sticker)
	if options.Name == nil { // the server always wants one
		now, err := m.Fetch(ctx, id)
		if err != nil {
			return nil, err
		}
		options.Name = &now.Name
	}
	s, err := m.from(m.guild.owner().call[Sticker](because(ctx, options.Reason), rest.Ops.UpdateGuildSticker, edit{options}, m.guild.id(), id))
	if old := m.Cache.Get(id); err == nil && old != nil {
		s.User = old.User
	}
	return s, err
}

// Delete deletes a sticker.
func (m GuildStickerManager) Delete[S StickerResolvable](ctx context.Context, sticker S, reason ...string) error {
	return m.guild.owner().run(because(ctx, reason...), rest.Ops.DeleteGuildSticker, nil, m.guild.id(), idOf(sticker))
}

// --- What changed ---

// Fluxer sends the full list on every change. The individual events come from comparing it with what the client knew.
func compare[V interface {
	comparable
	keyed
}](before, now []V, same func(a, b V) bool, created func(V), changed func(old, now V), deleted func(V)) {
	old := make(map[Snowflake]V, len(before))
	for _, v := range before {
		old[v.key()] = v
	}
	for _, v := range now {
		o, ok := old[v.key()]
		delete(old, v.key())
		switch {
		case !ok:
			created(v)
		case !same(o, v):
			changed(o, v)
		}
	}
	for _, v := range before {
		if _, gone := old[v.key()]; gone {
			deleted(v)
		}
	}
}

// FetchSticker looks up any sticker by its ID, also one of a guild the bot is not in.
func (c *Client) FetchSticker(ctx context.Context, id Snowflake) (*Sticker, error) {
	return c.call[Sticker](ctx, rest.Ops.GetStickerMetadata, nil, id)
}
