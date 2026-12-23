Everything that happens on a server arrives as an **event**.

```go
client.On(fluxer.Events.GuildMemberAdd, func(m *fluxer.Member) {
	log.Printf("%s joined", m.DisplayName())
})
```

Go knows the type of every event. If your function does not match, your editor already tells you.

## Only once, and unsubscribing

```go
client.Once(fluxer.Events.Ready, func(*fluxer.Ready) {}) // only the first time

off := client.On(fluxer.Events.TypingStart, func(*fluxer.Typing) {})
off() // stop listening
```

## Waiting for an answer

`WaitFor` waits for the next matching event, for example a user's answer:

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	if m.Content != "!name" {
		return
	}
	m.Reply(ctx, "What's your name?")

	wait, cancel := context.WithTimeout(ctx, 30*time.Second) // at most 30 seconds
	defer cancel()
	answer, err := client.WaitFor(wait, fluxer.Events.MessageCreate, func(r *fluxer.Message) bool {
		return r.ChannelID == m.ChannelID && r.Author.ID == m.Author.ID
	})
	if err != nil {
		m.Reply(ctx, "Too slow!")
		return
	}
	answer.Reply(ctx, "Hello "+answer.Content)
})
```

While the handler waits, other handlers **of the same server** are paused. For long conversations, start it as a goroutine: `go ask(ctx, client, m)`.

## Collecting several reactions or answers

A normal loop that ends when the time is up or you `break`:

```go
client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	if m.Content != "!vote" {
		return
	}
	go func() { // in the background, so the bot keeps responding
		q, err := m.Reply(ctx, "Pizza? React with 👍")
		if err != nil {
			return
		}
		wait, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		votes := 0
		for r := range q.CollectReactions(wait) {
			if r.Emoji.Name == "👍" {
				votes++
			}
			if votes == 10 {
				break // enough
			}
		}
		q.Reply(ctx, fmt.Sprint(votes, " want pizza"))
	}()
})
```

| Call | Collects |
| ---- | -------- |
| `m.CollectReactions(wait)` | new reactions to this message |
| `ch.CollectMessages(wait)` | new messages in this channel |
| `client.Collect(wait, event, filter)` | any other event |

The first two skip whatever the bot itself writes or clicks. To see everyone who has reacted **so far**, use `m.FetchReactions(ctx, "👍")`.

## Joining, leaving, being online

| Event | When |
| ----- | ---- |
| `Ready` | The bot is online **and** knows its servers. Once per `Login`. |
| `GuildCreate` | The bot was **newly** added to a server. Not on startup. |
| `GuildDelete` | The bot was removed, left, or the server was deleted. |
| `GuildUnavailable`, `GuildAvailable` | A server is temporarily down and comes back. |
| `ShardDisconnect`, `ShardResume` | Connection lost and restored. fluxergo handles this for you. |

If a server is down on startup, `Ready` still arrives after 15 seconds at the latest.

## Who changed?

| What happens | Event |
| ------------ | ----- |
| Someone's nickname or roles change on a server | `GuildMemberUpdate` |
| Someone changes the name, display name or avatar of their account | `UserUpdate` (plus `GuildMemberUpdate` for each shared server) |
| The own account changes, including email and settings | `AccountUpdate` |
| Someone comes online or changes their status | `PresenceUpdate`, user accounts only |

```go
client := fluxer.New(token, fluxer.WithCache(fluxer.DefaultCache|fluxer.CacheUsers))

client.On(fluxer.Events.UserUpdate, func(u *fluxer.UserUpdate) {
	log.Println(u.Old.DisplayName(), "is now called", u.New.DisplayName())
})
```

`UserUpdate` compares with what the bot last saw of that person: in messages, reactions, member lists and direct messages. This means:

- The bot cannot compare someone it has never seen. `guild.FetchMembers(ctx)` gets to know everyone at once.
- Someone who shares no server with the bot and only writes to it is noticed **with their next message**. Fluxer does not report such changes on its own. To check right away: `client.Users.Fetch(ctx, id)`.
- Register the handler **before** `Login`, otherwise fluxergo remembers nothing at first.

## Requesting data

Fluxer sends some things only when asked:

```go
client.On(fluxer.Events.GuildCountsUpdate, func(c *fluxer.GuildCounts) {
	log.Println(c.Counts[0].MemberCount, "members,", c.Counts[0].OnlineCount, "online")
})
client.RequestGuildCounts(ctx, guildID)
```

| Request | Answer |
| ------- | ------ |
| `RequestGuildCounts` | `GuildCountsUpdate` |
| `RequestChannelMemberCounts` | `ChannelMemberCountsUpdate` |
| `RequestMembers` | `GuildMembersChunk` |
| `Subscribe` | continuous: sorted member list, listeners of a stage, members of a thread |

## Background errors

```go
client.On(fluxer.Events.Error, func(err error) { log.Print(err) })
```

If a handler crashes (`panic`), this is logged and the bot keeps running.

## Reading everything

```go
client.On(fluxer.Events.Raw, func(e *fluxer.RawEvent) {
	log.Println(e.Type, string(e.Data))
})
```

Handy for exploring, but expensive: every event is copied. All events are listed in the [event reference](Event-Reference).

---

Next: [Messages](Messages)
