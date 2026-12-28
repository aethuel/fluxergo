This page shows how to send, answer, change, read and find messages. In the examples, `message` is a message you got from an [event](Events) and `channel` is a channel.

## Sending

`channel.Send` writes to a channel, `message.Reply` answers a message:

```go
channel.Send(ctx, "Hello everybody!")
message.Reply(ctx, "Hello to you!")
```

People and members have `Send`, too. That is a direct message:

```go
message.Author.Send(ctx, "This is just between us.")
```

If you only have an ID, go through the client:

```go
client.Channels.CreateMessage(ctx, channelID, "Hello")
client.Users.Send(ctx, userID, "Hello")
```

### More than text

`Send`, `Reply` and `Edit` take a text, or a `fluxer.MessageOptions` for everything else:

```go
channel.Send(ctx, fluxer.MessageOptions{
	Content:  "Look at this!",
	Files:    []*fluxer.AttachmentBuilder{fluxer.NewAttachmentBuilder("cat.png")},
	Stickers: []fluxer.Snowflake{id},
})
```

There is a page for each kind: [embeds](Embeds), [files](Files) and [polls](Polls).

A bot can write at least 4,000 characters. A message can have up to 10 embeds, 10 files and 3 stickers.

> [!WARNING]
> If you repeat what somebody has written, there may be an `@everyone` in it. [Formatting and mentions](Formatting#who-gets-notified) shows how nobody gets notified.

### Showing that the bot is typing

If something takes a while, show people that the bot is busy:

```go
channel.SendTyping(ctx)
// … something slow …
channel.Send(ctx, "Here is the result.")
```

## Changing and deleting

`Send` and `Reply` return the message they have sent. With it, you can change or delete it later:

```go
sent, err := message.Reply(ctx, "One moment …")
if err != nil {
	return
}
sent.Edit(ctx, "Done!")
sent.Delete(ctx)
```

A bot can only edit its own messages. To delete those of others, it needs the permission `ManageMessages`. You can ask before you try:

```go
if message.Deletable() {
	message.Delete(ctx)
}
```

`BulkDelete` deletes up to 100 at once: the latest ones, or those you name. It returns the IDs of the deleted ones:

```go
deleted, err := channel.BulkDelete(ctx, 10)
if err == nil {
	log.Println(len(deleted), "messages deleted")
}
```

## Commands

Fluxer has no slash commands yet, so bots read commands from the text. `strings.Fields` splits it into words:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	words := strings.Fields(message.Content) // "!say hello world" → "!say", "hello", "world"
	if message.Author.Bot || len(words) == 0 {
		return
	}

	switch words[0] {
	case "!ping":
		message.Reply(ctx, "Pong!")
	case "!say":
		message.Reply(ctx, strings.Join(words[1:], " "))
	}
})
```

### How fast is the bot?

There are two answers. How long people wait is the time between their command and the answer of the bot. So send a message first, compare the two times and edit it:

```go
sent, err := message.Reply(ctx, "Pinging …")
if err != nil {
	return
}
sent.Edit(ctx, fmt.Sprintf("Pong! It took %v. The connection to Fluxer: %v",
	sent.CreatedAt().Sub(message.CreatedAt()), client.Ping().Round(time.Millisecond)))
```

`client.Ping()` is only the live connection: how long Fluxer takes to answer a heartbeat. It is 0 until the first one was answered, shortly after the start.

### Mentions in commands

If somebody mentions a person or a role in a command, take it from `message.Mentions`:

```go
if user := message.Mentions.Users.First(); user != nil {
	message.Reply(ctx, "You mean "+user.DisplayName()+"?")
}
```

## Reading old messages

`FetchMany` gets up to 100 messages at once, the latest first:

```go
latest, err := channel.Messages.FetchMany(ctx, fluxer.FetchMessagesOptions{Limit: 50})
if err != nil {
	return
}
log.Println(len(latest), "messages")
```

`All` goes further back, page by page, until you leave the loop:

```go
for message, err := range channel.Messages.All(ctx) {
	if err != nil {
		log.Print(err)
		break
	}
	log.Println(message.Author.DisplayName(), message.Content)
}
```

`Before` and `After` say where to begin. They take the ID of a message, or a point in time:

```go
hourAgo := fluxer.SnowflakeAt(time.Now().Add(-time.Hour))
recent, err := channel.Messages.FetchMany(ctx, fluxer.FetchMessagesOptions{After: hourAgo})
```

A single message, and the one that was answered:

```go
one, err := channel.Messages.Fetch(ctx, messageID)
original, err := message.FetchReference(ctx)
```

## Searching

Search a whole server like this:

```go
result, err := guild.SearchMessages(ctx, fluxer.GuildSearchMessagesOptions{
	Content:   "invoice",
	AuthorIDs: []fluxer.Snowflake{userID},
	MinID:     fluxer.SnowflakeAt(time.Now().AddDate(0, -1, 0)), // from the last month
})
if err != nil {
	return
}
log.Println(result.TotalResults, "found")
for _, message := range result.Messages {
	log.Println(message.Author.Username, message.Content)
}
```

`guild.SearchAllMessages` goes through all pages in a loop, and `channel.Messages.Search` only looks in one channel. The very first search on a server takes a few seconds longer.

## Pinning

```go
message.Pin(ctx)
message.Unpin(ctx)

pins, err := channel.Messages.FetchPins(ctx)
if err != nil {
	return
}
for _, pin := range pins.Items {
	log.Println(pin.Message.Content)
}
```

The bot needs the permission `PinMessages`.

## Forwarding

```go
message.Forward(ctx, channelID)
```

## Announcements

In an announcement channel, `Crosspost` publishes a message, so that it also appears in all channels that follow:

```go
message.Crosspost(ctx)
```

This works 10 times in a row for each channel, then once every 6 minutes. [Channels](Channels#announcements) shows how to follow one.

## Who wrote it?

Fluxer has two kinds of names: `max` and, depending on the instance, `max#1234`. fluxergo separates them for you:

| Call | with number | without number |
| ---- | ----------- | -------------- |
| `message.Author.Username` | `max` | `max` |
| `message.Author.Discriminator` | `1234` | empty |
| `message.Author.Tag()` | `max#1234` | `max` |
| `message.Author.DisplayName()` | display name, or else `max` | display name, or else `max` |
| `message.Member.DisplayName()` | nickname on this server, or else the same | the same |

> [!IMPORTANT]
> **To remember people, always use `message.Author.ID`.** Names and numbers can change, the ID never does.

The avatar is an address you can put into an embed. It moves if the picture does. With `Extension: "png"` or `ForceStatic: true` it always stands still:

```go
moving := message.Author.DisplayAvatarURL(fluxer.ImageURLOptions{Size: 256})
still := message.Author.DisplayAvatarURL(fluxer.ImageURLOptions{Extension: "png", Size: 256})
```

## When something is missing

Not every message has everything. In a direct message, for example, `message.Member` is `nil`. This is how to check:

```go
if message.Content != "" { // texts and IDs are empty
	log.Println(message.Content)
}
if message.Member != nil { // objects are nil
	log.Println(message.Member.DisplayName())
}
if !message.EditedAt.IsZero() { // points in time are zero
	log.Println("edited at", message.EditedAt)
}
```

**In Fluxer's documentation:** [the message object](https://docs.fluxer.com/http-api/messages/) with all fields and limits, and [search](https://docs.fluxer.com/http-api/search/).

---

Next: [Collectors](Collectors)
