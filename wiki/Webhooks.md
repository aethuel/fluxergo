With a webhook you can write to a channel **without any bot**. Ideal for scripts, build servers or notifications. Copy the address from the webhook settings in Fluxer.

```go
hook, err := fluxer.NewWebhookClient(fluxer.WebhookData{URL: "https://…/webhooks/ID/TOKEN"})
if err != nil {
	log.Fatal(err)
}
hook.Send(ctx, "Build finished!")
```

Instead of the address you can also use the ID and token:

```go
fluxer.NewWebhookClient(fluxer.WebhookData{ID: "123", Token: "abc"})

// self-hosted: the server address is missing here, so add it
fluxer.NewWebhookClient(fluxer.WebhookData{ID: "123", Token: "abc"}, fluxer.WithInstance("https://chat.example.org"))
```

| Given | Used |
| ----- | ---- |
| only `URL` | the URL, including its server |
| `ID` and `Token` | ID and token |
| all three | **ID and token**, the URL is ignored |

> **The token is a password.** Anyone who knows the address can write to the channel. That is why fluxergo never puts it in an error message.

## More than text

```go
m, err := hook.SendMessage(ctx, fluxer.WebhookMessage{
	Content:  "New version",
	Username: "Build server", // shown instead of the webhook's name
	Embeds:   []fluxer.Embed{{Title: "1.2.0", Description: "Everything is new"}},
})
if err != nil {
	log.Fatal(err)
}
hook.EditMessage(ctx, m.ID, fluxer.WebhookMessage{Content: "The new version is online"})
hook.DeleteMessage(ctx, m.ID)
```

| Action | Call |
| ------ | ---- |
| Attach a file | `WebhookMessage.Files`, see [Messages](Messages) |
| Write to a thread | `hook.InThread(threadID).Send(ctx, "…")` |
| Create a forum post | `WebhookMessage{ThreadName: "Title", Content: "…"}` |
| Fetch a message | `hook.FetchMessage(ctx, id)` |
| View, rename, delete the webhook | `hook.Fetch(ctx)`, `hook.Edit(ctx, fluxer.WebhookEdit{…})`, `hook.Delete(ctx)` |
| Slack, GitHub, Instatus format | `hook.REST.ExecuteSlackWebhook(…)` etc. |

Fluxer allows about 60 messages per minute for each webhook. fluxergo waits on its own if there are too many.
