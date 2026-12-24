In the API, Fluxer calls a server a **guild**.

## Guilds

```go
g, ok := client.Guilds.Get(guildID)  // from the cache, no request
all := client.Guilds.List()          // all servers of the bot
g.Edit(ctx, fluxer.GuildEdit{Name: new("New name")})
g.Leave(ctx)
```

In a handler you can also use `m.Guild()`. In direct messages it is `nil`.

## Members

```go
member, err := g.FetchMember(ctx, userID)
member.SetNickname(ctx, "Newbie")
member.AddRole(ctx, roleID)
member.RemoveRole(ctx, roleID)
member.Timeout(ctx, 10*time.Minute, "Please calm down")
member.Kick(ctx)
member.Ban(ctx, "Spam")
g.Unban(ctx, userID)
```

For messages received on a server, `m.Member` is already there: `m.Member.AddRole(ctx, roleID)`.

The bot needs the matching permission, and its role must be **above** the target's role. Otherwise you get the error `MISSING_PERMISSIONS`.

**Reason in the audit log:** wrap `ctx` with `fluxer.Reason`:

```go
member.Kick(fluxer.Reason(ctx, "Advertising"))
```

## Audit log: who did what?

```go
log.Println("The latest kicks:")
entries, err := g.FetchAuditLog(ctx, fluxer.AuditLogQuery{Type: fluxer.AuditMemberKick, Limit: 10})
if err != nil {
	log.Print(err)
	return
}
for _, e := range entries {
	if e.User != nil && e.Target != nil {
		log.Println(e.User.Tag(), "kicked", e.Target.Tag(), "reason:", e.Reason)
	}
}
```

All kinds start with `fluxer.Audit…`, e.g. `AuditMemberBanAdd`, `AuditChannelDelete`, `AuditMessageDelete`. Get older entries with `Before: entries[len(entries)-1].ID`.

**Following along live** works as an event. It only contains the IDs:

```go
client.On(fluxer.Events.GuildAuditLogEntryCreate, func(e *fluxer.AuditLogEntry) {
	log.Println(e.UserID, "did", e.ActionType, "to", e.TargetID)
})
```

For both, the bot needs permission to view the audit log.

## Emojis and stickers

```go
image, err := fluxer.LoadImage("party.png")
if err != nil {
	log.Print(err)
	return
}
emoji, err := g.CreateEmoji(ctx, "party", image)
if err != nil {
	log.Print(err)
	return
}
m.Reply(ctx, "New: "+emoji.String())
emoji.SetName(ctx, "celebrate")
emoji.Delete(ctx)
```

Stickers work the same way with `g.CreateSticker(ctx, fluxer.StickerCreate{…})`, `sticker.Edit` and `sticker.Delete`. All at once: `g.FetchEmojis(ctx)`, `g.FetchStickers(ctx)`.

| Event | When |
| ----- | ---- |
| `GuildEmojiCreate`, `GuildStickerCreate` | created |
| `GuildEmojiUpdate`, `GuildStickerUpdate` | changed, with `Old` and `New` |
| `GuildEmojiDelete`, `GuildStickerDelete` | deleted |

Register them **before** `Login`: fluxergo compares with the state at startup. **Who** did it is in the audit log.

## Is someone allowed to do that?

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	ch, err := m.Channel(ctx)
	if err != nil || m.Member == nil {
		return
	}
	perms, ok := client.PermissionsIn(ch, m.Member)
	if ok && perms.Has(rest.PermissionBanMembers) {
		m.Reply(ctx, "You may ban.")
	}
})
```

## Roles

```go
role, err := g.CreateRole(ctx, fluxer.RoleCreate{
	Name:        "Helper",
	Color:       new(0x57F287),
	Permissions: new(rest.PermissionKickMembers | rest.PermissionManageMessages),
})
role.SetName(ctx, "Moderator")
role.Delete(ctx)

r, ok := g.Role(roleID) // from the cache
```

## All members

```go
members, err := g.FetchMembers(ctx)
if err == nil {
	log.Println(len(members), "members")
}
```

The server allows this only about every 30 seconds per guild. fluxergo then waits on its own. Set a deadline with `context.WithTimeout`: if the connection breaks in the middle, the rest of the answer may never arrive.

---

Next: [Polls](Polls)
