package fluxer

import (
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/aethuel/fluxergo/rest"
)

// Embed is the box with a colored edge below a received message. To send one, use an EmbedBuilder.
type Embed struct {
	Type        string         `json:"type,omitzero"` // "rich" if somebody has built it, otherwise what a link leads to
	Title       string         `json:"title,omitzero"`
	Description string         `json:"description,omitzero"`
	URL         string         `json:"url,omitzero"`
	Color       int            `json:"color,omitzero"` // 0 without one
	Timestamp   time.Time      `json:"timestamp,omitzero"`
	Author      *EmbedAuthor   `json:"author,omitzero"`
	Provider    *EmbedProvider `json:"provider,omitzero"`
	Footer      *EmbedFooter   `json:"footer,omitzero"`
	Image       *EmbedMedia    `json:"image,omitzero"`
	Thumbnail   *EmbedMedia    `json:"thumbnail,omitzero"`
	Video       *EmbedMedia    `json:"video,omitzero"`
	Audio       *EmbedMedia    `json:"audio,omitzero"`
	Fields      []EmbedField   `json:"fields,omitzero"`
	NSFW        bool           `json:"nsfw,omitzero"`
	Children    []*Embed       `json:"children,omitzero"` // more pictures of the same link
	HTML        string         `json:"html,omitzero"`     // a player to embed
	HTMLWidth   int            `json:"html_width,omitzero"`
	HTMLHeight  int            `json:"html_height,omitzero"`
}

// HexColor is the Color as a text, for example "#5865f2", and "" without one.
func (e *Embed) HexColor() string {
	if e.Color == 0 {
		return ""
	}
	return hexOf(e.Color)
}

// EmbedAuthor is shown above the title.
type EmbedAuthor struct {
	Name         string `json:"name"`
	URL          string `json:"url,omitzero"`
	IconURL      string `json:"icon_url,omitzero"`
	ProxyIconURL string `json:"proxy_icon_url,omitzero"` // only in received ones: the same picture through the media server
}

// EmbedProvider is the website a link leads to.
type EmbedProvider struct {
	Name         string `json:"name"`
	URL          string `json:"url,omitzero"`
	IconURL      string `json:"icon_url,omitzero"`
	ProxyIconURL string `json:"proxy_icon_url,omitzero"`
}

// EmbedFooter is shown at the bottom.
type EmbedFooter struct {
	Text         string `json:"text"`
	IconURL      string `json:"icon_url,omitzero"`
	ProxyIconURL string `json:"proxy_icon_url,omitzero"`
}

// EmbedField is a named field.
type EmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitzero"` // next to each other instead of below
}

// EmbedMedia is a picture, video or sound. To send one, only the first two count.
type EmbedMedia struct {
	URL         string `json:"url"`                  // for a file sent along: "attachment://name.png"
	Description string `json:"description,omitzero"` // for people who cannot see it

	ProxyURL    string               `json:"proxy_url,omitzero"` // the same through the media server
	Width       int                  `json:"width,omitzero"`
	Height      int                  `json:"height,omitzero"`
	Duration    int                  `json:"duration,omitzero"` // seconds
	ContentType string               `json:"content_type,omitzero"`
	ContentHash string               `json:"content_hash,omitzero"`
	Placeholder string               `json:"placeholder,omitzero"` // a tiny preview
	Flags       rest.EmbedMediaFlags `json:"flags,omitzero"`
}

// EmbedBuilder builds an embed. The fields can also be filled directly.
type EmbedBuilder struct {
	Title       string       `json:"title,omitzero"`
	Description string       `json:"description,omitzero"`
	URL         string       `json:"url,omitzero"`
	Color       int          `json:"color,omitzero"`
	Timestamp   time.Time    `json:"timestamp,omitzero"`
	Author      *EmbedAuthor `json:"author,omitzero"`
	Footer      *EmbedFooter `json:"footer,omitzero"`
	Image       *EmbedMedia  `json:"image,omitzero"`
	Thumbnail   *EmbedMedia  `json:"thumbnail,omitzero"`
	Fields      []EmbedField `json:"fields,omitzero"`

	err error // comes back when it is sent
}

// EmbedData is an *Embed or an *EmbedBuilder.
type EmbedData interface{ builder() *EmbedBuilder }

// NewEmbedBuilder starts an empty embed, or with a copy of another one, to change it and send it again.
func NewEmbedBuilder(from ...EmbedData) *EmbedBuilder {
	if len(from) == 0 {
		return new(EmbedBuilder)
	}
	return from[0].builder()
}

func (b *EmbedBuilder) builder() *EmbedBuilder {
	c := *b
	c.Fields = slices.Clone(b.Fields)
	c.Author, c.Footer, c.Image, c.Thumbnail = copied(b.Author), copied(b.Footer), copied(b.Image), copied(b.Thumbnail)
	return &c
}

func copied[T any](v *T) *T {
	if v == nil {
		return nil
	}
	return new(*v)
}

func (e *Embed) builder() *EmbedBuilder {
	b := &EmbedBuilder{Title: e.Title, Description: e.Description, URL: e.URL, Color: e.Color, Timestamp: e.Timestamp, Fields: slices.Clone(e.Fields)}
	if a := e.Author; a != nil {
		b.Author = &EmbedAuthor{Name: a.Name, URL: a.URL, IconURL: a.IconURL}
	}
	if f := e.Footer; f != nil {
		b.Footer = &EmbedFooter{Text: f.Text, IconURL: f.IconURL}
	}
	if m := e.Image; m != nil {
		b.Image = &EmbedMedia{URL: m.URL, Description: m.Description}
	}
	if m := e.Thumbnail; m != nil {
		b.Thumbnail = &EmbedMedia{URL: m.URL, Description: m.Description}
	}
	return b
}

// SetTitle sets the title.
func (b *EmbedBuilder) SetTitle(title string) *EmbedBuilder {
	b.Title = title
	return b
}

// SetDescription sets the text below the title.
func (b *EmbedBuilder) SetDescription(text string) *EmbedBuilder {
	b.Description = text
	return b
}

// SetURL makes the title a link.
func (b *EmbedBuilder) SetURL(url string) *EmbedBuilder {
	b.URL = url
	return b
}

// SetColor sets the color of the edge: 0x5865F2, "#5865F2", "Blurple" or Colors.Blurple, see ColorResolvable.
func (b *EmbedBuilder) SetColor[C ColorResolvable](color C) *EmbedBuilder {
	b.Color, b.err = ResolveColor(color)
	return b
}

// SetTimestamp shows a point in time next to the footer, without a value the current one.
func (b *EmbedBuilder) SetTimestamp(t ...time.Time) *EmbedBuilder {
	b.Timestamp = time.Now()
	if len(t) > 0 {
		b.Timestamp = t[0]
	}
	return b
}

// SetAuthor sets the line above the title.
func (b *EmbedBuilder) SetAuthor(author EmbedAuthor) *EmbedBuilder {
	b.Author = &author
	return b
}

// SetFooter sets the line at the bottom.
func (b *EmbedBuilder) SetFooter(footer EmbedFooter) *EmbedBuilder {
	b.Footer = &footer
	return b
}

// SetImage sets the large picture: an address on the web, or "attachment://cat.png" for a file in MessageOptions.Files. The
// name of such a file may only contain letters, digits and . _ -
func (b *EmbedBuilder) SetImage(url string) *EmbedBuilder {
	b.Image = media(url)
	return b
}

// SetThumbnail sets the small picture in the corner, see SetImage.
func (b *EmbedBuilder) SetThumbnail(url string) *EmbedBuilder {
	b.Thumbnail = media(url)
	return b
}

func media(url string) *EmbedMedia {
	if url == "" {
		return nil
	}
	if name, ok := strings.CutPrefix(url, "attachment://"); ok { // the server does the same with the name of the file
		url = "attachment://" + strings.Join(strings.Fields(name), "_")
	}
	return &EmbedMedia{URL: url}
}

// AddFields adds fields at the end. An embed can have up to 25.
func (b *EmbedBuilder) AddFields(fields ...EmbedField) *EmbedBuilder {
	b.Fields = append(b.Fields, fields...)
	return b
}

// SetFields replaces all fields.
func (b *EmbedBuilder) SetFields(fields ...EmbedField) *EmbedBuilder {
	b.Fields = slices.Clone(fields)
	return b
}

// SpliceFields removes count fields from index on and puts others in their place, like splice in JavaScript. A
// negative index counts from the end: SpliceFields(-1, 1) removes the last one.
func (b *EmbedBuilder) SpliceFields(index, count int, fields ...EmbedField) *EmbedBuilder {
	n := len(b.Fields)
	if index < 0 {
		index += n
	}
	index = min(max(index, 0), n)
	end := min(index+max(count, 0), n)
	b.Fields = slices.Concat(b.Fields[:index], fields, b.Fields[end:])
	return b
}

// Length is how many characters count towards the limit of an embed: title, description, fields, footer and author.
func (b *EmbedBuilder) Length() int {
	n := characters(b.Title) + characters(b.Description)
	for _, f := range b.Fields {
		n += characters(f.Name) + characters(f.Value)
	}
	if b.Footer != nil {
		n += characters(b.Footer.Text)
	}
	if b.Author != nil {
		n += characters(b.Author.Name)
	}
	return n
}

// The server counts like JavaScript: most emojis are two.
func characters(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
