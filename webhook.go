package fluxer

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/aethuel/fluxergo/rest"
)

// WebhookData tells which webhook is meant: ID and Token, or URL.
// If ID and Token are set, only they count and URL is ignored.
type WebhookData struct {
	ID    Snowflake
	Token string
	URL   string
}

// WebhookClient writes through a webhook, without any bot or login.
type WebhookClient struct {
	// REST offers all other operations, e.g. messages in the format of Slack or GitHub.
	REST *rest.Client

	ID     Snowflake
	Token  string
	thread Snowflake
}

// WebhookEdit changes the webhook itself.
type WebhookEdit = rest.WebhookTokenUpdateRequest

// Webhook is the data of the webhook itself.
type Webhook = rest.WebhookTokenResponse

// WebhookMessage is a message sent through a webhook.
type WebhookMessage struct {
	Content         string                       `json:"content,omitzero"`
	Username        string                       `json:"username,omitzero"`   // instead of the webhook's name
	AvatarURL       string                       `json:"avatar_url,omitzero"` // instead of its image
	Embeds          []Embed                      `json:"embeds,omitzero"`
	Poll            *PollCreate                  `json:"poll,omitzero"`
	StickerIDs      []Snowflake                  `json:"sticker_ids,omitzero"`
	AllowedMentions *rest.AllowedMentionsRequest `json:"allowed_mentions,omitzero"`
	Flags           rest.MessageFlags            `json:"flags,omitzero"`
	TTS             bool                         `json:"tts,omitzero"`
	Reference       *Reference                   `json:"message_reference,omitzero"`
	ThreadName      string                       `json:"thread_name,omitzero"`  // in forums: creates a post
	AppliedTags     []Snowflake                  `json:"applied_tags,omitzero"` // tags of that post
	Files           []File                       `json:"-"`
}

var (
	opWebhookSend = rest.Operation{ID: "execute_webhook", Method: http.MethodPost, Route: "/webhooks/{webhook_id}/{token}"}
	opWebhookEdit = rest.Operation{ID: "edit_webhook_message", Method: http.MethodPatch, Route: "/webhooks/{webhook_id}/{token}/messages/{message_id}"}
)

// NewWebhookClient creates a webhook client. With ID and Token it uses the official instance,
// select another with WithInstance; a URL already contains it. WithHTTPClient works here too.
func NewWebhookClient(data WebhookData, opts ...Option) (*WebhookClient, error) {
	cfg := config{instance: DefaultInstance}
	for _, o := range opts {
		o(&cfg)
	}
	w := &WebhookClient{ID: data.ID, Token: data.Token}
	switch {
	case data.ID != "" && data.Token != "":
		w.REST = rest.New(cfg.instance, rest.Anonymous())
	case data.URL != "":
		api, id, token, err := parseWebhookURL(data.URL)
		if err != nil {
			return nil, err
		}
		w.ID, w.Token, w.REST = id, token, rest.NewAt(api, rest.Anonymous())
	default:
		return nil, errors.New("fluxer: webhook needs ID and Token or a URL")
	}
	w.REST.GlobalRateLimit = cfg.global
	if cfg.http != nil {
		w.REST.HTTP = cfg.http
	}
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

// InThread returns the same webhook for a thread or post of its channel.
func (w *WebhookClient) InThread(id Snowflake) *WebhookClient {
	t := *w
	t.thread = id
	return &t
}

// Send sends a text message.
func (w *WebhookClient) Send(ctx context.Context, content string) (*Message, error) {
	return w.SendMessage(ctx, WebhookMessage{Content: content})
}

// SendMessage sends a message with embeds, files, a custom name etc.
func (w *WebhookClient) SendMessage(ctx context.Context, msg WebhookMessage) (*Message, error) {
	var body any = msg
	if len(msg.Files) > 0 {
		body = struct {
			WebhookMessage
			Attachments []attachmentRef `json:"attachments"`
		}{msg, attachmentRefs(msg.Files)}
	}
	return w.do(ctx, &opWebhookSend, "", body, msg.Files)
}

// EditMessage changes text, embeds, mentions and flags of a message of this webhook.
func (w *WebhookClient) EditMessage(ctx context.Context, id Snowflake, msg WebhookMessage) (*Message, error) {
	return w.do(ctx, &opWebhookEdit, id, WebhookMessage{
		Content: msg.Content, Embeds: msg.Embeds, AllowedMentions: msg.AllowedMentions, Flags: msg.Flags,
	}, nil)
}

// FetchMessage fetches a message of this webhook.
func (w *WebhookClient) FetchMessage(ctx context.Context, id Snowflake) (*Message, error) {
	m, err := w.REST.GetWebhookMessage(ctx, w.ID, w.Token, id, &rest.GetWebhookMessageParams{ThreadID: string(w.thread)})
	if err != nil {
		return nil, err
	}
	return &Message{MessageResponse: *m}, nil
}

// DeleteMessage deletes a message of this webhook.
func (w *WebhookClient) DeleteMessage(ctx context.Context, id Snowflake) error {
	return w.REST.DeleteWebhookMessage(ctx, w.ID, w.Token, id, &rest.DeleteWebhookMessageParams{ThreadID: string(w.thread)})
}

// Fetch fetches the name, image and channel of the webhook.
func (w *WebhookClient) Fetch(ctx context.Context) (*Webhook, error) {
	return w.REST.GetWebhookWithToken(ctx, w.ID, w.Token)
}

// Edit changes the name or image of the webhook.
func (w *WebhookClient) Edit(ctx context.Context, edit WebhookEdit) (*Webhook, error) {
	return w.REST.UpdateWebhookWithToken(ctx, w.ID, w.Token, &edit)
}

// Delete deletes the webhook.
func (w *WebhookClient) Delete(ctx context.Context) error {
	return w.REST.DeleteWebhookWithToken(ctx, w.ID, w.Token)
}

func (w *WebhookClient) do(ctx context.Context, op *rest.Operation, message Snowflake, body any, files []File) (*Message, error) {
	var p rest.Path
	p.Lit("/webhooks/")
	p.Arg(string(w.ID))
	p.Lit("/")
	p.Arg(w.Token)
	if message == "" {
		p.Str("wait", "true") // otherwise the server does not return the message
	} else {
		p.Lit("/messages/")
		p.Arg(string(message))
	}
	p.Str("thread_id", string(w.thread))
	m := new(Message)
	if err := w.REST.Do(ctx, &rest.Request{Op: op, Major: string(w.ID), Path: p.String(), Body: body, Files: files, Out: m}); err != nil {
		return nil, err
	}
	return m, nil
}
