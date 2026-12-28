package fluxer

import (
	"net/url"
	"strconv"
	"strings"
)

// ImageURLOptions say what the address of a picture should lead to, as in discord.js. Without them, a picture that moves keeps moving, and all
// others stand still.
type ImageURLOptions struct {
	Extension   string // "webp" (default), "gif", "png" or "jpg". The last two never move
	Size        int    // the length of the edges in pixels, for example 128
	ForceStatic bool   // a still picture, even if it could move, also as "webp" or "gif"
}

// picture is an address on the media server, "" without a picture. Those that move have a hash with a_.
func (c *Client) picture(hash string, options []ImageURLOptions, path ...string) string {
	if hash == "" {
		return ""
	}
	name, moves := strings.CutPrefix(hash, "a_")
	return c.media(moves, options, append(path, name)...)
}

func (c *Client) media(moves bool, options []ImageURLOptions, path ...string) string {
	if c == nil {
		return ""
	}
	e := c.REST.Known() // it is, because the picture came from the server
	if e == nil {
		return ""
	}
	o := first(options)
	ext := strings.TrimPrefix(o.Extension, ".")
	switch ext {
	case "":
		ext = "webp"
	case "jpg":
		ext = "jpeg"
	}
	q := url.Values{}
	if o.Size > 0 {
		q.Set("size", strconv.Itoa(o.Size))
	}
	// For a format that cannot move, the server would put all the frames below each other.
	if moves && !o.ForceStatic && (ext == "webp" || ext == "gif" || ext == "apng") {
		q.Set("animated", "true")
	}
	out := e.Media + "/" + strings.Join(path, "/") + "." + ext
	if len(q) > 0 {
		out += "?" + q.Encode()
	}
	return out
}

// defaultPicture is what Fluxer shows for users without a picture.
func (c *Client) defaultPicture(id Snowflake) string {
	if c == nil || c.REST.Known() == nil {
		return ""
	}
	n, _ := strconv.ParseUint(string(id), 10, 64)
	e := c.REST.Known()
	base := e.StaticCDN
	if base == "" {
		base = e.Webapp
	}
	return base + "/avatars/" + strconv.FormatUint(n%6, 10) + ".png"
}

func (c *Client) address(path string) string {
	if c == nil || c.REST.Known() == nil {
		return ""
	}
	return c.REST.Known().Webapp + path
}

// MessageLink is the address of a message, without a guild in direct messages.
func (c *Client) MessageLink(channelID, messageID, guildID Snowflake) string {
	if link := c.ChannelLink(channelID, guildID); link != "" {
		return link + "/" + string(messageID)
	}
	return ""
}

// ChannelLink is the address of a channel, without a guild in direct messages.
func (c *Client) ChannelLink(channelID, guildID Snowflake) string {
	if guildID == "" {
		guildID = "@me"
	}
	return c.address("/channels/" + string(guildID) + "/" + string(channelID))
}
