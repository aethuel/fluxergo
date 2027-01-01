All settings of a client are optional. `fluxer.NewClient()` works without any of them.

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	Instance: "https://chat.example.org",
	Intents:  fluxer.GatewayIntentBits.Guilds | fluxer.GatewayIntentBits.GuildMessages,
	Presence: fluxer.PresenceData{
		Activities: []fluxer.ActivityOptions{{Name: "waiting for !ping"}},
	},
})
```

## Instance

The address of a self-hosted instance. Without it, the bot connects to the official Fluxer.

## Intents

Intents are groups of events. With them, the bot only gets what it needs, which saves a lot of traffic on large servers. **Without them, everything arrives**, so for a small bot you can ignore them.

A bot that only answers commands on servers needs these two:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	Intents: fluxer.GatewayIntentBits.Guilds | fluxer.GatewayIntentBits.GuildMessages,
})
```

| `fluxer.GatewayIntentBits.` | Events |
| --------------------------- | ------ |
| `Guilds` | servers, channels, threads, roles, stages. Without it the bot knows no servers |
| `GuildMembers` | who joins, leaves or changes |
| `GuildModeration` | bans, audit log |
| `GuildExpressions` | emojis, stickers, sounds |
| `GuildWebhooks`, `GuildInvites`, `GuildVoiceStates`, `GuildPresences` | as they say |
| `GuildMessages`, `GuildMessageReactions`, `GuildMessageTyping`, `GuildMessagePolls` | on servers |
| `DirectMessages`, `DirectMessageReactions`, `DirectMessageTyping`, `DirectMessagePolls` | in direct messages |

Which event belongs to which one is in the [event reference](Event-Reference).

> [!TIP]
> **Does an event never arrive?** Then its intent is usually missing.

Fluxer itself has no intents. fluxergo tells it which events to [leave out](https://docs.fluxer.com/gateway/event-filtering/#ignored-events), so it feels the same as in discord.js. `MessageContent` exists as well, but has no effect: Fluxer always sends the text.

## Status

`Presence` is how the bot appears from the beginning. You can change it at any time:

```go
client.User().SetActivity(ctx, "with fire", fluxer.ActivityOptions{Emoji: "🔥"})
client.User().SetStatus(ctx, fluxer.PresenceUpdateStatus.DoNotDisturb)
```

Fluxer shows the text as it is. There is no "playing" or "listening to" in front of it. This removes it again:

```go
client.User().SetPresence(ctx, fluxer.PresenceData{Activities: []fluxer.ActivityOptions{}})
```

## What the bot remembers

By default, the bot keeps in memory what it has seen: servers, channels, roles, emojis, members and users, and the latest 200 messages of every channel. `MakeCache` sets limits, and `new(0)` turns something off:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	MakeCache: fluxer.CacheLimits{
		MessageManager:     new(50),  // per channel
		GuildMemberManager: new(200), // per server
		PresenceManager:    new(0),
	},
	KeepOverLimit: fluxer.CacheFilters{
		GuildMembers: func(member *fluxer.GuildMember) bool { return member.ID == "123" }, // never forget this one
	},
})
```

These filters may look things up in the cache, for example `member.Guild().OwnerID == member.ID` to keep the owner. They run for every new object above the limit, so they should be quick and not ask the server.

Nothing at all is also possible. Then `Cache.Get` always returns `nil`, and `old` in events, too. `Fetch` still works:

```go
client := fluxer.NewClient(fluxer.ClientOptions{MakeCache: fluxer.CacheNothing})
```

### Forgetting old things

Sweepers remove things from the memory from time to time. This one forgets messages that are older than half an hour, and looks once an hour:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	Sweepers: fluxer.SweeperOptions{
		Messages: fluxer.SweepOptions[*fluxer.Message]{Interval: time.Hour, Lifetime: 30 * time.Minute},
		Users: fluxer.SweepOptions[*fluxer.User]{Interval: time.Hour, Filter: func(user *fluxer.User) bool {
			return user.Bot // removes everything for which it returns true
		}},
	},
})
```

Threads that have been closed for four hours go by themselves. By hand, it works with `client.Sweepers.SweepMessages(filter)` and so on.

## Requests

`REST` changes how requests are sent:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	REST: rest.Options{
		Timeout: 10 * time.Second,
		Retries: 5,
		RejectOnRateLimit: func(info *rest.RateLimitData) bool {
			return info.RetryAfter > time.Minute // an error instead of a long wait
		},
	},
})
```

| Field | Meaning |
| ----- | ------- |
| `HTTP` | your own `*http.Client` |
| `Timeout` | how long the server may stand still, 30 seconds without it. Large files may take longer as long as they move |
| `GlobalRequestsPerSecond` | 50 without it. For instances that allow more, `-1` for any number |
| `API` | send the requests to a proxy of your own, see [Large bots](Large-Bots#one-limit-for-all-programs) |
| `Headers`, `UserAgentAppendix` | sent along with every request |
| `RetryBackoff` | how long to wait before a request is repeated |
| `RejectOnCaptcha` | an error instead of solving a captcha, see below |

### Captchas

Before some actions, an instance can ask for a [captcha](https://docs.fluxer.com/topics/captcha/), for example when an app signs in, opens a group conversation or creates another app. Nobody has to click on pictures: it is a sum the computer has to work out. fluxergo does that by itself and then sends the request again.

It usually takes less than a second and uses at most half of the CPU cores, so your bot keeps running. If a captcha is too much work, fluxergo gives up after a minute at the latest. When `ctx` ends, it stops at once. If you do not want your program to do this work, get the error of the server instead:

```go
client := fluxer.NewClient(fluxer.ClientOptions{
	REST: rest.Options{RejectOnCaptcha: true},
})

_, err := client.Channels.CreateGroup(ctx, "123", "456")
if fluxer.IsCode(err, rest.CodeCaptchaRequired) {
	log.Println("the instance wants a captcha")
}
```

A request with a file from a stream that can only be read once cannot be sent again. It returns this error as well.

### Through a proxy

`HTTP` is used for requests, for the live connection and for the connection to the voice server:

```go
proxy, _ := url.Parse("http://proxy.example.org:3128")

client := fluxer.NewClient(fluxer.ClientOptions{REST: rest.Options{HTTP: &http.Client{
	Transport: &http.Transport{Proxy: http.ProxyURL(proxy)},
}}})
```

If your `Transport` is your own type, for example for logging, it must not wrap `res.Body` when `res.StatusCode` is 101 (`http.StatusSwitchingProtocols`).

> [!NOTE]
> Sound and video themselves go directly to the voice server (WebRTC, usually UDP). No HTTP proxy can carry them, so a firewall has to let them through.

## The rest

| Field | Meaning |
| ----- | ------- |
| `AllowedMentions` | whom messages notify if they do not say so themselves, see [Formatting and mentions](Formatting#who-gets-notified) |
| `EnforceNonce` | makes it safe to repeat a message when the connection breaks, see [Errors](Errors#errors-from-the-network) |
| `WaitGuildTimeout` | how long `ClientReady` waits for all servers, 15 seconds without it |
| `Logger` | a `*slog.Logger` for what happens in the background |
| `Workers`, `Sequential` | how many handlers run at the same time, see [Running a bot](Running-a-Bot#several-things-at-the-same-time) |
| `WS` | the live connection, see [Large bots](Large-Bots) |
| `UserAccount` | signs in a user account, see [User accounts](User-Accounts) |

---

Next: [Running a bot](Running-a-Bot)
