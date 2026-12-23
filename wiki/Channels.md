In Fluxer, threads and forum posts are channels too, so everything is a `*fluxer.Channel`.

## Finding and creating

```go
ch, ok := client.Channels.Get(channelID)          // from the cache, no request
ch, err := client.Channels.Fetch(ctx, channelID)  // fresh from the server

guild, _ := client.Guilds.Get(guildID)
text, err := guild.CreateChannel(ctx, fluxer.ChannelCreate{
	Name:  "chatting",
	Topic: fluxer.Set("About everything"),
})
```

`fluxer.Set(...)` is for fields that may also be empty. `fluxer.Null[string]()` clears such a field. Fill fields with a `*` using `new(...)`, for example `NSFW: new(true)`.

Choose other kinds of channels with `Type`:

```go
voice, err := guild.CreateChannel(ctx, fluxer.ChannelCreate{Name: "talk", Type: fluxer.ChannelVoice})
```

| Constant | Kind |
| -------- | ---- |
| `ChannelText` | text channel (default) |
| `ChannelVoice` | voice channel, see [Voice](Voice-and-Video) |
| `ChannelCategory` | category |
| `ChannelAnnouncement` | announcements |
| `ChannelStage` | stage |
| `ChannelForum` | forum |
| `ChannelMedia` | media channel |
| `ChannelLink` | link (needs `URL`) |

## Editing and deleting

```go
text.SetName(ctx, "new-name")
text.SetTopic(ctx, "What this is about")
text.Edit(ctx, fluxer.ChannelEdit{NSFW: fluxer.Set(true)}) // everything else
text.Delete(ctx)
```

Who may do what here? `@everyone` has the same ID as the server:

```go
// Everyone may read but not write
text.SetPermissions(ctx, guild.ID, false, 0, rest.PermissionSendMessages)
```

## Threads

```go
thread, err := m.StartThread(ctx, "Discussion")           // on a message
private, err := ch.StartThread(ctx, fluxer.ThreadOptions{ // without a message
	Name: "internal", Type: fluxer.ChannelPrivateThread,
})

thread.Send(ctx, "Let's go")
thread.AddMember(ctx, userID)
thread.Join(ctx)
thread.SetArchived(ctx, true)
thread.SetLocked(ctx, true)
thread.Delete(ctx)
```

## Forums

```go
forum, err := guild.CreateChannel(ctx, fluxer.ChannelCreate{
	Type:          fluxer.ChannelForum,
	Name:          "help",
	AvailableTags: []fluxer.ForumTag{{Name: "question"}},
})

post, err := forum.CreatePost(ctx, fluxer.PostOptions{
	Name:        "How do I start?",
	Message:     fluxer.MessageSend{Content: "I'm stuck."},
	AppliedTags: []fluxer.Snowflake{forum.AvailableTags[0].ID},
})
```

`post` is a thread: `post.Send`, `post.SetLocked` etc. all work.

## Related events

`ChannelCreate`, `ChannelUpdate`, `ChannelDelete`, `ChannelPinsUpdate`, `ThreadCreate`, `ThreadUpdate`, `ThreadDelete`, `ThreadMembersUpdate`, `InviteCreate`, `WebhooksUpdate`.

```go
client.On(fluxer.Events.ThreadCreate, func(t *fluxer.Channel) { t.Join(ctx) })
```

---

Next: [Servers](Servers)
