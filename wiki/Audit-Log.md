The audit log remembers who has changed what on a server: kicks, bans, new channels, changed roles. Fluxer keeps the entries for 45 days. To read it, the bot needs the permission `ViewAuditLog`.

## Reading the audit log

```go
logs, err := guild.FetchAuditLogs(ctx)
if err != nil {
	log.Print(err)
	return
}
for _, entry := range logs.Entries {
	log.Println(entry.CreatedAt(), entry.ActionType(), entry.TargetType(), "by", entry.Executor())
}
```

Usually you are only interested in one kind. All kinds are in `fluxer.AuditLogEvent`:

```go
logs, err := guild.FetchAuditLogs(ctx, fluxer.GuildAuditLogsFetchOptions{
	Type:  fluxer.AuditLogEvent.MemberKick,
	Limit: 10,
})
if err != nil {
	return
}
for _, entry := range logs.Entries {
	log.Println(entry.Executor(), "kicked", entry.Target(), "reason:", entry.Reason)
}
```

Up to 100 entries come at once. For older ones, continue after the last one:

```go
logs, err := guild.FetchAuditLogs(ctx)
if err != nil || len(logs.Entries) == 0 {
	return
}
older, err := guild.FetchAuditLogs(ctx, fluxer.GuildAuditLogsFetchOptions{Before: logs.Entries.Last().ID})
```

## Following along

Every new entry also comes as an event. This writes all of them into a channel:

```go
client.On(fluxer.Events.GuildAuditLogEntryCreate, func(entry *fluxer.GuildAuditLogsEntry, guild *fluxer.Guild) {
	channel.Send(ctx, fluxer.MessageOptions{
		Content:         fmt.Sprintf("%s: %s by %s", entry.ActionType(), entry.TargetType(), fluxer.UserMention(entry.ExecutorID)),
		AllowedMentions: &fluxer.MessageMentionOptions{},
	})
})
```

This is the best way to learn **who** did something. Events like `GuildBanAdd` only say that it has happened:

```go
client.On(fluxer.Events.GuildAuditLogEntryCreate, func(entry *fluxer.GuildAuditLogsEntry, guild *fluxer.Guild) {
	if entry.Action == fluxer.AuditLogEvent.MemberBanAdd {
		log.Println(entry.ExecutorID, "has banned", entry.TargetID, "because:", entry.Reason)
	}
})
```

## Leaving a reason

What your bot does is in the audit log as well. Always say why, then people understand it later. The reason is the last argument, or the field `Reason`:

```go
member.Kick(ctx, "Advertising")
channel.SetName(ctx, "archive", "the event is over")
guild.Channels.Create(ctx, fluxer.GuildChannelCreateOptions{Name: "event", Reason: "for the summer party"})
```

**In Fluxer's documentation:** [audit logs](https://docs.fluxer.com/http-api/guild-audit-logs/) with all actions.

---

Next: [Emojis, stickers and sounds](Emojis-Stickers-Sounds)
