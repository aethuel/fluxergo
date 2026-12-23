package fluxer

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Image addresses on the media server of the instance. size is the desired edge
// length in pixels (0: default). Without an image the result is "".

// LoadImage reads an image the way Fluxer expects it for emojis, stickers and avatars.
func LoadImage(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	typ := http.DetectContentType(data)
	if !strings.HasPrefix(typ, "image/") {
		return "", fmt.Errorf("fluxer: %s is not an image but %s", path, typ)
	}
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// AvatarURL is the address of a user's avatar.
func (c *Client) AvatarURL(ctx context.Context, u User, size int) string {
	return c.imageURL(ctx, "/avatars/"+string(u.ID)+"/", u.Avatar, size)
}

// IconURL is the address of a guild's icon.
func (c *Client) IconURL(ctx context.Context, g *Guild, size int) string {
	return c.imageURL(ctx, "/icons/"+string(g.ID)+"/", g.Icon, size)
}

// EmojiURL is the address of a custom emoji.
func (c *Client) EmojiURL(ctx context.Context, id Snowflake, animated bool, size int) string {
	return c.assetURL(ctx, "/emojis/", id, animated, size)
}

// StickerURL is the address of a sticker.
func (c *Client) StickerURL(ctx context.Context, id Snowflake, animated bool, size int) string {
	return c.assetURL(ctx, "/stickers/", id, animated, size)
}

func (c *Client) imageURL(ctx context.Context, path, hash string, size int) string {
	if hash == "" {
		return ""
	}
	return c.mediaURL(ctx, path+hash+".webp", strings.HasPrefix(hash, "a_"), size)
}

func (c *Client) assetURL(ctx context.Context, path string, id Snowflake, animated bool, size int) string {
	return c.mediaURL(ctx, path+string(id)+".webp", animated, size)
}

func (c *Client) mediaURL(ctx context.Context, path string, animated bool, size int) string {
	e, err := c.REST.Endpoints(ctx) // already known after login, no request
	if err != nil {
		return ""
	}
	sep := "?"
	url := e.Media + path
	if size > 0 {
		url += sep + "size=" + strconv.Itoa(size)
		sep = "&"
	}
	if animated {
		url += sep + "animated=true"
	}
	return url
}
