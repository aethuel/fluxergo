package fluxer

import (
	"context"
	"time"

	"github.com/aethuel/fluxergo/rest"
)

// GuildAuditLogsFetchOptions choose which entries of the audit log to fetch. All of them are optional.
type GuildAuditLogsFetchOptions struct {
	Limit  int                     // at most this many, up to 100
	Type   rest.AuditLogActionType // only this kind, for example AuditLogEvent.MemberKick
	User   Snowflake               // only what this person did
	Before Snowflake               // only entries older than this one
	After  Snowflake               // only entries newer than this one
}

// GuildAuditLogs is a part of the audit log.
type GuildAuditLogs struct {
	Entries Collection[*GuildAuditLogsEntry] // the latest first
}

// GuildAuditLogsEntry tells who did what.
type GuildAuditLogsEntry struct {
	ID         Snowflake                               `json:"id"`
	GuildID    Snowflake                               `json:"guild_id,omitzero"`
	Action     rest.AuditLogActionType                 `json:"action_type"` // AuditLogEvent
	Changes    []rest.AuditLogChange                   `json:"changes,omitzero"`
	Extra      *rest.GuildAuditLogEntryResponseOptions `json:"options,omitzero"`
	Reason     string                                  `json:"reason,omitzero"`
	ExecutorID Snowflake                               `json:"user_id,omitzero"`
	TargetID   Snowflake                               `json:"target_id,omitzero"`

	client *Client
}

func (e *GuildAuditLogsEntry) key() Snowflake { return e.ID }
func (e *GuildAuditLogsEntry) bind(c *Client) { e.client = c }

// CreatedAt is when it happened.
func (e *GuildAuditLogsEntry) CreatedAt() time.Time { return e.ID.Time() }

// Executor is who did it. If the client does not know them, only the ID is set.
func (e *GuildAuditLogsEntry) Executor() *User { return e.client.user(e.ExecutorID) }

// TargetType says what it happened to: "Guild", "Channel", "User", "Role", "Invite", "Webhook", "Emoji", "Message",
// "StageInstance", "Sticker", "Thread", "SoundboardSound" or "Unknown".
func (e *GuildAuditLogsEntry) TargetType() string {
	switch a := int(e.Action); {
	case a < 10:
		return "Guild"
	case a < 20:
		return "Channel"
	case a < 30:
		return "User"
	case a < 40:
		return "Role"
	case a < 50:
		return "Invite"
	case a < 60:
		return "Webhook"
	case a < 70:
		return "Emoji"
	case a < 80:
		return "Message"
	case a >= 83 && a <= 85:
		return "StageInstance"
	case a >= 90 && a <= 92:
		return "Sticker"
	case a >= 110 && a <= 112:
		return "Thread"
	case a >= 130 && a <= 132:
		return "SoundboardSound"
	}
	return "Unknown"
}

// ActionType is "Create", "Update" or "Delete".
func (e *GuildAuditLogsEntry) ActionType() string {
	switch e.Action {
	case AuditLogEvent.ChannelCreate, AuditLogEvent.ChannelOverwriteCreate, AuditLogEvent.MemberBanRemove, AuditLogEvent.BotAdd, AuditLogEvent.RoleCreate, AuditLogEvent.InviteCreate,
		AuditLogEvent.WebhookCreate, AuditLogEvent.EmojiCreate, AuditLogEvent.MessagePin, AuditLogEvent.StageInstanceCreate, AuditLogEvent.StickerCreate, AuditLogEvent.ThreadCreate, AuditLogEvent.SoundboardSoundCreate:
		return "Create"
	case AuditLogEvent.ChannelDelete, AuditLogEvent.ChannelOverwriteDelete, AuditLogEvent.MemberKick, AuditLogEvent.MemberPrune, AuditLogEvent.MemberBanAdd, AuditLogEvent.MemberDisconnect,
		AuditLogEvent.RoleDelete, AuditLogEvent.InviteDelete, AuditLogEvent.WebhookDelete, AuditLogEvent.EmojiDelete, AuditLogEvent.MessageDelete, AuditLogEvent.MessageBulkDelete,
		AuditLogEvent.MessageUnpin, AuditLogEvent.StageInstanceDelete, AuditLogEvent.StickerDelete, AuditLogEvent.ThreadDelete, AuditLogEvent.SoundboardSoundDelete:
		return "Delete"
	}
	return "Update"
}

// Target is what it happened to, such as a *Guild, *Channel or *User. For messages it is the author, or the channel if several were
// deleted. It is nil if the client does not know it; TargetID is always there.
func (e *GuildAuditLogsEntry) Target() any {
	if e.client == nil || e.TargetID == "" {
		return nil
	}
	g := e.client.guild(e.GuildID)
	known := func(v any, ok bool) any {
		if ok {
			return v
		}
		return nil
	}
	switch e.TargetType() {
	case "Guild":
		return g
	case "Channel", "Thread":
		ch := e.client.cache.channel(e.TargetID)
		return known(ch, ch != nil)
	case "User":
		return e.client.user(e.TargetID)
	case "Message":
		if e.Action == AuditLogEvent.MessageBulkDelete {
			return e.client.channel(e.TargetID, e.GuildID)
		}
		return e.client.user(e.TargetID)
	case "Role":
		return e.client.role(e.GuildID, e.TargetID)
	case "Webhook":
		w := &Webhook{ID: e.TargetID, GuildID: e.GuildID}
		w.bind(e.client)
		return w
	case "Emoji":
		x := g.Emojis.Cache.Get(e.TargetID)
		return known(x, x != nil)
	case "Sticker":
		x := g.Stickers.Cache.Get(e.TargetID)
		return known(x, x != nil)
	case "SoundboardSound":
		x := g.SoundboardSounds.Cache.Get(e.TargetID)
		return known(x, x != nil)
	case "StageInstance":
		x := g.StageInstances.Cache.Get(e.TargetID)
		return known(x, x != nil)
	}
	return nil
}

// user returns a user, even if the client knows nothing but the ID.
func (c *Client) user(id Snowflake) *User {
	if id == "" {
		return nil
	}
	if c != nil {
		if u := (everybody{c}).get(id); u != nil {
			return u
		}
	}
	return &User{ID: id, client: c}
}

// FetchAuditLogs fetches entries of the audit log, the latest first. The bot needs permission to view it. New entries also
// arrive on their own as Events.GuildAuditLogEntryCreate.
func (g *Guild) FetchAuditLogs(ctx context.Context, options ...GuildAuditLogsFetchOptions) (*GuildAuditLogs, error) {
	o, c := first(options), g.owner()
	var page struct {
		Entries Collection[*GuildAuditLogsEntry] `json:"audit_log_entries"`
		Users   Collection[*User]                `json:"users"`
	}
	q := params("limit", amount(o.Limit), "action_type", amount(int(o.Type)), "user_id", string(o.User), "before", string(o.Before), "after", string(o.After))
	if err := c.request(ctx, &rest.Request{Op: rest.Ops.ListGuildAuditLogs, Args: []string{string(g.ID)}, Query: q, Out: &page}); err != nil {
		return nil, err
	}
	c.known(page.Users)
	for _, e := range page.Entries {
		e.GuildID = g.ID
		e.bind(c)
	}
	return &GuildAuditLogs{page.Entries}, nil
}
