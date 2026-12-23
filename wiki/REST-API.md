The convenient methods (`m.Reply`, `ch.Send` …) cover the common cases. **Everything else** is under `client.REST`: each of Fluxer's 475 operations as its own method, fully typed.

```go
import "github.com/aethuel/fluxergo/rest"

webhooks, err := client.REST.ListChannelWebhooks(ctx, channelID)
hooks, err := client.REST.ListGuildWebhooks(ctx, guildID)
stage, err := client.REST.CreateStageInstance(ctx, &rest.StageInstanceCreateRequest{ChannelID: id, Topic: "Topic"})
```

In your editor, just type `client.REST.` and keep going. Above every method you see which route it uses and who may call it ("Auth: Bot, User").

## Filling in requests

| Field | Meaning | How to write it |
| ----- | ------- | --------------- |
| `Name string` | required | `Name: "x"` |
| `Name *string` | optional | `Name: new("x")` |
| `Topic Nullable[string]` | optional, may be empty | `rest.Set("x")` or `rest.Null[string]()` |

Anything you leave out stays unchanged on the server.

For webhooks without a bot there is a separate, more convenient client: [Webhooks](Webhooks).

## Other ways to authenticate

```go
rest.New(instance, rest.Bot(token))
rest.New(instance, rest.Bearer(accessToken)) // OAuth2: on behalf of a user who agreed
rest.New(instance, rest.User(sessionToken))  // user account
rest.New(instance, rest.VoiceNode("key", "secret")) // your own voice server manages itself
```

For a user account with events: `fluxer.New(sessionToken, fluxer.WithUserAccount())`. Whether you may automate a user account depends on the rules of the instance. Check first, otherwise the account may be banned.

## Errors

```go
_, err := client.REST.GetChannel(ctx, channelID)
var e *rest.Error
if errors.As(err, &e) {
	log.Println(e.Status, e.Code, e.Message) // 404 UNKNOWN_CHANNEL …
}
```

Some errors carry further details in `e.Extra`, e.g. `e.Extra["ticket"]` for `IP_AUTHORIZATION_REQUIRED`.

## Admin API

For operators of their own instance, 190 operations. It is a **separate module** with its own license:

```sh
go get github.com/aethuel/fluxergo/admin
```

```go
import "github.com/aethuel/fluxergo/admin"

a := admin.New("https://chat.example.org", rest.Admin(apiKey))
cfg, err := a.GetAdminInstanceConfig(ctx)
```

These routes can change with every Fluxer update.

> **License:** `admin` is under AGPL-3.0-or-later, everything else is MIT. If you share a program that uses `admin`, or let others use it over a network, you generally have to offer them its source code. Bots without `admin` are not affected.

---

Next: [Running a bot](Running-a-Bot)
