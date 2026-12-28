Most names are the same, so you can often guess them. In Go they begin with a capital letter, functions get `ctx`, and errors are returned instead of thrown.

fluxergo follows **version 15** of discord.js, which is not finished yet. If you know version 14, see [below](#if-you-know-version-14).

```js
// discord.js
const client = new Client({
	intents: [GatewayIntentBits.Guilds, GatewayIntentBits.GuildMessages],
});
client.once(Events.ClientReady, (client) => console.log(client.user.tag));
client.on(Events.MessageCreate, async (message) => {
	if (message.content === '!roles') {
		const names = message.member.roles.cache.map((role) => role.name);
		await message.reply(names.join(', '));
	}
});
client.login(token);
```

```go
// fluxergo
client := fluxer.NewClient(fluxer.ClientOptions{
	Intents: fluxer.GatewayIntentBits.Guilds | fluxer.GatewayIntentBits.GuildMessages,
})
client.Once(fluxer.Events.ClientReady, func(client *fluxer.Client) { log.Println(client.User().Tag()) })
client.On(fluxer.Events.MessageCreate, func(message *fluxer.Message) {
	if message.Content == "!roles" {
		names := message.Member.Roles.Cache.Map(func(role *fluxer.Role) string { return role.Name })
		message.Reply(ctx, strings.Join(names, ", "))
	}
})
client.Login(ctx, token)
```

## How to translate

| discord.js | fluxergo |
| ---------- | -------- |
| `client.guilds.cache.get(id)` | `client.Guilds.Cache.Get(id)`, `nil` instead of `undefined` |
| `await guild.members.fetch(id)` | `guild.Members.Fetch(ctx, id)` |
| `await guild.members.fetch()` | `guild.Members.FetchAll(ctx)` |
| `message.guild`, `message.channel`, `member.voice` | functions: `message.Guild()`, `message.Channel()`, `member.Voice()` |
| `{ name: 'x' }` when creating | `fluxer.GuildChannelCreateOptions{Name: "x"}` |
| `{ name: 'x' }` when editing | `fluxer.GuildChannelEditOptions{Name: new("x")}`. What is not set stays, `new("")` removes |
| `member.kick('Spam')` | `member.Kick(ctx, "Spam")` |
| `ChannelType.GuildText`, `Colors.Red` | `fluxer.ChannelType.GuildText`, `fluxer.Colors.Red` |
| `[PermissionFlagsBits.A, PermissionFlagsBits.B]` | `fluxer.PermissionFlagsBits.A \| fluxer.PermissionFlagsBits.B` |
| `new EmbedBuilder().setTitle('x')` | `fluxer.NewEmbedBuilder().SetTitle("x")` |
| `collector.on('collect', …)` | `collector.OnCollect(…)` |
| `joinVoiceChannel({ …, selfDeaf: false })` | `voice.JoinVoiceChannelOptions{…, SelfDeaf: new(false)}`. Without it the bot is deaf, too |
| `client.channels.createMessage(id, 'x')` | `client.Channels.CreateMessage(ctx, id, "x")` |
| `client.ws.on(WebSocketShardEvents.Closed, …)` | `client.WS.On(fluxer.WebSocketShardEvents.Closed, …)` |
| `embed.clearTitle()` | `embed.SetTitle("")` |
| `client.off(event, fn)` | `client.Off(event, fn)`. Or `off := client.On(event, fn)`, then `off()` |
| `try { … } catch (error) { … }` | `if err != nil { … }` |
| `@discordjs/voice` | the module `voice`, with the same names, see [Voice connections](Voice-and-Video) |
| `ShardingManager`, `@discordjs/proxy`, `@discordjs/brokers`, `create-discord-bot` | all there, see [Large bots](Large-Bots) and [Getting started](Getting-Started) |

## What behaves differently

| | discord.js | fluxergo |
| --- | --- | --- |
| Objects you keep | change by themselves | are snapshots. The current state is in the cache, see [Events](Events#what-you-get-is-a-snapshot) |
| Handlers | overlap whenever one waits, but only one runs at any moment | overlap as well, and can really run at the same time. Protect shared variables with a `sync.Mutex`, see [Running a bot](Running-a-Bot#several-things-at-the-same-time) |
| Events about something unknown, such as old messages | only come with `partials` | always come. `old` is `nil` or `Partial()` is true, see [Events](Events#things-the-bot-does-not-know) |
| No `intents` | not possible | everything comes |
| Direct messages | need `Partials.Channel` | always come |
| `login` | returns at once | waits until the bot ends |
| Joining a voice channel | `entersState(connection, 'ready', …)` | `JoinVoiceChannel` waits by itself |
| `inlineVolume` | has to be turned on | `resource.Volume` always works |
| Recordings | without the pauses | with them |

## If you know version 14

| Version 14 | Version 15 and fluxergo |
| ---------- | ----------------------- |
| `client.on('shardReady')`, `'shardResume'`, `'shardDisconnect'`, `'shardError'`, `'raw'` | `client.WS.On(fluxer.WebSocketShardEvents.Ready)`, `Resumed`, `Closed`, `SocketError`, `Dispatch` |
| `client.ws.ping` | `client.Ping()` |
| `shards`, `shardCount` | `WS: fluxer.WebSocketOptions{ShardIDs, ShardCount}` |
| `{ reply: … }`, `{ forward: … }` | `MessageReference`, or simply `message.Reply` and `message.Forward` |
| `EmbedBuilder.from(embed)` | `fluxer.NewEmbedBuilder(embed)` |
| `file.setName()`, `file.setFile()` | `file.SetFilename()`, `file.SetFileData()` |
| `client.emojis.cache.get(id)` | `fluxer.ResolveGuildEmoji(client, id)` |
| `user.fetchFlags()` | `user.Fetch(ctx)`, then `Flags` |
| `guild.roles.fetch(id)` is `null` if there is none | an error, `fluxer.IsNotFound(err)` |
| `channel.bulkDelete()` returns messages | the IDs of the deleted ones |

## What Fluxer does not have

Slash commands, buttons, menus, modals, components, scheduled events, integrations, auto moderation, server templates, welcome screens, subscriptions and entitlements. fluxergo adds them when Fluxer does.

## What Fluxer has in addition

Self-hosted instances, an [admin API](Admin-API), video for bots, roles people take themselves, bans that end on their own, statistics, and [user accounts](User-Accounts) in your own app.

---

Next: [Embeds](Embeds)
