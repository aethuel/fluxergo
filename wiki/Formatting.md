Fluxer uses Markdown: `**bold**` becomes **bold**. fluxergo has functions for it, so that you do not have to remember the signs.

## Text styles

```go
message.Reply(ctx, fluxer.Bold("Important:")+" "+fluxer.Italic("read this"))
message.Reply(ctx, fluxer.CodeBlock("go", "x := 42"))
```

There are also `Underline`, `Strikethrough`, `Spoiler`, `InlineCode` and `Hyperlink`. These are for whole lines:

```go
text := strings.Join([]string{
	fluxer.Heading("Shopping list"),
	fluxer.UnorderedList([]string{"apples", "bread"}),
	fluxer.Quote("Buy only what you need."),
	fluxer.Subtext("written by a bot"),
}, "\n")
channel.Send(ctx, text)
```

If a link should not show a preview, wrap it in `HideLinkEmbed`:

```go
channel.Send(ctx, "More at "+fluxer.HideLinkEmbed("https://example.com"))
```

## Text from other people

If you repeat what somebody has written, their stars and hashes would format your message. `EscapeMarkdown` shows them as they are:

```go
message.Reply(ctx, "You wrote: "+fluxer.EscapeMarkdown(message.Content))
```

## Points in time

`fluxer.Time` shows a time that everybody sees in their own time zone and language:

```go
start := time.Now().Add(time.Hour)

message.Reply(ctx, "It starts at "+fluxer.Time(start))
message.Reply(ctx, "It starts "+fluxer.Time(start, fluxer.TimestampStyles.RelativeTime)) // in 1 hour
```

## Mentions

Users, members, channels and roles turn into a mention when you use them as text:

```go
message.Reply(ctx, "Hello "+message.Author.String()+", see "+channel.String())
```

If you only have an ID:

```go
channel.Send(ctx, fluxer.UserMention(userID)+" "+fluxer.ChannelMention(channelID)+" "+fluxer.RoleMention(roleID))
```

And the other way round: whom does a message mention?

```go
if message.Mentions.Has(client.User()) {
	message.Reply(ctx, "Did you call me?")
}
for _, user := range message.Mentions.Users {
	log.Println(user.DisplayName())
}
```

There are also `message.Mentions.Members()`, `Roles()` and `Channels()`. `message.CleanContent()` is the text with names instead of `<@123>`.

## Who gets notified

A mention notifies people. If the text comes from somebody else, there may be an `@everyone` in it. With empty `AllowedMentions`, nobody is notified, whatever the text says:

```go
channel.Send(ctx, fluxer.MessageOptions{
	Content:         message.Content,
	AllowedMentions: &fluxer.MessageMentionOptions{},
})
```

Or only certain people:

```go
channel.Send(ctx, fluxer.MessageOptions{
	Content:         "@everyone: " + fluxer.UserMention(userID) + " has won!",
	AllowedMentions: &fluxer.MessageMentionOptions{Users: []fluxer.Snowflake{userID}},
})
```

You can set it once for all messages of the bot:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	AllowedMentions: &fluxer.MessageMentionOptions{},
})
```

**In Fluxer's documentation:** [allowed mentions](https://docs.fluxer.com/http-api/messages/#allowed-mentions-object).

---

Next: [Polls](Polls)
