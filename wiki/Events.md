Everything that happens on a server reaches your bot as an **event**: somebody writes a message, joins the server or changes their nickname. You tell the client which events you want to handle.

## Listening to events

`client.On` takes the event and a function that is called every time:

```go
client.On(fluxer.Events.GuildMemberAdd, func(member *fluxer.GuildMember) {
	log.Printf("%s joined %s", member.DisplayName(), member.Guild().Name)
})
```

Go knows which values belong to which event. If your function does not match, your editor tells you before you even start the bot. All events with their values are in the [event reference](Event-Reference).

Use `client.Once` if something should only happen the first time:

```go
client.Once(fluxer.Events.ClientReady, func(client *fluxer.Client) {
	log.Println("on", client.Guilds.Cache.Size(), "servers")
})
```

## Stop listening

Pass the same function to `client.Off`. For that, it needs a name:

```go
onTyping := func(typing *fluxer.Typing) {
	log.Println(typing.User.DisplayName(), "is typing")
}

client.On(fluxer.Events.TypingStart, onTyping)
client.Off(fluxer.Events.TypingStart, onTyping)
```

`client.On` also returns a function that does the same, which is shorter:

```go
off := client.On(fluxer.Events.TypingStart, func(typing *fluxer.Typing) {})
off()
```

## Before and after a change

When something changes, your function gets two values: how it was and how it is now.

```go
client.On(fluxer.Events.MessageUpdate, func(old, now *fluxer.Message) {
	if old != nil {
		log.Println("edited:", old.Content, "→", now.Content)
	}
})
```

> [!IMPORTANT]
> **`old` is `nil` if the bot does not know it.** That is the case for everything it has not seen since it started.

By default, the bot remembers the latest 200 messages of every channel and the members it has seen. The [client options](Client-Options#what-the-bot-remembers) change that.

Voice channels work the same way. From the two values you can tell whether somebody joined, left or moved:

```go
client.On(fluxer.Events.VoiceStateUpdate, func(old, now *fluxer.VoiceState) {
	switch {
	case old.ChannelID == now.ChannelID:
		// only muted, turned on the camera or something like that
	case old.ChannelID == "":
		log.Println(now.Member().DisplayName(), "joined", now.Channel().Name)
	case now.ChannelID == "":
		log.Println(now.Member().DisplayName(), "left")
	default:
		log.Println(now.Member().DisplayName(), "moved")
	}
})
```

## Things the bot does not know

Right after a start, the bot does not know any older messages. If somebody deletes one or reacts to it, the event still comes, but Fluxer only tells the bot the ID of the message. Then `message.Partial()` is true, the text is empty and `message.Author` is `nil`.

`Fetch` gets the rest from the server:

```go
client.On(fluxer.Events.MessageReactionAdd, func(reaction *fluxer.MessageReaction, user *fluxer.User) {
	message := reaction.Message
	if message.Partial() {
		full, err := message.Fetch(ctx)
		if err != nil {
			log.Print(err)
			return
		}
		message = full
	}
	log.Println(user.DisplayName(), "reacted to:", message.Content)
})
```

You only need this if you want to read more than IDs. `reaction.Message.ID` and `reaction.Emoji` are always there, so giving somebody a role for a reaction works without it.

What has been deleted cannot be fetched any more, so just check:

```go
client.On(fluxer.Events.MessageDelete, func(message *fluxer.Message) {
	if message.Partial() {
		log.Println("a message from before the start was deleted")
		return
	}
	log.Println("deleted:", message.Author.DisplayName(), message.Content)
})
```

Members, users and channels have `Partial()` as well.

## What you get is a snapshot

`message`, `member` and everything else show how it was **when the event came**. They do not change afterwards. That is different from discord.js. The current state is in the cache, or on the server:

```go
channel := client.Channels.Cache.Get(message.ChannelID) // what the bot knows now, without a request
fresh, err := message.Fetch(ctx)                        // asks the server
```

Lists such as `guild.Members.Cache` always show the current state.

## Which event tells me that somebody has changed?

That depends on what has changed. A nickname or a role belongs to a **server**, a name or an avatar to the **account**:

```go
client.On(fluxer.Events.GuildMemberUpdate, func(old, now *fluxer.GuildMember) {
	if old != nil && old.Nickname != now.Nickname {
		log.Println("new nickname:", now.DisplayName())
	}
})

client.On(fluxer.Events.UserUpdate, func(old, now *fluxer.User) {
	log.Println("the account has changed:", now.Tag())
})
```

Whether somebody is online is `PresenceUpdate`. And if the bot meets a member it did not know, because something about them has changed, you get `GuildMemberAvailable`.

> [!NOTE]
> `UserUpdate` compares with what the bot has last seen of that person. Fluxer does not report changes of people who share no server with the bot. They are only noticed with their next message.

## Starting, joining and leaving

`ClientReady` comes when the bot is online **and** knows its servers. If a server is down, it comes after 15 seconds at the latest.

`GuildCreate` means that somebody has **added the bot** to a server. It does not come for all the servers at the start, so you can use it to say hello:

```go
client.On(fluxer.Events.GuildCreate, func(guild *fluxer.Guild) {
	if channel := guild.SystemChannel(); channel != nil {
		channel.Send(ctx, "Hello! Write `!help` to see what I can do.")
	}
})
```

`GuildDelete` is the opposite: the bot was removed, has left, or the server was deleted. If a server is only down for a while, you get `GuildUnavailable` and later `GuildAvailable`.

If the connection breaks, it comes back by itself, usually with everything the bot has missed. To follow along, listen to `client.WS`:

```go
client.WS.On(fluxer.WebSocketShardEvents.Resumed, func(shardID int) {
	log.Println("connection", shardID, "is back and has missed nothing")
})
```

## Waiting for a single event

Sometimes you do not want a handler, but the next event of a kind. `WaitFor` waits until one matches:

```go
ban, err := client.WaitFor(ctx, fluxer.Events.GuildBanAdd, func(ban *fluxer.GuildBan) bool {
	return ban.User.ID == userID
})
if err != nil {
	return
}
log.Println("banned from", ban.Guild().Name)
```

`Collect` goes through all of them in a loop, until `ctx` ends:

```go
for member := range client.Collect(ctx, fluxer.Events.GuildMemberAdd, nil) {
	log.Println(member.DisplayName())
}
```

Both work inside a handler as well. To wait for messages and reactions, there is something better: [collectors](Collectors).

## Asking for data

Some things Fluxer only sends if you ask. The answer then comes as an event:

```go
client.On(fluxer.Events.GuildCountsUpdate, func(counts *fluxer.GuildCounts) {
	log.Println(counts.Counts[0].MemberCount, "members,", counts.Counts[0].OnlineCount, "online")
})

client.RequestGuildCounts(ctx, guildID)
```

| Request | Answer |
| ------- | ------ |
| `client.RequestGuildCounts` | `GuildCountsUpdate` |
| `client.RequestChannelMemberCounts` | `ChannelMemberCountsUpdate` |
| `client.Subscribe` | keeps coming: the sorted member list, listeners of a stage, members of a thread |

## Errors in the background

If something goes wrong while nobody is waiting for it, you get `Events.Error`:

```go
client.On(fluxer.Events.Error, func(err error) {
	log.Print(err)
})
```

A handler that crashes (`panic`) does not take down the bot. It is written to the log, and everything goes on. A crash in a filter of `Sweepers` or `KeepOverLimit`, or because the server has sent something broken, also arrives here as an error, and the event is left out. `Events.Warn` and `Events.Debug` tell you as text what the bot is doing.

## Seeing everything Fluxer sends

This shows the raw data of every event, which is handy to explore:

```go
client.WS.On(fluxer.WebSocketShardEvents.Dispatch, func(packet *fluxer.RawPacket, shardID int) {
	log.Println(packet.T, string(packet.D))
})
```

> [!NOTE]
> Every event is copied for this, so do not leave it in a large bot.

**In Fluxer's documentation:** [gateway events](https://docs.fluxer.com/gateway/events/), and [which events a bot gets](https://docs.fluxer.com/gateway/event-filtering/).

---

Next: [Messages](Messages)
