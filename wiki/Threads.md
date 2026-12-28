A thread is a small channel inside another one, for a topic that should not get in the way of everything else. A post in a forum is a thread, too. Both are a `*fluxer.Channel`, so everything from the page about [messages](Messages) works in them.

## Creating a thread

On a message:

```go
thread, err := message.StartThread(ctx, fluxer.StartThreadOptions{
	Name:                "Food talk",
	AutoArchiveDuration: fluxer.ThreadAutoArchiveDuration.OneHour,
	Reason:              "Needed a separate thread for food",
})
if err != nil {
	return
}
thread.Send(ctx, "Let's go!")
```

Or without a message, in the channel:

```go
thread, err := channel.Threads.Create(ctx, fluxer.GuildTextThreadCreateOptions{Name: "Food talk"})
```

A private thread is only visible to those who are in it, and to moderators:

```go
private, err := channel.Threads.Create(ctx, fluxer.GuildTextThreadCreateOptions{
	Name: "Internal",
	Type: fluxer.ChannelType.PrivateThread,
})
if err != nil {
	return
}
private.Members.Add(ctx, userID)
```

## Joining and leaving

```go
if thread.Joinable() {
	thread.Join(ctx)
}
thread.Leave(ctx)
```

The bot can join every new thread by itself:

```go
client.On(fluxer.Events.ThreadCreate, func(thread *fluxer.Channel, newlyCreated bool) {
	if newlyCreated {
		thread.Join(ctx)
	}
})
```

## Closing, opening and locking

A thread closes by itself when nobody writes for a while. Without a setting, that is after three days. `ThreadAutoArchiveDuration` has `OneHour`, `OneDay`, `ThreeDays` and `OneWeek`.

You can also do it yourself. In the API this is called archiving:

```go
thread.SetArchived(ctx, true)  // closed
thread.SetArchived(ctx, false) // open again
```

Anybody who writes in a closed thread opens it again. If only moderators should be able to do that, lock it as well:

```go
thread.SetLocked(ctx, true)
```

And this deletes it with all messages:

```go
thread.Delete(ctx)
```

## Finding threads

All open ones of a channel or of the whole server:

```go
active, err := channel.Threads.FetchActive(ctx) // or guild.Channels.FetchActiveThreads(ctx)
if err != nil {
	return
}
for _, thread := range active.Threads {
	log.Println(thread.Name)
}
```

The closed ones in a loop:

```go
for thread, err := range channel.Threads.AllArchived(ctx) {
	if err != nil {
		log.Print(err)
		break
	}
	log.Println(thread.Name)
}
```

Which message was it started on? In a forum, that is the first message of the post:

```go
starter, err := thread.FetchStarterMessage(ctx)
```

## Forums

A forum only has posts. When you create one, you can give it tags:

```go
forum, err := guild.Channels.Create(ctx, fluxer.GuildChannelCreateOptions{
	Type:          fluxer.ChannelType.GuildForum,
	Name:          "help",
	AvailableTags: []fluxer.ForumTag{{Name: "question"}, {Name: "solved"}},
})
```

### Creating a post

A post needs a first message:

```go
post, err := forum.Threads.Create(ctx, fluxer.GuildForumThreadCreateOptions{
	Name:        "How do I start?",
	Message:     &fluxer.MessageOptions{Content: "I'm stuck."},
	AppliedTags: []fluxer.Snowflake{forum.AvailableTags[0].ID},
})
```

### Changing a post

Everything you can do with a thread works here as well. In addition, posts have tags and can be pinned to the top. This marks a question as solved:

```go
var solved fluxer.Snowflake
for _, tag := range forum.AvailableTags {
	if tag.Name == "solved" {
		solved = tag.ID
	}
}

post.SetAppliedTags(ctx, []fluxer.Snowflake{solved})
post.SetArchived(ctx, true)
```

```go
post.Pin(ctx)
post.Unpin(ctx)
```

### Finding a post

`Search` looks at the names, also of closed posts:

```go
for post, err := range forum.Threads.Search(ctx, fluxer.SearchThreadsOptions{Name: "start"}) {
	if err != nil {
		break
	}
	log.Println(post.Name)
}
```

### Changing the tags of the forum

```go
forum.CreateTag(ctx, fluxer.ForumTag{Name: "bug"})
forum.DeleteTag(ctx, forum.AvailableTags[0].ID)
```

`EditTag` changes one, and `SetAvailableTags` replaces all of them.

## Events

`ThreadCreate`, `ThreadUpdate`, `ThreadDelete`, `ThreadMembersUpdate`, `ThreadMemberUpdate` (the bot itself) and `ThreadListSync` (the bot can suddenly see more threads).

```go
client.On(fluxer.Events.ThreadUpdate, func(old, now *fluxer.Channel) {
	if old != nil && !old.Archived() && now.Archived() {
		log.Println(now.Name, "was closed")
	}
})
```

**In Fluxer's documentation:** [threads](https://docs.fluxer.com/http-api/threads/) and [forums](https://docs.fluxer.com/http-api/forums/).

---

Next: [Members and roles](Members-and-Roles)
