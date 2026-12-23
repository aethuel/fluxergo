package fluxer

import (
	"context"

	"github.com/aethuel/fluxergo/rest"
)

// AuditAction is the kind of an audit log entry.
type AuditAction = rest.AuditLogActionType

// The possible values.
const (
	AuditBotAdd                 = rest.AuditLogActionTypeBotAdd
	AuditChannelCreate          = rest.AuditLogActionTypeChannelCreate
	AuditChannelDelete          = rest.AuditLogActionTypeChannelDelete
	AuditChannelOverwriteCreate = rest.AuditLogActionTypeChannelOverwriteCreate
	AuditChannelOverwriteDelete = rest.AuditLogActionTypeChannelOverwriteDelete
	AuditChannelOverwriteUpdate = rest.AuditLogActionTypeChannelOverwriteUpdate
	AuditChannelUpdate          = rest.AuditLogActionTypeChannelUpdate
	AuditEmojiCreate            = rest.AuditLogActionTypeEmojiCreate
	AuditEmojiDelete            = rest.AuditLogActionTypeEmojiDelete
	AuditEmojiUpdate            = rest.AuditLogActionTypeEmojiUpdate
	AuditGuildUpdate            = rest.AuditLogActionTypeGuildUpdate
	AuditInviteCreate           = rest.AuditLogActionTypeInviteCreate
	AuditInviteDelete           = rest.AuditLogActionTypeInviteDelete
	AuditInviteUpdate           = rest.AuditLogActionTypeInviteUpdate
	AuditMemberBanAdd           = rest.AuditLogActionTypeMemberBanAdd
	AuditMemberBanRemove        = rest.AuditLogActionTypeMemberBanRemove
	AuditMemberDisconnect       = rest.AuditLogActionTypeMemberDisconnect
	AuditMemberKick             = rest.AuditLogActionTypeMemberKick
	AuditMemberMove             = rest.AuditLogActionTypeMemberMove
	AuditMemberPrune            = rest.AuditLogActionTypeMemberPrune
	AuditMemberRoleUpdate       = rest.AuditLogActionTypeMemberRoleUpdate
	AuditMemberUpdate           = rest.AuditLogActionTypeMemberUpdate
	AuditMessageBulkDelete      = rest.AuditLogActionTypeMessageBulkDelete
	AuditMessageDelete          = rest.AuditLogActionTypeMessageDelete
	AuditMessagePin             = rest.AuditLogActionTypeMessagePin
	AuditMessageUnpin           = rest.AuditLogActionTypeMessageUnpin
	AuditRoleCreate             = rest.AuditLogActionTypeRoleCreate
	AuditRoleDelete             = rest.AuditLogActionTypeRoleDelete
	AuditRoleUpdate             = rest.AuditLogActionTypeRoleUpdate
	AuditStageInstanceCreate    = rest.AuditLogActionTypeStageInstanceCreate
	AuditStageInstanceDelete    = rest.AuditLogActionTypeStageInstanceDelete
	AuditStageInstanceUpdate    = rest.AuditLogActionTypeStageInstanceUpdate
	AuditStickerCreate          = rest.AuditLogActionTypeStickerCreate
	AuditStickerDelete          = rest.AuditLogActionTypeStickerDelete
	AuditStickerUpdate          = rest.AuditLogActionTypeStickerUpdate
	AuditThreadCreate           = rest.AuditLogActionTypeThreadCreate
	AuditThreadDelete           = rest.AuditLogActionTypeThreadDelete
	AuditThreadUpdate           = rest.AuditLogActionTypeThreadUpdate
	AuditWebhookCreate          = rest.AuditLogActionTypeWebhookCreate
	AuditWebhookDelete          = rest.AuditLogActionTypeWebhookDelete
	AuditWebhookUpdate          = rest.AuditLogActionTypeWebhookUpdate
)

// AuditLogQuery filters FetchAuditLog. All fields are optional.
type AuditLogQuery struct {
	Limit  int         // at most this many, 1 to 100
	Type   AuditAction // only this kind, e.g. AuditMemberKick
	UserID Snowflake   // only actions by this person
	Before Snowflake   // only entries older than this one, for paging
	After  Snowflake   // only entries newer than this one
}

// FetchAuditLog fetches audit log entries, newest first. The bot needs permission to view the
// log. New entries also arrive on their own as Events.GuildAuditLogEntryCreate.
func (g *Guild) FetchAuditLog(ctx context.Context, q AuditLogQuery) ([]*AuditLogEntry, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	p := &rest.ListGuildAuditLogsParams{Before: q.Before, After: q.After, UserID: q.UserID}
	if q.Limit > 0 {
		p.Limit = &q.Limit
	}
	if q.Type != 0 {
		p.ActionType = new(int(q.Type))
	}
	log, err := g.client.REST.ListGuildAuditLogs(ctx, g.ID, p)
	if err != nil {
		return nil, err
	}
	users := make(map[Snowflake]*User, len(log.Users))
	for i := range log.Users {
		users[log.Users[i].ID] = &log.Users[i]
	}
	out := make([]*AuditLogEntry, len(log.AuditLogEntries))
	for i, e := range log.AuditLogEntries {
		out[i] = &AuditLogEntry{GuildAuditLogEntryResponse: e, GuildID: g.ID, User: users[e.UserID], Target: users[Snowflake(e.TargetID)]}
	}
	return out, nil
}

// FetchBans fetches all bans.
func (g *Guild) FetchBans(ctx context.Context) ([]rest.GuildBanResponse, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	return g.client.REST.ListGuildBans(ctx, g.ID)
}

// FetchInvites fetches all invites of the guild.
func (g *Guild) FetchInvites(ctx context.Context) ([]rest.InviteMetadataResponse, error) {
	if g.client == nil {
		return nil, errNoClient
	}
	return g.client.REST.ListGuildInvites(ctx, g.ID)
}
