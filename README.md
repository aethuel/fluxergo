# fluxergo

Go library for [Fluxer](https://fluxer.app) bots. It works much like discord.js: create a client, listen to events, log in.

```go
client := fluxer.New(os.Getenv("FLUXER_BOT_TOKEN"))

client.On(fluxer.Events.MessageCreate, func(m *fluxer.Message) {
	if m.Content == "!ping" {
		m.Reply(ctx, "Pong!")
	}
})

client.Login(ctx)
```

```sh
go get github.com/aethuel/fluxergo
```

**→ [Read the wiki](https://github.com/aethuel/fluxergo/wiki)**, new here? [Your first bot](https://github.com/aethuel/fluxergo/wiki/Getting-Started)

## What fluxergo can do

- **Bots:** messages, embeds, files, reactions, threads, forums, polls, roles, moderation, audit log
- **[Voice and video](https://github.com/aethuel/fluxergo/wiki/Voice-and-Video):** play, listen, record, even in encrypted channels
- **[Webhooks](https://github.com/aethuel/fluxergo/wiki/Webhooks)** without any bot
- **[The full API](https://github.com/aethuel/fluxergo/wiki/REST-API):** each of the 475 operations as a typed method, plus the [admin API](https://github.com/aethuel/fluxergo/wiki/REST-API#admin-api) as a separate module
- **Automatic:** reconnecting, rate limits, sharding
- **Everywhere:** official and self-hosted instances, several bots in one program

## Wiki

| Learn | Look up |
| ----- | ------- |
| [1. Getting started](https://github.com/aethuel/fluxergo/wiki/Getting-Started) | [Webhooks](https://github.com/aethuel/fluxergo/wiki/Webhooks) |
| [2. Events](https://github.com/aethuel/fluxergo/wiki/Events) | [The full API](https://github.com/aethuel/fluxergo/wiki/REST-API) |
| [3. Messages](https://github.com/aethuel/fluxergo/wiki/Messages) | [Running a bot](https://github.com/aethuel/fluxergo/wiki/Running-a-Bot) |
| [4. Channels, threads, forums](https://github.com/aethuel/fluxergo/wiki/Channels) | [Event reference](https://github.com/aethuel/fluxergo/wiki/Event-Reference) |
| [5. Servers, members, roles](https://github.com/aethuel/fluxergo/wiki/Servers) | [Example bot](examples/pingpong/main.go) |
| [6. Polls](https://github.com/aethuel/fluxergo/wiki/Polls) | |
| [7. Voice and video](https://github.com/aethuel/fluxergo/wiki/Voice-and-Video) | |

## Status

Early version: names may still change. Requires Go 1.27, tested against Fluxer 2026.1218. In code the package is called `fluxer`.

Unofficial project, not made by the creators of Fluxer.

## License

Copyright (c) 2026 Aethuel. [MIT](LICENSE), except for the `admin` module, which is [AGPL-3.0-or-later](admin/LICENSE), see its [notice](admin/NOTICE). You only get it if you install it yourself.
