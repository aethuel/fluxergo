With a **collector**, your bot waits for messages or reactions: for the answer to a question, or for everybody who clicks 👍 within a minute.

## Asking a question

`AwaitMessages` waits for messages in a channel and returns them. This asks for a name and waits 30 seconds for the answer:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content != "!name" {
		return
	}
	message.Reply(ctx, "What's your name?")

	answers, err := message.Channel().AwaitMessages(ctx, fluxer.AwaitMessagesOptions{
		Filter: func(answer *fluxer.Message) bool { return answer.Author.ID == message.Author.ID },
		Max:    1,
		Time:   30 * time.Second,
	})
	if err != nil || len(answers) == 0 {
		message.Reply(ctx, "Too slow!")
		return
	}
	answers.First().Reply(ctx, "Hello "+answers.First().Content)
})
```

`Filter` decides which messages count, here only those of the person who has asked. `Max` ends the waiting after so many messages, and `Time` ends it in any case.

While this handler waits, the bot keeps reacting to everything else.

> [!WARNING]
> **Always set `Time`.** Without it, the bot waits until `ctx` ends, even if nobody ever answers.

## Asking with reactions

`AwaitReactions` does the same with reactions to a message:

```go
question, err := channel.Send(ctx, "Delete everything?")
if err != nil {
	return
}
question.React(ctx, "✅")
question.React(ctx, "❌")

reactions, err := question.AwaitReactions(ctx, fluxer.AwaitReactionsOptions{
	Filter: func(reaction *fluxer.MessageReaction, user *fluxer.User) bool {
		return user.ID == userID && (reaction.Emoji.Name == "✅" || reaction.Emoji.Name == "❌")
	},
	Max:  1,
	Time: time.Minute,
})
if err == nil && len(reactions) > 0 && reactions.First().Emoji.Name == "✅" {
	channel.Send(ctx, "Okay, here we go.")
}
```

## Reacting while collecting

If you want to do something for each one, and not only at the end, create the collector yourself. `OnCollect` is called every time, `OnEnd` once at the end:

```go
question, err := channel.Send(ctx, "Pizza? React with 👍")
if err != nil {
	return
}
collector := question.CreateReactionCollector(fluxer.ReactionCollectorOptions{
	Filter: func(reaction *fluxer.MessageReaction, user *fluxer.User) bool {
		return reaction.Emoji.Name == "👍" && !user.Bot
	},
	Time: time.Minute,
	Max:  10,
})
collector.OnCollect(func(reaction *fluxer.MessageReaction, user *fluxer.User) {
	log.Println(user.DisplayName(), "wants pizza")
})
collector.OnEnd(func(collected fluxer.Collection[*fluxer.MessageReaction], reason string) {
	channel.Send(ctx, fmt.Sprint(len(collector.Users()), " want pizza"))
})
```

For messages it is `CreateMessageCollector`. If a loop suits you better, that works, too:

```go
collector := channel.CreateMessageCollector(fluxer.MessageCollectorOptions{Time: time.Minute})
for message := range collector.All() {
	log.Println(message.Content)
}
```

> [!NOTE]
> As in discord.js, collectors also take what **the bot itself** writes and clicks. `!message.Author.Bot` or `!user.Bot` in the `Filter` leaves out all bots.

## Options

You can leave out all of them:

| Option | Meaning |
| ------ | ------- |
| `Filter` | only what this function allows |
| `Time` | ends after this time |
| `Idle` | ends when nothing new comes for so long |
| `Max` | ends after so many |
| `MaxUsers`, `MaxEmojis` | reactions: ends after so many people or different emojis |
| `MaxProcessed` | messages: like `Max`, but also counts those that `Filter` rejects |
| `Dispose` | forgets reactions that are taken back and messages that are deleted. `OnDispose` tells you |
| `Errors` | only for `Await…`: with these reasons it returns an error, for example `[]string{"time"}` |

## Ending or extending a collector

```go
collector := channel.CreateMessageCollector(fluxer.MessageCollectorOptions{Idle: time.Minute})

collector.ResetTimer()     // Time and Idle begin again
collector.Stop("finished") // ends it now, with a reason of your own
log.Println(collector.Ended(), collector.EndReason())
```

`EndReason` is `"time"`, `"idle"`, `"limit"`, or what you have passed to `Stop`. `collector.Next(ctx)` waits for the next one and `collector.Wait(ctx)` for the end.

A collector only sees what is new. Who has reacted **so far** is in `message.Reactions`, see [Reactions](Reactions).

---

Next: [Embeds](Embeds)
