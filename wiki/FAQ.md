Short answers to common questions. In the examples, `message`, `member`, `guild` and `channel` come from an [event](Events).

## Something does not work

### The bot is online, but does not react

Usually it is one of these:

- The bot cannot see the channel. Check its permissions there.
- You have set `Intents` and one is missing, see [Client options](Client-Options#intents).
- An error comes back and nobody looks at it, see [Errors](Errors).

This shows whether anything arrives at all:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	log.Println(message.Channel(), message.Author.Tag(), message.Content)
})
```

### `MISSING_PERMISSIONS`, although the bot has the permission

The highest role of the bot has to be **above** that of the member. Move it up in the settings of the server.

### `old` is `nil`, or a message has no text

The bot has not seen it since it was started. See [Things the bot does not know](Events#things-the-bot-does-not-know).

### ffmpeg is not found

Everything that is not Opus needs [ffmpeg](https://ffmpeg.org). Install it, or set `voice.FFmpegPath` to where it is.

### The bot cannot join a voice channel

Perhaps this call runs on Fluxer's new voice server, which fluxergo cannot join yet. See [Voice connections](Voice-and-Video#fluxers-new-voice-server).

## How do I …?

### … leave a field of an embed empty?

Write `"\u200b"` into it, an invisible character. [Embeds](Embeds#empty-fields) has an example.

### … mention somebody?

```go
channel.Send(ctx, "Hello "+member.String())
channel.Send(ctx, "Hello "+fluxer.UserMention(userID))
```

### … write a direct message?

```go
if _, err := member.Send(ctx, "Psst!"); err != nil {
	log.Println("they do not accept direct messages:", err)
}
```

### … wait for an answer?

With [`AwaitMessages`](Collectors#asking-a-question).

### … get the avatar of somebody?

```go
address := message.Author.DisplayAvatarURL(fluxer.ImageURLOptions{Size: 512})
```

### … find out when an account was created?

Every ID contains the time it was created:

```go
created := message.Author.ID.Time()
message.Reply(ctx, "Your account is from "+fluxer.Time(created))
```

### … delete the last messages?

```go
channel.BulkDelete(ctx, 50)
```

### … find a role or a channel by its name?

```go
role := guild.Roles.Cache.Find(func(role *fluxer.Role) bool { return role.Name == "Helper" })
channel := guild.Channels.Cache.Find(func(channel *fluxer.Channel) bool { return channel.Name == "general" })
```

### … do something every day?

That is plain Go, without fluxergo:

```go
client.Once(fluxer.Events.ClientReady, func(client *fluxer.Client) {
	for range time.Tick(24 * time.Hour) {
		channel.Send(ctx, "Good morning!")
	}
})
```

### … save something?

The bot forgets everything when it ends. For a few values, a file is enough. For more, use a database such as SQLite or PostgreSQL.

### … make slash commands and buttons?

Fluxer does not have them yet, but plans to. fluxergo will add them like in discord.js. Until then, read [commands](Messages#commands) from the text and ask with [reactions](Collectors#asking-with-reactions).

### … use something fluxergo has no function for?

Every operation of Fluxer is available through [`client.REST`](REST-API).

---

Next: [The full API](REST-API)
