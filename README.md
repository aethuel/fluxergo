# fluxergo

Go library for everything you can do with [Fluxer](https://fluxer.com): bots, your own apps, websites and tools for your instance. It works like discord.js 15: create a client, listen to events, log in. The names are the same, too.

```go
client := fluxer.NewClient()

client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content == "!ping" {
		message.Reply(ctx, "Pong!")
	}
})

client.Login(ctx, os.Getenv("FLUXER_TOKEN"))
```

It also plays music, shows videos, signs people in to your website and speaks every part of the Fluxer API.

## Installation

For everything you need [Go](https://go.dev/dl/) 1.27 or newer. Start with a small bot that already works:

```sh
go run github.com/aethuel/fluxergo/cmd/create-fluxer-bot@latest my-bot
```

Or add it to your project: `go get github.com/aethuel/fluxergo`

**→ [Read the wiki](https://github.com/aethuel/fluxergo/wiki)**. New here? [Your first bot](https://github.com/aethuel/fluxergo/wiki/Getting-Started). You know discord.js? [What is different](https://github.com/aethuel/fluxergo/wiki/Coming-from-discordjs)

## What fluxergo can do

- **Bots:** messages, embeds, files, reactions, collectors, threads, forums, polls, roles, moderation, audit log, soundboard, what something was before a change
- **[Voice and video](https://github.com/aethuel/fluxergo/wiki/Voice-and-Video):** play music in any format, pause, volume, listen, record, show films, even in encrypted channels. It uses LiveKit, like Fluxer today. Fluxer's new voice server does not let bots in yet
- **[Webhooks](https://github.com/aethuel/fluxergo/wiki/Webhooks)** without any bot
- **[The full API](https://github.com/aethuel/fluxergo/wiki/REST-API):** each of the 491 operations as a typed method
- **[Large bots](https://github.com/aethuel/fluxergo/wiki/Large-Bots):** several programs, a shared rate limit, restarts without missing anything
- **[User accounts](https://github.com/aethuel/fluxergo/wiki/User-Accounts):** write your own app, with friends, direct messages and [calls](https://github.com/aethuel/fluxergo/wiki/Calls), also directly between two people
- **[Sign in with Fluxer](https://github.com/aethuel/fluxergo/wiki/Sign-in-with-Fluxer)** for your website, also without a bot
- **[Admin API](https://github.com/aethuel/fluxergo/wiki/Admin-API)** for your own instance, as a separate module
- **Automatic:** reconnecting, rate limits, sharding, compression
- **Everywhere:** official and self-hosted instances, several bots in one program

## Guide

The [wiki](https://github.com/aethuel/fluxergo/wiki) explains one topic per page, with examples to copy:

| Topic | Pages |
| ----- | ----- |
| The basics | [Getting started](https://github.com/aethuel/fluxergo/wiki/Getting-Started), [Events](https://github.com/aethuel/fluxergo/wiki/Events), [Messages](https://github.com/aethuel/fluxergo/wiki/Messages), [Collectors](https://github.com/aethuel/fluxergo/wiki/Collectors) |
| Nicer messages | [Embeds](https://github.com/aethuel/fluxergo/wiki/Embeds), [Files](https://github.com/aethuel/fluxergo/wiki/Files), [Reactions](https://github.com/aethuel/fluxergo/wiki/Reactions), [Polls](https://github.com/aethuel/fluxergo/wiki/Polls), [Webhooks](https://github.com/aethuel/fluxergo/wiki/Webhooks) |
| Your server | [Channels](https://github.com/aethuel/fluxergo/wiki/Channels), [Threads and forums](https://github.com/aethuel/fluxergo/wiki/Threads), [Members and roles](https://github.com/aethuel/fluxergo/wiki/Members-and-Roles), [Permissions](https://github.com/aethuel/fluxergo/wiki/Permissions) |
| Voice | [Voice connections](https://github.com/aethuel/fluxergo/wiki/Voice-and-Video), [Audio player](https://github.com/aethuel/fluxergo/wiki/Audio-Player), [Recording](https://github.com/aethuel/fluxergo/wiki/Recording), [Video](https://github.com/aethuel/fluxergo/wiki/Video) |
| Running a bot | [Errors](https://github.com/aethuel/fluxergo/wiki/Errors), [Client options](https://github.com/aethuel/fluxergo/wiki/Client-Options), [Questions and answers](https://github.com/aethuel/fluxergo/wiki/FAQ) |

How Fluxer itself works is described at [docs.fluxer.com](https://docs.fluxer.com/).

## Status

Early version: names may still change. In code the package is called `fluxer`.

| Works with | Version |
| ---------- | ------- |
| Go | 1.27 or newer |
| [Self-hosted Fluxer](https://github.com/fluxerapp/fluxer/releases) | tested on release 2026.1229 |
| [fluxer.com](https://fluxer.com) | tested on 2026.1227 |
| [Fluxer API](https://github.com/fluxerapp/fluxer/releases) | tested on version 2026.1230 |

Newer versions of Fluxer usually work, too. If something breaks, please [open an issue](https://github.com/aethuel/fluxergo/issues).

Unofficial project, not made by the creators of Fluxer.

## License

Copyright (c) 2026 Aethuel. [MIT](LICENSE), except for the `admin` module, which is [AGPL-3.0-or-later](admin/LICENSE), see its [notice](admin/NOTICE). You only get it if you install it yourself.
