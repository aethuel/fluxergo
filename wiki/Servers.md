What people call a server is a **guild** in the API. This page shows how to find and change one, and how the bot's memory works.

## Finding a server

In a handler, you usually have it already:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	guild := message.Guild()
	if guild == nil {
		return // a direct message
	}
	message.Reply(ctx, fmt.Sprintf("%s has %d members.", guild.Name, guild.MemberCount))
})
```

Otherwise look it up by its ID, or go through all servers of the bot:

```go
guild := client.Guilds.Cache.Get(guildID)

for _, guild := range client.Guilds.Cache.Values() {
	log.Println(guild.Name, guild.MemberCount)
}
```

## The cache, and how to fetch

The bot remembers what it has seen. This memory is the **cache**. Almost everything has a manager with the same functions: `client.Guilds`, `client.Channels`, `client.Users`, `guild.Members`, `guild.Roles`, `guild.Channels`, `guild.Emojis` and so on.

`Cache.Get` looks into the memory. That is fast, but returns `nil` if the bot does not know it:

```go
member := guild.Members.Cache.Get(userID)
if member == nil {
	log.Println("not seen yet")
}
```

`Fetch` looks into the memory first and asks the server if it is not there:

```go
member, err := guild.Members.Fetch(ctx, userID)
if fluxer.IsNotFound(err) {
	log.Println("not on this server")
	return
}
```

`fluxer.FetchOptions{Force: true}` as the last argument always asks the server. `FetchAll` gets all of them:

```go
bans, err := guild.Bans.FetchAll(ctx)
```

### Collections

`Cache` and all lists are collections, like in discord.js. They have functions to search, filter and sort:

```go
helpers := guild.Members.Cache.Filter(func(member *fluxer.GuildMember) bool {
	return member.Roles.Cache.Some(func(role *fluxer.Role) bool { return role.Name == "Helper" })
})
log.Println(helpers.Size(), "helpers")

names := helpers.Map(func(member *fluxer.GuildMember) string { return member.DisplayName() })
log.Println(strings.Join(names, ", "))
```

There are also `Find`, `Every`, `First`, `Last`, `Random`, `Sort`, `Partition`, `Reduce` and more. Your editor shows all of them after the dot.

## Changing a server

```go
guild.SetName(ctx, "New name")
guild.SetIcon(ctx, "icon.png") // a file or an address
```

Several things at once go into `Edit`:

```go
guild.Edit(ctx, fluxer.GuildEditOptions{
	Name:   new("New name"),
	Icon:   new("icon.png"),
	Reason: "a fresh look",
})
```

`new(…)` around a value means "set this". What you leave out stays as it is.

## Invites

Create an invite for a channel. Without any options, it is valid for a day:

```go
invite, err := channel.CreateInvite(ctx, fluxer.InviteCreateOptions{
	MaxAge:  new(3600), // seconds, new(0) for forever
	MaxUses: 5,
})
if err != nil {
	return
}
message.Reply(ctx, "Come in: "+invite.URL())
```

Look at an invite somebody has posted, or list all of a server:

```go
invite, err := client.FetchInvite(ctx, "abcdef")
invites, err := guild.Invites.FetchAll(ctx)
```

To add **the bot** to a server, people need another link. You choose which permissions it asks for:

```go
link := client.GenerateInvite(fluxer.InviteGenerationOptions{
	Permissions: fluxer.PermissionFlagsBits.SendMessages | fluxer.PermissionFlagsBits.ManageRoles,
})
```

Servers with the feature `VANITY_URL` have a code of their own:

```go
vanity, err := guild.FetchVanityData(ctx)
if err == nil {
	log.Println(vanity.Code, "was used", vanity.Uses, "times")
}
guild.SetVanityCode(ctx, "party")
```

## Leaving

```go
guild.Leave(ctx)
```

The owner can also give the server away with `guild.SetOwner(ctx, userID)` or delete it with `guild.Delete(ctx)`. User accounts have to give their password there.

**In Fluxer's documentation:** [guilds](https://docs.fluxer.com/http-api/guilds/) and [invites](https://docs.fluxer.com/http-api/invites/).

---

Next: [Channels](Channels)
