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

**→ [Read the wiki](wiki/Home.md)**, new here? [Your first bot](wiki/Getting-Started.md)

## What fluxergo can do

- **Bots:** messages, embeds, files, reactions, threads, forums, polls, roles, moderation, audit log
- **[Voice and video](wiki/Voice-and-Video.md):** play, listen, record, even in encrypted channels
- **[Webhooks](wiki/Webhooks.md)** without any bot
- **[The full API](wiki/REST-API.md):** each of the 475 operations as a typed method, plus the [admin API](wiki/REST-API.md#admin-api) as a separate module
- **Automatic:** reconnecting, rate limits, sharding
- **Everywhere:** official and self-hosted instances, several bots in one program

## Wiki

| Learn | Look up |
| ----- | ------- |
| [1. Getting started](wiki/Getting-Started.md) | [Webhooks](wiki/Webhooks.md) |
| [2. Events](wiki/Events.md) | [The full API](wiki/REST-API.md) |
| [3. Messages](wiki/Messages.md) | [Running a bot](wiki/Running-a-Bot.md) |
| [4. Channels, threads, forums](wiki/Channels.md) | [Event reference](wiki/Event-Reference.md) |
| [5. Servers, members, roles](wiki/Servers.md) | [Example bot](examples/pingpong/main.go) |
| [6. Polls](wiki/Polls.md) | |
| [7. Voice and video](wiki/Voice-and-Video.md) | |

## Status

Early version: names may still change. Requires Go 1.27, tested against Fluxer 2026.1218. In code the package is called `fluxer`.

Unofficial project, not made by the creators of Fluxer.

## License

Copyright (c) 2026 Aethuel. [MIT](LICENSE), except for the `admin` module, which is [AGPL-3.0-or-later](admin/LICENSE), see its [notice](admin/NOTICE). You only get it if you install it yourself.
