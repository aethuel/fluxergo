package fluxer

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// WebhookClientData tells which webhook is meant: ID and Token, or URL.
// If ID and Token are set, only they count and URL is ignored.
type WebhookClientData struct {
	ID    Snowflake
	Token string
	URL   string
}

// WebhookClientOptions change how a WebhookClient works.
type WebhookClientOptions struct {
	Instance        string // like ClientOptions.Instance; a URL already contains it
	AllowedMentions *MessageMentionOptions
	REST            rest.Options
}

// WebhookClient writes through a webhook, without any bot or login.
type WebhookClient struct {
	// REST offers all other operations.
	REST *rest.Client

	ID    Snowflake
	Token string

	client *Client
}

// NewWebhookClient creates a webhook client.
func NewWebhookClient(data WebhookClientData, options ...WebhookClientOptions) (*WebhookClient, error) {
	o := first(options)
	w := &WebhookClient{ID: data.ID, Token: data.Token}
	switch {
	case data.ID != "" && data.Token != "":
		if o.Instance == "" {
			o.Instance = DefaultInstance
		}
		w.REST = rest.New(o.Instance, rest.Anonymous(), o.REST)
	case data.URL != "":
		api, id, token, err := parseWebhookURL(data.URL)
		if err != nil {
			return nil, err
		}
		w.ID, w.Token, w.REST = id, token, rest.NewAt(api, rest.Anonymous(), o.REST)
	default:
		return nil, errors.New("fluxer: webhook needs ID and Token or a URL")
	}
	w.client = &Client{REST: w.REST, options: ClientOptions{AllowedMentions: o.AllowedMentions, MakeCache: CacheNothing}}
	w.client.cache.init(w.client)
	return w, nil
}

// The errors do not state the address: the token in it is secret.
func parseWebhookURL(s string) (api string, id Snowflake, token string, err error) {
	bad := errors.New("fluxer: invalid webhook address, want https://…/webhooks/ID/TOKEN")
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", "", "", bad
	}
	base, path, ok := strings.Cut(u.Path, "/webhooks/")
	parts := strings.Split(path, "/")
	if !ok || len(parts) < 2 || parts[1] == "" || strings.Trim(parts[0], "0123456789") != "" || parts[0] == "" {
		return "", "", "", bad
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(base, "/v1"), Snowflake(parts[0]), parts[1], nil
}

// WebhookMessageCreateOptions describe a message sent through a webhook.
type WebhookMessageCreateOptions struct {
	Content         string
	Embeds          []*EmbedBuilder
	Files           []*AttachmentBuilder
	Poll            *PollData
	Stickers        []Snowflake
	AllowedMentions *MessageMentionOptions
	Flags           rest.MessageFlags
	TTS             bool
	Username        string      // instead of the name of the webhook
	AvatarURL       string      // instead of its picture
	ThreadID        Snowflake   // a thread or post of its channel
	ThreadName      string      // in forums: creates a post
	AppliedTags     []Snowflake // tags of that post
}

// WebhookMessageEditOptions are the same. Only Content, Embeds, AllowedMentions, Flags and ThreadID have an effect.
type WebhookMessageEditOptions = WebhookMessageCreateOptions

func webhookMessageOf[M string | WebhookMessageCreateOptions](message M) WebhookMessageCreateOptions {
	if text, ok := any(message).(string); ok {
		return WebhookMessageCreateOptions{Content: text}
	}
	return any(message).(WebhookMessageCreateOptions)
}

func (o WebhookMessageCreateOptions) message() MessageOptions {
	return MessageOptions{Content: o.Content, Embeds: o.Embeds, Files: o.Files, Poll: o.Poll, Stickers: o.Stickers, AllowedMentions: o.AllowedMentions, Flags: o.Flags, TTS: o.TTS}
}

// Send sends a message: a text, or WebhookMessageCreateOptions with embeds, files, another name and so on.
func (w *WebhookClient) Send[M string | WebhookMessageCreateOptions](ctx context.Context, message M) (*Message, error) {
	o := webhookMessageOf(message)
	m := o.message()
	if err := m.check(); err != nil {
		return nil, err
	}
	files, done, err := openFiles(ctx, w.client, o.Files)
	if err != nil {
		return nil, err
	}
	defer done()
	body := m.body(w.client)
	body.Username, body.AvatarURL, body.ThreadName, body.AppliedTags = o.Username, o.AvatarURL, o.ThreadName, o.AppliedTags
	// Without wait the server does not return the message.
	return w.client.ask[Message](ctx, &rest.Request{Op: rest.Ops.ExecuteWebhook, Args: []string{string(w.ID), w.Token}, Query: params("wait", "true", "thread_id", string(o.ThreadID)), Body: body, Files: files})
}

// EditMessage changes a message of this webhook.
func (w *WebhookClient) EditMessage[M MessageResolvable, O string | WebhookMessageCreateOptions](ctx context.Context, message M, options O) (*Message, error) {
	o := webhookMessageOf(options)
	if len(o.Files) > 0 {
		return nil, errors.New("fluxer: a webhook cannot change the files of a message")
	}
	m := MessageOptions{Content: o.Content, Embeds: o.Embeds, AllowedMentions: o.AllowedMentions, Flags: o.Flags}
	if err := m.check(); err != nil {
		return nil, err
	}
	return w.client.ask[Message](ctx, &rest.Request{Op: rest.Ops.EditWebhookMessage, Args: w.args(messageID(message)), Query: params("thread_id", string(o.ThreadID)), Body: m.body(w.client)})
}

func (w *WebhookClient) args(message Snowflake) []string {
	return []string{string(w.ID), w.Token, string(message)}
}

// FetchMessage fetches a message of this webhook. If it is in a thread, name the thread, too.
func (w *WebhookClient) FetchMessage(ctx context.Context, id Snowflake, thread ...Snowflake) (*Message, error) {
	return w.client.ask[Message](ctx, &rest.Request{Op: rest.Ops.GetWebhookMessage, Args: w.args(id), Query: params("thread_id", string(first(thread)))})
}

// DeleteMessage deletes a message of this webhook. If it is in a thread, name the thread, too.
func (w *WebhookClient) DeleteMessage[M MessageResolvable](ctx context.Context, message M, thread ...Snowflake) error {
	return w.client.request(ctx, &rest.Request{Op: rest.Ops.DeleteWebhookMessage, Args: w.args(messageID(message)), Query: params("thread_id", string(first(thread)))})
}

// URL is the address of the webhook. Whoever knows it can write in the channel.
func (w *WebhookClient) URL() string {
	if e := w.REST.Known(); e != nil {
		return e.APIPublic + "/v1/webhooks/" + string(w.ID) + "/" + w.Token
	}
	return ""
}

// Fetch fetches the name, picture and channel of the webhook.
func (w *WebhookClient) Fetch(ctx context.Context) (*Webhook, error) {
	return w.client.ask[Webhook](ctx, &rest.Request{Op: rest.Ops.GetWebhookWithToken, Args: []string{string(w.ID), w.Token}})
}

// WebhookEditOptions describe changes to a webhook. Only what is set changes, new("") removes the picture.
type WebhookEditOptions struct {
	Name    *string    `json:"name,omitzero"`
	Avatar  *string    `json:"avatar,omitzero"`     // a file or an address
	Channel *Snowflake `json:"channel_id,omitzero"` // not with a WebhookClient
	Reason  string     `json:"-"`
}

// Edit changes the name or picture of the webhook.
func (w *WebhookClient) Edit(ctx context.Context, options WebhookEditOptions) (*Webhook, error) {
	if err := w.client.images(ctx, &options.Avatar); err != nil {
		return nil, err
	}
	options.Channel = nil
	return w.client.ask[Webhook](ctx, &rest.Request{Op: rest.Ops.UpdateWebhookWithToken, Args: []string{string(w.ID), w.Token}, Body: edit{options}})
}

// Delete deletes the webhook.
func (w *WebhookClient) Delete(ctx context.Context) error {
	return w.client.request(ctx, &rest.Request{Op: rest.Ops.DeleteWebhookWithToken, Args: []string{string(w.ID), w.Token}})
}

// Webhook is a webhook of a channel. If its Token is known, it can also send messages.
type Webhook struct {
	ID            Snowflake        `json:"id"`
	Type          rest.WebhookType `json:"type"` // WebhookType
	GuildID       Snowflake        `json:"guild_id"`
	ChannelID     Snowflake        `json:"channel_id"`
	Name          string           `json:"name"`
	Avatar        string           `json:"avatar,omitzero"` // see AvatarURL
	Token         string           `json:"token,omitzero"`  // secret, like a password
	Owner         *User            `json:"user,omitzero"`   // who made it
	SourceGuild   *WebhookSource   `json:"source_guild,omitzero"`
	SourceChannel *WebhookSource   `json:"source_channel,omitzero"`

	client *Client
}

// WebhookSource is the announcement channel a webhook follows, or its guild.
type WebhookSource struct {
	ID   Snowflake `json:"id"`
	Name string    `json:"name"`
	Icon string    `json:"icon,omitzero"`
}

func (w *Webhook) key() Snowflake { return w.ID }

func (w *Webhook) bind(c *Client) {
	w.client = c
	w.Owner = c.adopt(w.Owner)
}

// CreatedAt is when the webhook was made.
func (w *Webhook) CreatedAt() time.Time { return w.ID.Time() }

// Channel is the channel it writes in. If the client does not know it, only its ID is set.
func (w *Webhook) Channel() *Channel { return w.client.channel(w.ChannelID, w.GuildID) }

// IsIncoming reports whether programs can write through it.
func (w *Webhook) IsIncoming() bool { return w.Type == WebhookType.Incoming }

// IsChannelFollower reports whether it brings the messages of an announcement channel.
func (w *Webhook) IsChannelFollower() bool { return w.Type == WebhookType.ChannelFollower }

// AvatarURL is the address of the picture, "" without one.
func (w *Webhook) AvatarURL(options ...ImageURLOptions) string {
	return w.client.picture(w.Avatar, options, "avatars", string(w.ID))
}

// URL is the address of the webhook, "" if the Token is not known. Whoever knows it can write in the channel.
func (w *Webhook) URL() string {
	if w.Token == "" || w.client == nil {
		return ""
	}
	return w.writer().URL()
}

func (w *Webhook) writer() *WebhookClient {
	x := &WebhookClient{ID: w.ID, Token: w.Token, client: w.client}
	if w.client != nil {
		x.REST = w.client.REST
	}
	return x
}

func (w *Webhook) sender() (*WebhookClient, error) {
	if w.client == nil {
		return nil, errNoClient
	}
	if w.Token == "" {
		return nil, errors.New("fluxer: the token of the webhook is not known")
	}
	return w.writer(), nil
}

// Send sends a message: a text, or WebhookMessageCreateOptions with embeds, files, another name and so on.
func (w *Webhook) Send[M string | WebhookMessageCreateOptions](ctx context.Context, message M) (*Message, error) {
	x, err := w.sender()
	if err != nil {
		return nil, err
	}
	m, err := x.Send(ctx, message)
	return w.client.back(w.GuildID)(m, err)
}

// EditMessage changes a message of this webhook.
func (w *Webhook) EditMessage[M MessageResolvable, O string | WebhookMessageCreateOptions](ctx context.Context, message M, options O) (*Message, error) {
	x, err := w.sender()
	if err != nil {
		return nil, err
	}
	m, err := x.EditMessage(ctx, message, options)
	return w.client.back(w.GuildID)(m, err)
}

// FetchMessage fetches a message of this webhook. If it is in a thread, name the thread, too.
func (w *Webhook) FetchMessage(ctx context.Context, id Snowflake, thread ...Snowflake) (*Message, error) {
	x, err := w.sender()
	if err != nil {
		return nil, err
	}
	m, err := x.FetchMessage(ctx, id, thread...)
	return w.client.back(w.GuildID)(m, err)
}

// DeleteMessage deletes a message of this webhook. If it is in a thread, name the thread, too.
func (w *Webhook) DeleteMessage[M MessageResolvable](ctx context.Context, message M, thread ...Snowflake) error {
	x, err := w.sender()
	if err != nil {
		return err
	}
	return x.DeleteMessage(ctx, message, thread...)
}

// Edit changes the name, picture or channel of the webhook.
func (w *Webhook) Edit(ctx context.Context, options WebhookEditOptions) (*Webhook, error) {
	if err := w.client.images(ctx, &options.Avatar); err != nil {
		return nil, err
	}
	return w.client.call[Webhook](because(ctx, options.Reason), rest.Ops.UpdateWebhook, edit{options}, w.ID)
}

// Delete deletes the webhook.
func (w *Webhook) Delete(ctx context.Context, reason ...string) error {
	return w.client.run(because(ctx, reason...), rest.Ops.DeleteWebhook, nil, w.ID)
}

// ChannelWebhookCreateOptions describe a new webhook of a channel.
type ChannelWebhookCreateOptions struct {
	Name   string
	Avatar string // a file or an address
	Reason string
}

func (c *Client) createWebhook(ctx context.Context, channel Snowflake, o ChannelWebhookCreateOptions) (*Webhook, error) {
	avatar, err := c.image(ctx, o.Avatar)
	if err != nil {
		return nil, err
	}
	return c.call[Webhook](because(ctx, o.Reason), rest.Ops.CreateWebhook, &rest.WebhookCreateRequest{Name: o.Name, Avatar: setIf(avatar)}, channel)
}

// FetchWebhook fetches a webhook by its ID, or also with its token, then without any permission.
func (c *Client) FetchWebhook(ctx context.Context, id Snowflake, token ...string) (*Webhook, error) {
	if t := first(token); t != "" {
		w, err := c.ask[Webhook](ctx, &rest.Request{Op: rest.Ops.GetWebhookWithToken, Args: []string{string(id), t}})
		if err == nil {
			w.Token = t
		}
		return w, err
	}
	return c.call[Webhook](ctx, rest.Ops.GetWebhook, nil, id)
}

// WebhookDeleteOptions change what DeleteWebhook does.
type WebhookDeleteOptions struct {
	Token  string // instead of a permission
	Reason string
}

// DeleteWebhook deletes a webhook.
func (c *Client) DeleteWebhook(ctx context.Context, id Snowflake, options ...WebhookDeleteOptions) error {
	o := first(options)
	if o.Token != "" {
		return c.request(because(ctx, o.Reason), &rest.Request{Op: rest.Ops.DeleteWebhookWithToken, Args: []string{string(id), o.Token}})
	}
	return c.run(because(ctx, o.Reason), rest.Ops.DeleteWebhook, nil, id)
}
