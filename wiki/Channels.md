Text channels, voice channels, categories, threads and forum posts: in fluxergo, all of them are a `*fluxer.Channel`.

## Finding a channel

In a handler, `message.Channel()` is the one the message is in. Otherwise look it up:

```go
channel := client.Channels.Cache.Get(channelID) // nil if the bot does not know it

rules := guild.Channels.Cache.Find(func(channel *fluxer.Channel) bool {
	return channel.Name == "rules"
})
```

To find out what kind it is, ask:

```go
switch {
case channel.IsThread():
	log.Println("a thread or a forum post")
case channel.IsVoiceBased():
	log.Println("a voice channel or a stage")
case channel.IsDMBased():
	log.Println("a direct message or a group")
case channel.IsTextBased():
	log.Println("a text channel")
}
```

## Creating a channel

Without a `Type`, you get a text channel:

```go
text, err := guild.Channels.Create(ctx, fluxer.GuildChannelCreateOptions{
	Name:  "chatting",
	Topic: "About everything",
})
```

Here a category with a voice channel inside:

```go
category, err := guild.Channels.Create(ctx, fluxer.GuildChannelCreateOptions{
	Name: "Games",
	Type: fluxer.ChannelType.GuildCategory,
})
if err != nil {
	return
}
guild.Channels.Create(ctx, fluxer.GuildChannelCreateOptions{
	Name:   "talk",
	Type:   fluxer.ChannelType.GuildVoice,
	Parent: category.ID,
})
```

| `fluxer.ChannelType.` | Kind |
| --------------------- | ---- |
| `GuildText` | text channel |
| `GuildVoice` | voice channel, see [Voice connections](Voice-and-Video) |
| `GuildCategory` | category |
| `GuildAnnouncement` | [announcements](#announcements) |
| `GuildStageVoice` | [stage](#stages) |
| `GuildForum` | forum, see [Threads and forums](Threads) |
| `GuildMedia` | media channel |
| `GuildLink` | a link, needs `LinkURL` |

## Changing a channel

There is a function for each setting. The last argument is the reason for the [audit log](Audit-Log), you can leave it out:

```go
text.SetName(ctx, "new-name")
text.SetTopic(ctx, "What this is about", "the old one was wrong")
text.SetRateLimitPerUser(ctx, 10*time.Second) // slow mode
text.SetParent(ctx, id)                       // into another category
text.SetPosition(ctx, 0)                      // to the top
```

Several things at once go into `Edit`. Only what you set changes, so `new(false)` turns something off:

```go
text.Edit(ctx, fluxer.GuildChannelEditOptions{
	Name: new("help"),
	NSFW: new(false),
})
```

`Clone` creates a copy with all settings, but without the messages:

```go
copied, err := text.Clone(ctx)
```

And this is how to delete one:

```go
text.Delete(ctx)
```

## Who may do what here?

Channels can allow or forbid something for a role or a person. `@everyone` has the same ID as the server:

```go
// Everybody may read, but only one role may write
text.PermissionOverwrites.Create(ctx, guild.ID, fluxer.PermissionOverwriteOptions{
	Deny: fluxer.PermissionFlagsBits.SendMessages,
})
text.PermissionOverwrites.Create(ctx, role, fluxer.PermissionOverwriteOptions{
	Allow: fluxer.PermissionFlagsBits.SendMessages | fluxer.PermissionFlagsBits.AttachFiles,
})
```

More about this is on the page about [permissions](Permissions#permissions-in-a-channel).

## Who is in it?

For a text channel, `Members` are those who can see it. For a voice channel, those who are in it:

```go
for _, member := range channel.Members.Values() {
	log.Println(member.DisplayName())
}
```

## Announcements

Messages from an announcement channel can appear in other channels, also on other servers. Let a channel follow:

```go
news.AddFollower(ctx, channelID)
```

From then on, every message you publish is copied there:

```go
message, err := news.Send(ctx, "Version 2 is here!")
if err != nil {
	return
}
message.Crosspost(ctx)

guilds, channels, err := news.FetchFollowerCount(ctx)
if err == nil {
	log.Println(channels, "channels on", guilds, "servers follow")
}
```

> **Note:** a copy never notifies anybody, not even with `@everyone`.

## Stages

A stage is a voice channel with speakers and listeners. It is live while it has a stage instance:

```go
stage, err := channel.CreateStageInstance(ctx, fluxer.StageInstanceCreateOptions{Topic: "Ask us anything"})
if err != nil {
	return
}
stage.SetTopic(ctx, "Questions about Go")
stage.Delete(ctx) // it is over
```

`channel.StageInstance()` is what is going on right now. As a moderator, the bot decides who speaks:

```go
member.Voice().SetSuppressed(ctx, false) // may speak
member.Voice().SetSuppressed(ctx, true)  // listens again
```

People are asked first whether they want to speak, bots can do so at once. How the bot itself speaks is on the page about [voice connections](Voice-and-Video#on-a-stage).

## Events

`ChannelCreate`, `ChannelUpdate`, `ChannelDelete`, `ChannelPinsUpdate` and `WebhooksUpdate`:

```go
client.On(fluxer.Events.ChannelUpdate, func(old, now *fluxer.Channel) {
	if old != nil && old.Name != now.Name {
		log.Println(old.Name, "is now called", now.Name)
	}
})
```

**In Fluxer's documentation:** [channels](https://docs.fluxer.com/http-api/channels/), [announcement channels](https://docs.fluxer.com/topics/announcement-channels/) and [stages](https://docs.fluxer.com/http-api/stage-instances/).

---

Next: [Threads and forums](Threads)
