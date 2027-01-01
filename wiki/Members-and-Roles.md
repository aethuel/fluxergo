A **user** is an account. A **member** is this account on one server, with nickname and roles. This page shows how to manage members and roles.

## Finding a member

For messages on a server, `message.Member` is already there. Otherwise:

```go
member, err := guild.Members.Fetch(ctx, userID)
if err != nil {
	return
}
log.Println(member.DisplayName(), "is here since", member.JoinedAt)
```

By name:

```go
found, err := guild.Members.Search(ctx, fluxer.GuildSearchMembersOptions{Query: "ma", Limit: 10})
```

### Getting to know everybody

At the start, the bot only knows the members it has seen. This gets all of them:

```go
members, err := guild.Members.FetchAll(ctx)
if err == nil {
	log.Println(len(members), "members")
}
```

> [!NOTE]
> Fluxer allows this only about every 30 seconds for each server. fluxergo then waits by itself. If nothing comes for two minutes, it returns `rest.ErrTimeout`, unless `ctx` has a time limit of its own.

If there are many and you do not want to keep them all in memory, go through them one by one:

```go
for member, err := range guild.Members.All(ctx) {
	if err != nil {
		log.Print(err)
		break
	}
	log.Println(member.DisplayName())
}
```

If you only want to know how many there are, `guild.MemberCount` is enough.

## Kicking, banning, timing out

The last argument is the reason. It appears in the [audit log](Audit-Log):

```go
member.Kick(ctx, "Advertising")
member.Timeout(ctx, 10*time.Minute, "Please calm down")
```

A ban can also delete what the person has written, up to seven days back. With `Duration`, it ends by itself:

```go
member.Ban(ctx, fluxer.BanOptions{
	Reason:               "Spam",
	DeleteMessageSeconds: 3600,
	Duration:             24 * time.Hour,
})
guild.Members.Unban(ctx, userID)
```

You can also ban somebody who is not on the server (any more):

```go
guild.Bans.Create(ctx, userID, fluxer.BanOptions{Reason: "Spam"})
```

> [!WARNING]
> **The bot's role has to be above that of the member.** Otherwise you get the error `MISSING_PERMISSIONS`, even if the bot has the permission.

You can ask before you try:

```go
if !member.Kickable() {
	message.Reply(ctx, "I am not allowed to do that.")
	return
}
```

`Bannable()` and `Moderatable()` (for `Timeout`) do the same for the others.

## A complete command

This puts it together. Somebody writes `!kick @max`, and the bot checks whether they are allowed to:

```go
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if !strings.HasPrefix(message.Content, "!kick ") || message.Member == nil {
		return
	}
	if !message.Member.Permissions().Has(fluxer.PermissionFlagsBits.KickMembers) {
		message.Reply(ctx, "You are not allowed to do that.")
		return
	}
	user := message.Mentions.Users.First()
	if user == nil {
		message.Reply(ctx, "Whom? Mention somebody.")
		return
	}
	member, err := message.Guild().Members.Fetch(ctx, user.ID)
	if err != nil || !member.Kickable() || !message.Member.IsAbove(member) {
		message.Reply(ctx, "That does not work.")
		return
	}
	if err := member.Kick(ctx, "by "+message.Author.Tag()); err != nil {
		log.Print(err)
		return
	}
	message.Reply(ctx, member.DisplayName()+" is gone.")
})
```

## Nickname

```go
member.SetNickname(ctx, "Newbie")
member.SetNickname(ctx, "") // back to the normal name
```

The bot itself is `guild.Members.Me()`. It changes its own nickname on a server like this:

```go
guild.Members.EditMe(ctx, fluxer.GuildMemberEditMeOptions{Nick: new("Helper")})
```

## Giving and taking roles

```go
member.Roles.Add(ctx, roleID)
member.Roles.Remove(ctx, roleID)
member.Roles.Set(ctx, []fluxer.Snowflake{id1, id2}) // replaces all
```

Has somebody a role?

```go
if member.Roles.Cache.Has(roleID) {
	log.Println("yes")
}
log.Println("highest role:", member.Roles.Highest().Name, "colour:", member.DisplayHexColor())
```

A role for everybody who joins:

```go
client.On(fluxer.Events.GuildMemberAdd, func(member *fluxer.GuildMember) {
	if err := member.Roles.Add(ctx, roleID, "welcome"); err != nil {
		log.Print(err)
	}
})
```

## Creating and changing roles

```go
role, err := guild.Roles.Create(ctx, fluxer.RoleCreateOptions{
	Name:        "Helper",
	Color:       fluxer.Colors.Green,
	Permissions: new(fluxer.PermissionFlagsBits.KickMembers | fluxer.PermissionFlagsBits.ManageMessages),
	Hoist:       true, // shown separately in the member list
})
if err != nil {
	return
}
role.SetName(ctx, "Moderator")
role.SetColor(ctx, "#E67E22")
role.SetPosition(ctx, 3)
role.Delete(ctx)
```

How many people have it?

```go
count, err := role.FetchMemberCount(ctx)
```

> [!NOTE]
> Some roles belong to a bot. Then `role.Managed` is true, and `role.Tags.BotID` says which one. Nobody can give such a role to somebody else, take it away or delete it.

### Roles people take themselves

> [!IMPORTANT]
> **Not available everywhere yet.** Fluxer has this built in, but is only turning it on step by step. At the end of 2026 it was still off for most servers. On your own instance, an administrator can [turn it on](https://docs.fluxer.com/admin-api/instance/#self-assignable-roles-configuration-object).

Where it is on, members see an entry called **Roles** at the top of the channel list. On that page they choose roles for themselves, for example a colour or what interests them. You decide which roles are there, in sections:

```go
err := guild.Roles.SetSelfAssignable(ctx,
	fluxer.RoleSection{Title: "Your colour", Roles: []fluxer.Snowflake{id1, id2}, Max: 1},
	fluxer.RoleSection{Title: "What interests you?", Roles: []fluxer.Snowflake{roleID}},
)
if fluxer.IsCode(err, rest.CodeSelfAssignableRolesUnavailable) {
	log.Print("Fluxer has not turned it on for this server yet")
}
```

`Max: 1` means that people can only choose one role of this section. Without any sections, the page is gone again:

```go
guild.Roles.SetSelfAssignable(ctx)
```

An app with a [user account](User-Accounts) can choose roles, too: `role.Take(ctx)` and `role.Drop(ctx)`.

**Where it is off,** let people click on a reaction instead. This works on every server, see [Reactions](Reactions#listening-for-reactions).

## Members in voice channels

`member.Voice()` is where somebody is, and what the bot can do there:

```go
voice := member.Voice()
if voice.ChannelID != "" {
	log.Println("in", voice.Channel().Name)
}
voice.SetMute(ctx, true)          // for everybody
voice.SetChannel(ctx, channelID)  // move
voice.Disconnect(ctx)
```

## Friends of a bot

People can be friends with a bot. The nice thing about it: the bot may write to its friends, even if they have no server in common.

This is off at first. The owner of the bot turns it on in Fluxer, in the settings of the application: **Friendly bot**. From then on, Fluxer accepts every friend request to the bot by itself.

This greets every new friend:

```go
client.On(fluxer.Events.RelationshipUpdate, func(friend *fluxer.Friend) {
	if friend.Type == fluxer.RelationshipType.Friend {
		client.Users.Send(ctx, friend.ID, "Hello, my friend!")
	}
})
```

| Event | When |
| ----- | ---- |
| `RelationshipAdd` | somebody has sent a friend request |
| `RelationshipUpdate` | the request was accepted, now they are friends |
| `RelationshipRemove` | the friendship or the request is gone |

The other direction does not work. Fluxer does not let a bot send friend requests, accept them itself or list its friends. This also means:

- **Remember friends yourself.** After a restart, Fluxer does not tell the bot who they are. Save the IDs, for example in a file or a database.
- **Leave "Require manual friend approval" off.** With it, every request stays open, because Fluxer does not let the bot accept or decline it. If it was on, people have to take back their request and send it again.

**In Fluxer's documentation:** [members](https://docs.fluxer.com/http-api/guild-members/), [bans](https://docs.fluxer.com/http-api/guild-moderation/) and [roles](https://docs.fluxer.com/http-api/permissions/).

---

Next: [Permissions](Permissions)
