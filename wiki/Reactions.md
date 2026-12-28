Your bot can react to messages with emojis and see who else has reacted.

## Reacting to a message

For a normal emoji, pass the emoji itself:

```go
message.React(ctx, "👍")
```

An emoji of a server is named by its name and ID. In Fluxer, write `\` before the emoji in a message, then you see its text to copy:

```go
message.React(ctx, "<:party:123456789012345678>")
message.React(ctx, "party:123456789012345678") // the same, shorter
```

If you only know the name, look it up on the server:

```go
party := guild.Emojis.Cache.Find(func(emoji *fluxer.GuildEmoji) bool {
	return emoji.Name == "party"
})
if party != nil {
	message.React(ctx, party)
}
```

## Several reactions in order

Every call waits until the reaction is there. So they appear in the order in which you write them:

```go
for _, emoji := range []string{"🍎", "🍊", "🍇"} {
	if _, err := message.React(ctx, emoji); err != nil {
		log.Print(err)
		return
	}
}
```

## Who has reacted?

`message.Reactions.Cache` has all reactions with their number:

```go
for _, reaction := range message.Reactions.Cache.Values() {
	log.Println(reaction.Emoji, reaction.Count)
}
```

Fluxer does not send along **who** it was. Fetch it:

```go
thumbs := message.Reactions.Cache.Get("👍")
if thumbs == nil {
	return // nobody
}
users, err := thumbs.Users.Fetch(ctx) // up to 100
if err != nil {
	return
}
for _, user := range users {
	log.Println(user.DisplayName())
}
```

If there may be more than 100, `thumbs.Users.All(ctx)` goes through everybody in a loop.

## Removing reactions

From a single person up to all of them:

```go
if thumbs := message.Reactions.Cache.Get("👍"); thumbs != nil {
	thumbs.Users.Remove(ctx, userID) // the one of this person
	thumbs.Remove(ctx)               // this emoji of everybody
}
message.Reactions.RemoveAll(ctx) // everything
```

For the reactions of others, the bot needs the permission `ManageMessages`.

## Listening for reactions

Here, people get a role when they click on ✅ below a certain message, and lose it when they take it back:

```go
client.On(fluxer.Events.MessageReactionAdd, func(reaction *fluxer.MessageReaction, user *fluxer.User) {
	guild := reaction.Message.Guild()
	if guild == nil || reaction.Message.ID != messageID || reaction.Emoji.Name != "✅" {
		return
	}
	guild.Members.AddRole(ctx, fluxer.AddOrRemoveGuildMemberRoleOptions{User: user.ID, Role: roleID})
})

client.On(fluxer.Events.MessageReactionRemove, func(reaction *fluxer.MessageReaction, user *fluxer.User) {
	guild := reaction.Message.Guild()
	if guild == nil || reaction.Message.ID != messageID || reaction.Emoji.Name != "✅" {
		return
	}
	guild.Members.RemoveRole(ctx, fluxer.AddOrRemoveGuildMemberRoleOptions{User: user.ID, Role: roleID})
})
```

This also works for messages from before the bot has started, because it only needs IDs. If you want to read the text of the message, see [Things the bot does not know](Events#things-the-bot-does-not-know).

To wait for reactions to **one** message for a while, use a [collector](Collectors#asking-with-reactions).

> [!NOTE]
> A message can have up to 30 different emojis.

**In Fluxer's documentation:** [reactions](https://docs.fluxer.com/http-api/messages/#reaction-object).

---

Next: [Formatting and mentions](Formatting)
