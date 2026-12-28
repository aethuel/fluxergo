fluxergo is a Go library for [Fluxer](https://fluxer.app): bots first, but also your own apps and tools for your instance. It works like [discord.js](https://discord.js.org), and the names are the same.

This is all it takes to answer a message:

```go
client := fluxer.NewClient()

client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content == "!ping" {
		message.Reply(ctx, "Pong!")
	}
})

client.Login(ctx, os.Getenv("FLUXER_TOKEN"))
```

**New here?** Start with [Getting started](Getting-Started), then read on page by page. Every page explains one topic with examples you can copy.

**You know discord.js?** Read [Coming from discord.js](Coming-from-discordjs) first. It shows what is the same and what is different.

## What is in this guide

| Topic | Pages |
| ----- | ----- |
| The basics | [Getting started](Getting-Started), [Events](Events), [Messages](Messages), [Collectors](Collectors) |
| Nicer messages | [Embeds](Embeds), [Files](Files), [Reactions](Reactions), [Formatting and mentions](Formatting), [Polls](Polls), [Webhooks](Webhooks) |
| Your server | [Servers](Servers), [Channels](Channels), [Threads and forums](Threads), [Members and roles](Members-and-Roles), [Permissions](Permissions), [Audit log](Audit-Log), [Emojis, stickers and sounds](Emojis-Stickers-Sounds) |
| Voice | [Voice connections](Voice-and-Video), [Audio player](Audio-Player), [Audio resources](Audio-Resources), [Recording](Recording), [Video](Video), [Calls](Calls) |
| Running a bot | [Errors](Errors), [Client options](Client-Options), [Running a bot](Running-a-Bot), [Large bots](Large-Bots), [Questions and answers](FAQ) |
| More than bots | [The full API](REST-API), [Sign in with Fluxer](Sign-in-with-Fluxer), [User accounts](User-Accounts), [Admin API](Admin-API) |
| To look things up | [Event reference](Event-Reference) |

## fluxergo and Fluxer's own documentation

This guide explains how to do things with fluxergo. How Fluxer itself works, with every field and every limit, is described at [docs.fluxer.com](https://docs.fluxer.com/). The pages here link to the right place there.

Which versions of Fluxer it was tested with is listed [in the README](https://github.com/aethuel/fluxergo#status).

Self-hosted instances can choose many limits themselves. Where this guide names a number, it is Fluxer's default.
