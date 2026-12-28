Permissions decide who may do what. They come from the roles of a member, and every channel can make exceptions.

## Checking what somebody may do

`Permissions()` is what a member may do on the whole server:

```go
if message.Member.Permissions().Has(fluxer.PermissionFlagsBits.BanMembers) {
	message.Reply(ctx, "You may ban.")
}
```

In a certain channel, there can be exceptions. `PermissionsIn` takes them into account:

```go
if message.Member.PermissionsIn(channel).Has(fluxer.PermissionFlagsBits.SendMessages) {
	message.Reply(ctx, "You may write there.")
}
```

> [!IMPORTANT]
> In direct messages, `message.Member` is `nil`. Check that first.

Administrators may do everything, so `Has` is always true for them.

Combine several permissions with `|`. `Missing` tells you which ones are not there:

```go
needed := fluxer.PermissionFlagsBits.ManageMessages | fluxer.PermissionFlagsBits.ManageThreads

if missing := message.Member.Permissions().Missing(needed); missing != 0 {
	message.Reply(ctx, "You are missing: "+strings.Join(missing.Names(), ", "))
}
```

## Checking what the bot may do

The bot itself is `guild.Members.Me()`. For the common questions, there are shortcuts that answer at once:

```go
if !channel.Sendable() {
	log.Println("I may not write here")
}
if member.Bannable() {
	member.Ban(ctx)
}
```

| About | Questions |
| ----- | --------- |
| A message | `Editable`, `Deletable`, `BulkDeletable`, `Pinnable`, `Crosspostable` |
| A member | `Kickable`, `Bannable`, `Moderatable`, `Manageable` (is the bot above them?) |
| A channel or thread | `Viewable`, `Sendable`, `Manageable`, `Editable`, `Deletable` |
| A thread | `Joinable`, `Joined`, `Unarchivable` |
| A voice channel | `Joinable`, `Speakable`, `Full` |
| A role, emoji or sticker | `role.Editable`, `emoji.Deletable`, `sticker.Deletable` |

The answer is also no if the bot does not know enough, for example because it does not keep any roles in memory.

## Who is above whom?

The order of the roles counts, too. Nobody can kick or change somebody whose highest role is above their own. That also applies to the bot:

```go
if !message.Member.IsAbove(member) {
	message.Reply(ctx, "They are above you.")
}
```

## Permissions of a role

```go
role.SetPermissions(ctx, fluxer.PermissionFlagsBits.ViewChannel|fluxer.PermissionFlagsBits.SendMessages)

// add one to those it already has
role.SetPermissions(ctx, role.Permissions|fluxer.PermissionFlagsBits.AttachFiles)

// take one away
role.SetPermissions(ctx, role.Permissions&^fluxer.PermissionFlagsBits.AttachFiles)
```

A bot can only give permissions that it has itself.

## Permissions in a channel

An exception allows or forbids something for a role or a person in one channel. A channel that only one role can see:

```go
channel.PermissionOverwrites.Set(ctx, []fluxer.OverwriteData{
	{ID: guild.ID, Deny: fluxer.PermissionFlagsBits.ViewChannel}, // @everyone
	{ID: role.ID, Allow: fluxer.PermissionFlagsBits.ViewChannel},
})
```

`@everyone` has the same ID as the server.

`Set` replaces all exceptions of the channel. There are also functions for a single role or person:

```go
channel.PermissionOverwrites.Create(ctx, role, fluxer.PermissionOverwriteOptions{
	Allow: fluxer.PermissionFlagsBits.SendMessages,
})
channel.PermissionOverwrites.Edit(ctx, role, fluxer.PermissionOverwriteOptions{
	Deny: fluxer.PermissionFlagsBits.AttachFiles,
})
channel.PermissionOverwrites.Delete(ctx, role)
```

`Create` replaces everything that was there for this role, `Edit` only changes what you name.

### Like the category

A channel can take over the exceptions of its category:

```go
if !channel.PermissionsLocked() {
	channel.LockPermissions(ctx)
}
```

## When a permission is missing

Then you get an error with the code `MISSING_PERMISSIONS`:

```go
_, err := channel.Send(ctx, "Hello")
if fluxer.IsForbidden(err) {
	log.Println("I am not allowed to write there")
}
```

**In Fluxer's documentation:** [all permissions and what they allow](https://docs.fluxer.com/http-api/permissions/).

---

Next: [Audit log](Audit-Log)
