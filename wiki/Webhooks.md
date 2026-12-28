With a webhook you can write to a channel **without any bot**. That is ideal for scripts, build servers and notifications.

## Creating one

In Fluxer, open the settings of a channel, create a webhook there and copy its address.

> [!CAUTION]
> **The address is a password.** Anyone who knows it can write to the channel. That is why fluxergo never puts it in an error message.

A bot can create one, too. For that, it needs the permission `ManageWebhooks`:

```go
webhook, err := channel.CreateWebhook(ctx, fluxer.ChannelWebhookCreateOptions{
	Name:   "News",
	Avatar: "news.png",
})
if err != nil {
	return
}
webhook.Send(ctx, "Hello from the webhook!")
```

## Using one

With the address you get a `WebhookClient`. It needs no login:

```go
webhook, err := fluxer.NewWebhookClient(fluxer.WebhookClientData{URL: "https://…/webhooks/ID/TOKEN"})
if err != nil {
	log.Fatal(err)
}
webhook.Send(ctx, "Build finished!")
```

If you have stored ID and token separately, that works as well. For a self-hosted instance, add its address:

```go
webhook, err := fluxer.NewWebhookClient(
	fluxer.WebhookClientData{ID: "123", Token: "abc"},
	fluxer.WebhookClientOptions{Instance: "https://chat.example.org"},
)
```

## Sending messages

A webhook can use another name and picture for every message:

```go
embed := fluxer.NewEmbedBuilder().SetTitle("1.2.0").SetDescription("Everything is new")

webhook.Send(ctx, fluxer.WebhookMessageCreateOptions{
	Content:   "New version",
	Username:  "Build server",
	AvatarURL: "https://example.com/build.png",
	Embeds:    []*fluxer.EmbedBuilder{embed},
})
```

[Files](Files) go into `Files`, just like with a bot.

To write to a thread, name it. In a forum, `ThreadName` creates a new post:

```go
webhook.Send(ctx, fluxer.WebhookMessageCreateOptions{Content: "Hello", ThreadID: thread.ID})
webhook.Send(ctx, fluxer.WebhookMessageCreateOptions{Content: "What is new", ThreadName: "Version 1.2.0"})
```

## Changing and deleting messages

`Send` returns the message. The webhook can change it later, or fetch it by its ID:

```go
message, err := webhook.Send(ctx, "Build is running …")
if err != nil {
	return
}
webhook.EditMessage(ctx, message, "Build finished!")

old, err := webhook.FetchMessage(ctx, messageID)
if err == nil {
	webhook.DeleteMessage(ctx, old)
}
```

If the message is in a thread, name it at the end: `webhook.FetchMessage(ctx, messageID, threadID)`. When editing, it is the field `ThreadID`.

> [!NOTE]
> The files of a webhook message cannot be changed afterwards.

## Changing the webhook

```go
webhook.Edit(ctx, fluxer.WebhookEditOptions{Name: new("Build server")})
webhook.Delete(ctx)
```

A bot finds all webhooks of a channel or server like this:

```go
webhooks, err := channel.FetchWebhooks(ctx) // or guild.FetchWebhooks(ctx)
if err != nil {
	return
}
for _, webhook := range webhooks {
	log.Println(webhook.Name)
}
```

## Who gets notified

A mention like `<@123>` in a webhook message notifies that person. Roles and `@everyone` have to be allowed. If the text comes from somebody else, turn off all mentions, also when you edit the message:

```go
webhook.Send(ctx, fluxer.WebhookMessageCreateOptions{
	Content:         "Written by <@123>",
	AllowedMentions: &fluxer.MessageMentionOptions{},
})
```

## How many messages?

Fluxer allows about 60 messages per minute for each webhook. If there are more, fluxergo waits by itself.

**In Fluxer's documentation:** [webhooks](https://docs.fluxer.com/http-api/webhooks/).

---

Next: [Servers](Servers)
