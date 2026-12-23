`m` is a received `*fluxer.Message`.

```go
m.Reply(ctx, "Answer")              // reply
m.React(ctx, "👍")                   // react
m.Pin(ctx)                          // pin

ch, err := m.Channel(ctx)           // the channel, usually from the cache without a request
ch.Send(ctx, "Hello channel")       // write without referring to m
client.Send(ctx, m.ChannelID, "Hi") // the same with the channel ID

m.Member.Send(ctx, "psst")          // direct message
```

Edit and delete your own messages:

```go
sent, err := m.Reply(ctx, "One moment …")
if err != nil {
	return
}
sent.Edit(ctx, "Done!")
sent.Delete(ctx)
```

## Embeds (formatted boxes)

```go
m.ReplyEmbed(ctx, fluxer.Embed{
	Title:       "Server info",
	Description: "Everything important",
	Color:       0x5865F2,
	Fields: []fluxer.EmbedField{
		{Name: "You", Value: m.Author.Mention(), Inline: true},
	},
})
```

## Files

```go
file, closer, err := fluxer.OpenFile("image.png")
if err != nil {
	return
}
defer closer.Close()

m.ReplyMessage(ctx, fluxer.MessageSend{
	Content: "Here you go",
	Files:   []fluxer.File{file},
	Embeds:  []fluxer.Embed{{Image: &fluxer.EmbedMedia{URL: "attachment://image.png"}}},
})
```

Files are read while sending, not loaded into memory first. `Reader` accepts anything Go can read: `fluxer.File{Name: "log.txt", Reader: strings.NewReader(text)}`.

Received files are in `m.Attachments`, each with `URL`, `Filename` and `Size`.

## Commands with arguments

Fluxer has no slash commands, buttons or menus (as of release 2026.1218). You read commands from the text:

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	parts := strings.Fields(m.Content) // "!say hello world" → ["!say" "hello" "world"]
	if m.Author.Bot || len(parts) == 0 {
		return
	}
	switch parts[0] {
	case "!say":
		m.Reply(ctx, strings.Join(parts[1:], " "))
	case "!ping":
		m.Reply(ctx, fmt.Sprintf("Pong! %v", client.Latency()))
	}
})
```

## What is the author called?

Fluxer has two kinds of names: `max` and, depending on the instance, `max#1234` as Discord used to have. fluxergo separates them for you:

| Call | with number | without number |
| ---- | ----------- | -------------- |
| `m.Author.Username` | `max` | `max` |
| `m.Author.Discriminator` | `1234` | empty |
| `m.Author.Tag()` | `max#1234` | `max` |
| `m.Author.DisplayName()` | display name, or else `max` | display name, or else `max` |

```go
if m.Author.Discriminator != "" {
	log.Println("has the number", m.Author.Discriminator)
}
```

`max#0000` exists too: on instances with numbers it is a real, special number. Instances without numbers also send `0000` but mean "none". fluxergo tells the difference by the instance and leaves `Discriminator` empty in that case.

To **remember** people, always use `m.Author.ID`, because names and numbers can change.

## What if something is missing?

| Kind | When missing | Check |
| ---- | ------------ | ----- |
| Texts and IDs | empty | `if m.Content != ""` |
| Lists | empty | `if len(m.Mentions) > 0` |
| Yes/no | `false` | `if m.Author.Bot` |
| Numbers that can be missing | `nil` | `if ch.Position != nil` |
| Objects like `m.Member` | `nil` | `if m.Member != nil` |

This way you never confuse "not sent" with a real `0`. To use a number that can be `nil`, put an asterisk in front:

```go
if ch.Position != nil {
	log.Println("Position", *ch.Position)
}
```

## More actions

| Action | Call |
| ------ | ---- |
| Fetch old messages | `ch.Messages(ctx, 50)` |
| Delete several | `client.BulkDelete(ctx, channelID, id1, id2)` |
| Remove your own reaction | `m.Unreact(ctx, "👍")` |
| Remove all reactions | `m.RemoveReactions(ctx, "")` |
| Show "is typing …" | `ch.SendTyping(ctx)` |
| Publish an announcement | `m.Crosspost(ctx)` |
| Set the status | `client.SetStatus(ctx, fluxer.StatusIdle, "On a break")` |
| Show as mobile | `client.SetMobile(ctx, true)`, only works with `StatusOnline` |
| Image address | `client.AvatarURL(ctx, m.Author, 256)` |

---

Next: [Channels](Channels)
